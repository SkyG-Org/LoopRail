package render

import (
	"os"
	"testing"
)

// The trail of the live V2 page lists a faked run of rows.toml as nested
// episodes, one per step run, folded when quiet and open while they run or
// fail, with a send-back as a divider and every kind of row; it fetches an
// episode's rows through search when they are not on the page, follows the
// run until the reader scrolls up, scopes to a node, jumps to failures and
// send-backs, opens the node of a row on the Line, draws a second view
// through its registry, names the running episode in the phone's peek bar
// and stays within its bounds with 300 items, as testdata/v2-live-trail.js
// checks.
func TestV2LiveTrail(t *testing.T) {
	tmp, err := os.MkdirTemp("/tmp", "lr-trail-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(tmp) })
	t.Setenv("TMPDIR", tmp)
	liveScenario(t, "rows.toml", "v2-live-trail.js")
}
