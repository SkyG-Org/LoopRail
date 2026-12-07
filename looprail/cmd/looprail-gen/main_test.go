package main

import (
	"flag"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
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
	files, err := generate()
	if err != nil {
		t.Fatal(err)
	}
	var written []string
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

func TestTheCommandLineTakesOnlyHelp(t *testing.T) {
	for _, c := range []struct {
		args []string
		err  string
	}{
		{args: nil},
		{args: []string{"--help"}, err: flag.ErrHelp.Error()},
		{args: []string{"-h"}, err: flag.ErrHelp.Error()},
		{args: []string{"--pages"}, err: "flag provided but not defined: -pages"},
		{args: []string{"spec"}, err: `unexpected argument "spec"`},
	} {
		err := parseArgs(c.args)
		got := ""
		if err != nil {
			got = err.Error()
		}
		if !strings.Contains(got, c.err) || (c.err == "") != (err == nil) {
			t.Errorf("parseArgs(%q) = %q; want an error holding %q", c.args, got, c.err)
		}
	}
	for _, want := range []string{"looprail-gen writes", "Usage:\n  looprail-gen\n"} {
		if !strings.Contains(usage, want) {
			t.Errorf("the help lacks %q", want)
		}
	}
}
