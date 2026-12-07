package sitetest

import (
	"regexp"
	"strings"
	"testing"
)

// recipes are the cookbook's recipes, by their ids.
var recipes = []string{"harness", "decision", "script", "list", "see", "modes", "watch", "mcp", "stop", "runs", "parallel", "slow", "hidden"}

var (
	codeBlock = regexp.MustCompile(`(?s)<pre\b[^>]*><code class="language-([a-z]+)">(.*?)</code></pre>`)
	src       = regexp.MustCompile(`\bsrc\s*=\s*"([^"]*)"`)
)

func TestTheDocsPageOpensOnQuickStartAndInstallThenTheRecipes(t *testing.T) {
	t.Parallel()
	page := Page(t, Build(t, "2026.12.7"), "docs/index.html")
	for _, want := range []string{
		`<h2><small>Start</small>Quick start</h2>`,
		`<h2><small>Start</small>Install</h2>`,
		// Rendered from site/mds/: a heading of each, the anchor of each
		// harness and a link into the spec. The spec links go to a bare
		// ../guide/ because a person decided so: the spec page is a stub with
		// no section ids yet, and linkcheck fails on an anchor that does not
		// land. Once the spec page has its sections, point every ../guide/
		// link in site/mds/ at its section, as ../guide/#<anchor>, and expect
		// the anchor here.
		`<h3 id="before-you-start">`,
		`<h3 id="get-the-binary">`,
		`<h4 id="claude-code">`, `<h4 id="codex">`, `<h4 id="grok">`, `<h4 id="goose">`,
		`id="opencode"`, `id="commandcode"`,
		`<a href="../guide/">Claude</a>`,
		`<a href="../cheatsheet/index.html">`,
		`href="https://github.com/SkyG-Org/LoopRail/blob/main/CONTRIBUTING.md"`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %s", want)
		}
	}
	quick, install := strings.Index(page, `id="quickstart"`), strings.Index(page, `id="install"`)
	if quick < 0 || install < quick {
		t.Errorf("the page does not open on Quick start, then Install")
	}
	for _, id := range append([]string{"quickstart", "install"}, recipes...) {
		if !regexp.MustCompile(`<section\s+class="sec[^"]*"\s+id="` + id + `"`).MatchString(page) {
			t.Errorf("the page has no section %s", id)
		}
		if !strings.Contains(page, `<a href="#`+id+`"`) {
			t.Errorf("the list of recipes has no link to %s", id)
		}
		if strings.Index(page, `id="`+id+`"`) < install && id != "quickstart" && id != "install" {
			t.Errorf("the recipe %s comes before Install", id)
		}
	}
}

func TestTheDocsPageHoldsNoTokeniserCheatSheetOrMarker(t *testing.T) {
	t.Parallel()
	page := Page(t, Build(t, "2026.12.7"), "docs/index.html")
	for _, bad := range []string{
		"function toml(", "colour(", // the inline tokeniser
		`id="sheet"`, `class="sheet"`, "#sheet", // the cheat sheet
		"@@LOOPRAIL_VERSION@@",
	} {
		if strings.Contains(page, bad) {
			t.Errorf("the page holds %s", bad)
		}
	}
	for _, m := range src.FindAllStringSubmatch(page, -1) {
		if strings.Contains(m[1], "://") || strings.HasPrefix(m[1], "//") {
			t.Errorf("the page loads %s from another site", m[1])
		}
	}
}

func TestTheDocsPageCodeIsHighlightedAtBuildTime(t *testing.T) {
	t.Parallel()
	page := Page(t, Build(t, ""), "docs/index.html")
	toml := ""
	n := 0
	for _, m := range codeBlock.FindAllStringSubmatch(page, -1) {
		if m[1] != "toml" && m[1] != "sh" {
			continue
		}
		n++
		if !strings.Contains(m[2], `<span class="tk-`) {
			t.Errorf("a %s block has no token spans:\n%s", m[1], m[2])
		}
		if m[1] == "toml" {
			toml += m[2]
		}
	}
	if n < 20 {
		t.Errorf("the page has %d TOML and shell blocks, want the recipes' and the Markdown's", n)
	}
	// No TOML on the page holds a boolean; highlight's own tests cover tk-b.
	for _, class := range []string{"tk-h", "tk-k", "tk-s", "tk-t", "tk-n", "tk-c"} {
		if !strings.Contains(toml, `<span class="`+class+`">`) {
			t.Errorf("the page's TOML has no %s span", class)
		}
	}
}
