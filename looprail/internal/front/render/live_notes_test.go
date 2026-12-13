package render

import (
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/render/browsertest"
)

// The Line view of the live page shows each drawn node's newest log
// records in a note beside it. What a note says, where the notes go for a
// width and the stored toggle are TestPageModulesInNode's. Here only what
// needs a real browser: the notes sit in the margin beside the column of a
// wide Line pane and under their nodes on a narrow one and on a phone, a
// click on a note line opens its node, a node pulses once per record with
// the notes on and off, and the toggle, kept over a reload, hides them, as
// testdata/live-notes.js checks. Under prefers-reduced-motion a record
// pings its node with no animation, and the Line follows a stop in the
// frame that painted it rather than gliding there. It waits only on the
// page's own looprail-notes event.
func TestLiveNotes(t *testing.T) {
	browserTest(t)
	file := liveFile(t, "rows.toml", "live-notes.js")
	for _, size := range []string{"390,844", "1440,1000"} {
		t.Run(size, func(t *testing.T) {
			t.Parallel()
			// The reload is a second tab in the same profile, as in
			// TestLivePanel.
			profile := browsertest.NewProfile(t)
			browseIn(t, profile, size, "file://"+file)
			browseIn(t, profile, size, "file://"+file+"?phase=reload")
		})
	}
	t.Run("still", func(t *testing.T) {
		t.Parallel()
		browse(t, "1440,1000", "file://"+file+"?phase=still", browsertest.ReducedMotion)
	})
}
