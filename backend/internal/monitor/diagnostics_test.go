package monitor

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"upmonitor/internal/config"
	"upmonitor/internal/db"
)

func TestCheckDiagnosticsOnBadStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Set-Cookie", "sid=hunter2")
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("database is down " + strings.Repeat("x", 5000)))
	}))
	defer srv.Close()

	d := Check(context.Background(), srv.Client(), config.Service{URL: srv.URL + "/h?token=abc"}).Diag
	if d.Phase != PhaseResponse || d.StatusCode == nil || *d.StatusCode != 503 || d.RemoteAddr == "" {
		t.Errorf("diagnostics = %+v", d)
	}
	if !strings.HasPrefix(d.Body, "database is down") || len(d.Body) != maxBodySnippet || !d.Truncated {
		t.Errorf("body len=%d truncated=%v", len(d.Body), d.Truncated)
	}
	if d.Headers["Set-Cookie"] != "[redacted]" || strings.Contains(d.URL, "abc") {
		t.Errorf("secrets leaked: %v %s", d.Headers, d.URL)
	}
}

func TestCheckDiagnosticsPhaseOnFailure(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close() // refused

	res := Check(context.Background(), http.DefaultClient, config.Service{URL: url})
	if res.Status != db.StatusOffline || res.Diag.Phase != PhaseConnect || res.Diag.Error == "" {
		t.Errorf("result = %s %+v", res.Status, res.Diag)
	}
}

func TestDetailsStoredOnceWhileFailureUnchanged(t *testing.T) {
	w := &worker{}
	cycle := func(status, phase string) cycleResult {
		d := Diagnostics{Phase: phase}
		return cycleResult{Result: Result{Status: status, Diag: d}, Trail: []Diagnostics{d}}
	}
	steps := []struct {
		prev, status, phase string
		stored              bool
	}{
		{db.StatusOnline, db.StatusOffline, PhaseConnect, true},
		{db.StatusOffline, db.StatusOffline, PhaseConnect, false},
		{db.StatusOffline, db.StatusOffline, PhaseWait, true},
		{db.StatusOffline, db.StatusOnline, PhaseResponse, false},
		{db.StatusOnline, db.StatusOffline, PhaseWait, true},
	}
	for i, s := range steps {
		got := w.detailsToStore(config.Service{}, s.prev, cycle(s.status, s.phase))
		if (got != "") != s.stored {
			t.Errorf("step %d: stored = %v, want %v", i, got != "", s.stored)
		}
	}
}
