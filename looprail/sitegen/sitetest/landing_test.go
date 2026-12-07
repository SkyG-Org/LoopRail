package sitetest

import (
	"errors"
	"html"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	nethtml "golang.org/x/net/html"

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
