package cli

import (
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/render/browsertest"
)

// TestStatusWebPageDrawsTheStateViewOfTheRecordedRun loads the page status
// --web serves for the recorded state run in a headless browser, fed its
// snapshot and records, and checks with the render package's
// testdata/live-state-view.js that its State view lists the run, its three
// tickets by their labels and the checks under each, opens on the run,
// shows the 13 changes of ticket 415's errors in their History, oldest
// first, and offers the three runs of its checks.
func TestStatusWebPageDrawsTheStateViewOfTheRecordedRun(t *testing.T) {
	browser := browsertest.Chromium(t)
	r := serveStateRun(t)
	drawStatus(t, browser, r.url, "../front/render/testdata/live-state-view.js")
	r.release()
	if code := r.exit(t); code != 0 {
		t.Errorf("status --web exit %d: %s", code, r.stderr.String())
	}
}
