package archive

import (
	"archive/zip"
	"bytes"
	"testing"

	"upmonitor/internal/config"
	"upmonitor/internal/db"
)

func TestIncidentLogRoundTrip(t *testing.T) {
	srcDir, srcDB := seed(t)
	inc, err := srcDB.CreateIncident("api", "auto", 1000, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	code := 500
	if err := srcDB.AddIncidentLog(db.IncidentLogEntry{
		IncidentID: inc.ID, Ts: 1000, Status: db.StatusOffline, StatusCode: &code, Error: "boom", Attempts: 1,
		Detail: []db.ProbeAttempt{{Body: "trace", Headers: map[string]string{"Server": "x"}}},
	}); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := Export(srcDir, &buf, srcDB); err != nil {
		t.Fatal(err)
	}

	dstDir, dstDB := seed(t)
	if _, err := Import(dstDir, buf.Bytes(), dstDB); err != nil {
		t.Fatal(err)
	}
	got, err := dstDB.ListIncidentLog(inc.ID)
	if err != nil || len(got) != 1 || got[0].Error != "boom" || *got[0].StatusCode != 500 ||
		got[0].Detail[0].Body != "trace" || got[0].Detail[0].Headers["Server"] != "x" {
		t.Fatalf("imported log = %+v, %v", got, err)
	}
}

// bundle builds an archive from config.yaml plus the given entries.
func bundle(t *testing.T, entries map[string][]byte) []byte {
	t.Helper()
	dir, _ := seed(t)
	var exported bytes.Buffer
	if err := Export(dir, &exported, nil); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(exported.Bytes()), int64(exported.Len()))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range zr.File {
		if f.Name == config.FileName {
			if err := zw.Copy(f); err != nil {
				t.Fatal(err)
			}
		}
	}
	for name, data := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestImportArchiveWithoutIncidentLog(t *testing.T) {
	dir, database := seed(t)
	old := bundle(t, map[string][]byte{incidentsFile: []byte(
		`{"incidents":[{"ID":7,"ServiceID":"api","Status":"resolved","Source":"auto","StartedAt":1,"ResolvedAt":2}]}`)})
	if _, err := Import(dir, old, database); err != nil {
		t.Fatal(err)
	}
	if _, err := database.GetIncident(7); err != nil {
		t.Fatal(err)
	}
}

func TestImportRejectsOversizedIncidentLog(t *testing.T) {
	dir, database := seed(t)
	big := bundle(t, map[string][]byte{incidentLogFile: bytes.Repeat([]byte(" "), maxIncidentLogSize+1)})
	if _, err := Import(dir, big, database); err == nil {
		t.Fatal("oversized incident_log.json was accepted")
	}
}
