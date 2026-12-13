package fsx

import (
	"bytes"
	"errors"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
)

func TestTwoReplacesOfOnePathBothSucceedAndLeaveOneWholeFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	a, b := bytes.Repeat([]byte("a"), 1<<20), bytes.Repeat([]byte("b"), 1<<20)
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i, data := range [][]byte{a, b} {
		wg.Go(func() { errs[i] = Replace(path, data, Options{Sync: true}) })
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("writer %d: %v", i, err)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, a) && !bytes.Equal(got, b) {
		t.Fatalf("the file holds neither write whole: %d bytes", len(got))
	}
	assertOnly(t, dir, "state.json")
}

func TestBeforeSayingNoKeepsTheOldFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "f")
	if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := Replace(path, []byte("new"), Options{Before: func() bool { return false }})
	if !errors.Is(err, ErrChanged) {
		t.Fatalf("err = %v, want ErrChanged", err)
	}
	if got, _ := os.ReadFile(path); string(got) != "old" {
		t.Fatalf("file = %q, want old", got)
	}
	assertOnly(t, dir, "f")
}

func TestModes(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		mode fs.FileMode
		want fs.FileMode
	}{
		{"0 means 0600", 0, 0o600},
		{"the given mode", 0o644, 0o644},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "f")
			if err := Replace(path, []byte("x"), Options{Mode: c.mode}); err != nil {
				t.Fatal(err)
			}
			assertMode(t, path, c.want)
		})
	}
}

func TestDirModeMakesTheFolder(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "a", "b")
	path := filepath.Join(dir, "f")
	if err := Replace(path, []byte("x"), Options{}); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("with no DirMode: err = %v, want a missing folder", err)
	}
	if err := Replace(path, []byte("x"), Options{DirMode: 0o700}); err != nil {
		t.Fatal(err)
	}
	assertMode(t, dir, fs.ModeDir|0o700)
}

func TestTempNamesEndInTmp(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	var seen string
	before := func() bool {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			seen = e.Name()
		}
		return true
	}
	if err := Replace(filepath.Join(dir, "f.json"), []byte("x"), Options{Before: before}); err != nil {
		t.Fatal(err)
	}
	tmp, err := CreateTemp(dir, "id", []byte("x"), 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{seen, filepath.Base(tmp)} {
		if !strings.HasPrefix(name, ".") || !strings.HasSuffix(name, ".tmp") {
			t.Errorf("temp name %q is not .<base>.*.tmp", name)
		}
	}
	assertMode(t, tmp, 0o600)
}

func TestImportsNoLooprailPackage(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), f, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range parsed.Imports {
			path, _ := strconv.Unquote(imp.Path.Value)
			if strings.HasPrefix(path, "github.com/SkyG-Org/Looprail/") {
				t.Errorf("%s imports %s", f, path)
			}
		}
	}
}

func assertOnly(t *testing.T, dir string, name string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != name {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("dir holds %v, want only %s", names, name)
	}
}

func assertMode(t *testing.T, path string, want fs.FileMode) {
	t.Helper()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode() != want {
		t.Fatalf("%s mode = %v, want %v", path, fi.Mode(), want)
	}
}
