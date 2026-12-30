-- +goose Up
-- Each kind of event has its own publisher, so that many campaign messages do
-- not hold up consent changes.
CREATE INDEX outbox_unpublished_by_key ON outbox (routing_key, id) WHERE published_at IS NULL;
DROP INDEX outbox_unpublished;
