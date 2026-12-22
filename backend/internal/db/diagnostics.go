package db

// Positions of a log row relative to an incident.
const (
	LogBefore = "before"
	LogDuring = "during"
	LogAfter  = "after"
)

// Bounds on an incident's check log: context either side, and the first/last
// cycles of the incident itself (a long outage has thousands).
const (
	logContext = 5
	logHead    = 200
	logTail    = 50
)

// LogEntry is one check cycle around an incident.
type LogEntry struct {
	Check
	Position string
}

// ErrorGroup counts the identical failures seen during an incident.
type ErrorGroup struct {
	StatusCode *int
	Error      string
	Count      int
	FirstTs    int64
	LastTs     int64
}

// IncidentLog is the check history around a time span.
type IncidentLog struct {
	Entries []LogEntry // chronological
	Total   int        // cycles during the span
	Failed  int        // of those, not online
	Omitted int        // cycles during the span left out of Entries
	Errors  []ErrorGroup
}

// IncidentLog gathers a service's checks in [from, to] plus a little context.
func (db *DB) IncidentLog(serviceID string, from, to int64) (*IncidentLog, error) {
	out := &IncidentLog{Entries: []LogEntry{}, Errors: []ErrorGroup{}}
	err := db.QueryRow(`
		SELECT COUNT(*), COALESCE(SUM(status != 'online'), 0)
		FROM checks WHERE service_id = ? AND ts >= ? AND ts <= ?`,
		serviceID, from, to).Scan(&out.Total, &out.Failed)
	if err != nil {
		return nil, err
	}

	const cols = `SELECT id, ts, status, latency_ms, status_code, COALESCE(error, ''), attempts, COALESCE(details, '')
		FROM checks WHERE service_id = ? `
	add := func(position, clause string, args ...any) error {
		rows, err := db.Query(cols+clause, append([]any{serviceID}, args...)...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			e := LogEntry{Position: position}
			if err := rows.Scan(&e.ID, &e.Ts, &e.Status, &e.LatencyMs, &e.StatusCode, &e.Error, &e.Attempts, &e.Details); err != nil {
				return err
			}
			out.Entries = append(out.Entries, e)
		}
		return rows.Err()
	}

	if err := add(LogBefore, `AND id IN (SELECT id FROM checks WHERE service_id = ? AND ts < ? ORDER BY ts DESC, id DESC LIMIT ?)
		ORDER BY ts, id`, serviceID, from, logContext); err != nil {
		return nil, err
	}
	head := min(out.Total, logHead)
	tail := min(out.Total-head, logTail)
	out.Omitted = out.Total - head - tail
	if err := add(LogDuring, `AND ts >= ? AND ts <= ? ORDER BY ts, id LIMIT ?`, from, to, head); err != nil {
		return nil, err
	}
	if err := add(LogDuring, `AND ts >= ? AND ts <= ? ORDER BY ts, id LIMIT ? OFFSET ?`,
		from, to, tail, out.Total-tail); err != nil {
		return nil, err
	}
	if err := add(LogAfter, `AND ts > ? ORDER BY ts, id LIMIT ?`, to, logContext); err != nil {
		return nil, err
	}

	rows, err := db.Query(`
		SELECT status_code, COALESCE(error, ''), COUNT(*), MIN(ts), MAX(ts)
		FROM checks WHERE service_id = ? AND ts >= ? AND ts <= ? AND status != 'online'
		GROUP BY status_code, error ORDER BY COUNT(*) DESC, MIN(ts) LIMIT 10`, serviceID, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var g ErrorGroup
		if err := rows.Scan(&g.StatusCode, &g.Error, &g.Count, &g.FirstTs, &g.LastTs); err != nil {
			return nil, err
		}
		out.Errors = append(out.Errors, g)
	}
	return out, rows.Err()
}

// NotificationAttempt is one delivery logged for an incident.
type NotificationAttempt struct {
	Name   string
	Type   string
	Event  string
	Status string
	Error  string
	SentAt int64
}

// IncidentNotifications lists the deliveries for an incident, oldest first.
func (db *DB) IncidentNotifications(incidentID int64) ([]NotificationAttempt, error) {
	rows, err := db.Query(`
		SELECT i.name, i.type, n.event, n.status, COALESCE(n.error, ''), n.sent_at
		FROM notification_log n JOIN integrations i ON i.id = n.integration_id
		WHERE n.incident_id = ? ORDER BY n.sent_at, n.id`, incidentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []NotificationAttempt{}
	for rows.Next() {
		var n NotificationAttempt
		if err := rows.Scan(&n.Name, &n.Type, &n.Event, &n.Status, &n.Error, &n.SentAt); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}
