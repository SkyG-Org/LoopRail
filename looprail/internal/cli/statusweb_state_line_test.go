package cli

import (
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/render/browsertest"
)

// TestStatusWebPageShowsTheStateOnTheLine loads the page status --web
// serves for the recorded state run in a headless browser, and checks
// with the render package's testdata/live-state-line.js that the Line
// shows the state chips the run gives plan and ticket, the same kinds on
// the line of single-ticket opened with Go inside, the pips of the item
// rows, and the trace of errors of single-ticket, which Clear, the same
// chip and Esc end.
func TestStatusWebPageShowsTheStateOnTheLine(t *testing.T) {
	browser := browsertest.Chromium(t)
	r := serveStateRun(t)
	drawStatus(t, browser, r.url, "../front/render/testdata/live-state-line.js")
	r.release()
	if code := r.exit(t); code != 0 {
		t.Errorf("status --web exit %d: %s", code, r.stderr.String())
	}
}
