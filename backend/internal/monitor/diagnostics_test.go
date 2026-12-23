package monitor

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"upmonitor/internal/config"
	"upmonitor/internal/db"
)

func checkURL(t *testing.T, client *http.Client, url string, timeout time.Duration) Result {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return Check(ctx, client, config.Service{URL: url})
}

func TestProbeFailedResponse(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Server", "nginx")
		w.Header().Set("Retry-After", strings.Repeat("9", 1000))
		w.Header().Set("Set-Cookie", "session=secret")
		w.Header().Set("X-Custom", "nope")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, "boom "+strings.Repeat("é", 4000))
	}))
	defer srv.Close()

	p := checkURL(t, srv.Client(), srv.URL, 5*time.Second).Probe

	if p.Status != db.StatusOffline || p.StatusCode == nil || *p.StatusCode != 500 || p.At == "" {
		t.Fatalf("probe = %+v", p)
	}
	if p.RemoteIP != "127.0.0.1" || p.ConnectMs == nil || p.TLSMs == nil || p.TTFBMs == nil || p.Reused {
		t.Errorf("connection diagnostics = %+v", p)
	}
	if p.Headers["Server"] != "nginx" || len(p.Headers["Retry-After"]) != maxHeaderValue {
		t.Errorf("headers = %v", p.Headers)
	}
	if _, ok := p.Headers["Set-Cookie"]; ok || p.Headers["X-Custom"] != "" {
		t.Errorf("headers outside the allowlist were kept: %v", p.Headers)
	}
	if !p.BodyTruncated || len(p.Body) > maxBodySnippet || !utf8.ValidString(p.Body) ||
		!strings.HasPrefix(p.Body, "boom ") || strings.ContainsRune(p.Body, utf8.RuneError) {
		t.Errorf("body: truncated=%v len=%d", p.BodyTruncated, len(p.Body))
	}
}

func TestProbeSuccessKeepsNoContent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Server", "nginx")
		_, _ = io.WriteString(w, "private")
	}))
	defer srv.Close()

	client := srv.Client()
	p := checkURL(t, client, srv.URL, 5*time.Second).Probe
	if p.Status != db.StatusOnline || p.Body != "" || p.Headers != nil || p.FinalURL != "" {
		t.Errorf("probe = %+v", p)
	}
	again := checkURL(t, client, srv.URL, 5*time.Second).Probe
	if !again.Reused || again.ConnectMs != nil || again.RemoteIP != "127.0.0.1" {
		t.Errorf("reused connection probe = %+v", again)
	}
}

func TestProbeRefusedConnection(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	url := "http://" + l.Addr().String()
	l.Close()

	p := checkURL(t, &http.Client{Transport: &http.Transport{}}, url, 5*time.Second).Probe

	if p.Status != db.StatusOffline || p.Error == "" || p.StatusCode != nil {
		t.Fatalf("probe = %+v", p)
	}
	if p.RemoteIP != "127.0.0.1" || p.ConnectMs == nil || p.TTFBMs != nil {
		t.Errorf("diagnostics = %+v", p)
	}
}

func TestProbeTimeout(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	defer srv.Close()
	defer close(release)

	p := checkURL(t, srv.Client(), srv.URL, 100*time.Millisecond).Probe

	if !strings.Contains(p.Error, "deadline") || p.RemoteIP != "127.0.0.1" || p.ConnectMs == nil ||
		p.TTFBMs != nil || p.TotalMs < 90 {
		t.Errorf("probe = %+v", p)
	}
}

func TestProbeRedirect(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			http.Redirect(w, r, "/login?token=abc", http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer srv.Close()

	p := checkURL(t, srv.Client(), srv.URL+"/", 5*time.Second).Probe

	if p.FinalURL != srv.URL+"/login?token=abc" || p.StatusCode == nil || *p.StatusCode != 502 || p.TTFBMs == nil {
		t.Errorf("probe = %+v", p)
	}
}

func TestRunCycleRecordsEveryAttempt(t *testing.T) {
	for _, tt := range []struct {
		name      string
		codes     []int
		delays    []int
		wantCodes []int
	}{
		{"warning", []int{500, 200}, []int{0}, []int{500, 200}},
		{"offline", []int{500, 502, 503}, []int{0}, []int{500, 502, 503}},
		{"ladder cut short", []int{500}, []int{1000}, []int{500}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			srv, _ := codeServer(t, tt.codes...)
			s := &Scheduler{client: srv.Client()}
			got := s.runCycle(context.Background(), config.Service{
				URL:   srv.URL,
				Check: config.ServiceCheck{Interval: 300, Timeout: 5, RetryAttempts: 3, RetryDelays: tt.delays},
			}, db.StatusOnline)

			if len(got.Log) != len(tt.wantCodes) {
				t.Fatalf("recorded %d attempts, want %d", len(got.Log), len(tt.wantCodes))
			}
			for i, want := range tt.wantCodes {
				if code := got.Log[i].StatusCode; code == nil || *code != want {
					t.Errorf("attempt %d code = %v, want %d", i+1, code, want)
				}
			}
		})
	}
}
