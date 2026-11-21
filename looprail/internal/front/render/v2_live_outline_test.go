package render

import "testing"

// The live V2 page draws no graph: an address of the Graph view opens the
// Line, and the step list beside a step's details shows each step's state,
// as testdata/v2-live-outline.js checks.
func TestV2LiveOutline(t *testing.T) {
	liveScenario(t, "ship.toml", "v2-live-outline.js")
}
