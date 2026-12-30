-- +goose Up
-- Grows by 1 each time the status changes.
ALTER TABLE messages ADD COLUMN status_version bigint NOT NULL DEFAULT 0;

-- Status changes that still have to be published for tracking.
CREATE TABLE outbox (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    routing_key  text NOT NULL,
    payload      jsonb NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    published_at timestamptz
);
CREATE INDEX outbox_unpublished ON outbox (id) WHERE published_at IS NULL;
