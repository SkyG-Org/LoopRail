package render

import (
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/render/browsertest"
)

// The trail's frame on the live page stays hidden until something is
// mounted in it, then sits right of the Line on a desktop, resized by its
// grip and its keys, and at the bottom on a phone, as a sheet whose handle
// snaps it to peek, half or full; both collapse, leave a step's details and
// keep their width and collapse over a reload, as testdata/live-panel.js
// checks.
func TestLivePanel(t *testing.T) {
	browserTest(t)
	file := liveFile(t, "ship.toml", "live-panel.js")
	for _, size := range []string{"390,844", "1440,1000"} {
		t.Run(size, func(t *testing.T) {
			t.Parallel()
			// The reload is a second tab in the same profile, as in
			// TestPageInTheBrowser.
			profile := browsertest.NewProfile(t)
			browseIn(t, profile, size, "file://"+file)
			browseIn(t, profile, size, "file://"+file+"?phase=reload")
		})
	}
}
