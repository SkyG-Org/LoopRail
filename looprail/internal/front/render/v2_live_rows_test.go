package render

import (
	"os"
	"testing"
)

// The Line view of the live V2 page opens each for_each stop into a row per
// item once the run reported its list, folds and filters a long list, says
// a send-back once and keeps the earlier run, and draws a looprail step's
// items as tracks that open their own lines in place, as
// testdata/v2-live-rows.js checks.
func TestV2LiveRows(t *testing.T) {
	tmp, err := os.MkdirTemp("/tmp", "lr-rows-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(tmp) })
	t.Setenv("TMPDIR", tmp)
	liveScenario(t, "rows.toml", "v2-live-rows.js")
}
