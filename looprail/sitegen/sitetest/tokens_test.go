package sitetest

import (
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var (
	// lookBlock is a block of a style or a colour vision: the attribute,
	// its value and the declarations.
	lookBlock  = regexp.MustCompile(`(?s):root\[data-(palette|vision)="([^"]+)"\]\s*\{([^{}]*)\}`)
	cssComment = regexp.MustCompile(`(?s)/\*.*?\*/`)
)

// tokens are the custom properties declarations set, each value as css
// writes it.
func tokens(declarations string) map[string]string {
	out := map[string]string{}
	for _, d := range strings.Split(cssComment.ReplaceAllString(declarations, ""), ";") {
		name, value, ok := strings.Cut(strings.TrimSpace(d), ":")
		if ok && strings.HasPrefix(name, "--") {
			out[strings.TrimSpace(name)] = css(value)
		}
	}
	return out
}

// looks are the style and colour-vision blocks of a style sheet, by
// selector, each its tokens. It fails on a selector set twice.
func looks(t *testing.T, name, style string) map[string]map[string]string {
	t.Helper()
	out := map[string]map[string]string{}
	for _, m := range lookBlock.FindAllStringSubmatch(style, -1) {
		key := `data-` + m[1] + `="` + m[2] + `"`
		if _, ok := out[key]; ok {
			t.Errorf("%s sets %s twice", name, key)
		}
		out[key] = tokens(m[3])
	}
	return out
}

// sameTokens names each token of want that got lacks or sets apart, in
// where. With all, it names each token got sets that want lacks too.
func sameTokens(t *testing.T, where string, got, want map[string]string, all bool) {
	t.Helper()
	for _, name := range slices.Sorted(maps.Keys(want)) {
		g, ok := got[name]
		switch {
		case !ok && all:
			t.Errorf("%s: the site lacks %s, which theme.css sets to %s", where, name, want[name])
		case ok && g != want[name]:
			t.Errorf("%s: the site sets %s to %s, theme.css to %s", where, name, g, want[name])
		}
	}
	if !all {
		return
	}
	for _, name := range slices.Sorted(maps.Keys(got)) {
		if _, ok := want[name]; !ok {
			t.Errorf("%s: the site sets %s to %s, which theme.css lacks", where, name, got[name])
		}
	}
}

// The site offers the run pages' Theme dialog, so it keeps their styles:
// site/static/site.css sets each style and colour-vision block that
// render's theme.css sets, and no other, with every token of each at
// theme.css's value, and every token of its :root that theme.css's :root
// sets too at that value.
func TestTheSiteKeepsTheRunPagesStyles(t *testing.T) {
	t.Parallel()
	read := func(path ...string) string {
		b, err := os.ReadFile(filepath.Join(append([]string{Root(t)}, path...)...))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	site := read("site", "static", "site.css")
	theme := read("looprail", "internal", "front", "render", "assets", "css", "theme.css")

	want, got := looks(t, "theme.css", theme), looks(t, "site.css", site)
	palettes, visions := 0, 0
	for key := range want {
		if strings.HasPrefix(key, "data-palette=") {
			palettes++
		} else {
			visions++
		}
	}
	if palettes == 0 || visions == 0 {
		t.Fatalf("theme.css has %d styles and %d colour visions; the test no longer reads it", palettes, visions)
	}
	for key, w := range want {
		g, ok := got[key]
		if !ok {
			t.Errorf("site.css has no :root[%s] block, which theme.css has", key)
			continue
		}
		sameTokens(t, ":root["+key+"]", g, w, true)
	}
	for key := range got {
		if _, ok := want[key]; !ok {
			t.Errorf("site.css has a :root[%s] block, which theme.css lacks", key)
		}
	}

	// The site's :root adds --rails and leaves out the tokens of the run's
	// states, so it holds only the tokens both set.
	siteRoot, themeRoot := rootBlock.FindStringSubmatch(site), rootBlock.FindStringSubmatch(theme)
	if siteRoot == nil || themeRoot == nil {
		t.Fatal("site.css or theme.css has no :root block")
	}
	g, w := tokens(siteRoot[1]), tokens(themeRoot[1])
	shared := 0
	for name := range g {
		if _, ok := w[name]; ok {
			shared++
		}
	}
	if shared == 0 {
		t.Fatal("the site's :root shares no token with theme.css's")
	}
	sameTokens(t, ":root", g, w, false)
}
