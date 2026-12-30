-- +goose Up

CREATE TABLE company_events (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY, -- the order for sending
    event_id     uuid NOT NULL,                                   -- same as in the payload, to find an event that a consumer reports
    company_id   uuid NOT NULL,
    payload      jsonb NOT NULL,                                  -- the whole event as it is sent to Kafka
    created_at   timestamptz NOT NULL DEFAULT now(),
    published_at timestamptz
);

CREATE INDEX company_events_unpublished
    ON company_events (id) WHERE published_at IS NULL;

-- +goose Down
DROP TABLE company_events;
