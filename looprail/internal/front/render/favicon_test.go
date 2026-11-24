package render

import (
	"html"
	"regexp"
	"strings"
	"testing"
)

// TestFaviconIsTheAgentBot checks favicon.svg draws the agent the way
// kit.js does, with the colours of theme.css.
func TestFaviconIsTheAgentBot(t *testing.T) {
	read := func(name string) string {
		b, err := assetFiles.ReadFile("assets/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	glyph := regexp.MustCompile(`if \(kind === 'agent'\) g = '(.+?)';\n`).FindStringSubmatch(read("js/kit.js"))
	if glyph == nil {
		t.Fatal("kit.js draws no agent")
	}
	want := strings.ReplaceAll(glyph[1], "' + f + '", "var(--f-agent)")
	theme := read("css/theme.css")
	want = regexp.MustCompile(`var\((--f-[a-z-]+)\)`).ReplaceAllStringFunc(want, func(v string) string {
		name := strings.TrimSuffix(strings.TrimPrefix(v, "var("), ")")
		m := regexp.MustCompile(regexp.QuoteMeta(name) + `: (#[0-9a-f]+);`).FindStringSubmatch(theme)
		if m == nil {
			t.Fatalf("theme.css has no colour %s", name)
		}
		return m[1]
	})
	if !strings.Contains(string(faviconSVG), want) {
		t.Errorf("favicon.svg does not draw the agent as kit.js does:\n%s", want)
	}
}

func TestEveryPageHasTheFavicon(t *testing.T) {
	link := `<link rel="icon" href="` + Favicon + `">`

	page, err := execute(&doc{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(html.UnescapeString(string(page)), link) {
		t.Error("the page has no favicon link")
	}
}
