package render

import (
	"testing"
)

// Every node of the Line view of the live page carries its node key and
// loop, finds its element back or the nearest one drawn, and opens with the
// right detail, as testdata/live-nodes.js checks.
func TestLiveNodes(t *testing.T) {
	browserTest(t)
	liveScenario(t, "rows.toml", "live-nodes.js")
}
