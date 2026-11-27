package render

import "testing"

// The live page draws no graph: an address of the Graph view opens the
// Line, and the step list beside a step's details shows each step's state,
// as testdata/live-outline.js checks.
func TestLiveOutline(t *testing.T) {
	browserTest(t)
	liveScenario(t, "ship.toml", "live-outline.js")
}
