package cli

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/ui"
)

var updateHelp = flag.Bool("update", false, "rewrite testdata/help/* and testdata/statusline/script.txt")

// helpGoldens is where the help goldens live: one plain and one coloured
// file for the overview and for each node that is not hidden.
var helpGoldens = filepath.Join("testdata", "help")

// helpGoldenName is the golden name of n: its words joined by -, or overview
// for the overview.
func helpGoldenName(n *node) string {
	if n == nil {
		return "overview"
	}
	return strings.ReplaceAll(n.path, " ", "-")
}

// drawHelp is the help of n, or the overview when n is nil, at width 80.
func drawHelp(n *node, color bool) string {
	var buf bytes.Buffer
	o := &ui.Out{W: &buf, Color: color, Width: 80}
	if n == nil {
		drawOverview(o)
	} else {
		drawCommandHelp(o, n)
	}
	return buf.String()
}

// TestHelpMatchesTheGoldens pins the text help of the overview and of every
// node that is not hidden, plain and coloured, so a change to it shows in the
// diff. Run it with -update to rewrite the goldens.
func TestHelpMatchesTheGoldens(t *testing.T) {
	want := map[string]string{}
	for _, n := range append([]*node{nil}, allNodes()...) {
		if n != nil && n.hidden {
			continue
		}
		name := helpGoldenName(n)
		plain, colored := drawHelp(n, false), drawHelp(n, true)
		if i := strings.IndexByte(plain, 0x1b); i >= 0 {
			t.Errorf("the plain help of %s holds an ESC byte at %d:\n%q", name, i, plain)
		}
		if plain == colored {
			t.Errorf("the coloured help of %s draws no colour", name)
		}
		want[name+".txt"] = plain
		// The coloured golden shows each ESC as \e, so a diff of it reads.
		want[name+".color.txt"] = strings.ReplaceAll(colored, "\x1b", `\e`)
	}

	if *updateHelp {
		if err := os.RemoveAll(helpGoldens); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(helpGoldens, 0o755); err != nil {
			t.Fatal(err)
		}
		for name, text := range want {
			if err := os.WriteFile(filepath.Join(helpGoldens, name), []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return
	}

	entries, err := os.ReadDir(helpGoldens)
	if err != nil {
		t.Fatalf("%v; run the test with -update to write the goldens", err)
	}
	var have []string
	for _, e := range entries {
		have = append(have, e.Name())
		if _, ok := want[e.Name()]; !ok {
			t.Errorf("%s is the golden of no command that is not hidden; run the test with -update", filepath.Join(helpGoldens, e.Name()))
		}
	}
	for name, text := range want {
		path := filepath.Join(helpGoldens, name)
		if !slices.Contains(have, name) {
			t.Errorf("%s is missing; run the test with -update to write it", path)
			continue
		}
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != text {
			t.Errorf("%s differs from the help; run the test with -update and read the diff:\n%s", path, text)
		}
	}
}
