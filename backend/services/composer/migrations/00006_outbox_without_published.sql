-- +goose Up
-- A published event is deleted instead of marked. This also drops the index on
-- the events that were not published yet.
DELETE FROM outbox WHERE published_at IS NOT NULL;
ALTER TABLE outbox DROP COLUMN published_at;
CREATE INDEX outbox_by_key ON outbox (routing_key, id);
