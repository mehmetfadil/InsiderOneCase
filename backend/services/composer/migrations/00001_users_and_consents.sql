-- +goose Up
CREATE TABLE users (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    first_name text NOT NULL CHECK (first_name <> ''),
    last_name  text NOT NULL,
    email      text NOT NULL,
    phone      text NOT NULL,
    city       text NOT NULL
);
-- Identifies a user: the same address in another case is the same person.
CREATE UNIQUE INDEX users_email_key ON users (lower(email));

CREATE TABLE cart_additions (
    id       bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id  bigint NOT NULL REFERENCES users,
    added_at timestamptz NOT NULL
);
CREATE INDEX ON cart_additions (user_id, added_at);

CREATE TABLE purchases (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id      bigint NOT NULL REFERENCES users,
    amount_minor bigint NOT NULL CHECK (amount_minor > 0),
    purchased_at timestamptz NOT NULL
);
CREATE INDEX ON purchases (user_id, purchased_at);

CREATE TABLE consents (
    user_id bigint NOT NULL REFERENCES users,
    channel text NOT NULL CHECK (channel IN ('sms', 'email')),
    granted boolean NOT NULL,
    version bigint NOT NULL DEFAULT 1,
    PRIMARY KEY (user_id, channel)
);

CREATE TABLE outbox (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    routing_key  text NOT NULL,
    payload      jsonb NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    published_at timestamptz
);
CREATE INDEX outbox_unpublished ON outbox (id) WHERE published_at IS NULL;
