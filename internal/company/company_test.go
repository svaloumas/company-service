package company

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func validInput() Input {
	return Input{
		Name:        new("test-company"),
		Description: new("Makes everything"),
		Employees:   new(10),
		Registered:  new(true),
		Type:        new(NonProfit),
	}
}

func TestSetAcceptsValidInput(t *testing.T) {
	tests := []struct {
		name string
		edit func(*Input)
	}{
		{"all fields", func(*Input) {}},
		{"no description", func(in *Input) { in.Description = nil }},
		{"longest name", func(in *Input) { in.Name = new(strings.Repeat("Ω", 15)) }},
		{"longest description", func(in *Input) { in.Description = new(strings.Repeat("Ω", 3000)) }},
		{"description with several lines", func(in *Input) { in.Description = new("one\n\ttwo") }},
		{"no employees and not registered", func(in *Input) { in.Employees, in.Registered = new(0), new(false) }},
		{"most employees", func(in *Input) { in.Employees = new(10_000_000) }},
		{"type with a space", func(in *Input) { in.Type = new(Type("Sole Proprietorship")) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := validInput()
			tt.edit(&in)

			var c Company
			if err := c.set(in); err != nil {
				t.Error(err)
			}
		})
	}
}

func TestSetRejectsInvalidInput(t *testing.T) {
	tests := []struct {
		name   string
		edit   func(*Input)
		fields []string
	}{
		{"nothing sent", func(in *Input) { *in = Input{} }, []string{"name", "employees", "registered", "type"}},
		{"blank name", func(in *Input) { in.Name = new("  ") }, []string{"name"}},
		{"long name", func(in *Input) { in.Name = new(strings.Repeat("a", 16)) }, []string{"name"}},
		{"null character in name", func(in *Input) { in.Name = new("test\x00company") }, []string{"name"}},
		{"long description", func(in *Input) { in.Description = new(strings.Repeat("a", 3001)) }, []string{"description"}},
		{"null character in description", func(in *Input) { in.Description = new("a\x00b") }, []string{"description"}},
		{"negative employees", func(in *Input) { in.Employees = new(-1) }, []string{"employees"}},
		{"too many employees", func(in *Input) { in.Employees = new(10_000_001) }, []string{"employees"}},
		{"unknown type", func(in *Input) { in.Type = new(Type("nonprofit")) }, []string{"type"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := validInput()
			tt.edit(&in)

			var c Company
			err := c.set(in)

			var invalid *ValidationError
			if !errors.As(err, &invalid) {
				t.Fatalf("got %v, want a ValidationError", err)
			}
			var fields []string
			for _, f := range invalid.Fields {
				fields = append(fields, f.Field)
			}
			if !slices.Equal(fields, tt.fields) {
				t.Errorf("invalid fields: got %v, want %v", fields, tt.fields)
			}
			if c != (Company{}) {
				t.Errorf("the company changed: %+v", c)
			}
		})
	}
}
