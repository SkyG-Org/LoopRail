package cli

import (
	"bytes"
	"context"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/docgen/specdoc"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/lrinfo"
)

// TestSpecMatchesTheCommittedFiles fails when a page of docs/LRPS,
// looprail.schema.json or looprail-std.schema.json is stale, missing or
// extra: run the generator from looprail/.
func TestSpecMatchesTheCommittedFiles(t *testing.T) {
	dir := filepath.Join("..", "..", specdoc.Dir)
	want := map[string][]string{specdoc.SchemaFile: {"spec", "--json"}, events.SchemaFile: {"spec", "--std"}}
	for _, p := range lrinfo.SpecPages() {
		want[filepath.Join(dir, p.Path)] = []string{"spec", p.Name}
	}
	err := filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		if _, ok := want[path]; !ok {
			t.Errorf("%s is not a page of the spec; run %s from looprail/, which removes it", path, specdoc.Generator)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range slices.Sorted(maps.Keys(want)) {
		args := want[file]
		var out, errOut bytes.Buffer
		if code := Run(context.Background(), args, strings.NewReader(""), &out, &errOut); code != 0 {
			t.Fatalf("%v: exit %d: %s", args, code, errOut.String())
		}
		path := file
		if file == specdoc.SchemaFile || file == events.SchemaFile {
			path = filepath.Join("..", "..", file)
		}
		got, err := os.ReadFile(path)
		if err != nil {
			t.Errorf("%s: %v; run %s from looprail/", path, err, specdoc.Generator)
			continue
		}
		if !bytes.Equal(out.Bytes(), got) {
			t.Errorf("%v differs from %s; run %s from looprail/", args, path, specdoc.Generator)
		}
	}
}

// The MCP spec resources and get_looprail_file_spec serve lrinfo, so it must
// be what `looprail spec` prints.
func TestSpecMatchesLrinfo(t *testing.T) {
	for args, gen := range map[string]func() ([]byte, error){
		"spec":           lrinfo.Spec,
		"spec index":     func() ([]byte, error) { return lrinfo.SpecPageText("index") },
		"spec kinds/api": func() ([]byte, error) { return lrinfo.SpecPageText("kinds/api") },
		"spec --all":     lrinfo.SpecAll,
	} {
		var out, errOut bytes.Buffer
		if code := Run(context.Background(), strings.Fields(args), strings.NewReader(""), &out, &errOut); code != 0 {
			t.Fatalf("%s: exit %d: %s", args, code, errOut.String())
		}
		want, err := gen()
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(out.Bytes(), want) {
			t.Errorf("looprail %s differs from lrinfo", args)
		}
	}
}

func TestSpecPages(t *testing.T) {
	index, err := lrinfo.Spec()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range lrinfo.SpecPages()[1:] {
		if !strings.Contains(string(index), "| `"+p.Name+"` | `"+specdoc.ResourceURI+"/"+p.Name+"` |") {
			t.Errorf("the index does not name the page %s with its resource", p.Name)
		}
	}
	var out bytes.Buffer
	if code := Run(context.Background(), []string{"spec", "kinds/api.md"}, strings.NewReader(""), &out, io.Discard); code != 0 || !strings.Contains(out.String(), "# `api` steps") {
		t.Errorf("looprail spec kinds/api.md: exit %d, %q", code, out.String())
	}
	all, err := lrinfo.SpecAll()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range lrinfo.SpecPages()[1:] {
		if !strings.Contains(string(all), "\n## "+p.Title+"\n") {
			t.Errorf("looprail spec --all has no section %q", p.Title)
		}
	}
}

func TestSpecUsage(t *testing.T) {
	for args, want := range map[string]string{
		"--yaml":        "looprail help spec",
		"--json x":      "looprail: spec takes one page, --all, --json or --std\nlooprail: usage: looprail spec [flags] [page]\n",
		"--all --json":  "looprail: spec takes one page, --all, --json or --std\nlooprail: usage: looprail spec [flags] [page]\n",
		"--std --json":  "looprail: spec takes one page, --all, --json or --std\nlooprail: usage: looprail spec [flags] [page]\n",
		"--std index":   "looprail: spec takes one page, --all, --json or --std\nlooprail: usage: looprail spec [flags] [page]\n",
		"file inputs":   "looprail: spec takes one page, --all, --json or --std\nlooprail: usage: looprail spec [flags] [page]\n",
		"nope":          `the spec has no page "nope"; its pages are index, file, inputs,`,
		"kinds/bash.md": `the spec has no page "kinds/bash"`,
	} {
		var errOut bytes.Buffer
		if code := Run(context.Background(), append([]string{"spec"}, strings.Fields(args)...), strings.NewReader(""), io.Discard, &errOut); code != 2 || !strings.Contains(errOut.String(), want) {
			t.Errorf("%v: exit %d, %q", args, code, errOut.String())
		}
	}
}
