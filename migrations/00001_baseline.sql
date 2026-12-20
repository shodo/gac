-- Baseline: no schema yet. It records version 1 so that every database starts its
-- migration history from the same point.

-- +goose Up
SELECT 1;

-- +goose Down
SELECT 1;
