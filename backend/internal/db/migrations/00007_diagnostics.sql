-- +goose Up
-- JSON diagnostics for failed check cycles, and a copy of the triggering one on
-- the incident so the cause survives check retention.
ALTER TABLE checks ADD COLUMN details TEXT;
ALTER TABLE incidents ADD COLUMN cause TEXT;

-- +goose Down
ALTER TABLE incidents DROP COLUMN cause;
ALTER TABLE checks DROP COLUMN details;
