package tsbuild

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func page(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for name, src := range map[string]string{
		"page/tsconfig.json": `{"compilerOptions": {"rootDir": "..", "outDir": "../../out/gen"}, "include": ["**/*.ts", "../common/**/*.ts"]}`,
		"page/a.ts":          "a",
		"page/sub/b.ts":      "b",
		"common/c.ts":        "c",
		"other/d.ts":         "d",
	} {
		p := filepath.Join(root, "ts", filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(root, "ts", "page")
}

// A test binary of any package of the module finds a page's sources from
// where it was compiled, even run in a folder outside the checkout, so it
// fails on scripts older than them.
func TestATestOfAnyPackageFailsOnStaleScripts(t *testing.T) {
	here, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	module, err := ModuleRoot(here)
	if err != nil {
		t.Fatal(err)
	}
	built, err := Hash(filepath.Join(module, "internal", "front", "ts", "expert"))
	if err != nil {
		t.Fatal(err)
	}
	// A test binary that runs itself as the command runs in a temporary
	// folder, outside the checkout.
	t.Chdir(t.TempDir())
	if err := Fresh("internal/front/ts/expert", built); err != nil {
		t.Errorf("fresh scripts are stale: %v", err)
	}
	err = Fresh("internal/front/ts/expert", "an older hash")
	if err == nil || !strings.Contains(err.Error(), `run "go generate ./..." in looprail/`) || !strings.Contains(err.Error(), "internal/front/ts/expert") {
		t.Errorf("stale scripts: %v", err)
	}
}

// The hash covers the tsconfig and what it includes, and nothing else.
func TestTheHashFollowsTheSourcesAPageCompiles(t *testing.T) {
	dir := page(t)
	c, err := Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := c.Out(), filepath.Join(filepath.Dir(filepath.Dir(dir)), "out", "gen"); got != want {
		t.Errorf("Out = %s, want %s", got, want)
	}
	before, err := Hash(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := Stale(dir, before); err != nil {
		t.Errorf("fresh scripts are stale: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "..", "other", "d.ts"), []byte("d2"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Stale(dir, before); err != nil {
		t.Errorf("a file the page does not compile made it stale: %v", err)
	}
	for _, name := range []string{"sub/b.ts", "../common/c.ts", "tsconfig.json"} {
		p := filepath.Join(dir, filepath.FromSlash(name))
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, append(b, ' '), 0o600); err != nil {
			t.Fatal(err)
		}
		err = Stale(dir, before)
		if err == nil || !strings.Contains(err.Error(), `run "go generate ./..." in looprail/`) {
			t.Errorf("a change to %s: %v", name, err)
		}
		if err := os.WriteFile(p, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}
