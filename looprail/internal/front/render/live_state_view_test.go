package render

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// stateViewScenario draws the live page of fixture with each of scripts
// from testdata, as liveFile does, and runs it in headless Chromium at a
// phone's size, at 820px, where the State view stacks, and at a
// desktop's.
func stateViewScenario(t *testing.T, fixture string, scripts ...string) {
	t.Helper()
	browser, err := exec.LookPath("chromium")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("chromium not found; nix develop provides it")
		}
		t.Skip("chromium not found; run the test in nix develop")
	}
	file := liveFile(t, fixture, scripts...)
	dir := filepath.Dir(file)
	for _, size := range []string{"390,844", "820,1000", "1440,1000"} {
		t.Run(size, func(t *testing.T) {
			browse(t, browser, filepath.Join(dir, "profile-"+size), size, "file://"+file)
		})
	}
}

// The State view lists the runs that keep a state and shows each entry of
// the one chosen: its type, description, value by its type and changes,
// its History and the runs of a step that ran twice. A value that changes
// updates and flashes its row, the keyboard reaches every control, and a
// reload opens the same run, as testdata/live-state-view.js checks on the
// run testdata/live-state-run.js sets.
func TestLiveStateView(t *testing.T) {
	stateViewScenario(t, "state.toml", "live-state-run.js", "live-state-view.js")
}

// A looprail that declares no state, and runs none that does, has no State
// link, and an address that names the State view opens the Line.
func TestLiveStateViewOfALooprailWithNone(t *testing.T) {
	stateViewScenario(t, "ship.toml", "live-state-view.js")
}

// The page carries the State view's script and styles, and the header's
// State link is drawn only from the design.
func TestLivePageCarriesTheStateView(t *testing.T) {
	for _, want := range []string{"live-state-view.js draws the State view", ".stview", "data-to=\"state\""} {
		if !strings.Contains(pageAssets.LiveJS+pageAssets.LiveCSS, want) {
			t.Errorf("the live assets have no %q", want)
		}
	}
	if page := livePage(t); strings.Contains(body(page), `class="stmode"`) {
		t.Error("the live page draws a State link before the design came")
	}
}
