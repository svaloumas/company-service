-- +goose Up

CREATE TABLE company_events (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY, -- the order for sending
    event_id     uuid NOT NULL,                                   -- consumers can spot duplicates by this field
    company_id   uuid NOT NULL,
    payload      jsonb NOT NULL, 
    created_at   timestamptz NOT NULL DEFAULT now(),
    published_at timestamptz
);

CREATE INDEX company_events_unpublished
    ON company_events (id) WHERE published_at IS NULL;

-- +goose Down
DROP TABLE company_events;
