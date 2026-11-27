package render

import (
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/render/browsertest"
)

// The flat view of the trail lists the rows of a faked run of rows.toml as
// one table, oldest first: seven columns from 640 px of panel and four
// below, the selected row opened to the rest, the step events hidden until
// asked for; it keeps the trail's scope, follow-live, selection and bounds,
// opens a row's node on the Line, draws two-line rows on a phone and keeps
// the reader's view over a reload, as testdata/live-flat.js checks.
func TestLiveFlat(t *testing.T) {
	browserTest(t)
	file := liveFile(t, "rows.toml", "live-flat.js")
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
