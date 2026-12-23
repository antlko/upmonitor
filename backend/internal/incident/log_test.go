package incident

import (
	"context"
	"fmt"
	"testing"

	"upmonitor/internal/config"
	"upmonitor/internal/db"
)

func TestIncidentLog(t *testing.T) {
	database := openDB(t)
	svc := config.Service{ID: "svc"}
	code := func(c int) *int { return &c }
	step := func(prev, status string, c int, msg string, ts int64) {
		OnTransition(context.Background(), database, nil, svc, prev, Outcome{
			Status: status, StatusCode: code(c), Error: msg, Attempts: 1,
			Log: []db.ProbeAttempt{{Status: status, StatusCode: code(c)}},
		}, ts)
	}

	step(db.StatusOnline, db.StatusOffline, 500, "read tcp 10.0.0.1:1111->10.0.0.2:80: reset", 100)
	step(db.StatusOffline, db.StatusOffline, 500, "read tcp 10.0.0.1:2222->10.0.0.2:80: reset", 200)
	inc, _ := database.GetOngoingIncident("svc")
	entries, _ := database.ListIncidentLog(inc.ID)
	if len(entries) != 1 || len(entries[0].Detail) != 1 {
		t.Fatalf("unchanged failure: log = %+v", entries)
	}

	step(db.StatusOffline, db.StatusOffline, 503, "Service Unavailable", 300)
	step(db.StatusOffline, db.StatusOnline, 200, "", 400)
	entries, _ = database.ListIncidentLog(inc.ID)
	if len(entries) != 3 || *entries[1].StatusCode != 503 || entries[2].Status != db.StatusOnline || entries[2].Ts != 400 {
		t.Fatalf("log = %+v", entries)
	}

	step(db.StatusOnline, db.StatusWarning, 200, "boom", 500)
	all, _ := database.ListIncidents("svc", "", db.SeverityWarning, 0, 0)
	if entries, _ = database.ListIncidentLog(all[0].ID); len(entries) != 1 || entries[0].Error != "boom" {
		t.Fatalf("warning log = %+v", entries)
	}

	// Deleting the incident takes its log with it.
	if err := database.DeleteIncident(inc.ID); err != nil {
		t.Fatal(err)
	}
	if n, _ := database.CountIncidentLog(inc.ID); n != 0 {
		t.Errorf("log survived its incident: %d entries", n)
	}
}

func TestIncidentLogCapAndManualIncident(t *testing.T) {
	database := openDB(t)
	svc := config.Service{ID: "svc"}
	ctx := context.Background()

	// An unchanged offline cycle never creates an incident.
	OnTransition(ctx, database, nil, svc, db.StatusOffline, Outcome{Status: db.StatusOffline, Error: "x"}, 1)
	if list, _ := database.ListIncidents("", "", "", 0, 0); len(list) != 0 {
		t.Fatalf("created %d incidents", len(list))
	}

	// A failure attaches to a manual incident that is already open.
	inc, err := database.CreateIncident("svc", "manual", 1, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	OnTransition(ctx, database, nil, svc, db.StatusOnline, Outcome{Status: db.StatusOffline, Error: "first"}, 2)
	for i := range 150 {
		OnTransition(ctx, database, nil, svc, db.StatusOffline,
			Outcome{Status: db.StatusOffline, Error: fmt.Sprint(i)}, int64(3+i))
	}
	if n, _ := database.CountIncidentLog(inc.ID); n != maxLogEntries-1 {
		t.Fatalf("entries while offline = %d, want %d", n, maxLogEntries-1)
	}
	OnTransition(ctx, database, nil, svc, db.StatusOffline, Outcome{Status: db.StatusOnline}, 500)
	last, _ := database.LastIncidentLog(inc.ID)
	if n, _ := database.CountIncidentLog(inc.ID); n != maxLogEntries || last.Status != db.StatusOnline {
		t.Errorf("after resolve: %d entries, last %+v", n, last)
	}
}

// x509 puts the current time in its expiry error, so the text differs on every
// cycle of an otherwise unchanged outage.
func TestIncidentLogIgnoresCertClock(t *testing.T) {
	database := openDB(t)
	svc := config.Service{ID: "svc"}
	msg := func(now, rel, limit string) string {
		return `Get "https://example.com": tls: failed to verify certificate: x509: ` +
			"certificate has expired or is not yet valid: current time " + now + " is " + rel + " " + limit
	}
	prev := db.StatusOnline
	for i, e := range []string{
		msg("2026-01-02T00:00:00Z", "after", "2026-01-01T00:00:00Z"),
		msg("2026-01-02T00:00:30Z", "after", "2026-01-01T00:00:00Z"),
		msg("2026-01-02T01:01:00+01:00", "after", "2026-01-01T00:00:00Z"),
		// A different certificate is a real change.
		msg("2026-01-02T00:01:30Z", "before", "2026-02-01T00:00:00Z"),
	} {
		OnTransition(context.Background(), database, nil, svc, prev,
			Outcome{Status: db.StatusOffline, Error: e}, int64(100+i))
		prev = db.StatusOffline
	}
	inc, _ := database.GetOngoingIncident("svc")
	entries, _ := database.ListIncidentLog(inc.ID)
	if len(entries) != 2 || entries[1].Ts != 103 {
		t.Fatalf("log = %+v", entries)
	}
}
