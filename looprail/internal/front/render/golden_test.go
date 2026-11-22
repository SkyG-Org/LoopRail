package render

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/SkyG-Org/LoopRail/looprail/internal/spec"
)

// fixtures is the folder of looprails the golden pages and the v2 tests
// draw: every step kind, a clean split, two on_fail edges and a looprail
// step.
const fixtures = "testdata/looprails"

func loadFixture(t *testing.T, name string) *spec.File {
	t.Helper()
	f, err := spec.Load(filepath.Join(fixtures, name))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.LoadRuns(fixtures); err != nil {
		t.Fatal(err)
	}
	return f
}

func fixtureEntries(t *testing.T) []Entry {
	t.Helper()
	var entries []Entry
	for _, name := range []string{"docs.toml", "fanout.toml", "ship.toml"} {
		entries = append(entries, Entry{Path: filepath.Join(fixtures, name), File: loadFixture(t, name)})
	}
	return entries
}

func golden(t *testing.T, name string, page []byte) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if os.Getenv("LOOPRAIL_UPDATE_GOLDEN") != "" {
		if err := os.WriteFile(path, page, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(page, want) {
		t.Errorf("the page differs from %s; run LOOPRAIL_UPDATE_GOLDEN=1 go test -run %s and review the change", path, t.Name())
	}
}

// The classic page stays byte for byte what it was before v2 existed.
func TestClassicPageIsUnchanged(t *testing.T) {
	file, err := HTML(loadFixture(t, "ship.toml"))
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "classic-file.golden.html", file)
	folder, err := Folder(fixtures, fixtures, fixtureEntries(t))
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "classic-folder.golden.html", folder)
	abs, err := filepath.Abs(fixtures)
	if err != nil {
		t.Fatal(err)
	}
	live, err := Live(loadFixture(t, "ship.toml"), fixtures)
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "classic-live.golden.html", bytes.ReplaceAll(live, []byte(abs), []byte("FIXTURES")))
}
