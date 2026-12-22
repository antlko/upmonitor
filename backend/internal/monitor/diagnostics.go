package monitor

import (
	"crypto/tls"
	"encoding/json"
	"io"
	"mime"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Phases a request passes through. A failed attempt records the one it was in.
const (
	PhaseDNS      = "dns"
	PhaseConnect  = "connect"
	PhaseTLS      = "tls"
	PhaseSend     = "send"
	PhaseWait     = "wait"     // request sent, no response yet
	PhaseResponse = "response" // a response arrived (e.g. unexpected status)
)

// maxBodySnippet bounds how much of a failing response body is kept.
const maxBodySnippet = 2048

// Diagnostics is what one attempt observed. It is stored as JSON alongside
// failed cycles. Headers and Body are only ever shown to admins.
type Diagnostics struct {
	Attempt     int               `json:"attempt"`
	At          time.Time         `json:"at"`
	Method      string            `json:"method"`
	URL         string            `json:"url"` // after redirects, without query or credentials
	Phase       string            `json:"phase"`
	StatusCode  *int              `json:"statusCode,omitempty"`
	Error       string            `json:"error,omitempty"`
	RemoteAddr  string            `json:"remoteAddr,omitempty"`
	ResolvedIPs []string          `json:"resolvedIps,omitempty"`
	Reused      bool              `json:"reused,omitempty"` // kept-alive connection: no dns/connect/tls
	DNSMs       *int              `json:"dnsMs,omitempty"`
	ConnectMs   *int              `json:"connectMs,omitempty"`
	TLSMs       *int              `json:"tlsMs,omitempty"`
	TTFBMs      *int              `json:"ttfbMs,omitempty"`
	TotalMs     int               `json:"totalMs"`
	Proto       string            `json:"proto,omitempty"`
	Headers     map[string]string `json:"headers,omitempty"`
	Body        string            `json:"body,omitempty"`
	Truncated   bool              `json:"bodyTruncated,omitempty"`
}

// tracer collects httptrace events. The hooks can run concurrently (dual-stack
// dialing) and even after client.Do has returned, hence the lock.
type tracer struct {
	mu    sync.Mutex
	d     Diagnostics
	start time.Time

	dnsStart, connStart, tlsStart time.Time
}

func since(t time.Time) *int {
	if t.IsZero() {
		return nil
	}
	ms := int(time.Since(t).Milliseconds())
	return &ms
}

func (t *tracer) locked(fn func()) {
	t.mu.Lock()
	defer t.mu.Unlock()
	fn()
}

func (t *tracer) hooks() *httptrace.ClientTrace {
	return &httptrace.ClientTrace{
		// A new hop (first request or redirect): drop the previous hop's data.
		GetConn: func(string) {
			t.locked(func() {
				t.d.Phase, t.d.RemoteAddr, t.d.ResolvedIPs, t.d.Reused = PhaseConnect, "", nil, false
				t.d.DNSMs, t.d.ConnectMs, t.d.TLSMs, t.d.TTFBMs = nil, nil, nil, nil
				t.connStart = time.Time{}
			})
		},
		DNSStart: func(httptrace.DNSStartInfo) {
			t.locked(func() { t.d.Phase, t.dnsStart = PhaseDNS, time.Now() })
		},
		DNSDone: func(i httptrace.DNSDoneInfo) {
			t.locked(func() {
				t.d.DNSMs = since(t.dnsStart)
				for _, a := range i.Addrs {
					t.d.ResolvedIPs = append(t.d.ResolvedIPs, a.String())
				}
				if i.Err == nil {
					t.d.Phase = PhaseConnect
				}
			})
		},
		ConnectStart: func(_, addr string) {
			t.locked(func() {
				t.d.RemoteAddr = addr
				if t.connStart.IsZero() {
					t.connStart = time.Now()
				}
			})
		},
		ConnectDone: func(_, addr string, err error) {
			t.locked(func() {
				if err == nil {
					t.d.RemoteAddr, t.d.ConnectMs = addr, since(t.connStart)
				}
			})
		},
		TLSHandshakeStart: func() {
			t.locked(func() { t.d.Phase, t.tlsStart = PhaseTLS, time.Now() })
		},
		TLSHandshakeDone: func(_ tls.ConnectionState, err error) {
			t.locked(func() { t.d.TLSMs = since(t.tlsStart) })
		},
		GotConn: func(i httptrace.GotConnInfo) {
			var addr net.Addr
			if i.Conn != nil {
				addr = i.Conn.RemoteAddr()
			}
			t.locked(func() {
				t.d.Phase, t.d.Reused = PhaseSend, i.Reused
				if addr != nil {
					t.d.RemoteAddr = addr.String()
				}
			})
		},
		WroteRequest: func(i httptrace.WroteRequestInfo) {
			t.locked(func() {
				if i.Err == nil {
					t.d.Phase = PhaseWait
				}
			})
		},
		GotFirstResponseByte: func() {
			t.locked(func() { t.d.Phase, t.d.TTFBMs = PhaseResponse, since(t.start) })
		},
	}
}

// snapshot copies what has been collected so far.
func (t *tracer) snapshot() Diagnostics {
	t.mu.Lock()
	defer t.mu.Unlock()
	d := t.d
	d.ResolvedIPs = append([]string(nil), d.ResolvedIPs...)
	d.TotalMs = int(time.Since(t.start).Milliseconds())
	return d
}

// cleanURL drops credentials, query and fragment, which tend to carry tokens.
func cleanURL(u *url.URL) string {
	c := *u
	c.User, c.RawQuery, c.ForceQuery, c.Fragment, c.RawFragment = nil, "", false, "", ""
	return c.String()
}

// safeHeaders flattens response headers, redacting anything credential-like.
func safeHeaders(h http.Header) map[string]string {
	out := make(map[string]string, len(h))
	for name, values := range h {
		v := strings.Join(values, ", ")
		lower := strings.ToLower(name)
		for _, secret := range []string{"cookie", "authorization", "token", "secret", "api-key", "apikey", "session"} {
			if strings.Contains(lower, secret) {
				v = "[redacted]"
				break
			}
		}
		if lower == "location" {
			if u, err := url.Parse(v); err == nil {
				v = cleanURL(u)
			}
		}
		if len(v) > 300 {
			v = strings.ToValidUTF8(v[:300], "") + "…"
		}
		out[name] = v
	}
	return out
}

// bodySnippet reads the start of a textual response body; binary content is
// skipped. A read error just yields whatever arrived.
func bodySnippet(resp *http.Response) (string, bool) {
	if ct := resp.Header.Get("Content-Type"); ct != "" {
		mt, _, _ := mime.ParseMediaType(ct)
		textual := strings.HasPrefix(mt, "text/")
		for _, kind := range []string{"json", "xml", "javascript"} {
			textual = textual || strings.Contains(mt, kind)
		}
		if !textual {
			return "", false
		}
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, maxBodySnippet+1))
	truncated := len(b) > maxBodySnippet
	if truncated {
		b = b[:maxBodySnippet]
	}
	return strings.ToValidUTF8(string(b), ""), truncated
}

// encodeDiagnostics renders a cycle's attempts for storage ("" when empty).
func encodeDiagnostics(attempts []Diagnostics) string {
	if len(attempts) == 0 {
		return ""
	}
	b, err := json.Marshal(attempts)
	if err != nil {
		return ""
	}
	return string(b)
}
