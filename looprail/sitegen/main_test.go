package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
	"github.com/SkyG-Org/Looprail/looprail/sitegen/sitetest"
)

// The build reads the site, its guides of site/mds/, and the examples and
// diagrams of the checkout that holds it, and writes into the site's out/.
func TestRunBuildsIntoTheSiteFolderByDefault(t *testing.T) {
	root := t.TempDir()
	// The guides show and link to files of docs/ and assets/.
	for _, dir := range []string{"site", "docs", "assets"} {
		if err := os.CopyFS(filepath.Join(root, dir), os.DirFS(filepath.Join("..", "..", dir))); err != nil {
			t.Fatal(err)
		}
	}
	site := filepath.Join(root, "site")
	if err := os.RemoveAll(filepath.Join(site, "out")); err != nil {
		t.Fatal(err)
	}
	guide := filepath.Join(site, "mds", "operator.md")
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

// The first-run notice links the telemetry section of the built spec page.
func TestTheTelemetryNoticeLinksASectionOfTheSpecPage(t *testing.T) {
	const prefix = "https://looprails.skyg.ca/guide/#"
	id, ok := strings.CutPrefix(telemetry.DocsURL, prefix)
	if !ok {
		t.Fatalf("telemetry.DocsURL is %s, not a section of %s", telemetry.DocsURL, prefix)
	}
	page := sitetest.Page(t, sitetest.Build(t, ""), "guide/index.html")
	if !strings.Contains(page, ` id="`+id+`"`) {
		t.Errorf("the spec page has no id %q, which telemetry.DocsURL links", id)
	}
}
