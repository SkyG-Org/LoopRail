package render

import "testing"

// The live V2 page shows the run's operator: its notes under the steps'
// rows, its response in the failure modal with the fix to edit, the ask
// box and, once the run ended, Self-reflect, each stoppable, as
// testdata/v2-live-operator.js checks.
func TestV2LiveOperator(t *testing.T) {
	liveScenario(t, "ship.toml", "v2-live-operator.js")
}

// The live V2 page shows the run's title its operator set above the
// looprail's name, and its header as before while there is none, as
// testdata/v2-live-title.js checks.
func TestV2LiveTitle(t *testing.T) {
	liveScenario(t, "ship.toml", "v2-live-title.js")
}

// The live V2 page shows the operator at work: the chip on a failure's
// row and its column in the failure modal, the trail of its turn in the
// Ask Operator view, Stop, a reload mid-turn, and the swap to its
// response, as testdata/v2-live-opwork.js checks.
func TestV2LiveOperatorWork(t *testing.T) {
	liveScenario(t, "ship.toml", "v2-live-opwork.js")
}
