package render

import (
	"os"
	"os/exec"
	"testing"
)

// The page modules that decide with no page under them, live-notes-model.js,
// line-fit.js, live-trail-names.js, live-loopback.js and markdown.js, run
// under node --test: what a note says, where the notes go for a width, the
// toggle's stored choice, when the Line draws its rows anew, how the trail's
// jump index names an item, how the Line names an item and words a loop
// back, and how agent text and briefs render as Markdown.
// The tests are nodetest/*.test.js, and a browser test of the same rules
// would only be slower and flakier.
func TestPageModulesInNode(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("node not found; nix develop provides it")
		}
		t.Skip("node not found; run the test in nix develop")
	}
	if out, err := exec.Command(node, "--test", "nodetest/live-notes-model.test.js", "nodetest/line-fit.test.js", "nodetest/live-trail-names.test.js", "nodetest/live-loopback.test.js", "nodetest/markdown.test.js").CombinedOutput(); err != nil {
		t.Fatalf("node --test: %v\n%s", err, out)
	}
}
