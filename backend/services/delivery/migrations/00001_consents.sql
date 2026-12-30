-- +goose Up
-- Local copy of the consents that composer owns, kept up to date by its events.
CREATE TABLE consents (
    user_id bigint NOT NULL,
    channel text NOT NULL,
    granted boolean NOT NULL,
    version bigint NOT NULL,
    PRIMARY KEY (user_id, channel)
);
