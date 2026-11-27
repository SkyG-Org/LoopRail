package render

import (
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/render/browsertest"
)

// The Line view of the live page shows each drawn node's newest log
// records in a note beside it, rolled up for a parent and a fold and summed
// up once the node settled; a node pulses once per record; the notes sit in
// the margin of a wide Line pane and under their nodes on a narrow one, open
// their node when clicked, and turn off and on with a toggle kept over a
// reload, as testdata/live-notes.js checks.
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
}
