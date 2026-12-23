package monitor

import (
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"upmonitor/internal/db"
)

// Limits on what is kept from a failed response.
const (
	maxBodySnippet = 2 << 10
	maxHeaderValue = 256
)

// capturedHeaders is an allowlist: anything else, Set-Cookie above all, is dropped.
var capturedHeaders = []string{
	"Server", "Content-Type", "Location", "Retry-After", "Via",
	"X-Request-Id", "X-Correlation-Id", "X-Amzn-Requestid", "X-Amz-Request-Id",
	"X-Amzn-Trace-Id", "Cf-Ray",
}

// phase is the time span of one connection step.
type phase struct{ start, end time.Time }

// hop holds what was observed for one request of a redirect chain.
type hop struct {
	start, firstByte  time.Time
	dns, connect, tls phase
	remoteAddr        string
	gotConn, reused   bool
}

// tracer collects httptrace events. The transport may call them concurrently
// (dual-stack dialing) or after the request is over (a dial that outlives it),
// hence the mutex and the done flag.
type tracer struct {
	mu   sync.Mutex
	hop  hop
	done bool
}

func (t *tracer) record(f func(h *hop, now time.Time)) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.done {
		f(&t.hop, time.Now())
	}
}

func (t *tracer) trace() *httptrace.ClientTrace {
	return &httptrace.ClientTrace{
		// Called once per redirect hop: only the last hop is reported.
		GetConn: func(string) {
			t.record(func(h *hop, now time.Time) { *h = hop{start: now} })
		},
		DNSStart: func(httptrace.DNSStartInfo) {
			t.record(func(h *hop, now time.Time) {
				if !h.gotConn {
					h.dns = phase{start: now}
				}
			})
		},
		DNSDone: func(httptrace.DNSDoneInfo) {
			t.record(func(h *hop, now time.Time) {
				if !h.gotConn {
					h.dns.end = now
				}
			})
		},
		ConnectStart: func(_, addr string) {
			t.record(func(h *hop, now time.Time) {
				if !h.gotConn && h.connect.start.IsZero() {
					h.connect.start, h.remoteAddr = now, addr
				}
			})
		},
		ConnectDone: func(_, addr string, err error) {
			t.record(func(h *hop, now time.Time) {
				// Once one dial has succeeded, later ones are the losers.
				if h.gotConn || (!h.connect.end.IsZero() && err != nil) {
					return
				}
				h.connect.end = now
				if err == nil {
					h.remoteAddr = addr
				}
			})
		},
		TLSHandshakeStart: func() {
			t.record(func(h *hop, now time.Time) { h.tls = phase{start: now} })
		},
		TLSHandshakeDone: func(tls.ConnectionState, error) {
			t.record(func(h *hop, now time.Time) { h.tls.end = now })
		},
		GotConn: func(info httptrace.GotConnInfo) {
			t.record(func(h *hop, _ time.Time) {
				h.gotConn, h.reused = true, info.Reused
				if info.Conn != nil {
					h.remoteAddr = info.Conn.RemoteAddr().String()
				}
				if info.Reused {
					h.dns, h.connect, h.tls = phase{}, phase{}, phase{}
				}
			})
		},
		GotFirstResponseByte: func() {
			t.record(func(h *hop, now time.Time) { h.firstByte = now })
		},
	}
}

// finish copies the observations into p and ignores all later events.
func (t *tracer) finish(p *db.ProbeAttempt, failed bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.done = true
	now := time.Now()
	span := func(ph phase) *int {
		end := ph.end
		if end.IsZero() && failed {
			end = now
		}
		if ph.start.IsZero() || end.IsZero() {
			return nil
		}
		ms := msSince(ph.start, end)
		return &ms
	}
	h := t.hop
	p.DNSMs, p.ConnectMs, p.TLSMs = span(h.dns), span(h.connect), span(h.tls)
	if !h.firstByte.IsZero() {
		ms := msSince(h.start, h.firstByte)
		p.TTFBMs = &ms
	}
	p.Reused = h.reused
	p.RemoteIP = h.remoteAddr
	if host, _, err := net.SplitHostPort(h.remoteAddr); err == nil {
		p.RemoteIP = host
	}
}

func msSince(start, end time.Time) int { return int(end.Sub(start).Milliseconds()) }

// captureHeaders keeps the allowlisted headers, with capped values.
func captureHeaders(h http.Header) map[string]string {
	out := map[string]string{}
	for _, name := range capturedHeaders {
		if v := strings.Join(h.Values(name), ", "); v != "" {
			out[name], _ = truncateUTF8(v, maxHeaderValue)
		}
	}
	return out
}

// captureBody reads the first bytes of a response body as valid UTF-8 and
// reports whether there was more. A read error keeps whatever arrived.
func captureBody(r io.Reader) (string, bool) {
	data, _ := io.ReadAll(io.LimitReader(r, maxBodySnippet+1))
	return truncateUTF8(string(data), maxBodySnippet)
}

// truncateUTF8 caps s at limit bytes without splitting a rune and replaces
// invalid sequences.
func truncateUTF8(s string, limit int) (string, bool) {
	truncated := len(s) > limit
	if truncated {
		cut := limit
		for cut > limit-utf8.UTFMax && !utf8.RuneStart(s[cut]) {
			cut--
		}
		s = s[:cut]
	}
	return strings.ToValidUTF8(s, "\uFFFD"), truncated
}
