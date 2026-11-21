package render

import (
	"os"
	"testing"
)

// The trail of the live V2 page answers its vim-like keys on the Line view
// and not in a field: it moves, goes to the top and the bottom, opens a
// row's node, moves between episodes, folds and collapses; its search
// finds a record older than the page's own through search, walks the
// matches past the first page with a count, keeps to the scope and works
// in a second view; and the Line's keys and those of a step's details work
// as before, as testdata/v2-live-keys.js checks.
func TestV2LiveKeys(t *testing.T) {
	tmp, err := os.MkdirTemp("/tmp", "lr-keys-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(tmp) })
	t.Setenv("TMPDIR", tmp)
	liveScenario(t, "rows.toml", "v2-live-keys.js")
}
