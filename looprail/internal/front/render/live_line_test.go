package render

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// The Line view of the live page shows the run: each stop's state, the
// stop the run is at, its loops, a looprail step's progress and the Answer
// button, as testdata/live-line.js checks.
func TestLiveLine(t *testing.T) {
	// Chromium leaves a folder in TMPDIR for each run, so it gets one of its
	// own that is removed after. It sits in /tmp, as a nested TMPDIR makes
	// the path of Chromium's socket in it too long.
	tmp, err := os.MkdirTemp("/tmp", "lr-line-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(tmp) })
	t.Setenv("TMPDIR", tmp)
	liveScenario(t, "ship.toml", "live-line.js")
}

// The live page draws the first steps of a run, and its last steps that
// nothing joins, as stacked lanes, each on one spur in the state of the
// stop it is at, with no rail above the first spur or below the last, as
// testdata/live-splits.js checks.
func TestLiveLineSplits(t *testing.T) {
	tmp, err := os.MkdirTemp("/tmp", "lr-splits-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(tmp) })
	t.Setenv("TMPDIR", tmp)
	liveScenario(t, "forks.toml", "live-splits.js")
}

// The live page draws the five for_each steps of atlas.toml that run at
// once as lanes stacked top to bottom, each a card with a spur, a strip of
// its items and its rows under it, which stay legible in a Line column of
// 360, 600 and 720 px, and under prefers-reduced-motion nothing in them
// moves, as testdata/live-lanes.js checks.
func TestLiveLineLanes(t *testing.T) {
	tmp, err := os.MkdirTemp("/tmp", "lr-lanes-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(tmp) })
	t.Setenv("TMPDIR", tmp)
	browser, err := exec.LookPath("chromium")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("chromium not found; nix develop provides it")
		}
		t.Skip("chromium not found; run the test in nix develop")
	}
	file := liveFile(t, "atlas.toml", "live-lanes.js")
	dir := filepath.Dir(file)
	// Each size of the browser gives the Line column the width col.
	for _, c := range []struct{ size, col string }{{"500,844", "360"}, {"990,1000", "600"}, {"1440,1000", "720"}} {
		t.Run(c.size, func(t *testing.T) {
			browse(t, browser, filepath.Join(dir, "profile-"+c.size), c.size, "file://"+file+"?col="+c.col)
		})
	}
	t.Run("still", func(t *testing.T) {
		browse(t, browser, filepath.Join(dir, "profile-still"), "1440,1000", "file://"+file+"?phase=still", "--force-prefers-reduced-motion")
	})
}
