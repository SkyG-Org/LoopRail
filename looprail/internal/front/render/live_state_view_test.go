package render

import (
	"strings"
	"testing"
)

// stateViewScenario draws the Expert page run --web serves for fixture,
// whose selector of the views the Simple page's changes draw, with each
// of scripts from testdata, as liveFile does, and runs it in headless
// Chromium at a phone's size, at 820px, where the State view stacks, and
// at a desktop's.
func stateViewScenario(t *testing.T, fixture string, scripts ...string) {
	t.Helper()
	file := servedFile(t, fixture, scripts...)
	for _, size := range []string{"390,844", "820,1000", "1440,1000"} {
		t.Run(size, func(t *testing.T) {
			t.Parallel()
			browse(t, size, "file://"+file)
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
	browserTest(t)
	stateViewScenario(t, "state.toml", "live-state-run.js", "live-state-view.js")
}

// A history the page read only the newest records of says how many older
// changes it does not show, in place of the default, shows unknown up to
// each entry's first set it read and the exact values from there, and its
// step line skips what it does not know; a change that comes while it is
// open reads only the newer records; an entry the view counts no change of
// has a whole history; and the page keeps only the newest records as the
// run goes on, as testdata/live-state-history.js
// checks on a run of state.toml with more state records than the page
// reads.
func TestLiveStateViewTruncatedHistory(t *testing.T) {
	browserTest(t)
	liveScenario(t, "state.toml", "live-state-history.js", "1440,1000")
}

// A looprail that declares no state, and runs none that does, has no State
// link, and an address that names the State view opens the Line.
func TestLiveStateViewOfALooprailWithNone(t *testing.T) {
	browserTest(t)
	stateViewScenario(t, "ship.toml", "live-state-view.js")
}

// The page carries the State view's script and styles, and its selector
// has no State entry before the run's design says the run keeps state.
func TestLivePageCarriesTheStateView(t *testing.T) {
	for _, want := range []string{"live-state-view.js draws the State view", ".stview", "data-to=\"state\""} {
		if !strings.Contains(pageAssets.LiveJS+pageAssets.LiveCSS, want) {
			t.Errorf("the live assets have no %q", want)
		}
	}
	if page := livePage(t); strings.Contains(body(page), `data-to="state"`) {
		t.Error("the live page draws a State link before the design came")
	}
}
