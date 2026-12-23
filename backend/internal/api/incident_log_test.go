package api

import (
	"encoding/json"
	"io"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"

	"upmonitor/internal/config"
	"upmonitor/internal/db"
)

func TestGetIncidentDetailByRole(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	s := &Server{cfg: config.Default(), database: database}

	start := time.Now().Add(-2 * time.Hour).Unix()
	inc, err := database.CreateIncident("svc", "auto", start, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.ResolveIncident(inc.ID, start+3600); err != nil {
		t.Fatal(err)
	}
	msg := `Get "https://sso.example/cb?token=hush": context deadline exceeded`
	if err := database.AddIncidentLog(db.IncidentLogEntry{
		IncidentID: inc.ID, Ts: start, Status: db.StatusOffline, Error: msg, Attempts: 1,
		Detail: []db.ProbeAttempt{{
			Error: msg, RemoteIP: "10.0.0.9", FinalURL: "https://sso.example/cb?token=hush",
			Headers: map[string]string{"Location": "/x?token=hush"}, Body: "hush", BodyTruncated: true,
		}},
	}); err != nil {
		t.Fatal(err)
	}
	// Before the window, around the start, mid-outage, around the end.
	for _, ts := range []int64{start - 3000, start - 30, start, start + 1800, start + 3600} {
		if err := database.InsertCheck("svc", ts, db.StatusOffline, nil, nil, msg, 1); err != nil {
			t.Fatal(err)
		}
	}
	channel, err := database.CreateIntegration("slack", "ops", true, false, []byte(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := database.LogNotification(channel.ID, &inc.ID, "incident_start", "failed",
		"POST https://hooks.example/hush", start); err != nil {
		t.Fatal(err)
	}

	get := func(role string) (string, incidentDetailDTO) {
		app := fiber.New()
		app.Get("/i/:id", func(c fiber.Ctx) error {
			c.Locals(userLocalKey, &db.User{Role: role})
			return s.handleGetIncident(c)
		})
		res, err := app.Test(httptest.NewRequest("GET", "/i/1", nil))
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		var out incidentDetailDTO
		if err := json.Unmarshal(body, &out); err != nil {
			t.Fatalf("%v: %s", err, body)
		}
		return string(body), out
	}

	raw, out := get("readonly")
	if strings.Contains(raw, "hush") {
		t.Errorf("readonly response leaks a secret: %s", raw)
	}
	if a := out.Log[0].Detail[0]; a.RemoteIP != "10.0.0.9" || !strings.Contains(a.Error, "deadline") {
		t.Errorf("readonly attempt = %+v", a)
	}
	if len(out.Checks.Start) != 2 || len(out.Checks.End) != 1 || out.Checks.Omitted != 1 || out.Checks.Expired {
		t.Errorf("checks = %+v", out.Checks)
	}
	if len(out.Notifications) != 1 || out.Notifications[0].ChannelName != "ops" || out.Notifications[0].Status != "failed" {
		t.Errorf("notifications = %+v", out.Notifications)
	}

	_, out = get("admin")
	if a := out.Log[0].Detail[0]; a.Body != "hush" || a.FinalURL == "" || a.Headers["Location"] == "" {
		t.Errorf("admin attempt = %+v", a)
	}
}

func TestIncidentChecksOmittedCountsOnlyTheGap(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	s := &Server{cfg: config.Default(), database: database}

	// A 5s interval puts more cycles in the 10 minute margin than one list holds.
	now := time.Now()
	start := now.Add(-3 * time.Hour).Unix()
	seed := func(service string, duration int64) db.Incident {
		for ts := start - 700; ts <= start+duration+700; ts += 5 {
			if err := database.InsertCheck(service, ts, db.StatusOnline, nil, nil, "", 1); err != nil {
				t.Fatal(err)
			}
		}
		end := start + duration
		return db.Incident{ServiceID: service, StartedAt: start, ResolvedAt: &end}
	}

	short, err := s.incidentChecks(seed("short", 60), true, now)
	if err != nil {
		t.Fatal(err)
	}
	if short.Omitted != 0 {
		t.Errorf("short incident: omitted = %d, want 0", short.Omitted)
	}

	long, err := s.incidentChecks(seed("long", 3600), true, now)
	if err != nil {
		t.Fatal(err)
	}
	// Shown: start-500..start+495 and start+3100..start+4095.
	if want := (3100-495)/5 - 1; long.Omitted != want {
		t.Errorf("long incident: omitted = %d, want %d", long.Omitted, want)
	}
}
