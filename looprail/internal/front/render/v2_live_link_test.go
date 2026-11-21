package render

import (
	"os"
	"testing"
)

// The live V2 page links the margin notes and the trail both ways: a note
// line selects its record in the trail, fetching it, and stays marked; on a
// phone it sets the peek bar and leaves the sheet; a note's ⟩ scopes the
// trail; and hovering either side lights the other, through repaints and
// on a second view, as testdata/v2-live-link.js checks.
func TestV2LiveLink(t *testing.T) {
	tmp, err := os.MkdirTemp("/tmp", "lr-link-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(tmp) })
	t.Setenv("TMPDIR", tmp)
	liveScenario(t, "rows.toml", "v2-live-link.js")
}
