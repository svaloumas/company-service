package company

import (
	"context"
	"errors"
	"fmt"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	columns = `id, name, coalesce(description, '') AS description, employees,
		registered, type, version, created_at, updated_at`

	selectByID = `SELECT ` + columns + ` FROM companies WHERE id = $1 AND deleted_at IS NULL`
)

// PostgresRepository stores the companies in PostgreSQL.
type PostgresRepository struct {
	pool *pgxpool.Pool
}

// NewPostgresRepository returns a repository that uses pool.
func NewPostgresRepository(pool *pgxpool.Pool) *PostgresRepository {
	return &PostgresRepository{pool: pool}
}

// Create creates a new company in the repository.
func (r *PostgresRepository) Create(ctx context.Context, c Company) (Company, error) {
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		var err error
		c, err = queryCompany(ctx, tx, `
			INSERT INTO companies (id, name, description, employees, registered, type)
			VALUES ($1, $2, nullif($3, ''), $4, $5, $6)
			RETURNING `+columns,
			c.ID, c.Name, c.Description, c.Employees, c.Registered, c.Type)
		if err != nil {
			return err
		}
		return insertEvent(ctx, tx, eventCreated, c)
	})
	if err != nil {
		return Company{}, err
	}
	return c, nil
}

// Get retrieves a company by its ID from the repository.
func (r *PostgresRepository) Get(ctx context.Context, id uuid.UUID) (Company, error) {
	return queryCompany(ctx, r.pool, selectByID, id)
}

// Update updates an existing company in the repository.
func (r *PostgresRepository) Update(
	ctx context.Context, id uuid.UUID, change func(*Company) (changed bool, err error),
) (Company, error) {
	var c Company
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		var err error
		// The lock makes other updates of this company wait for this one.
		c, err = queryCompany(ctx, tx, selectByID+` FOR UPDATE`, id)
		if err != nil {
			return err
		}

		changed, err := change(&c)
		// !changed means nothing to do, so we return early the current (cached) company.
		if err != nil || !changed {
			return err
		}

		// now() is the start of the transaction, which can be before the
		// previous update if this one had to wait.
		c, err = queryCompany(ctx, tx, `
			UPDATE companies
			SET name = $2, description = nullif($3, ''), employees = $4, registered = $5,
				type = $6, version = version + 1, updated_at = clock_timestamp()
			WHERE id = $1
			RETURNING `+columns,
			id, c.Name, c.Description, c.Employees, c.Registered, c.Type)
		if err != nil {
			return err
		}
		return insertEvent(ctx, tx, eventUpdated, c)
	})
	if err != nil {
		return Company{}, err
	}
	return c, nil
}

// Delete marks a company as deleted in the repository.
func (r *PostgresRepository) Delete(ctx context.Context, id uuid.UUID, check func(Company) error) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		c, err := queryCompany(ctx, tx, selectByID+` FOR UPDATE`, id)
		if err != nil {
			return err
		}
		if err := check(c); err != nil {
			return err
		}

		c, err = queryCompany(ctx, tx, `
			UPDATE companies
			SET deleted_at = clock_timestamp(), updated_at = clock_timestamp(), version = version + 1
			WHERE id = $1
			RETURNING `+columns, id)
		if err != nil {
			return err
		}
		return insertEvent(ctx, tx, eventDeleted, c)
	})
}

// querier is implemented by both a pool and a transaction.
type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// queryCompany runs a query that returns one company.
func queryCompany(ctx context.Context, db querier, sql string, args ...any) (Company, error) {
	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		return Company{}, fmt.Errorf("query company: %w", err)
	}

	c, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[Company])

	var pgErr *pgconn.PgError
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return Company{}, ErrNotFound
	case errors.As(err, &pgErr) && pgErr.ConstraintName == "companies_name_unique":
		return Company{}, ErrNameTaken
	case err != nil:
		return Company{}, fmt.Errorf("query company: %w", err)
	}

	// The API always shows UTC, wherever the service runs.
	c.CreatedAt, c.UpdatedAt = c.CreatedAt.UTC(), c.UpdatedAt.UTC()
	return c, nil
}
