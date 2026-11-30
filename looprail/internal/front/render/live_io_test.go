package render

import "testing"

// In and out, window.looprailIO, as a modal of the shell at a phone's size
// and a desktop's: the page behind inert and still, its foot with Close in
// view, a bottom sheet on a phone and centred on a desktop, Esc, the
// scrim, the head's button and Close each closing it and giving focus
// back, open refused while another modal of the shell is open, and an
// Answer closing it before its looprail-answer is heard, as
// testdata/live-io.js checks.
func TestLiveIO(t *testing.T) {
	browserTest(t)
	liveScenarioWith(t, "ship.toml", "live-io.js")
}
