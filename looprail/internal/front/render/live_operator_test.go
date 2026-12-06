package render

import "testing"

// The live page shows the run's operator: its notes under the steps'
// rows, its response in the failure modal with the fix to edit, the ask
// box and, once the run ended, Self-reflect, each stoppable, as
// testdata/live-operator.js checks.
func TestLiveOperator(t *testing.T) {
	browserTest(t)
	liveScenario(t, "ship.toml", "live-operator.js")
}

// Once a post of a run that ended reaches no server, the live page says
// looprail stopped serving it and greys out Self-reflect, the ask box and
// the title, as testdata/live-gone.js checks.
func TestLiveGone(t *testing.T) {
	browserTest(t)
	liveScenario(t, "ship.toml", "live-gone.js")
}

// The live page shows the run's title its operator set above the
// looprail's name, and its header as before while there is none, as
// testdata/live-title.js checks.
func TestLiveTitle(t *testing.T) {
	browserTest(t)
	liveScenario(t, "ship.toml", "live-title.js")
}

// The live page shows the operator at work: the chip on a failure's
// row and its column in the failure modal, the trail of its turn in the
// Ask Operator view, Stop, a reload mid-turn, and the swap to its
// response, as testdata/live-opwork.js checks.
func TestLiveOperatorWork(t *testing.T) {
	browserTest(t)
	liveScenario(t, "ship.toml", "live-opwork.js")
}

// The Ask Operator view shows the operator's latest status update with
// its estimate as of now and the earlier ones folded under it, and names a
// status turn in words, as testdata/live-opupdate.js checks.
func TestLiveOperatorUpdate(t *testing.T) {
	browserTest(t)
	liveScenario(t, "ship.toml", "live-opupdate.js")
}
