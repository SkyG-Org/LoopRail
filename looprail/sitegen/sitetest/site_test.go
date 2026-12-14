package sitetest

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/sitegen/build"
)

func TestTheBuildWritesTheFourPagesAndNothingElse(t *testing.T) {
	t.Parallel()
	out := Build(t, "")
	var got []string
	err := filepath.WalkDir(out, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(out, path)
		got = append(got, filepath.ToSlash(rel))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	want := slices.Clone(Pages)
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("the build wrote %q, want %q", got, want)
	}
}

var (
	header = regexp.MustCompile(`(?s)<header class="top">.*?</header>`)
	footer = regexp.MustCompile(`(?s)<footer class="foot">.*?</footer>`)
	pages  = regexp.MustCompile(`(?s)<nav class="pages"[^>]*>.*?</nav>`)
	link   = regexp.MustCompile(`<a [^>]*href="([^"]*)"[^>]*>([^<]*)</a>`)
	brand  = regexp.MustCompile(`(?s)<a class="brand" href="([^"]*)".*?<span class="nm">Looprails</span></a`)
	// resource is what an element other than a link loads: its tag, then
	// its URL.
	resource = regexp.MustCompile(`<([a-z]+)\b[^>]*?\s(?:src|href)\s*=\s*"([^"]*)"`)
)

// The GitHub release Home downloads from, the page that lists every
// release and the contributing guide the docs link: with the repository
// and the built release's page, which the header links, the only other
// site a page may link, and never load from.
const (
	contributing     = build.Repo + "/blob/main/CONTRIBUTING.md"
	releaseDownloads = build.Repo + "/releases/latest/download/"
	releasesPage     = build.Repo + "/releases"
	releaseTag       = build.Repo + "/releases/tag/looprail-"
)

// mayLink reports whether a page may link url on another site.
func mayLink(url string) bool {
	return url == build.Repo || url == releasesPage || url == contributing ||
		strings.HasPrefix(url, releaseDownloads) || strings.HasPrefix(url, releaseTag)
}

func TestEveryPageHasTheLayout(t *testing.T) {
	t.Parallel()
	out := Build(t, "2026.12.7")
	labels := []string{"Home", "Docs", "Cheatsheet", "Spec"}
	for i, name := range Pages {
		page := Page(t, out, name)
		root := strings.Repeat("../", strings.Count(name, "/"))
		t.Run(name, func(t *testing.T) {
			if m := brand.FindStringSubmatch(page); m == nil || m[1] != root+"index.html" {
				t.Errorf("no brand Looprails linking Home: %v", m)
			}
			for _, part := range []struct {
				name string
				re   *regexp.Regexp
			}{{"header", header}, {"footer", footer}} {
				nav := link.FindAllStringSubmatch(pages.FindString(part.re.FindString(page)), -1)
				if len(nav) != len(Pages) {
					t.Fatalf("the %s has %d links, want %d", part.name, len(nav), len(Pages))
				}
				for j, l := range nav {
					if l[2] != labels[j] || l[1] != root+Pages[j] {
						t.Errorf("the %s's link %d is %s to %s, want %s to %s", part.name, j, l[2], l[1], labels[j], root+Pages[j])
					}
					if current := strings.Contains(l[0], `aria-current="page"`); current != (i == j) {
						t.Errorf("the %s's link %s: aria-current is %v", part.name, l[2], current)
					}
				}
			}
			for _, want := range []string{
				`id="theme-open"`,
				`aria-haspopup="dialog"`,
				`localStorage.getItem("looprail-theme")`,
				`localStorage.getItem("looprail-theme-style")`,
				`localStorage.getItem("looprail-color-vision")`,
				`stores = { mode: "looprail-theme", style: "looprail-theme-style", vision: "looprail-color-vision" }`,
				`:root[data-palette="letterpress"] {`,
				`:root[data-vision="tritanopia"] {`,
				"body::before",
				"--rails: light-dark(",
				".tk-s {",
			} {
				if !strings.Contains(page, want) {
					t.Errorf("the page lacks %s", want)
				}
			}
			url := build.Address + strings.TrimSuffix(name, "index.html")
			if !strings.Contains(page, `<meta property="og:url" content="`+url+`" />`) {
				t.Errorf("the page's preview does not link %s", url)
			}
			images := regexp.MustCompile(`<meta property="og:image" content="([^"]*)" />`).FindAllStringSubmatch(page, -1)
			if len(images) != 2 || images[0][1] != build.Address+"og.gif" || images[1][1] != build.Address+"og.png" {
				t.Errorf("the preview's pictures are %v, want og.gif then og.png", images)
			}
			if !strings.Contains(page, `<meta name="twitter:image" content="`+build.Address+`og.png" />`) {
				t.Error("X's preview is not the still og.png")
			}
			description := regexp.MustCompile(`<meta name="description" content="([^"]+)" />`).FindStringSubmatch(page)
			if description == nil || !strings.Contains(page, `<meta property="og:description" content="`+description[1]+`" />`) {
				t.Errorf("the page lacks a description, or its preview shows another: %v", description)
			}
			if !regexp.MustCompile(`(?s)<div class="tools" role="group"[^>]*>\s*<button\s+class="btn theme-open"\s+id="theme-open"`).MatchString(header.FindString(page)) {
				t.Error("the header does not end with the group of buttons that holds the Theme button")
			}
			// What a page loads is the src or href of any element but <a>.
			// A link a person follows loads nothing, so it may go to
			// another site, as linkcheck allows. mayLink limits those
			// links, but on the spec, whose guides link the agents' and
			// tools' own docs.
			for _, m := range resource.FindAllStringSubmatch(page, -1) {
				if !strings.Contains(m[2], "://") && !strings.HasPrefix(m[2], "//") {
					continue
				}
				if m[1] != "a" || (name != "guide/index.html" && !mayLink(m[2])) {
					t.Errorf("the page loads %s from another site", m[2])
				}
			}
		})
	}
}

func TestTwoBuildsGiveTheSameBytes(t *testing.T) {
	t.Parallel()
	a, b := Build(t, "2026.12.7"), Build(t, "2026.12.7")
	for _, name := range Pages {
		x, err := os.ReadFile(filepath.Join(a, name))
		if err != nil {
			t.Fatal(err)
		}
		y, err := os.ReadFile(filepath.Join(b, name))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(x, y) {
			t.Errorf("%s differs between two builds", name)
		}
	}
}
