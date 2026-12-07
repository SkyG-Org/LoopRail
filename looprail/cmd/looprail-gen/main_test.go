package main

import (
	"flag"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"

	"github.com/SkyG-Org/Looprail/looprail/internal/docgen/guidedoc"
)

// manifestFile lists the files the generator writes, from looprail/.
const manifestFile = "../nix/dev/generated-files.toml"

type manifestEntry struct {
	Path   string `toml:"path"`
	Source string `toml:"source"`
}

type manifest struct {
	Generated []manifestEntry `toml:"generated"`
	Marked    []manifestEntry `toml:"marked"`
}

// covers says whether the manifest path entry, from the repo root, covers
// file: it is the file, or a folder, ending in /, that holds it.
func covers(entry, file string) bool {
	if strings.HasSuffix(entry, "/") {
		return strings.HasPrefix(file, entry)
	}
	return entry == file
}

// manifestProblems is what is wrong with m against written, the files the
// generator writes from the repo root: each file no entry covers, and each
// entry that covers no file.
func manifestProblems(m manifest, written []string) []string {
	entries := append(append([]manifestEntry{}, m.Generated...), m.Marked...)
	var problems []string
	for _, f := range written {
		covered := false
		for _, e := range entries {
			covered = covered || covers(e.Path, f)
		}
		if !covered {
			problems = append(problems, fmt.Sprintf("the generator writes %s, which no entry of %s covers", f, manifestFile))
		}
	}
	for _, e := range entries {
		used := false
		for _, f := range written {
			used = used || covers(e.Path, f)
		}
		if !used {
			problems = append(problems, fmt.Sprintf("%s lists %s, which the generator does not write", manifestFile, e.Path))
		}
	}
	return problems
}

func TestTheManifestListsWhatTheGeneratorWrites(t *testing.T) {
	t.Chdir("../..")
	var m manifest
	if _, err := toml.DecodeFile(manifestFile, &m); err != nil {
		t.Fatal(err)
	}
	files, _, err := generate()
	if err != nil {
		t.Fatal(err)
	}
	written := []string{filepath.ToSlash(filepath.Join("looprail", guidedoc.PageFile))}
	for path := range files {
		written = append(written, filepath.ToSlash(filepath.Join("looprail", path)))
	}
	for _, f := range written {
		if strings.HasPrefix(f, "docs/LRPS/") || strings.HasPrefix(f, "docs/reference/") {
			t.Errorf("the generator writes %s: the spec and reference pages are no files", f)
		}
	}
	for _, p := range manifestProblems(m, written) {
		t.Error(p)
	}
	stray := manifestProblems(m, append(written, "docs/stray.md"))
	if len(stray) != 1 || !strings.Contains(stray[0], "docs/stray.md") {
		t.Errorf("a file no entry covers gives %q, want one problem naming docs/stray.md", stray)
	}
}

func TestTheCommandLineTakesOnlyPagesAndHelp(t *testing.T) {
	for _, c := range []struct {
		args  []string
		pages bool
		err   string
	}{
		{args: nil},
		{args: []string{"--pages"}, pages: true},
		{args: []string{"--help"}, err: flag.ErrHelp.Error()},
		{args: []string{"-h"}, err: flag.ErrHelp.Error()},
		{args: []string{"--nope"}, err: "flag provided but not defined: -nope"},
		{args: []string{"spec"}, err: `"spec" is not a flag`},
	} {
		pages, err := parseArgs(c.args)
		got := ""
		if err != nil {
			got = err.Error()
		}
		if pages != c.pages || !strings.Contains(got, c.err) || (c.err == "") != (err == nil) {
			t.Errorf("parseArgs(%q) = %v, %q; want %v and an error holding %q", c.args, pages, got, c.pages, c.err)
		}
	}
	for _, want := range []string{"looprail-gen writes", "Usage:\n  looprail-gen [--pages]", "--pages     write only docs/looprail.html"} {
		if !strings.Contains(usage, want) {
			t.Errorf("the help lacks %q", want)
		}
	}
}
