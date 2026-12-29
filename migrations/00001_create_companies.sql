-- +goose Up
CREATE TABLE companies (
    id          uuid PRIMARY KEY,
    name        text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 15),
    description text CHECK (char_length(description) <= 3000),
    employees   integer NOT NULL CHECK (employees BETWEEN 0 AND 10000000),
    registered  boolean NOT NULL,
    type        text NOT NULL CHECK (type IN
        ('Corporations', 'NonProfit', 'Cooperative', 'Sole Proprietorship')),
    version     bigint NOT NULL DEFAULT 1,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    deleted_at  timestamptz
);

-- Names are unique ignoring case. Deleted companies do not count.
CREATE UNIQUE INDEX companies_name_unique
    ON companies (lower(name)) WHERE deleted_at IS NULL;

-- +goose Down
DROP TABLE companies;
