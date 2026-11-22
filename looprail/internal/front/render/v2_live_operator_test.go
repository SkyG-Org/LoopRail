package render

import "testing"

// The live V2 page shows the run's operator: its notes under the steps'
// rows, its response under a failure question with the fix to edit, the
// ask box and, once the run ended, Self-reflect, as
// testdata/v2-live-operator.js checks.
func TestV2LiveOperator(t *testing.T) {
	liveScenario(t, "ship.toml", "v2-live-operator.js")
}
