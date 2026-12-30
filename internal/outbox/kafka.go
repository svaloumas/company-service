package outbox

import (
	"context"
	"fmt"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/svaloumas/company-service/internal/config"
)

// publishTimeout includes the retries that the Kafka client does by itself.
const publishTimeout = 10 * time.Second

// KafkaPublisher sends messages to a Kafka topic.
type KafkaPublisher struct {
	client *kgo.Client
}

// NewKafkaPublisher returns a publisher.
func NewKafkaPublisher(cfg config.Kafka) (*KafkaPublisher, error) {
	client, err := kgo.NewClient(
		kgo.SeedBrokers(cfg.Brokers...),
		kgo.DefaultProduceTopic(cfg.Topic),
		// Without this, a message that is already on its way could
		// block the relay forever. It can cause a duplicate, which the
		// consumers have to expect anyway.
		kgo.AllowIdempotentProduceCancellation(),
	)
	if err != nil {
		return nil, fmt.Errorf("create kafka client: %w", err)
	}
	return &KafkaPublisher{client: client}, nil
}

// Publish sends a message and waits until all the in-sync replicas have it.
// Messages with the same key keep their order.
func (p *KafkaPublisher) Publish(ctx context.Context, key, value []byte) error {
	ctx, cancel := context.WithTimeout(ctx, publishTimeout)
	defer cancel()
	return p.client.ProduceSync(ctx, &kgo.Record{Key: key, Value: value}).FirstErr()
}

// Close closes the connections to Kafka.
func (p *KafkaPublisher) Close() {
	p.client.Close()
}
