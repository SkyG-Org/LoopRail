package feature

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestRelease(t *testing.T) {
	for v, want := range map[string]bool{
		"2026.12.2+e67c989":       true,
		" 2026.12.2+e67c989\n":    true,
		"":                        false,
		"dev":                     false,
		"2026.12.2-dev+e67c989":   false,
		"2026.12.2+e67c989-dirty": false,
		"2026.12.2-dev":           false,
	} {
		if got := Release(v); got != want {
			t.Errorf("Release(%q) = %v, want %v", v, got, want)
		}
	}
}

func TestEnvOffAndDoNotTrack(t *testing.T) {
	for v, want := range map[string]bool{"off": true, " FALSE ": true, "0": true, "on": false, "": false, "no": false} {
		if got := EnvOff(v); got != want {
			t.Errorf("EnvOff(%q) = %v, want %v", v, got, want)
		}
	}
	for v, want := range map[string]bool{"1": true, " True": true, "0": false, "": false, "yes": false} {
		if got := DoNotTrack(v); got != want {
			t.Errorf("DoNotTrack(%q) = %v, want %v", v, got, want)
		}
	}
}

func TestDevNullIsNotATerminal(t *testing.T) {
	f, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if Terminal(f) || Terminal(&bytes.Buffer{}) {
		t.Fatal("a non-terminal counts as a terminal")
	}
}

func TestWriteFileReplacesTheFileWhole(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a", "b")
	path := filepath.Join(dir, "state.json")
	for _, data := range []string{"first\n", "second\n"} {
		if err := WriteFile(path, []byte(data)); err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(path)
		if err != nil || string(got) != data {
			t.Fatalf("read %q, %v; want %q", got, err, data)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("the folder holds %v, %v; want only the file", entries, err)
	}
	if fi, err := os.Stat(dir); err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("the folder is %v, %v; want mode 0700", fi.Mode(), err)
	}
}
