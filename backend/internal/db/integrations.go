package db

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// Integration is a configured notification channel. Config is a JSON blob whose
// shape depends on Type (see internal/notify).
type Integration struct {
	ID      int64
	Type    string
	Name    string
	Enabled bool
	// NotifyWarnings opts this channel into warning notifications (a check that
	// recovered on a retry). Off by default: warnings are frequent by design.
	NotifyWarnings bool
	Config         json.RawMessage
	CreatedAt      int64
	UpdatedAt      int64
}

const integrationCols = `id, type, name, enabled, notify_warnings, config, created_at, updated_at`

func scanIntegration(row interface{ Scan(...any) error }) (*Integration, error) {
	var in Integration
	var cfg []byte
	if err := row.Scan(&in.ID, &in.Type, &in.Name, &in.Enabled, &in.NotifyWarnings, &cfg, &in.CreatedAt, &in.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	in.Config = json.RawMessage(cfg)
	return &in, nil
}

// CreateIntegration inserts a new notification channel and returns it.
func (db *DB) CreateIntegration(kind, name string, enabled, notifyWarnings bool, config json.RawMessage) (*Integration, error) {
	now := time.Now().Unix()
	res, err := db.Exec(
		`INSERT INTO integrations (type, name, enabled, notify_warnings, config, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		kind, name, enabled, notifyWarnings, []byte(config), now, now)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return db.GetIntegration(id)
}

// UpdateIntegration replaces a channel's name, flags and config.
func (db *DB) UpdateIntegration(id int64, name string, enabled, notifyWarnings bool, config json.RawMessage) (*Integration, error) {
	if _, err := db.Exec(
		`UPDATE integrations SET name = ?, enabled = ?, notify_warnings = ?, config = ?, updated_at = ? WHERE id = ?`,
		name, enabled, notifyWarnings, []byte(config), time.Now().Unix(), id); err != nil {
		return nil, err
	}
	return db.GetIntegration(id)
}

// DeleteIntegration removes a channel (its notification log cascades).
func (db *DB) DeleteIntegration(id int64) error {
	_, err := db.Exec(`DELETE FROM integrations WHERE id = ?`, id)
	return err
}

// GetIntegration returns a channel by id (ErrNotFound if absent).
func (db *DB) GetIntegration(id int64) (*Integration, error) {
	return scanIntegration(db.QueryRow(`SELECT `+integrationCols+` FROM integrations WHERE id = ?`, id))
}

// ListIntegrations returns all channels, oldest first.
func (db *DB) ListIntegrations() ([]Integration, error) {
	return db.queryIntegrations(`SELECT ` + integrationCols + ` FROM integrations ORDER BY created_at ASC, id ASC`)
}

// ListEnabledIntegrations returns only enabled channels.
func (db *DB) ListEnabledIntegrations() ([]Integration, error) {
	return db.queryIntegrations(`SELECT ` + integrationCols + ` FROM integrations WHERE enabled = 1 ORDER BY id ASC`)
}

func (db *DB) queryIntegrations(q string, args ...any) ([]Integration, error) {
	rows, err := db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Integration{}
	for rows.Next() {
		in, err := scanIntegration(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *in)
	}
	return out, rows.Err()
}

// LogNotification records a delivery attempt for auditing/debugging. incidentID
// is nil for a warning, which has no incident to point at.
func (db *DB) LogNotification(integrationID int64, incidentID *int64, event, status, errMsg string, ts int64) error {
	_, err := db.Exec(
		`INSERT INTO notification_log (integration_id, incident_id, event, status, error, sent_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		integrationID, incidentID, event, status, nullStr(errMsg), ts)
	return err
}

// NotificationDelivery is one logged delivery attempt for an incident. The
// stored error text is deliberately not selected: it can contain bot tokens or
// webhook URLs.
type NotificationDelivery struct {
	ChannelName string
	ChannelType string
	Event       string
	Status      string
	SentAt      int64
}

// ListIncidentNotifications returns an incident's delivery attempts, oldest first.
func (db *DB) ListIncidentNotifications(incidentID int64) ([]NotificationDelivery, error) {
	rows, err := db.Query(`
		SELECT i.name, i.type, n.event, n.status, n.sent_at
		FROM notification_log n JOIN integrations i ON i.id = n.integration_id
		WHERE n.incident_id = ? ORDER BY n.sent_at ASC, n.id ASC`, incidentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []NotificationDelivery{}
	for rows.Next() {
		var d NotificationDelivery
		if err := rows.Scan(&d.ChannelName, &d.ChannelType, &d.Event, &d.Status, &d.SentAt); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// ReplaceIntegrations deletes all integrations and inserts the given ones,
// preserving IDs (for archive import). notification_log rows cascade away.
func (db *DB) ReplaceIntegrations(integrations []Integration) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`DELETE FROM integrations`); err != nil {
		return err
	}
	for _, in := range integrations {
		cfg := in.Config
		if cfg == nil {
			cfg = json.RawMessage("{}")
		}
		if _, err := tx.Exec(
			`INSERT INTO integrations (id, type, name, enabled, notify_warnings, config, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			in.ID, in.Type, in.Name, in.Enabled, in.NotifyWarnings, []byte(cfg), in.CreatedAt, in.UpdatedAt); err != nil {
			return err
		}
	}
	return tx.Commit()
}
