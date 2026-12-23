-- +goose Up
-- Detailed probe log of an incident. It lives with the incident (not with
-- `checks`), so it survives check retention and dies with the incident.
CREATE TABLE incident_log (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    incident_id INTEGER NOT NULL REFERENCES incidents (id) ON DELETE CASCADE,
    ts          INTEGER NOT NULL,
    status      TEXT NOT NULL,
    status_code INTEGER,
    latency_ms  INTEGER,
    error       TEXT,
    attempts    INTEGER NOT NULL DEFAULT 1,
    detail      TEXT NOT NULL DEFAULT '[]' -- JSON array of db.ProbeAttempt
);
CREATE INDEX idx_incident_log_incident ON incident_log (incident_id, id);

-- +goose Down
DROP INDEX idx_incident_log_incident;
DROP TABLE incident_log;
