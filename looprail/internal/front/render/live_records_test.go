package render

import (
	"testing"
)

// The live page hands the run's log records on once each and folds them
// into rows, each node's newest, joins, summaries and search pages, with
// nothing drawn, as testdata/live-records.js checks.
func TestLiveRecords(t *testing.T) {
	browserTest(t)
	liveScenario(t, "rows.toml", "live-records.js")
}
