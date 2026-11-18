package pi

import (
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

func files(t *testing.T, fsys fs.FS) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.HasSuffix(p, ".go") {
			return err
		}
		b, err := fs.ReadFile(fsys, p)
		out[p] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// TestFilesMatchFolder checks that the embedded package is every file in
// this folder, so a file added here is not left out of the binary.
func TestFilesMatchFolder(t *testing.T) {
	got, want := files(t, Files), files(t, os.DirFS("."))
	if !reflect.DeepEqual(got, want) {
		var g, w []string
		for k := range got {
			g = append(g, k)
		}
		for k := range want {
			w = append(w, k)
		}
		t.Errorf("embedded %v, folder %v", g, w)
	}
	var manifest struct {
		Pi struct {
			Extensions []string `json:"extensions"`
		} `json:"pi"`
	}
	if err := json.Unmarshal([]byte(got["package.json"]), &manifest); err != nil {
		t.Fatal(err)
	}
	for _, e := range manifest.Pi.Extensions {
		if _, ok := got[filepath.Clean(e)]; !ok {
			t.Errorf("package.json names %s, which is not embedded", e)
		}
	}
	if _, ok := got["index.ts"]; !ok {
		t.Error("no index.ts")
	}
}

// TestToolPatternMatchesTheServersTools reads the pattern out of the extension:
// a tool it misses gets neither its result handled nor its call rendered.
func TestToolPatternMatchesTheServersTools(t *testing.T) {
	source, err := os.ReadFile("index.ts")
	if err != nil {
		t.Fatal(err)
	}
	found := regexp.MustCompile(`(?m)^const TOOL = /(.+)/;$`).FindSubmatch(source)
	if found == nil {
		t.Fatal("index.ts has no TOOL pattern")
	}
	tool := regexp.MustCompile(string(found[1]))
	for name, want := range map[string]string{
		"mcp__looprail__start_looprail": "start_looprail",
		"looprail_checks":               "checks",
		"mcp__other__start_looprail":    "",
		"read":                          "",
	} {
		got := ""
		if m := tool.FindStringSubmatch(name); m != nil {
			got = m[1]
		}
		if got != want {
			t.Errorf("%s: got %q, want %q", name, got, want)
		}
	}
}

// piPackage is the installed pi package, found from pi on PATH: its
// declarations are what the extension is checked against.
func piPackage(t *testing.T) (tsc, pkg string) {
	t.Helper()
	missing := func(what string) {
		if os.Getenv("CI") != "" {
			t.Fatalf("%s not found; nix develop provides it", what)
		}
		t.Skipf("%s not found; run the test in nix develop", what)
	}
	tsc, err := exec.LookPath("tsc")
	if err != nil {
		missing("tsc")
	}
	bin, err := exec.LookPath("pi")
	if err != nil {
		missing("pi")
	}
	real, err := filepath.EvalSymlinks(bin)
	if err != nil {
		t.Fatal(err)
	}
	pkg = filepath.Join(filepath.Dir(filepath.Dir(real)), "lib", "node_modules", "pi-monorepo")
	if _, err := os.Stat(filepath.Join(pkg, "dist", "index.d.ts")); err != nil {
		t.Fatalf("pi at %s has no declarations: %v", bin, err)
	}
	return tsc, pkg
}

// TestExtensionTypeChecks runs tsc --noEmit on the extension against the
// declarations of the pi on PATH.
func TestExtensionTypeChecks(t *testing.T) {
	tsc, pkg := piPackage(t)
	entry, err := filepath.Abs("index.ts")
	if err != nil {
		t.Fatal(err)
	}
	config := map[string]any{
		"compilerOptions": map[string]any{
			"strict":                     true,
			"noEmit":                     true,
			"noUnusedLocals":             true,
			"target":                     "ES2023",
			"lib":                        []string{"ES2023"},
			"module":                     "ESNext",
			"moduleResolution":           "bundler",
			"allowImportingTsExtensions": true,
			// pi's own declarations are not ours to check.
			"skipLibCheck": true,
			"types":        []string{"node"},
			"typeRoots":    []string{filepath.Join(pkg, "node_modules", "@types")},
			"paths": map[string][]string{
				"@earendil-works/pi-coding-agent": {filepath.Join(pkg, "dist", "index.d.ts")},
				"*":                               {filepath.Join(pkg, "node_modules", "*")},
			},
		},
		"files": []string{entry},
	}
	b, _ := json.Marshal(config)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "tsconfig.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(tsc, "-p", filepath.Join(dir, "tsconfig.json")).CombinedOutput()
	if err != nil {
		t.Fatalf("tsc: %v\n%s", err, out)
	}
}
