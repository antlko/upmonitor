package api

import (
	"regexp"
	"time"

	"upmonitor/internal/config"
	"upmonitor/internal/db"
)

const (
	// minCheckMargin and checkMarginIntervals size the window of cycles shown
	// around an incident's start and end: whichever is larger.
	minCheckMargin       = 10 * time.Minute
	checkMarginIntervals = 5
	// checksPerHalf bounds the cycles returned before, and after, each edge.
	checksPerHalf = 100
)

// urlPattern matches URLs inside an error message; locationPattern matches the
// quoted Location value of a redirect the client could not parse.
var (
	urlPattern      = regexp.MustCompile(`[a-zA-Z][a-zA-Z0-9+.-]*://[^\s"']+`)
	locationPattern = regexp.MustCompile(`Location header .*`)
)

// redactError removes URLs from an error for non-admins: after a redirect the
// message names the target, which can carry tokens.
func redactError(msg string, admin bool) string {
	if admin {
		return msg
	}
	msg = locationPattern.ReplaceAllString(msg, "Location header [redacted]")
	return urlPattern.ReplaceAllString(msg, "[url]")
}

// incidentLog loads an incident's probe log, stripping what only admins may see.
func (s *Server) incidentLog(id int64, admin bool) ([]incidentLogDTO, error) {
	entries, err := s.conn().ListIncidentLog(id)
	if err != nil {
		return nil, err
	}
	out := make([]incidentLogDTO, 0, len(entries))
	for _, e := range entries {
		for i := range e.Detail {
			a := &e.Detail[i]
			a.Error = redactError(a.Error, admin)
			if !admin {
				a.FinalURL, a.Headers, a.Body, a.BodyTruncated = "", nil, "", false
			}
		}
		out = append(out, incidentLogDTO{
			ID: e.ID, Ts: iso(e.Ts), Status: e.Status, StatusCode: e.StatusCode, LatencyMs: e.LatencyMs,
			Error: redactError(e.Error, admin), Attempts: e.Attempts, Detail: e.Detail,
		})
	}
	return out, nil
}

// incidentChecks loads the stored cycles around the incident's start and end (or
// now, while it is ongoing).
func (s *Server) incidentChecks(inc db.Incident, admin bool, now time.Time) (incidentChecksDTO, error) {
	out := incidentChecksDTO{Start: []checkRowDTO{}, End: []checkRowDTO{}}
	cfg := s.config()
	margin := minCheckMargin
	if svc := cfg.Find(inc.ServiceID); svc != nil {
		margin = max(margin, checkMarginIntervals*time.Duration(svc.Check.Interval)*time.Second)
	}
	m := int64(margin / time.Second)
	end := now.Unix()
	if inc.ResolvedAt != nil {
		end = *inc.ResolvedAt
	}
	start := inc.StartedAt

	days := cfg.Settings.Check.RetentionDays
	if days < 1 {
		days = config.DefaultRetentionDays
	}
	out.Expired = start-m < now.Add(-time.Duration(days)*24*time.Hour).Unix()

	database := s.conn()
	seen := map[int64]bool{}
	// The inner edges of the two lists, which bound the gap between them.
	var lastStart, firstEnd int64
	around := func(edge int64, dst *[]checkRowDTO) error {
		before, err := database.ChecksBetween(inc.ServiceID, edge-m, edge-1, checksPerHalf, true)
		if err != nil {
			return err
		}
		after, err := database.ChecksBetween(inc.ServiceID, edge, edge+m, checksPerHalf, false)
		if err != nil {
			return err
		}
		for _, row := range append(before, after...) {
			if seen[row.ID] {
				continue
			}
			seen[row.ID] = true
			if dst == &out.Start {
				lastStart = row.Ts
			} else if len(*dst) == 0 {
				firstEnd = row.Ts
			}
			dto := toCheckRowDTO(row)
			dto.Error = redactError(dto.Error, admin)
			*dst = append(*dst, dto)
		}
		return nil
	}
	if err := around(start, &out.Start); err != nil {
		return out, err
	}
	if err := around(end, &out.End); err != nil {
		return out, err
	}
	// Only the gap between the lists is counted, since that is where the reader
	// sees it; cycles cut off before the start or after the end are not.
	if len(out.Start) > 0 && len(out.End) > 0 {
		n, err := database.CountChecksBetween(inc.ServiceID, lastStart+1, firstEnd-1)
		if err != nil {
			return out, err
		}
		out.Omitted = n
	}
	return out, nil
}
