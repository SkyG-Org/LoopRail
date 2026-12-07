package sitetest

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// guideSections are the anchors of the sections the spec page holds: the
// file format, its load rules, its kinds, the proposals, the migration
// guides, the changelog, the reference of each interface, the Glossary and
// the hand-written guides.
var guideSections = []string{
	"format", "format-load-rules", "format-agent-steps", "format-shell-gate-steps", "format-looprail-steps",
	"format-proposals", "format-lrp-0000-spec-proposals", "format-migrating-to-100", "format-changelog",
	"mcp", "mcp-tools", "protocol", "protocol-events", "cli", "command-run", "telemetry", "glossary",
	"what-the-operator-is", "the-runs-folder", "routes", "state-view", "notifications", "agent-setup",
	"agent-questions", "configuration", "examples", "run-from-list", "looprail-page", "simple-page",
	"nix-shell", "answering-a-failure", "ways-to-run-one",
}

// onDocs are the anchors of the guides the docs page holds, not the spec
// page.
var onDocs = []string{"quickstart", "install"}

var (
	guideLink = regexp.MustCompile(`href="guide/#([^"]+)"`)
	srcAttr   = regexp.MustCompile(`\bsrc\s*=\s*["']?([^"' >]*)`)
	piWord    = regexp.MustCompile(`\bpi(?:-acp)?\b`)
)

func TestTheSpecPageHoldsItsSections(t *testing.T) {
	t.Parallel()
	out := Build(t, "")
	page := Page(t, out, "guide/index.html")
	for _, id := range guideSections {
		if !strings.Contains(page, `<section id="`+id+`"`) {
			t.Errorf("the spec page has no section #%s", id)
		}
	}
	for _, id := range onDocs {
		if strings.Contains(page, `id="`+id+`"`) || strings.Contains(page, `id="`+id+`-`) {
			t.Errorf("the spec page holds #%s, which is on the docs page", id)
		}
	}
	for _, title := range []string{"Your first looprail", "Installing looprail", "Quickstart", "Quick start"} {
		if strings.Contains(page, `data-title="`+title+`"`) || strings.Contains(page, ">"+title+"</h") {
			t.Errorf("the spec page has a section %q", title)
		}
	}

	// The landing page links into the spec page; the old copy of it, while
	// it is still there, too.
	landing := Page(t, out, "index.html")
	if old, err := os.ReadFile(filepath.Join(Root(t), "site", "index.html")); err == nil {
		landing += string(old)
	}
	var linked []string
	for _, m := range guideLink.FindAllStringSubmatch(landing, -1) {
		if !slices.Contains(onDocs, m[1]) && !slices.Contains(linked, m[1]) {
			linked = append(linked, m[1])
		}
	}
	for _, id := range linked {
		if !strings.Contains(page, `id="`+id+`"`) {
			t.Errorf("the landing page links guide/#%s, and the spec page has no such anchor", id)
		}
	}

	for _, m := range srcAttr.FindAllStringSubmatch(page, -1) {
		if strings.Contains(m[1], "://") || strings.HasPrefix(m[1], "//") {
			t.Errorf("the spec page loads %s from another site", m[1])
		}
	}
	if m := piWord.FindString(page); m != "" {
		t.Errorf("the spec page names %s, which it shows as goose", m)
	}
	if !regexp.MustCompile(`<code class="language-toml">[^<]*<span class="tk-`).MatchString(page) {
		t.Error("no TOML block of the spec page is coloured")
	}
}
