package render

import (
	"os"
	"testing"
)

// The Line view of the live page opens each for_each stop into a row per
// item once the run reported its list, folds and filters a long list, says
// a send-back once and keeps the earlier run, and draws a looprail step's
// items as tracks that open their own lines in place, as
// testdata/live-rows.js checks.
func TestLiveRows(t *testing.T) {
	tmp, err := os.MkdirTemp("/tmp", "lr-rows-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(tmp) })
	t.Setenv("TMPDIR", tmp)
	liveScenario(t, "rows.toml", "live-rows.js")
}

// A looprail step that ran more than once shows one group per loop on the
// Line view, the latest open, each openable to its rows and steps, and a
// new loop's steps wait until they start, as testdata/live-loops.js checks.
func TestLiveLoops(t *testing.T) {
	tmp, err := os.MkdirTemp("/tmp", "lr-loops-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(tmp) })
	t.Setenv("TMPDIR", tmp)
	liveScenario(t, "rows.toml", "live-loops.js")
	liveScenario(t, "ship.toml", "live-loops-line.js")
}
