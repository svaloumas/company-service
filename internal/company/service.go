package company

import (
	"context"
	"uuid"
)

// Repository stores the companies.
type Repository interface {
	// Create stores a new company and returns it with its version and
	// timestamps. It returns ErrNameTaken if the name is in use.
	Create(ctx context.Context, c Company) (Company, error)

	// Get returns ErrNotFound if the company does not exist or is deleted.
	Get(ctx context.Context, id uuid.UUID) (Company, error)

	// Update locks the company, calls change and stores the result, all in one
	// transaction. It stores nothing if change reports no change or an error.
	Update(ctx context.Context, id uuid.UUID, change func(*Company) (changed bool, err error)) (Company, error)

	// Delete locks the company, calls check and deletes the company, all in one
	// transaction. It deletes nothing if check returns an error.
	Delete(ctx context.Context, id uuid.UUID, check func(Company) error) error
}

// Service applies the business rules.
type Service struct {
	repo Repository
}

// NewService returns a service that stores the companies in repo.
func NewService(repo Repository) *Service {
	return &Service{repo: repo}
}

// Create validates in and stores it as a new company.
func (s *Service) Create(ctx context.Context, in Input) (Company, error) {
	c := Company{ID: uuid.NewV7()}
	if err := c.set(in); err != nil {
		return Company{}, err
	}
	return s.repo.Create(ctx, c)
}

// Get returns the company with the given ID.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (Company, error) {
	return s.repo.Get(ctx, id)
}

// Patch updates the company with the given ID. The function apply receives the
// current values and changes the ones that need to be updated. If version is not
// nil, the company must still have that version.
func (s *Service) Patch(ctx context.Context, id uuid.UUID, version *int64, apply func(*Input) error) (Company, error) {
	return s.repo.Update(ctx, id, func(c *Company) (bool, error) {
		if err := c.checkVersion(version); err != nil {
			return false, err
		}
		before := *c

		in := c.input()
		if err := apply(&in); err != nil {
			return false, err
		}
		if err := c.set(in); err != nil {
			return false, err
		}
		return *c != before, nil
	})
}

// Delete deletes the company with the given ID. If version is not nil, the
// company must still have that version.
func (s *Service) Delete(ctx context.Context, id uuid.UUID, version *int64) error {
	return s.repo.Delete(ctx, id, func(c Company) error {
		return c.checkVersion(version)
	})
}
