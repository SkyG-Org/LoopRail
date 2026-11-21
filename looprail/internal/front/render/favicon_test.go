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
		b, err := v2Files.ReadFile("v2/" + name)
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
	for _, design := range []Design{Classic, V2} {
		page, err := execute(&doc{design: design})
		if err != nil {
			t.Fatalf("design %v: %v", design, err)
		}
		if !strings.Contains(html.UnescapeString(string(page)), link) {
			t.Errorf("the page of design %v has no favicon link", design)
		}
	}
}
