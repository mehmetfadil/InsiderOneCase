-- +goose Up
-- A published event is deleted instead of marked. This also drops the index on
-- the events that were not published yet. There is only one kind of event, so the
-- primary key is enough to find the next ones.
DELETE FROM outbox WHERE published_at IS NOT NULL;
ALTER TABLE outbox DROP COLUMN published_at;
