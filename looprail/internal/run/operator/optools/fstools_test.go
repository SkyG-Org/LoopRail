package optools

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestFsTreeAndRead(t *testing.T) {
	f := newFixture(t)
	writeFile(t, filepath.Join(f.project, "bin.dat"), "\x00\x01ABC")
	c := connect(t, f.runDir)

	var tree treeOut
	c.call("fs.tree", map[string]any{"depth": 1}, &tree)
	var names []string
	for _, e := range tree.Entries {
		names = append(names, e.Name)
	}
	if want := []string{".looprail/", "bin.dat", "briefs/", "escape", "inside", fixtureFile, "src/"}; !slices.Equal(names, want) {
		t.Errorf("fs.tree depth 1 = %v, want %v", names, want)
	}
	c.call("fs.tree", map[string]any{"path": "src"}, &tree)
	if len(tree.Entries) != 1 || tree.Entries[0] != (entryView{Name: "main.go", Size: 29}) {
		t.Errorf("fs.tree src = %+v", tree)
	}
	c.call("fs.tree", map[string]any{"path": ".."}, &tree)
	if !slices.Contains(tree.Entries, entryView{Name: "project/escape", Link: f.outside}) {
		t.Errorf("fs.tree .. = %+v", tree.Entries)
	}

	for _, tc := range []struct {
		args  map[string]any
		lines []Line
	}{
		{map[string]any{"path": "src/main.go", "from": 3, "to": 3}, []Line{{3, "func main() {}"}}},
		{map[string]any{"path": "src/main.go", "tail": 2}, []Line{{2, ""}, {3, "func main() {}"}}},
		{map[string]any{"path": "inside", "to": 1}, []Line{{1, "package main"}}},
		{map[string]any{"path": "escape"}, []Line{{1, "outside"}}},
		{map[string]any{"path": "../secret.txt"}, []Line{{1, "outside"}}},
		{map[string]any{"path": f.outside}, []Line{{1, "outside"}}},
	} {
		var read readOut
		c.call("fs.read", tc.args, &read)
		if !slices.Equal(read.Lines.Lines, tc.lines) {
			t.Errorf("fs.read %v = %+v, want %v", tc.args, read.Lines.Lines, tc.lines)
		}
	}
	var read readOut
	c.call("fs.read", map[string]any{"path": "bin.dat"}, &read)
	if !read.Binary || len(read.Hex) != 1 || !strings.HasPrefix(read.Hex[0], "00000000  00 01 41 42 43") {
		t.Errorf("fs.read of a binary file = %+v", read)
	}
	for _, args := range []map[string]any{
		{"path": "src/main.go", "from": 1, "to": 501}, {"path": "src/main.go", "tail": 501}, {"path": "src/main.go", "tail": 1, "from": 1},
		{"path": "src"}, {"path": "nope"},
	} {
		c.fails("fs.read", args)
	}
}

func TestFsStat(t *testing.T) {
	f := newFixture(t)
	c := connect(t, f.runDir)
	for _, tc := range []struct {
		path string
		want statOut
	}{
		{"src/main.go", statOut{Kind: "file", Size: 29, Perm: "0644"}},
		{"src", statOut{Kind: "folder"}},
		{"escape", statOut{Kind: "symlink", Link: f.outside, LinkKind: "file"}},
	} {
		var got statOut
		c.call("fs.stat", map[string]any{"path": tc.path}, &got)
		if got.Kind != tc.want.Kind || got.Link != tc.want.Link || got.LinkKind != tc.want.LinkKind ||
			(tc.want.Size != 0 && got.Size != tc.want.Size) || (tc.want.Perm != "" && got.Perm != tc.want.Perm) {
			t.Errorf("fs.stat %s = %+v", tc.path, got)
		}
		if got.UID == nil || *got.UID != os.Getuid() || got.MTime.IsZero() {
			t.Errorf("fs.stat %s owner and time = %+v", tc.path, got)
		}
	}
}

func TestFsGlob(t *testing.T) {
	f := newFixture(t)
	old := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i, rel := range []string{"src/sub/b.go", "src/sub/b_test.go", "src/a.go"} {
		p := filepath.Join(f.project, filepath.FromSlash(rel))
		writeFile(t, p, "package x\n")
		if err := os.Chtimes(p, old, old.Add(time.Duration(i)*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	c := connect(t, f.runDir)
	for _, tc := range []struct {
		args map[string]any
		want []string
	}{
		{map[string]any{"pattern": "src/**/*.go"}, []string{"src/main.go", "src/a.go", "src/sub/b_test.go", "src/sub/b.go"}},
		{map[string]any{"pattern": "**/*_test.go"}, []string{"src/sub/b_test.go"}},
		{map[string]any{"pattern": "*.go", "root": "src"}, []string{"main.go", "a.go"}},
		{map[string]any{"pattern": "*.toml"}, []string{fixtureFile}},
		{map[string]any{"pattern": filepath.ToSlash(filepath.Join(f.project, "src", "s*", "b.go"))}, []string{filepath.ToSlash(filepath.Join(f.project, "src", "sub", "b.go"))}},
	} {
		var got globOut
		c.call("fs.glob", tc.args, &got)
		var paths []string
		for _, file := range got.Files {
			paths = append(paths, file.Path)
		}
		if !slices.Equal(paths, tc.want) {
			t.Errorf("fs.glob %v = %v, want %v", tc.args, paths, tc.want)
		}
	}
	c.fails("fs.glob", map[string]any{"pattern": "["})
	c.fails("fs.glob", map[string]any{"pattern": "nope/*.go"})
}

func TestFsGrep(t *testing.T) {
	f := newFixture(t)
	writeFile(t, filepath.Join(f.project, ".gitignore"), ".looprail/\n*.log\n")
	writeFile(t, filepath.Join(f.project, "src", "app.log"), "main log\n")
	writeFile(t, filepath.Join(f.project, "src", "bin.dat"), "main\x00")
	gitInit(t, f.project)
	c := connect(t, f.runDir)

	key := func(m grepMatch) string { return m.Path + ":" + m.Text }
	for _, tc := range []struct {
		args map[string]any
		want []string
	}{
		{map[string]any{"pattern": "main", "path": "src"}, []string{"main.go:package main", "main.go:func main() {}"}},
		{map[string]any{"pattern": "main", "path": "src", "all": true}, []string{"app.log:main log", "main.go:package main", "main.go:func main() {}"}},
		{map[string]any{"pattern": "PACKAGE", "ignore_case": true, "glob": "src/*.go"}, []string{"src/main.go:package main"}},
		{map[string]any{"pattern": "main", "glob": "*.toml"}, nil},
		{map[string]any{"pattern": "^outside$", "path": f.outside}, []string{filepath.ToSlash(f.outside) + ":outside"}},
	} {
		var got grepOut
		c.call("fs.grep", tc.args, &got)
		var keys []string
		for _, m := range got.Matches {
			keys = append(keys, key(m))
		}
		if !slices.Equal(keys, tc.want) {
			t.Errorf("fs.grep %v = %v, want %v", tc.args, keys, tc.want)
		}
	}

	var got grepOut
	c.call("fs.grep", map[string]any{"pattern": "^func", "path": "src/main.go", "context": 1}, &got)
	if len(got.Matches) != 1 || got.Matches[0].N != 3 || !slices.Equal(got.Matches[0].Before, []Line{{2, ""}}) || got.Matches[0].After != nil {
		t.Errorf("fs.grep with context = %+v", got)
	}
	c.call("fs.grep", map[string]any{"pattern": "main", "path": "src", "max": 1}, &got)
	if len(got.Matches) != 1 || got.Next != 1 || !strings.Contains(got.More, "offset = 1") {
		t.Errorf("fs.grep max 1 = %+v", got)
	}
	c.fails("fs.grep", map[string]any{"pattern": "("})
	c.fails("fs.grep", map[string]any{"pattern": "a", "context": 11})
}
