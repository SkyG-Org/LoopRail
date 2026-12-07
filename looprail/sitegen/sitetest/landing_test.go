package sitetest

import (
	"errors"
	"html"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	nethtml "golang.org/x/net/html"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/render/browsertest"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// Home holds each section of the landing page, with its chip.
func TestHomeHoldsEachSection(t *testing.T) {
	t.Parallel()
	page := Page(t, Build(t, ""), "index.html")
	for _, id := range []string{"hero", "start", "watch", "read", "why", "spec"} {
		section := regexp.MustCompile(`<section [^>]*\bid="` + id + `"[^>]*>`).FindString(page)
		if section == "" {
			t.Errorf("Home has no section %s", id)
		} else if !strings.Contains(section, `data-chip="`) {
			t.Errorf("the section %s has no chip: %s", id, section)
		}
	}
}

// Every tag Home opens is closed, in order.
func TestHomeMarkupIsBalanced(t *testing.T) {
	t.Parallel()
	page := Page(t, Build(t, ""), "index.html")
	void := []string{"area", "base", "br", "col", "embed", "hr", "img", "input", "link", "meta", "source", "track", "wbr"}
	var open []string
	z := nethtml.NewTokenizer(strings.NewReader(page))
	for {
		switch z.Next() {
		case nethtml.ErrorToken:
			if !errors.Is(z.Err(), io.EOF) {
				t.Fatal(z.Err())
			}
			if len(open) > 0 {
				t.Errorf("these tags are never closed: %s", strings.Join(open, " "))
			}
			return
		case nethtml.StartTagToken:
			name, _ := z.TagName()
			if !slices.Contains(void, string(name)) {
				open = append(open, string(name))
			}
		case nethtml.EndTagToken:
			name, _ := z.TagName()
			if len(open) == 0 || open[len(open)-1] != string(name) {
				t.Fatalf("</%s> closes <%s>, after %s", name, strings.Join(open[max(0, len(open)-1):], ""), strings.Join(open, " "))
			}
			open = open[:len(open)-1]
		}
	}
}

// The change looprail Home prints loads, its highlight tags stripped, with
// the briefs it names.
func TestHomeLooprailLoads(t *testing.T) {
	t.Parallel()
	page := Page(t, Build(t, ""), "index.html")
	start := strings.Index(page, `<pre><span data-n="1">`)
	if start < 0 {
		t.Fatal("Home prints no looprail")
	}
	end := strings.Index(page[start:], "</pre>")
	text := html.UnescapeString(regexp.MustCompile(`<[^>]+>`).ReplaceAllString(page[start:start+end], ""))
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "briefs"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"code.md", "review.md"} {
		if err := os.WriteFile(filepath.Join(dir, "briefs", name), []byte("Do the work.\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(dir, "change.toml")
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := spec.Load(file)
	if err != nil {
		t.Fatalf("Home's looprail does not load: %v\n%s", err, text)
	}
	if f.Name != "change" {
		t.Errorf("Home's looprail is %q", f.Name)
	}
}

// Home loads nothing from another site.
func TestHomeHoldsNoSrcToAnotherSite(t *testing.T) {
	t.Parallel()
	page := Page(t, Build(t, ""), "index.html")
	for _, m := range regexp.MustCompile(`\bsrc\s*=\s*"([^"]*)"`).FindAllStringSubmatch(page, -1) {
		if strings.Contains(m[1], "://") || strings.HasPrefix(m[1], "//") {
			t.Errorf("Home loads %s from another site", m[1])
		}
	}
}

// inlineScript is the text of an inline script.
var inlineScript = regexp.MustCompile(`(?s)<script>(.*?)</script>`)

func lookTSC(t *testing.T) string {
	t.Helper()
	tsc, err := exec.LookPath("tsc")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("tsc not found; nix develop provides it")
		}
		t.Skip("tsc not found; run the test in nix develop")
	}
	return tsc
}

// typeCheck runs tsc on files as one program of browser scripts. Strict
// mode stays off: the scripts are plain JavaScript, so an implicit any is
// not an error, but a wrong property, call or argument is.
func typeCheck(tsc string, files []string) ([]byte, error) {
	args := append([]string{"--allowJs", "--checkJs", "--strict", "false", "--noEmit", "--noResolve", "--skipLibCheck",
		"--target", "es2020", "--lib", "es2020,dom,dom.iterable", "--types", ""}, files...)
	return exec.Command(tsc, args...).CombinedOutput()
}

// Home's own scripts, site/static/landing/*.js, which the build inlines on
// Home alone, and the scripts the browser tests put on the pages
// type-check, with what the tests put on window.
func TestHomeScriptsTypeCheck(t *testing.T) {
	t.Parallel()
	tsc := lookTSC(t)
	files, err := filepath.Glob(filepath.Join(Root(t), "site", "static", "landing", "*.js"))
	if err != nil || len(files) == 0 {
		t.Fatalf("Home has no script of its own: %v", err)
	}
	for _, f := range []string{"globals.d.ts", "guard.js", "pages.js", "home.js"} {
		files = append(files, filepath.Join("testdata", f))
	}
	if out, err := typeCheck(tsc, files); err != nil {
		t.Fatalf("tsc on Home's script: %v\n%s", err, out)
	}
}

// Home works in headless Chromium at a desktop's and a phone's width, light
// and dark, with reduced motion, and in a window tall enough to show
// several sections at once, served over HTTP as the site is: the ride, the
// eye, the scroll, the rebuilds, the mock with Pause, Resume and Kill, the
// theme button, the callouts, the TOML's colours and the layout, as
// testdata/home.js checks, after testdata/guard.js. The checks wait for the
// hero's tour, a whole loop of the mock and a ride to each chip, so they get
// a longer budget.
func TestHomeInTheBrowser(t *testing.T) {
	browsertest.Chromium(t)
	t.Parallel()
	base := serveSite(t, Build(t, testVersion), guarded(t, map[string][]string{"index.html": {"home.js"}}))
	for _, c := range []struct {
		name, size, query string
		phone             bool
		opts              []browsertest.Option
	}{
		{"1200-light", "1200,900", "", false, nil},
		{"1200-dark", "1200,900", "?dark", false, []browsertest.Option{browsertest.Dark}},
		{"375-light", "500,800", "?phone", true, nil},
		{"375-dark", "500,800", "?phone&dark", true, []browsertest.Option{browsertest.Dark}},
		{"1200-reduced-motion", "1200,900", "?reduced", false, []browsertest.Option{browsertest.ReducedMotion}},
		{"375-reduced-motion", "500,800", "?phone&reduced", true, []browsertest.Option{browsertest.ReducedMotion}},
		{"1200-tall", "1200,2057", "", false, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			browsertest.Browse(t, 36*time.Second, c.size, at(base, "index.html", c.query, c.phone), c.opts...)
		})
	}
}
