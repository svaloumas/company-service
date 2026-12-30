package company

import (
	"context"
	"errors"
	"testing"
	"uuid"
)

// fakeRepository keeps the companies in memory.
type fakeRepository map[uuid.UUID]Company

func (r fakeRepository) Create(_ context.Context, c Company) (Company, error) {
	c.Version = 1
	r[c.ID] = c
	return c, nil
}

func (r fakeRepository) Get(_ context.Context, id uuid.UUID) (Company, error) {
	c, ok := r[id]
	if !ok {
		return Company{}, ErrNotFound
	}
	return c, nil
}

func (r fakeRepository) Update(ctx context.Context, id uuid.UUID, change func(*Company) (bool, error)) (Company, error) {
	c, err := r.Get(ctx, id)
	if err != nil {
		return Company{}, err
	}
	changed, err := change(&c)
	if err != nil {
		return Company{}, err
	}
	if changed {
		c.Version++
		r[id] = c
	}
	return c, nil
}

func (r fakeRepository) Delete(ctx context.Context, id uuid.UUID, check func(Company) error) error {
	c, err := r.Get(ctx, id)
	if err != nil {
		return err
	}
	if err := check(c); err != nil {
		return err
	}
	delete(r, id)
	return nil
}

func TestCreate(t *testing.T) {
	repo := fakeRepository{}
	in := validInput()
	in.Name = new("  test-company ")

	got, err := NewService(repo).Create(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}

	want := Company{
		ID:          got.ID, // generated
		Name:        "test-company",
		Description: "Makes everything",
		Employees:   10,
		Registered:  true,
		Type:        NonProfit,
		Version:     1,
	}
	if got.ID == uuid.Nil() {
		t.Error("the company has no ID")
	}
	if got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if repo[got.ID] != want {
		t.Errorf("stored %+v, want %+v", repo[got.ID], want)
	}
}

func TestCreateDoesNotStoreInvalidInput(t *testing.T) {
	repo := fakeRepository{}

	_, err := NewService(repo).Create(t.Context(), Input{})

	var invalid *ValidationError
	if !errors.As(err, &invalid) {
		t.Errorf("got %v, want a ValidationError", err)
	}
	if len(repo) != 0 {
		t.Errorf("stored %v", repo)
	}
}

func TestPatch(t *testing.T) {
	current := Company{
		ID:          uuid.New(),
		Name:        "test-company",
		Description: "Makes everything",
		Employees:   10,
		Registered:  true,
		Type:        NonProfit,
		Version:     1,
	}
	errBadRequest := errors.New("bad request")

	tests := []struct {
		name    string
		apply   func(*Input) error
		want    func(*Company) // expected difference from current
		invalid bool
		err     error
	}{
		{
			name:  "changes only the given field",
			apply: func(in *Input) error { *in.Employees = 0; return nil },
			want:  func(c *Company) { c.Employees, c.Version = 0, 2 },
		},
		{
			name:  "clears the description",
			apply: func(in *Input) error { in.Description = nil; return nil },
			want:  func(c *Company) { c.Description, c.Version = "", 2 },
		},
		{
			name:  "same values are not a change",
			apply: func(in *Input) error { *in.Name = " test-company "; return nil },
			want:  func(*Company) {},
		},
		{
			name:    "required field cannot be cleared",
			apply:   func(in *Input) error { in.Name = nil; return nil },
			want:    func(*Company) {},
			invalid: true,
		},
		{
			name:  "error while applying",
			apply: func(in *Input) error { *in.Employees = 5; return errBadRequest },
			want:  func(*Company) {},
			err:   errBadRequest,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := fakeRepository{current.ID: current}

			got, err := NewService(repo).Patch(t.Context(), current.ID, nil, tt.apply)

			want := current
			tt.want(&want)
			if repo[current.ID] != want {
				t.Errorf("stored %+v, want %+v", repo[current.ID], want)
			}

			var invalid *ValidationError
			switch {
			case tt.invalid:
				if !errors.As(err, &invalid) {
					t.Errorf("got %v, want a ValidationError", err)
				}
			case !errors.Is(err, tt.err):
				t.Errorf("got error %v, want %v", err, tt.err)
			case err == nil && got != want:
				t.Errorf("got %+v, want %+v", got, want)
			}
		})
	}
}

func TestPatchUnknownCompany(t *testing.T) {
	_, err := NewService(fakeRepository{}).Patch(t.Context(), uuid.New(), nil, func(*Input) error { return nil })
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("got %v, want %v", err, ErrNotFound)
	}
}
