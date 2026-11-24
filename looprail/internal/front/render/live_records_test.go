package render

import (
	"os"
	"testing"
)

// The live page hands the run's log records on once each and folds them
// into rows, each node's newest, joins, summaries and search pages, with
// nothing drawn, as testdata/live-records.js checks.
func TestLiveRecords(t *testing.T) {
	tmp, err := os.MkdirTemp("/tmp", "lr-records-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(tmp) })
	t.Setenv("TMPDIR", tmp)
	liveScenario(t, "rows.toml", "live-records.js")
}
