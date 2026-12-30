-- +goose Up
-- The rate limiter that all replicas share, one row per channel.
CREATE TABLE channels (
    channel text PRIMARY KEY,
    -- The first send slot that nobody has reserved.
    next_slot timestamptz NOT NULL DEFAULT '-infinity',
    paused_until timestamptz NOT NULL DEFAULT '-infinity',
    -- Grows with every pause, which makes the slots reserved before it invalid.
    pauses bigint NOT NULL DEFAULT 0
);

INSERT INTO channels (channel) VALUES ('sms'), ('email');
