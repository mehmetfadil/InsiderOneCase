-- +goose Up
-- One spelling per number, so that the same number cannot be stored twice.
ALTER TABLE users
    ADD CONSTRAINT users_phone_format CHECK (phone ~ '^\+90[0-9]{10}$'),
    ADD CONSTRAINT users_phone_key UNIQUE (phone);
