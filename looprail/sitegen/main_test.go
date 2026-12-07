package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The build reads the site, and the guides of the checkout that holds it,
// and writes into the site's out/.
func TestRunBuildsIntoTheSiteFolderByDefault(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{"site", "docs/guide", "assets/diagrams"} {
		if err := os.CopyFS(filepath.Join(root, dir), os.DirFS(filepath.Join("..", "..", dir))); err != nil {
			t.Fatal(err)
		}
	}
	site := filepath.Join(root, "site")
	if err := os.RemoveAll(filepath.Join(site, "out")); err != nil {
		t.Fatal(err)
	}
	guide := filepath.Join(root, "docs", "guide", "operator.md")
	b, err := os.ReadFile(guide)
	if err != nil {
		t.Fatal(err)
	}
	const mark = "A sentence only this copy of the guides holds."
	if err := os.WriteFile(guide, append(b, "\n"+mark+"\n"...), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"--site", site, "--version", "2026.12.7"}); err != nil {
		t.Fatal(err)
	}
	page, err := os.ReadFile(filepath.Join(site, "out", "guide", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(page), mark) {
		t.Error("the spec page does not show the guides of the site's checkout")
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
