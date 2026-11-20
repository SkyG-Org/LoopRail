package render

import (
	"os"
	"testing"
)

// The Line view of the live V2 page shows the run: each stop's state, the
// stop the run is at, its loops, a looprail step's progress and the Answer
// button, as testdata/v2-live-line.js checks.
func TestV2LiveLine(t *testing.T) {
	// Chromium leaves a folder in TMPDIR for each run, so it gets one of its
	// own that is removed after. It sits in /tmp, as a nested TMPDIR makes
	// the path of Chromium's socket in it too long.
	tmp, err := os.MkdirTemp("/tmp", "lr-line-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(tmp) })
	t.Setenv("TMPDIR", tmp)
	liveScenario(t, "ship.toml", "v2-live-line.js")
}
