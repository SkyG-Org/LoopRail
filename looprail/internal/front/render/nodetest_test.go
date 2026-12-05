package render

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The page modules that decide with no page under them run under node
// --test: the shared and pure TypeScript modules of ../ts/, by their
// compiled scripts, and the scripts still in JavaScript, such as
// live-notes-model.js, live-trail-names.js, live-loopback.js and
// markdown.js. The tests are every *.test.js under ../ts/, beside the
// module each tests, and nodetest/*.test.js, and a browser test of the
// same rules would only be slower and flakier.
func TestPageModulesInNode(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("node not found; nix develop provides it")
		}
		t.Skip("node not found; run the test in nix develop")
	}
	tests, err := filepath.Glob("nodetest/*.test.js")
	if err != nil {
		t.Fatal(err)
	}
	err = filepath.WalkDir(filepath.Join("..", "ts"), func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".test.js") {
			tests = append(tests, p)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(node, append([]string{"--test"}, tests...)...).CombinedOutput(); err != nil {
		t.Fatalf("node --test: %v\n%s", err, out)
	}
}
