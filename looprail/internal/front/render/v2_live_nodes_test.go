package render

import (
	"os"
	"testing"
)

// Every node of the Line view of the live V2 page carries its node key and
// loop, finds its element back or the nearest one drawn, and opens with the
// right detail, as testdata/v2-live-nodes.js checks.
func TestV2LiveNodes(t *testing.T) {
	tmp, err := os.MkdirTemp("/tmp", "lr-nodes-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(tmp) })
	t.Setenv("TMPDIR", tmp)
	liveScenario(t, "rows.toml", "v2-live-nodes.js")
}
