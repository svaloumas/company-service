package outbox

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

// NewOldestUnsentMetric returns the age of the oldest event that is not sent yet.
// It asks the database every time, so it is right even if the relay is stuck.
func NewOldestUnsentMetric(pool *pgxpool.Pool) prometheus.Collector {
	return prometheus.NewGaugeFunc(prometheus.GaugeOpts{
		Name: "outbox_oldest_unsent_seconds",
		Help: "Age of the oldest event that is not sent to Kafka yet, 0 if there is none.",
	}, func() float64 {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()

		age, err := oldestUnsentSeconds(ctx, pool)
		if err != nil {
			slog.ErrorContext(ctx, "metric is not available", "error", err)
			return math.NaN() // unknown, because 0 would mean that all is well
		}
		return age
	})
}

func oldestUnsentSeconds(ctx context.Context, pool *pgxpool.Pool) (float64, error) {
	var age float64
	err := pool.QueryRow(ctx, `
		SELECT coalesce(extract(epoch FROM now() - (
			SELECT created_at FROM company_events WHERE published_at IS NULL ORDER BY id LIMIT 1
		)), 0)::float8`).Scan(&age)
	if err != nil {
		return 0, fmt.Errorf("read age of the oldest unsent event: %w", err)
	}
	return age, nil
}
