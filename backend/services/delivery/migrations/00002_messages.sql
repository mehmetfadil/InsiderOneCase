-- +goose Up
-- One row per campaign, channel and user, so a repeated event adds nothing.
CREATE TABLE messages (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    campaign_id bigint NOT NULL,
    channel text NOT NULL,
    user_id bigint NOT NULL,
    recipient text NOT NULL,
    subject text NOT NULL,
    body text NOT NULL,
    status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'sent', 'failed', 'skipped')),
    -- Why the message was not sent.
    reason text NOT NULL DEFAULT '',
    -- When the message is due. A replica that takes a due message moves this
    -- ahead, so the message becomes due again if the replica dies.
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    -- Grows each time a replica takes the message. A result is stored only if
    -- the number is still the same.
    claim bigint NOT NULL DEFAULT 0,
    -- Sends to the provider, without those that it refused with a 429.
    attempts int NOT NULL DEFAULT 0,
    first_attempt_at timestamptz,
    -- Whether the provider may have accepted an attempt without us knowing.
    outcome_unknown boolean NOT NULL DEFAULT false,
    -- How often no consent record was found.
    consent_checks int NOT NULL DEFAULT 0,
    UNIQUE (campaign_id, channel, user_id)
);

-- In the order in which due messages are taken.
CREATE INDEX messages_due ON messages (channel, (first_attempt_at IS NULL), next_attempt_at, id)
    WHERE status = 'pending';
