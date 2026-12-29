-- +goose Up
-- When the first seed run started. Seeded history is dated relative to it, also
-- by a later run that adds the users an interrupted one left out.
CREATE TABLE seed_run (
    single     boolean PRIMARY KEY DEFAULT true CHECK (single),
    started_at timestamptz NOT NULL DEFAULT now()
);
