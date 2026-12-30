-- +goose Up
-- These tables hold briefs and masked values. PostgreSQL logs the whole row when a
-- CHECK or NOT NULL constraint fails, so the columns with text have none that the
-- service does not guarantee itself.
CREATE TABLE campaigns (
    id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    title           text NOT NULL,
    status          text NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    approved_at     timestamptz,
    version         bigint NOT NULL,
    -- Copies for the campaign list, from the latest brief and the last turn.
    recipients      json,
    next_attempt_at timestamptz
);

-- What the marketer asked for and what came back. The last turn is the only one
-- that can be in progress.
CREATE TABLE turns (
    campaign_id             bigint NOT NULL REFERENCES campaigns,
    id                      integer NOT NULL, -- 1, 2, 3 in each campaign
    kind                    text NOT NULL,
    message                 text NOT NULL,
    status                  text NOT NULL,
    segment                 json,
    ignored_parts           json NOT NULL,
    audience_change_refused boolean NOT NULL,
    content                 json,
    checks                  json,
    retry                   json,
    problem                 json,
    -- The brief as Claude sees it and the values behind its tokens.
    masked_message          text NOT NULL,
    tokens                  json NOT NULL,
    -- Failed attempts of the current call.
    failures                integer NOT NULL,
    -- When a worker may take the turn. While one works on it, this is the end of
    -- its lease, and lease tells its writes from those of an earlier worker.
    due_at                  timestamptz,
    lease                   bigint NOT NULL,
    leased                  boolean NOT NULL,
    PRIMARY KEY (campaign_id, id)
);
CREATE INDEX turns_due ON turns (due_at) WHERE status IN ('generating', 'retrying');
