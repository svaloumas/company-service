package outbox

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/svaloumas/company-service/internal/postgres/pgtest"
)

// fakePublisher remembers the messages in the order they were sent.
type fakePublisher struct {
	sent      []string
	onPublish func(message string) error // can fail a message
}

func (p *fakePublisher) Publish(_ context.Context, _, value []byte) error {
	if p.onPublish != nil {
		if err := p.onPublish(string(value)); err != nil {
			return err
		}
	}
	p.sent = append(p.sent, string(value))
	return nil
}

func TestRelay(t *testing.T) {
	pool, _ := pgtest.Start(t)

	t.Run("when event 3 of 5 fails, 1 and 2 stay published and the next round continues from 3", func(t *testing.T) {
		saveEvents(t, pool, "1", "2", "3", "4", "5")
		errKafka := errors.New("kafka is down")
		publisher := &fakePublisher{onPublish: func(message string) error {
			if message == "3" {
				return errKafka
			}
			return nil
		}}
		relay := NewRelay(pool, publisher)

		sent, err := relay.publishBatch(t.Context())
		if sent != 2 || !errors.Is(err, errKafka) {
			t.Errorf("first round: got %d sent and error %v, want 2 and %v", sent, err, errKafka)
		}
		wantUnsent(t, pool, "3", "4", "5")

		publisher.onPublish = nil // kafka is back
		sent, err = relay.publishBatch(t.Context())
		if sent != 3 || err != nil {
			t.Errorf("second round: got %d sent and error %v, want 3 and no error", sent, err)
		}
		wantUnsent(t, pool)

		if want := []string{"1", "2", "3", "4", "5"}; !slices.Equal(publisher.sent, want) {
			t.Errorf("sent %v, want %v", publisher.sent, want)
		}
	})

	t.Run("while one relay is sending, a second one sends nothing", func(t *testing.T) {
		saveEvents(t, pool, "1", "2")
		secondPublisher := &fakePublisher{}
		second := NewRelay(pool, secondPublisher)

		firstPublisher := &fakePublisher{onPublish: func(string) error {
			// The first relay is in the middle of a round here.
			if sent, err := second.publishBatch(t.Context()); sent != 0 || err != nil {
				t.Errorf("second relay: got %d sent and error %v, want 0 and no error", sent, err)
			}
			return nil
		}}
		if _, err := NewRelay(pool, firstPublisher).publishBatch(t.Context()); err != nil {
			t.Fatal(err)
		}

		if want := []string{"1", "2"}; !slices.Equal(firstPublisher.sent, want) {
			t.Errorf("first relay sent %v, want %v", firstPublisher.sent, want)
		}
		wantUnsent(t, pool)
	})

	t.Run("when the first relay is done, the second one can send", func(t *testing.T) {
		saveEvents(t, pool, "1")
		if _, err := NewRelay(pool, &fakePublisher{}).publishBatch(t.Context()); err != nil {
			t.Fatal(err)
		}

		saveEvents(t, pool, "2")
		second := &fakePublisher{}
		if _, err := NewRelay(pool, second).publishBatch(t.Context()); err != nil {
			t.Fatal(err)
		}
		if want := []string{"2"}; !slices.Equal(second.sent, want) {
			t.Errorf("second relay sent %v, want %v", second.sent, want)
		}
	})
}

// saveEvents adds one unsent event for each payload.
func saveEvents(t *testing.T, pool *pgxpool.Pool, payloads ...string) {
	t.Helper()

	for _, payload := range payloads {
		_, err := pool.Exec(t.Context(), `
			INSERT INTO company_events (event_id, company_id, payload)
			VALUES (gen_random_uuid(), gen_random_uuid(), $1)`, payload)
		if err != nil {
			t.Fatal(err)
		}
	}
}

func wantUnsent(t *testing.T, pool *pgxpool.Pool, want ...string) {
	t.Helper()

	rows, err := pool.Query(t.Context(), `SELECT payload::text FROM company_events WHERE published_at IS NULL ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	got, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, want) {
		t.Errorf("unsent events: got %v, want %v", got, want)
	}
}
