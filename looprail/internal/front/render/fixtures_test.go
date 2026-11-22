package render

import (
	"path/filepath"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// fixtures is the folder of looprails the render tests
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
