package render

import "testing"

// The shell of the live page's modals, window.looprailModal, at a phone's
// size and a desktop's: the page behind inert and still, focus in and back,
// Tab kept in, Esc and the scrim closing, one modal at a time, busy, the
// toast, the queue once a modal or another dialog closes, the free
// callback, make with no data-el refused, and the trail's keys, Esc on a
// trace and a new failure standing down while a modal is open, as
// testdata/live-modal.js checks.
func TestLiveModal(t *testing.T) {
	browserTest(t)
	liveScenarioWith(t, "state.toml", "live-state-run.js", "live-modal.js")
}
