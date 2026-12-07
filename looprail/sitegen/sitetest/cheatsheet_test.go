package sitetest

import (
	"regexp"
	"strings"
	"testing"
)

// sheetSections are the cheat sheet's sections, each in its group.
var sheetSections = []struct{ group, title string }{
	{"run", "Run"},
	{"run", "Which looprails exist"},
	{"run", "From your agent (MCP)"},
	{"run", "See it"},
	{"run", "Watch and answer"},
	{"run", "Stop · resume"},
	{"run", "Notify"},
	{"run", "Tab completion"},
	{"cfg", "Agents"},
	{"cfg", "Decision models"},
	{"cfg", "Step kinds"},
	{"cfg", "Scripts get"},
	{"tune", "Order and flow"},
	{"tune", "Failure knobs"},
	{"tune", "Parallelism"},
	{"tune", "One-run overrides"},
	{"ref", "State · temp · outputs"},
	{"ref", "Exit codes"},
}

var section = regexp.MustCompile(`<section class="cs (\w+)" data-g="(\w+)">\s*<h2>([^<]*)</h2>`)

func TestTheCheatsheetShowsEverySectionOfItsFourGroups(t *testing.T) {
	t.Parallel()
	page := Page(t, Build(t, ""), "cheatsheet/index.html")
	var got []string
	for _, m := range section.FindAllStringSubmatch(page, -1) {
		if m[1] != m[2] {
			t.Errorf("section %s is in group %s but coloured as %s", m[3], m[2], m[1])
		}
		got = append(got, m[2]+": "+m[3])
	}
	var want []string
	for _, s := range sheetSections {
		want = append(want, s.group+": "+s.title)
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("the sections are\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if !regexp.MustCompile(`<main class="sheet" id="sheet">`).MatchString(page) {
		t.Error("the sheet is not shown from the start")
	}
	for _, link := range []string{`href="../docs/"`, `href="../guide/"`} {
		if !strings.Contains(page, link) {
			t.Errorf("the page lacks the link %s", link)
		}
	}
}

func TestTheCheatsheetHasNoTokeniserVersionOrOutsideSource(t *testing.T) {
	t.Parallel()
	page := Page(t, Build(t, "2026.12.7"), "cheatsheet/index.html")
	blocks := regexp.MustCompile(`(?s)<pre><code class="language-toml">(.*?)</code></pre>`).FindAllStringSubmatch(page, -1)
	if len(blocks) != 4 {
		t.Errorf("the page has %d TOML blocks, want 4", len(blocks))
	}
	for _, b := range blocks {
		if !strings.Contains(b[1], `<span class="tk-h">`) {
			t.Errorf("a TOML block is not highlighted at build time:\n%s", b[1])
		}
	}
	for _, tokeniser := range []string{"function toml(", "function colour(", "LooprailKit", "Demo.colour"} {
		if strings.Contains(page, tokeniser) {
			t.Errorf("the page holds a tokeniser: %s", tokeniser)
		}
	}
	// The shared header shows the version; the sheet itself does not.
	sheet := regexp.MustCompile(`(?s)<main class="sheet" id="sheet">.*?</main>`).FindString(page)
	if sheet == "" {
		t.Error("the page has no sheet")
	}
	if strings.Contains(sheet, "2026.12.7") {
		t.Error("the sheet shows the version")
	}
	for _, m := range regexp.MustCompile(`\bsrc\s*=\s*"([^"]*)"`).FindAllStringSubmatch(page, -1) {
		if strings.Contains(m[1], "://") || strings.HasPrefix(m[1], "//") {
			t.Errorf("the page loads %s from another site", m[1])
		}
	}
}
