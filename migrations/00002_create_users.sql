-- +goose Up
CREATE TABLE users (
    id            uuid PRIMARY KEY,
    email         text NOT NULL,
    password_hash text NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now()
);

-- Emails are unique ignoring case.
CREATE UNIQUE INDEX users_email_unique ON users (lower(email));

-- +goose Down
DROP TABLE users;
