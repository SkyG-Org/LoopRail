package userconfig

import (
	"strings"
	"testing"
	"time"
)

// The Gen view's settings take their defaults when the file sets none, the
// file's values when it does, a batch window only from 1 to 10, and a
// quiet_ok only from 1 to 15 minutes.
func TestTheGenSettings(t *testing.T) {
	if got := (*File)(nil).Gen(); got != DefaultGen() {
		t.Errorf("no file: %+v", got)
	}
	home := t.TempDir()
	writeConfig(t, home, "[gen]\nreport_after_updates = 0\nreport_every_minutes = 2\nmax_reports = 3\nredraw_every_minutes = 0\nbatch_seconds = 3\nagent_report_minutes = 0\nquiet_ok_minutes = 7\n", 0o600)
	f, err := Load(home)
	if err != nil {
		t.Fatal(err)
	}
	want := Gen{ReportAfterUpdates: 0, ReportEvery: 2 * time.Minute, MaxReports: 3, RedrawEvery: 0, Batch: 3 * time.Second, AgentReport: 0, QuietOK: 7 * time.Minute}
	if got := f.Gen(); got != want {
		t.Errorf("the file's: %+v, want %+v", got, want)
	}
	k, _ := Lookup(KeyBatchSeconds)
	for _, bad := range []string{"0", "11"} {
		if _, err := k.Parse(bad); err == nil || !strings.Contains(err.Error(), "from 1 to 10") {
			t.Errorf("batch_seconds = %s: %v", bad, err)
		}
	}
	k, _ = Lookup(KeyQuietOKMinutes)
	for _, bad := range []string{"0", "16"} {
		if _, err := k.Parse(bad); err == nil || !strings.Contains(err.Error(), "from 1 to 15") {
			t.Errorf("quiet_ok_minutes = %s: %v", bad, err)
		}
	}
	if d := DefaultGen(); d.MaxReports != 60 || d.AgentReport != 2*time.Minute || d.QuietOK != 5*time.Minute {
		t.Errorf("the defaults: %+v", d)
	}
	k, _ = Lookup(KeyReportEveryMinutes)
	if _, err := k.Parse("-1"); err == nil {
		t.Error("report_every_minutes = -1 is taken")
	}
}
