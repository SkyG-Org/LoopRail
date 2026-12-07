package guide

import (
	"fmt"
	"html"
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

	"github.com/SkyG-Org/Looprail/looprail/internal/cli"
	"github.com/SkyG-Org/Looprail/looprail/internal/docgen/specdoc"
)

// checkoutRoot is the checkout's top folder, from the package.
var checkoutRoot = filepath.Join("..", "..", "..")

// linkRoots are the Markdown files and folders, relative to the checkout,
// whose relative links must lead to a file that exists, or to a page of
// pageDirs. The guides of site/mds/ are held to theirs by the build.
var linkRoots = []string{"docs", "README.md", ".agents/skills"}

// pageDirs are the folders, from the checkout, whose pages are built in
// memory and never written: a link into one leads to a section of the spec
// page, not to a file.
var pageDirs = []string{specdoc.DirFromRoot + "/", "docs/reference/"}

// generatedPages are the pages of pageDirs the spec page holds, by their
// path from the checkout: each page of the spec and each reference page.
func generatedPages(s sources) map[string]bool {
	pages := map[string]bool{}
	for _, p := range specdoc.List() {
		pages[path.Join(specdoc.DirFromRoot, p.Path)] = true
	}
	ref := []string{"cli/README.md", "mcp/README.md", "protocol/README.md", "telemetry.md"}
	for _, t := range s.tools {
		ref = append(ref, "mcp/"+t.Name+".md")
	}
	for _, m := range s.proto {
		ref = append(ref, messagePath(m))
	}
	for _, c := range s.cmds {
		ref = append(ref, commandPath(c.Name))
	}
	for _, p := range ref {
		pages["docs/reference/"+p] = true
	}
	return pages
}

// htmlLink is a src or href attribute of raw HTML, such as an <img>.
var htmlLink = regexp.MustCompile(`\b(?:src|href)="([^"]*)"`)

var plainMarkdown = goldmark.New(goldmark.WithExtensions(extension.Table, extension.Strikethrough))

// linksOf are the link and image targets of a Markdown file, those of its
// raw HTML among them, never those in code.
func linksOf(src []byte) []string {
	var links []string
	raw := func(s string) {
		for _, m := range htmlLink.FindAllStringSubmatch(s, -1) {
			links = append(links, m[1])
		}
	}
	doc := plainMarkdown.Parser().Parse(gmtext.NewReader(src))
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
			raw(string(n.Segments.Value(src)))
		case *ast.HTMLBlock:
			raw(string(n.Lines().Value(src)))
		}
		return ast.WalkContinue, nil
	})
	return links
}

// deadLinks lists each relative link, of each Markdown file under the roots
// in dir, that leads to no file: a link into one of pageDirs leads to one of
// pages, by their path from the checkout, and any other link to a file on
// disk. It needs no .git.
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
// spec page holds, and one that leads to a page that is gone is found.
func TestRelativeLinksLeadToFiles(t *testing.T) {
	t.Parallel()
	pages := generatedPages(checkoutSources(t))
	dead, err := deadLinks(checkoutRoot, linkRoots, pages)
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
	write("docs/contributing/notes.md", "# Notes\n")
	write("docs/reference/cli/gone.md", "# A stray file of a page folder\n")
	write("docs/contributing/operator.md", "See [runs ask](../reference/cli/ask.md#flags), [it](../reference/cli/runs-ask.md),\n"+
		"[steps](../LRPS/steps.md), [no page](../LRPS/nope.md), [a stray](../reference/cli/gone.md), [notes](notes.md),\n"+
		"[a section](#top), [the web](https://example.com/a.md) and `[code](gone.md)`.\n\n"+
		"<img src=\"../../assets/gone.svg\">\n\n```\n[block](gone.md)\n```\n")
	for _, p := range []string{"docs/reference/cli/runs-ask.md", "docs/LRPS/steps.md"} {
		if !pages[p] {
			t.Fatalf("the spec page holds no page %s", p)
		}
	}
	dead, err = deadLinks(dir, []string{"docs"}, pages)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"docs/contributing/operator.md: ../../assets/gone.svg",
		"docs/contributing/operator.md: ../LRPS/nope.md",
		"docs/contributing/operator.md: ../reference/cli/ask.md#flags",
		"docs/contributing/operator.md: ../reference/cli/gone.md",
	}
	if !slices.Equal(dead, want) {
		t.Errorf("dead links %q, want %q", dead, want)
	}
}

var (
	glossaryAnchorRE = regexp.MustCompile(`<a id="([^"]+)"></a>`)
	glossaryLinkRE   = regexp.MustCompile(`glossary\.md#([A-Za-z0-9_-]+)`)
)

// Every term of the glossary is linked from a guide other than the
// glossary, a page of docs/ or README.md, and every link of those pages into
// the glossary names a term it has.
func TestEveryGlossaryTermIsLinked(t *testing.T) {
	t.Parallel()
	s := checkoutSources(t)
	anchors := map[string]bool{}
	for _, m := range glossaryAnchorRE.FindAllStringSubmatch(s.guides["glossary.md"], -1) {
		anchors[m[1]] = true
	}
	if len(anchors) == 0 {
		t.Fatal("site/mds/glossary.md holds no anchor")
	}
	texts := map[string]string{}
	for name, text := range s.guides {
		if name != "glossary.md" {
			texts[guidesDir+name] = text
		}
	}
	docs, err := filepath.Glob(filepath.Join(checkoutRoot, "docs", "*.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range append(docs, filepath.Join(checkoutRoot, "README.md")) {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		texts[p] = string(b)
	}
	linked := map[string]bool{}
	for page, text := range texts {
		for _, m := range glossaryLinkRE.FindAllStringSubmatch(text, -1) {
			linked[m[1]] = true
			if !anchors[m[1]] {
				t.Errorf("%s links glossary.md#%s, which the glossary does not have", page, m[1])
			}
		}
	}
	for id := range anchors {
		if !linked[id] {
			t.Errorf("no page links the glossary's term %s as glossary.md#%s", id, id)
		}
	}
}

// A made-up flag and exit code of one command change that command's section
// and no other.
func TestANewFlagOrExitCodeChangesOnlyItsCommandsSection(t *testing.T) {
	t.Parallel()
	s := checkoutSources(t)
	mdOf := func(source, dir, prefix string, demote int) md {
		return md{source: source, dir: dir, prefix: prefix, demote: demote, files: files(s)}
	}
	before, err := commandBlocks(s.cmds, mdOf)
	if err != nil {
		t.Fatal(err)
	}
	what := "a made-up text"
	changed := slices.Clone(s.cmds)
	i := slices.IndexFunc(changed, func(c cli.CommandDoc) bool { return c.Name == "runs resume" })
	c := changed[i]
	c.Flags = append(slices.Clone(c.Flags), cli.FlagDoc{Name: "--made-up", Value: "string", ValueCount: 1, ValueNames: []string{"value"}, Description: what})
	c.ExitCodes = append(slices.Clone(c.ExitCodes), cli.ExitDoc{Code: 3, Meaning: what})
	changed[i] = c
	after, err := commandBlocks(changed, mdOf)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(before) {
		t.Fatalf("%d sections after, %d before", len(after), len(before))
	}
	for j := range before {
		same := before[j].html == after[j].html
		if mine := before[j].id == commandID("runs resume"); mine == same {
			t.Errorf("the section #%s changed: %v, want %v", before[j].id, !same, mine)
		}
	}
	section := after[slices.IndexFunc(after, func(b block) bool { return b.id == commandID("runs resume") })].html
	for _, w := range []string{"<code>--made-up</code>", "<td>3</td>"} {
		if !strings.Contains(section, w) {
			t.Errorf("the section of runs resume does not hold %q", w)
		}
	}
}

// The Examples section shows each file of docs/examples/ examples.md names
// as it is now, and examples.md holds no copy of one.
func TestTheExamplesShowTheCurrentFiles(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile(filepath.Join(checkoutRoot, "site", "mds", "examples.md"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "BEGIN generated") {
		t.Error("site/mds/examples.md holds a generated block")
	}
	named := fileRE.FindAllStringSubmatch(string(raw), -1)
	if len(named) == 0 {
		t.Fatal("site/mds/examples.md shows no file")
	}
	body, err := page(checkoutSources(t))
	if err != nil {
		t.Fatal(err)
	}
	_, section, _ := strings.Cut(body, `<section id="examples"`)
	section, _, _ = strings.Cut(section, "</section>")
	for _, m := range named {
		b, err := os.ReadFile(filepath.Join(checkoutRoot, "site", "mds", filepath.FromSlash(m[1])))
		if err != nil {
			t.Fatal(err)
		}
		if want := html.EscapeString(strings.TrimRight(string(b), "\n")); !strings.Contains(section, want) {
			t.Errorf("the Examples section does not show %s as it is", m[1])
		}
	}
}

// showFiles fills each data-file line with its file as a fenced block, a
// fence longer than the file's own, and fails on a file that is not there
// or is outside docs/examples/.
func TestShowFilesFillsEachLine(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	dir := filepath.Join(root, "docs", "examples", "ex")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.toml"), []byte("a = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "b.md"), []byte("```sh\nls\n```\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	doc := "Intro\n\n<div data-file=\"../../docs/examples/ex/a.toml\"></div>\n\n<div data-file=\"../../docs/examples/ex/b.md\"></div>\n\nEnd\n"
	got, err := showFiles(root, "site/mds/doc.md", doc)
	if err != nil {
		t.Fatal(err)
	}
	want := "Intro\n\n```toml\na = 1\n```\n\n````markdown\n```sh\nls\n```\n````\n\nEnd\n"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	for line, err := range map[string]string{
		`<div data-file="../../docs/examples/ex/gone.toml"></div>`: "site/mds/doc.md: ../../docs/examples/ex/gone.toml",
		`<div data-file="../../README.md"></div>`:                  "shows a file outside docs/examples/",
	} {
		if _, got := showFiles(root, "site/mds/doc.md", line+"\n"); got == nil || !strings.Contains(got.Error(), err) {
			t.Errorf("%s: got %v, want an error with %q", line, got, err)
		}
	}
}

// An example that does not load fails the build, naming it.
func TestAnExampleThatDoesNotLoadFails(t *testing.T) {
	t.Parallel()
	if err := loadExamples(checkoutRoot); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	dir := filepath.Join(root, "docs", "examples", "bad")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bad.toml"), []byte("not toml ="), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := loadExamples(root); err == nil || !strings.Contains(err.Error(), "docs/examples/bad/bad.toml") {
		t.Errorf("got %v, want an error naming docs/examples/bad/bad.toml", err)
	}
}
