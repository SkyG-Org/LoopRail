package render

import "testing"

func TestV2LiveGraph(t *testing.T) {
	liveScenario(t, "ship.toml", "v2-live-graph.js")
}

func TestV2LiveGraphForEach(t *testing.T) {
	liveScenario(t, "fanout.toml", "v2-live-graph.js")
}
