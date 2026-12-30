// Package outbox sends the saved events to Kafka.
package outbox

import (
	"context"
	"fmt"
	"log/slog"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	batchSize    = 100
	pollInterval = time.Second // wait when there is nothing more to send

	// batchTimeout is for a database that does not answer. Sending stops earlier,
	// because saving the progress needs the rest of that time.
	maxSendingTime = 30 * time.Second
	batchTimeout   = time.Minute

	// Wait after a failure. It doubles every time, up to the maximum.
	minBackoff = 500 * time.Millisecond
	maxBackoff = 30 * time.Second

	// lockID identifies the relay lock in PostgreSQL. The value has no meaning.
	lockID = 7_305_118
)

// Publisher sends one message and returns when it is confirmed.
type Publisher interface {
	Publish(ctx context.Context, key, value []byte) error
}

// Relay sends the events of the outbox table in the order they were saved.
type Relay struct {
	pool      *pgxpool.Pool
	publisher Publisher
}

// NewRelay returns a relay that reads the events from pool.
func NewRelay(pool *pgxpool.Pool, publisher Publisher) *Relay {
	return &Relay{pool: pool, publisher: publisher}
}

// Run sends events until ctx is cancelled.
func (r *Relay) Run(ctx context.Context) {
	nextBackoff := minBackoff
	for {
		var wait time.Duration
		sent, err := r.publishBatch(ctx)
		switch {
		case ctx.Err() != nil:
			return
		case err != nil:
			wait = nextBackoff
			nextBackoff = min(nextBackoff*2, maxBackoff)
			slog.ErrorContext(ctx, "publishing events failed", "error", err, "retry_in", wait.String())
		case sent == batchSize:
			wait = 0 // the batch was full, so there may be more events
			nextBackoff = minBackoff
		default:
			wait = pollInterval // everything is sent
			nextBackoff = minBackoff
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

type savedEvent struct {
	ID        int64
	CompanyID uuid.UUID
	Payload   []byte
}

// publishBatch sends the oldest unsent events, one by one, and returns how many
// were sent. It stops at the first failure, so that no event overtakes another.
// The events sent before the failure are still marked as published.
func (r *Relay) publishBatch(ctx context.Context) (sent int, err error) {
	conn, err := r.pool.Acquire(ctx)
	if err != nil {
		return 0, fmt.Errorf("connect to database: %w", err)
	}
	defer conn.Release()

	// When the service stops, finish the current event and save the progress.
	workCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), batchTimeout)
	defer cancel()

	var ids []int64
	var publishErr error
	err = pgx.BeginFunc(workCtx, conn, func(tx pgx.Tx) error {
		// Only one replica sends events at a time. PostgreSQL releases the lock
		// when the transaction ends, also if the service crashes.
		var locked bool
		if err := tx.QueryRow(workCtx, `SELECT pg_try_advisory_xact_lock($1)`, lockID).Scan(&locked); err != nil {
			return fmt.Errorf("lock relay: %w", err)
		}
		if !locked {
			return nil
		}

		events, err := unsentEvents(workCtx, tx)
		if err != nil {
			return err
		}
		start := time.Now()
		for _, e := range events {
			if ctx.Err() != nil || time.Since(start) > maxSendingTime {
				break
			}
			if err := r.publisher.Publish(workCtx, []byte(e.CompanyID.String()), e.Payload); err != nil {
				publishErr = fmt.Errorf("publish event %d: %w", e.ID, err)
				break
			}
			ids = append(ids, e.ID)
		}

		_, err = tx.Exec(workCtx, `UPDATE company_events SET published_at = clock_timestamp() WHERE id = ANY($1)`, ids)
		if err != nil {
			return fmt.Errorf("mark events as published: %w", err)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return len(ids), publishErr
}

func unsentEvents(ctx context.Context, tx pgx.Tx) ([]savedEvent, error) {
	rows, err := tx.Query(ctx, `
		SELECT id, company_id, payload FROM company_events
		WHERE published_at IS NULL ORDER BY id LIMIT $1`, batchSize)
	if err != nil {
		return nil, fmt.Errorf("read unsent events: %w", err)
	}
	events, err := pgx.CollectRows(rows, pgx.RowToStructByName[savedEvent])
	if err != nil {
		return nil, fmt.Errorf("read unsent events: %w", err)
	}
	return events, nil
}
