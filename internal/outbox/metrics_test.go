package outbox

import (
	"testing"

	"github.com/svaloumas/company-service/internal/postgres/pgtest"
)

func TestOldestUnsentSeconds(t *testing.T) {
	pool, _ := pgtest.Start(t)

	age := func(t *testing.T) float64 {
		t.Helper()

		seconds, err := oldestUnsentSeconds(t.Context(), pool)
		if err != nil {
			t.Fatal(err)
		}
		return seconds
	}

	t.Run("without events it is 0", func(t *testing.T) {
		if got := age(t); got != 0 {
			t.Errorf("got %v, want 0", got)
		}
	})

	t.Run("it is the age of the oldest unsent event and not of the newest", func(t *testing.T) {
		saveEvents(t, pool, "1")
		if _, err := pool.Exec(t.Context(), `UPDATE company_events SET created_at = now() - interval '1 hour'`); err != nil {
			t.Fatal(err)
		}
		saveEvents(t, pool, "2")

		if got := age(t); got < 3600 || got > 3660 {
			t.Errorf("got %v, want about 3600", got)
		}
	})

	t.Run("when all events are sent it is 0 again", func(t *testing.T) {
		if _, err := NewRelay(pool, &fakePublisher{}).publishBatch(t.Context()); err != nil {
			t.Fatal(err)
		}
		if got := age(t); got != 0 {
			t.Errorf("got %v, want 0", got)
		}
	})
}
