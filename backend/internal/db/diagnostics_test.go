package db

import (
	"path/filepath"
	"testing"
)

func TestIncidentLog(t *testing.T) {
	database, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	// 10 online, 300 offline (ts 10..309), 10 online.
	for ts := int64(0); ts < 320; ts++ {
		status, errMsg := StatusOnline, ""
		if ts >= 10 && ts < 310 {
			status, errMsg = StatusOffline, "boom"
		}
		if err := database.InsertCheck("svc", ts, status, nil, nil, errMsg, 1); err != nil {
			t.Fatal(err)
		}
	}

	log, err := database.IncidentLog("svc", 10, 310)
	if err != nil {
		t.Fatal(err)
	}
	// The span includes the recovery cycle at ts 310.
	if log.Total != 301 || log.Failed != 300 || log.Omitted != 51 {
		t.Errorf("total=%d failed=%d omitted=%d", log.Total, log.Failed, log.Omitted)
	}
	if want := logContext + logHead + logTail + logContext; len(log.Entries) != want {
		t.Fatalf("entries = %d, want %d", len(log.Entries), want)
	}
	for i := 1; i < len(log.Entries); i++ {
		if log.Entries[i].Ts <= log.Entries[i-1].Ts {
			t.Fatalf("not chronological at %d", i)
		}
	}
	if len(log.Errors) != 1 || log.Errors[0].Count != 300 {
		t.Errorf("errors = %+v", log.Errors)
	}
}
