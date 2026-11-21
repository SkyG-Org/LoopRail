package render

import (
	"os"
	"testing"
)

// The live V2 page hands the run's log records on once each and folds them
// into rows, each node's newest, joins, summaries and search pages, with
// nothing drawn, as testdata/v2-live-records.js checks.
func TestV2LiveRecords(t *testing.T) {
	tmp, err := os.MkdirTemp("/tmp", "lr-records-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(tmp) })
	t.Setenv("TMPDIR", tmp)
	liveScenario(t, "rows.toml", "v2-live-records.js")
}
