package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRunBuildsIntoTheSiteFolderByDefault(t *testing.T) {
	site := filepath.Join(t.TempDir(), "site")
	if err := os.CopyFS(site, os.DirFS("../../site")); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(site, "out")); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"--site", site, "--version", "2026.12.7"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(site, "out", "guide", "index.html")); err != nil {
		t.Error(err)
	}
}

func TestRunRefusesABadCall(t *testing.T) {
	for _, args := range [][]string{
		{"--version", "dev", "--out", t.TempDir()},
		{"extra"},
		{"--nope"},
	} {
		if err := run(args); err == nil {
			t.Errorf("run(%q) passed", args)
		}
	}
}
