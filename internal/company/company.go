package company

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
	"uuid"
)

// The same limits are enforced by the database.
const (
	maxNameLength        = 15
	maxDescriptionLength = 3000
	maxEmployees         = 10_000_000
)

var (
	ErrNotFound       = errors.New("company not found")
	ErrNameTaken      = errors.New("company name is already taken")
	ErrVersionChanged = errors.New("the company has changed, read it again")
)

// Type is the legal form of a company.
type Type string

// The supported company types.
const (
	Corporations       Type = "Corporations"
	NonProfit          Type = "NonProfit"
	Cooperative        Type = "Cooperative"
	SoleProprietorship Type = "Sole Proprietorship"
)

var types = []Type{Corporations, NonProfit, Cooperative, SoleProprietorship}

// Company is a stored company.
type Company struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Employees   int       `json:"employees"`
	Registered  bool      `json:"registered"`
	Type        Type      `json:"type"`
	Version     int64     `json:"version"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// Input holds the fields a client can set. A nil field has no value.
type Input struct {
	Name        *string `json:"name"`
	Description *string `json:"description"`
	Employees   *int    `json:"employees"`
	Registered  *bool   `json:"registered"`
	Type        *Type   `json:"type"`
}

// ValidationError lists all the invalid fields of an Input.
type ValidationError struct {
	Fields []FieldError
}

// FieldError describes what is wrong with one field.
type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

func (e *ValidationError) Error() string {
	parts := make([]string, len(e.Fields))
	for i, f := range e.Fields {
		parts[i] = f.Field + " " + f.Message
	}
	return "invalid company: " + strings.Join(parts, ", ")
}

// checkVersion returns ErrVersionChanged if the client expects another version.
// A nil version means that the client accepts any.
func (c Company) checkVersion(expected *int64) error {
	if expected != nil && *expected != c.Version {
		return ErrVersionChanged
	}
	return nil
}

// input returns the current values of the company.
func (c Company) input() Input {
	return Input{
		Name:        &c.Name,
		Description: &c.Description,
		Employees:   &c.Employees,
		Registered:  &c.Registered,
		Type:        &c.Type,
	}
}

// set validates input and copies its values to the company. An invalid input
// leaves the company as it was.
func (c *Company) set(in Input) error {
	in = in.normalize()
	if err := in.validate(); err != nil {
		return err
	}

	c.Name = *in.Name
	c.Description = *in.Description
	c.Employees = *in.Employees
	c.Registered = *in.Registered
	c.Type = *in.Type
	return nil
}

// normalize trims the name and turns a nil description into an empty one. In a
// patch, a description is nil only when the client sends null. When the client
// leaves it out, it still has the current value, see Service.Patch.
func (in Input) normalize() Input {
	if in.Name != nil {
		in.Name = new(strings.TrimSpace(*in.Name))
	}
	if in.Description == nil {
		in.Description = new("")
	}
	return in
}

func (in Input) validate() error {
	var fields []FieldError

	switch {
	case in.Name == nil:
		fields = append(fields, FieldError{"name", "is required"})
	case *in.Name == "" || utf8.RuneCountInString(*in.Name) > maxNameLength:
		fields = append(fields, FieldError{"name", fmt.Sprintf("must have 1 to %d characters", maxNameLength)})
	case strings.ContainsFunc(*in.Name, unicode.IsControl):
		fields = append(fields, FieldError{"name", "must not contain control characters"})
	}

	switch {
	case utf8.RuneCountInString(*in.Description) > maxDescriptionLength:
		fields = append(fields, FieldError{"description", fmt.Sprintf("must have at most %d characters", maxDescriptionLength)})
	case strings.ContainsRune(*in.Description, 0): // PostgreSQL cannot store it
		fields = append(fields, FieldError{"description", "must not contain null characters"})
	}

	switch {
	case in.Employees == nil:
		fields = append(fields, FieldError{"employees", "is required"})
	case *in.Employees < 0 || *in.Employees > maxEmployees:
		fields = append(fields, FieldError{"employees", fmt.Sprintf("must be between 0 and %d", maxEmployees)})
	}

	if in.Registered == nil {
		fields = append(fields, FieldError{"registered", "is required"})
	}

	switch {
	case in.Type == nil:
		fields = append(fields, FieldError{"type", "is required"})
	case !slices.Contains(types, *in.Type):
		fields = append(fields, FieldError{"type", fmt.Sprintf("must be one of %q", types)})
	}

	if len(fields) > 0 {
		return &ValidationError{Fields: fields}
	}
	return nil
}
