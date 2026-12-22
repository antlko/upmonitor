package api

import (
	"encoding/json"
	"regexp"
	"time"

	"github.com/gofiber/fiber/v3"

	"upmonitor/internal/db"
	"upmonitor/internal/monitor"
)

type incidentCheckConfigDTO struct {
	URL string `json:"url"`
	checkDTO
}

type errorGroupDTO struct {
	StatusCode *int   `json:"statusCode"`
	Error      string `json:"error"`
	Count      int    `json:"count"`
	FirstAt    string `json:"firstAt"`
	LastAt     string `json:"lastAt"`
}

type logEntryDTO struct {
	checkRowDTO
	Position string                `json:"position"`
	Details  []monitor.Diagnostics `json:"details"`
}

type notificationDTO struct {
	Name   string `json:"name"`
	Type   string `json:"type"`
	Event  string `json:"event"`
	Status string `json:"status"`
	Error  string `json:"error"`
	SentAt string `json:"sentAt"`
}

type incidentDiagnosticsDTO struct {
	// Service is the CURRENT check configuration; null if the service is gone.
	Service       *incidentCheckConfigDTO `json:"service"`
	Cause         []monitor.Diagnostics   `json:"cause"`
	TotalChecks   int                     `json:"totalChecks"`
	FailedChecks  int                     `json:"failedChecks"`
	OmittedChecks int                     `json:"omittedChecks"`
	Errors        []errorGroupDTO         `json:"errors"`
	Log           []logEntryDTO           `json:"log"`
	Notifications []notificationDTO       `json:"notifications"`
	RetentionDays int                     `json:"retentionDays"`
}

// URLs in delivery errors carry secrets (Telegram bot token, Slack webhook).
var urlPattern = regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://[^\s"']+`)

// decodeDiagnostics parses stored attempts. Response headers and bodies can hold
// internal data, so only admins get them.
func decodeDiagnostics(raw string, admin bool) []monitor.Diagnostics {
	out := []monitor.Diagnostics{}
	if raw == "" || json.Unmarshal([]byte(raw), &out) != nil {
		return []monitor.Diagnostics{}
	}
	if !admin {
		for i := range out {
			out[i].Headers, out[i].Body, out[i].Truncated = nil, "", false
		}
	}
	return out
}

// GET /api/incidents/:id/diagnostics → why it happened and what was logged.
func (s *Server) handleIncidentDiagnostics(c fiber.Ctx) error {
	inc, err := s.incidentParam(c)
	if err != nil {
		return err
	}
	u := userLocal(c)
	admin := u != nil && u.Role == "admin"

	end := time.Now().Unix()
	if inc.ResolvedAt != nil {
		end = *inc.ResolvedAt
	}
	log, err := s.conn().IncidentLog(inc.ServiceID, inc.StartedAt, end)
	if err != nil {
		return fiber.NewError(fiber.StatusInternalServerError, "could not load check log")
	}
	sent, err := s.conn().IncidentNotifications(inc.ID)
	if err != nil {
		return fiber.NewError(fiber.StatusInternalServerError, "could not load notifications")
	}

	cfg := s.config()
	out := incidentDiagnosticsDTO{
		Cause:         decodeDiagnostics(inc.Cause, admin),
		TotalChecks:   log.Total,
		FailedChecks:  log.Failed,
		OmittedChecks: log.Omitted,
		Errors:        []errorGroupDTO{},
		Log:           []logEntryDTO{},
		Notifications: []notificationDTO{},
		RetentionDays: cfg.Settings.Check.RetentionDays,
	}
	if svc := cfg.Find(inc.ServiceID); svc != nil {
		out.Service = &incidentCheckConfigDTO{URL: svc.URL, checkDTO: toServiceDTO(*svc, nil).Check}
	}
	for _, g := range log.Errors {
		out.Errors = append(out.Errors, errorGroupDTO{
			StatusCode: g.StatusCode, Error: g.Error, Count: g.Count,
			FirstAt: iso(g.FirstTs), LastAt: iso(g.LastTs),
		})
	}
	for _, e := range log.Entries {
		details := decodeDiagnostics(e.Details, admin)
		// Warnings (and edited incidents) carry no stored cause; use the check's.
		if len(out.Cause) == 0 && e.Position == db.LogDuring && len(details) > 0 {
			out.Cause = details
		}
		out.Log = append(out.Log, logEntryDTO{checkRowDTO: toCheckRowDTO(e.Check), Position: e.Position, Details: details})
	}
	for _, n := range sent {
		dto := notificationDTO{Name: n.Name, Type: n.Type, Event: n.Event, Status: n.Status, SentAt: iso(n.SentAt)}
		if admin {
			dto.Error = urlPattern.ReplaceAllString(n.Error, "[url]")
		}
		out.Notifications = append(out.Notifications, dto)
	}
	return c.JSON(out)
}
