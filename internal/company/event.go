package company

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
)

type eventType string

const (
	eventCreated eventType = "company.created"
	eventUpdated eventType = "company.updated"
	eventDeleted eventType = "company.deleted"
)

// event is the message that other services receive. It has the full company, so
// they do not need to call back.
type event struct {
	ID         uuid.UUID `json:"event_id"`
	Type       eventType `json:"type"`
	OccurredAt time.Time `json:"occurred_at"`
	Company    Company   `json:"company"`
}

// insertEvent saves an event for a change of c. Call it after the change and in
// the same transaction: the change locks the company, so the events of a company
// are always in the order of its changes.
func insertEvent(ctx context.Context, tx pgx.Tx, t eventType, c Company) error {
	e := event{
		ID:         uuid.NewV7(),
		Type:       t,
		OccurredAt: c.UpdatedAt,
		Company:    c,
	}
	payload, err := json.Marshal(e)
	if err != nil {
		return fmt.Errorf("encode event: %w", err)
	}

	_, err = tx.Exec(ctx, `INSERT INTO company_events (event_id, company_id, payload) VALUES ($1, $2, $3)`,
		e.ID, c.ID, payload)
	if err != nil {
		return fmt.Errorf("insert event: %w", err)
	}
	return nil
}
