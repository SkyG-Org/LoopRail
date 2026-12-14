package simple

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// drawMini is a Node script that runs the compiled scripts it is given, as
// the page carries them, and prints what looprail.kit.mini draws for each
// kind at each size, as JSON, in the order given.
const drawMini = `
const fs = require('node:fs'), vm = require('node:vm');
const [kinds, sizes, ...scripts] = process.argv.slice(1);
for (const f of scripts) vm.runInThisContext(fs.readFileSync(f, 'utf8'), { filename: f });
const out = [];
for (const k of JSON.parse(kinds)) for (const px of JSON.parse(sizes)) out.push(looprail.kit.mini(k, px));
process.stdout.write(JSON.stringify(out));
`

// The Go mini draws every step kind as the shared kit.ts does, at the sizes
// the page draws them: 30 on a card and 18 at a stop. The page draws the
// kinds of the design's steps, which spec.Kinds names. kit.ts also draws
// inputs, the Expert page's picture of a looprail's inputs, which is no step
// kind, so the page never draws it and the Go mini has no case for it.
func TestMiniDrawsAsTheKit(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("node not found; nix develop provides it")
		}
		t.Skip("node not found; run the test in nix develop")
	}
	if slices.Contains(spec.Kinds, "inputs") {
		t.Fatal("inputs is a step kind now: the Go mini must draw it as kit.ts does")
	}
	sizes := []int{30, 18}
	kinds, err := json.Marshal(spec.Kinds)
	if err != nil {
		t.Fatal(err)
	}
	px, err := json.Marshal(sizes)
	if err != nil {
		t.Fatal(err)
	}
	gen := filepath.Join("assets", "gen", "common")
	out, err := exec.Command(node, "-e", drawMini, string(kinds), string(px), filepath.Join(gen, "escape.js"), filepath.Join(gen, "kit.js")).Output()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	var drawn []string
	if err := json.Unmarshal(out, &drawn); err != nil {
		t.Fatalf("node printed %s: %v", out, err)
	}
	if len(drawn) != len(spec.Kinds)*len(sizes) {
		t.Fatalf("node drew %d shapes, not %d", len(drawn), len(spec.Kinds)*len(sizes))
	}
	for i, kind := range spec.Kinds {
		for j, size := range sizes {
			if got, want := string(mini(kind, size)), drawn[i*len(sizes)+j]; got != want {
				t.Errorf("mini(%q, %d) is\n%s\nkit.ts draws\n%s", kind, size, got, want)
			}
		}
	}
}
