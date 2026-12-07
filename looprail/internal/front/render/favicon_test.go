package render

import (
	"html"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/icons"
)

// TestFaviconIsTheAgentBot checks favicon.svg draws the agent the way
// mini does, in the compiled kit.js of ../ts/common/kit.ts, with the
// colours of theme.css.
func TestFaviconIsTheAgentBot(t *testing.T) {
	read := func(name string) string {
		b, err := assetFiles.ReadFile("assets/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	glyph := regexp.MustCompile(`if \(kind === 'agent'\)\s+g = '(.+?)';\n`).FindStringSubmatch(read("gen/common/kit.js"))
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

// The live page's tab shows the bot while it connects, then the run
// icon of what the run does, as testdata/live-favicon.js checks.
func TestLiveFaviconFollowsTheRun(t *testing.T) {
	browserTest(t)
	liveScenario(t, "ship.toml", "live-favicon.js")
}

// TestRunIconsAreTheBot checks each run icon is a small SVG of its own,
// with the bot's grey cap and its eye, no text, no animation and nothing
// outside it, and that the live page carries them, as data URLs, and no
// other page does.
func TestRunIconsAreTheBot(t *testing.T) {
	outside := regexp.MustCompile(`href|<text|<animate|<set|<script|<image|@import|url\((?:[^#]|#[^c])`)
	for _, name := range icons.Names {
		b := icons.SVG(name)
		if b == nil {
			t.Fatalf("no %s icon", name)
		}
		svg := string(b)
		if len(b) >= 500 || !strings.HasPrefix(svg, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="2 2 28 28">`) {
			t.Errorf("%s.svg is not a small SVG of the bot's view box", name)
		}
		for _, part := range []string{`<path d="M1 1h30v9.2L1 6.75z" fill="#a9a7ab" clip-path="url(#c)"/>`, `r="4.7" fill="#fffdf7"`, `r="2.05" fill="#14100c"`} {
			if !strings.Contains(svg, part) {
				t.Errorf("%s.svg has not the bot's %s", name, part)
			}
		}
		if m := outside.FindString(svg); m != "" {
			t.Errorf("%s.svg has %s", name, m)
		}
		if runIcons[name] != dataURL(b) || runIcons[name] == Favicon {
			t.Errorf("the %s icon is not its file as a data URL", name)
		}
		if !strings.Contains(pageAssets.LiveJS, runIcons[name]) || strings.Contains(pageAssets.JS, runIcons[name]) {
			t.Errorf("the %s icon is not on the live page alone", name)
		}
	}
}

// TestRunFramesTellTheirState checks each frame of the two animated icons
// as TestRunIconsAreTheBot checks the icons: a small SVG of the bot's view
// box with the outline and colour of its icon, so a tab frozen on any
// frame tells the state, the bot's grey cap and its eye, no text, no
// animation and nothing outside it, none the still icon itself, and that
// the live page carries them, as data URLs, and no other page does.
func TestRunFramesTellTheirState(t *testing.T) {
	outside := regexp.MustCompile(`href|<text|<animate|<set|<script|<image|@import|url\((?:[^#]|#[^c])`)
	outline := regexp.MustCompile(`</defs>(<path d="[^"]+" fill="#[0-9a-f]+"/>)`)
	eye := regexp.MustCompile(` r(?:x="4.7" ry="[0-9.]+"|="4.7") fill="#fffdf7"`)
	for _, name := range []string{"running", "waiting"} {
		still := readRunIcon(name)
		body := outline.FindStringSubmatch(still)
		if body == nil {
			t.Fatalf("%s.svg has no outline", name)
		}
		frames := runFrameSVGs[name]
		if len(frames) != 8 {
			t.Errorf("the %s icon has %d frames, not 8", name, len(frames))
		}
		for i, svg := range frames {
			if len(svg) >= 600 || !strings.HasPrefix(svg, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="2 2 28 28">`) || !strings.HasSuffix(svg, "</svg>") {
				t.Errorf("%s frame %d is not a small SVG of the bot's view box", name, i)
			}
			for _, part := range []string{body[1], `<path d="M1 1h30v9.2L1 6.75z" fill="#a9a7ab" clip-path="url(#c)"/>`} {
				if !strings.Contains(svg, part) {
					t.Errorf("%s frame %d has not its icon's %s", name, i, part)
				}
			}
			if !eye.MatchString(svg) {
				t.Errorf("%s frame %d has not the bot's eye", name, i)
			}
			if m := outside.FindString(svg); m != "" {
				t.Errorf("%s frame %d has %s", name, i, m)
			}
			if svg == strings.TrimSpace(still) {
				t.Errorf("%s frame %d is the still icon", name, i)
			}
			url := dataURL([]byte(svg))
			if !strings.Contains(pageAssets.LiveJS, url) || strings.Contains(pageAssets.JS, url) {
				t.Errorf("%s frame %d is not on the live page alone", name, i)
			}
		}
	}
}

// repoRoot is the checkout's top folder, from this package's folder.
const repoRoot = "../../../.."

// TestRepoFaviconIsThePages checks the repo's assets/favicon.svg, which a
// GitHub release shows beside its name, is the favicon the pages use.
func TestRepoFaviconIsThePages(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(repoRoot, "assets", "favicon.svg"))
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != string(faviconSVG) {
		t.Error("assets/favicon.svg is not the pages' favicon, internal/front/render/assets/favicon.svg")
	}
}
