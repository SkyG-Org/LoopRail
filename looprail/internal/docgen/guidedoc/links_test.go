package guidedoc

import (
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	gmtext "github.com/yuin/goldmark/text"

	"github.com/SkyG-Org/Looprail/looprail/internal/docgen/specdoc"
)

// linkRoots are the Markdown files and folders, relative to the repository,
// whose relative links must lead to a file that exists, or to a page of
// pageDirs.
var linkRoots = []string{"docs", "README.md", ".agents/skills"}

// htmlLink is a src or href attribute of raw HTML, such as an <img>.
var htmlLink = regexp.MustCompile(`\b(?:src|href)="([^"]*)"`)

var markdown = goldmark.New(goldmark.WithExtensions(extension.Table, extension.Strikethrough))

// linksOf are the link and image targets of a Markdown file, those of its
// raw HTML among them, never those in code.
func linksOf(src []byte) []string {
	var links []string
	html := func(s string) {
		for _, m := range htmlLink.FindAllStringSubmatch(s, -1) {
			links = append(links, m[1])
		}
	}
	doc := markdown.Parser().Parse(gmtext.NewReader(src))
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := n.(type) {
		case *ast.Link:
			links = append(links, string(n.Destination))
		case *ast.Image:
			links = append(links, string(n.Destination))
		case *ast.RawHTML:
			for i := range n.Segments.Len() {
				seg := n.Segments.At(i)
				html(string(seg.Value(src)))
			}
		case *ast.HTMLBlock:
			for i := range n.Lines().Len() {
				seg := n.Lines().At(i)
				html(string(seg.Value(src)))
			}
		}
		return ast.WalkContinue, nil
	})
	return links
}

// pageDirs are the folders, from the repository root, whose pages are built
// in memory and never written: a link into one leads to a page the
// generator has, not to a file.
var pageDirs = []string{specdoc.DirFromRoot + "/", strings.TrimPrefix(ReferenceDir, "../") + "/"}

// generatedPages are the pages of pageDirs the generator has, by their path
// from the repository root: each page of the spec and each reference page.
func generatedPages(t *testing.T) map[string]bool {
	t.Helper()
	pages := map[string]bool{}
	for _, p := range specdoc.List() {
		pages[path.Join(specdoc.DirFromRoot, p.Path)] = true
	}
	for p := range commandReference(t, helpCommands(t)) {
		pages[strings.TrimPrefix(filepath.ToSlash(p), "../")] = true
	}
	return pages
}

// deadLinks lists each relative link, of each Markdown file under the
// roots in dir, that leads to no file: a link into one of pageDirs leads to
// one of pages, the generator's pages by their path from the repository
// root, and any other link to a file on disk. It needs no .git.
func deadLinks(dir string, roots []string, pages map[string]bool) ([]string, error) {
	var dead []string
	check := func(file string) error {
		src, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		for _, link := range linksOf(src) {
			target, _, _ := strings.Cut(link, "#")
			target, _, _ = strings.Cut(target, "?")
			if target == "" || strings.HasPrefix(target, "/") || strings.Contains(target, ":") {
				continue
			}
			if t, err := url.PathUnescape(target); err == nil {
				target = t
			}
			to := filepath.Join(filepath.Dir(file), target)
			fromRoot, err := filepath.Rel(dir, to)
			if err != nil {
				return err
			}
			fromRoot = filepath.ToSlash(fromRoot)
			found := false
			if slices.ContainsFunc(pageDirs, func(d string) bool { return strings.HasPrefix(fromRoot, d) }) {
				found = pages[fromRoot]
			} else {
				_, err := os.Stat(to)
				found = err == nil
			}
			if !found {
				rel, _ := filepath.Rel(dir, file)
				dead = append(dead, fmt.Sprintf("%s: %s", filepath.ToSlash(rel), link))
			}
		}
		return nil
	}
	for _, root := range roots {
		err := filepath.WalkDir(filepath.Join(dir, root), func(path string, e fs.DirEntry, err error) error {
			if err != nil || e.IsDir() || filepath.Ext(path) != ".md" {
				return err
			}
			return check(path)
		})
		if err != nil {
			return nil, err
		}
	}
	slices.Sort(dead)
	return dead, nil
}

// Every relative link of the docs, the README and the skills leads to a
// file that exists, or into the spec and reference folders to a page the
// generator has, and one that leads to a page that is gone is found.
func TestRelativeLinksLeadToFiles(t *testing.T) {
	pages := generatedPages(t)
	dead, err := deadLinks("../../../..", linkRoots, pages)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range dead {
		t.Errorf("%s leads to no file", d)
	}

	dir := t.TempDir()
	write := func(path, body string) {
		t.Helper()
		path = filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("docs/guide/notes.md", "# Notes\n")
	write("docs/reference/cli/gone.md", "# A stray file of a page folder\n")
	write("docs/guide/operator.md", "See [runs ask](../reference/cli/ask.md#flags), [it](../reference/cli/runs-ask.md),\n"+
		"[steps](../LRPS/steps.md), [no page](../LRPS/nope.md), [a stray](../reference/cli/gone.md), [notes](notes.md),\n"+
		"[a section](#top), [the web](https://example.com/a.md) and `[code](gone.md)`.\n\n"+
		"<img src=\"../../assets/gone.svg\">\n\n```\n[block](gone.md)\n```\n")
	for _, p := range []string{"docs/reference/cli/runs-ask.md", "docs/LRPS/steps.md"} {
		if !pages[p] {
			t.Fatalf("the generator has no page %s", p)
		}
	}
	dead, err = deadLinks(dir, []string{"docs/guide"}, pages)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"docs/guide/operator.md: ../../assets/gone.svg",
		"docs/guide/operator.md: ../LRPS/nope.md",
		"docs/guide/operator.md: ../reference/cli/ask.md#flags",
		"docs/guide/operator.md: ../reference/cli/gone.md",
	}
	if !slices.Equal(dead, want) {
		t.Errorf("dead links %q, want %q", dead, want)
	}
}
