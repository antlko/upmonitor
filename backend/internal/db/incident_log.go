package db

import (
	"database/sql"
	"encoding/json"
	"errors"
)

// ProbeAttempt is the diagnostics of one HTTP attempt within a check cycle. It
// is stored as JSON inside an incident log entry and served with the same field
// names. Timings are milliseconds and describe the last redirect hop; a nil
// timing means that phase did not happen (e.g. a reused connection). On a failed
// attempt an unfinished phase holds the time spent in it until giving up.
type ProbeAttempt struct {
	At         string `json:"at"` // RFC3339, start of the attempt
	Status     string `json:"status"`
	StatusCode *int   `json:"statusCode"`
	Error      string `json:"error"`
	TotalMs    int    `json:"totalMs"`
	DNSMs      *int   `json:"dnsMs"`
	ConnectMs  *int   `json:"connectMs"`
	TLSMs      *int   `json:"tlsMs"`
	TTFBMs     *int   `json:"ttfbMs"`
	RemoteIP   string `json:"remoteIp"`
	Reused     bool   `json:"reused"`

	// The fields below may carry secrets and are shown to admins only. Headers
	// and Body are captured for failed attempts only.
	FinalURL      string            `json:"finalUrl,omitempty"`
	Headers       map[string]string `json:"headers,omitempty"`
	Body          string            `json:"body,omitempty"`
	BodyTruncated bool              `json:"bodyTruncated,omitempty"`
}

// IncidentLogEntry is one recorded cycle in an incident's probe log.
type IncidentLogEntry struct {
	ID         int64
	IncidentID int64
	Ts         int64
	Status     string
	StatusCode *int
	LatencyMs  *int
	Error      string
	Attempts   int
	Detail     []ProbeAttempt
}

const incidentLogCols = `id, incident_id, ts, status, status_code, latency_ms, COALESCE(error, ''), attempts, detail`

func scanIncidentLog(row interface{ Scan(...any) error }) (*IncidentLogEntry, error) {
	var e IncidentLogEntry
	var detail string
	if err := row.Scan(&e.ID, &e.IncidentID, &e.Ts, &e.Status, &e.StatusCode, &e.LatencyMs,
		&e.Error, &e.Attempts, &detail); err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(detail), &e.Detail); err != nil {
		return nil, err
	}
	return &e, nil
}

type execer interface {
	Exec(query string, args ...any) (sql.Result, error)
}

// insertIncidentLog writes e; a zero ID lets SQLite assign one.
func insertIncidentLog(x execer, e IncidentLogEntry) error {
	detail := e.Detail
	if detail == nil {
		detail = []ProbeAttempt{}
	}
	data, err := json.Marshal(detail)
	if err != nil {
		return err
	}
	var id any
	if e.ID != 0 {
		id = e.ID
	}
	_, err = x.Exec(
		`INSERT INTO incident_log (id, incident_id, ts, status, status_code, latency_ms, error, attempts, detail)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, e.IncidentID, e.Ts, e.Status, e.StatusCode, e.LatencyMs, nullStr(e.Error), e.Attempts, string(data))
	return err
}

// AddIncidentLog appends an entry to an incident's probe log.
func (db *DB) AddIncidentLog(e IncidentLogEntry) error {
	e.ID = 0
	return insertIncidentLog(db, e)
}

// CountIncidentLog returns how many entries an incident's log holds.
func (db *DB) CountIncidentLog(incidentID int64) (int, error) {
	var n int
	err := db.QueryRow(`SELECT COUNT(*) FROM incident_log WHERE incident_id = ?`, incidentID).Scan(&n)
	return n, err
}

// LastIncidentLog returns the newest entry of an incident's log, or (nil, nil).
func (db *DB) LastIncidentLog(incidentID int64) (*IncidentLogEntry, error) {
	e, err := scanIncidentLog(db.QueryRow(
		`SELECT `+incidentLogCols+` FROM incident_log WHERE incident_id = ? ORDER BY id DESC LIMIT 1`, incidentID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return e, err
}

// ListIncidentLog returns an incident's log, oldest first.
func (db *DB) ListIncidentLog(incidentID int64) ([]IncidentLogEntry, error) {
	return db.queryIncidentLog(
		`SELECT `+incidentLogCols+` FROM incident_log WHERE incident_id = ? ORDER BY id ASC`, incidentID)
}

// AllIncidentLog returns every log entry across all incidents (for export).
func (db *DB) AllIncidentLog() ([]IncidentLogEntry, error) {
	return db.queryIncidentLog(`SELECT ` + incidentLogCols + ` FROM incident_log ORDER BY id ASC`)
}

func (db *DB) queryIncidentLog(q string, args ...any) ([]IncidentLogEntry, error) {
	rows, err := db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []IncidentLogEntry{}
	for rows.Next() {
		e, err := scanIncidentLog(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *e)
	}
	return out, rows.Err()
}
