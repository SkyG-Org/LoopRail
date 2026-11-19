package render

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SkyG-Org/LoopRail/looprail/internal/spec"
)

func TestLivePageShowsAbsolutePaths(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"child.toml":  "[metadata]\nspec_version = \"0.1.0\"\nname = \"child\"\n[[step.s]]\nkind = \"shell\"\ndescription = \"Runs s.\"\nrun = [\"true\"]\n",
		"parent.toml": "[metadata]\nspec_version = \"0.1.0\"\nname = \"parent\"\n[[step.c]]\nkind = \"looprail\"\ndescription = \"Runs the child.\"\nlooprail = \"child.toml\"\n",
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	f, err := spec.Load(filepath.Join(dir, "parent.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.LoadRuns(dir); err != nil {
		t.Fatal(err)
	}
	child := `<span class="path">` + filepath.Join(dir, "child.toml") + `</span>`
	static, err := HTML(f)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(static), child) {
		t.Errorf("the rendered page shows the looprail step's path absolute")
	}
	live, err := Live(f, dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{child, `<span class="path">` + filepath.Join(dir, "parent.toml") + `</span>`} {
		if !strings.Contains(string(live), want) {
			t.Errorf("the live page has no %s", want)
		}
	}
}
