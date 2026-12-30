-- +goose Up
-- The newest known status of every finished message. A repeated or late event is
-- recognized by its version, so that it is not counted again.
CREATE TABLE messages (
    message_id  bigint PRIMARY KEY,
    campaign_id bigint NOT NULL,
    channel     text NOT NULL,
    status      text NOT NULL,
    reason      text NOT NULL,
    version     bigint NOT NULL
);

-- How many messages have each status, changed together with the messages. Reading
-- the statistics does not depend on the number of messages.
CREATE TABLE counts (
    campaign_id bigint NOT NULL,
    channel     text NOT NULL,
    status      text NOT NULL,
    reason      text NOT NULL,
    count       bigint NOT NULL,
    PRIMARY KEY (campaign_id, channel, status, reason)
);
