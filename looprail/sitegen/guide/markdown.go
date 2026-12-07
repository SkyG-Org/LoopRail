package guide

import (
	"bytes"
	"fmt"
	"html"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/lrinfo"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	ghtml "github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// file says where a Markdown file sits, so a link to it becomes an anchor:
// home when the link names no heading, prefix before one it names. A file
// with a page is on another page of the site, which page names relative to
// this one, as ../docs/: a link to it goes to that page, with no anchor, as
// the anchors of the docs page are not settled yet.
type file struct {
	home, prefix, page string
}

// links records what the Markdown of the page links to, so the build fails
// on a link that goes nowhere: each link to a Markdown file the page does
// not hold, and each in-page anchor, which check holds against the page's
// ids once it is whole.
type links struct {
	dead   []string
	inPage []inPage
}

type inPage struct{ source, link, anchor string }

// check fails, naming the file and the link, on each link to a Markdown file
// the page does not hold and on each in-page link whose anchor is not among
// ids.
func (l *links) check(ids map[string]bool) error {
	problems := l.dead
	for _, r := range l.inPage {
		if !ids[r.anchor] {
			problems = append(problems, fmt.Sprintf("%s: %s: the page has no anchor #%s", r.source, r.link, r.anchor))
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("dead links:\n%s", strings.Join(problems, "\n"))
	}
	return nil
}

// md renders Markdown for the page with goldmark: CommonMark and the GitHub
// tables, strikethrough, task lists and bare links. Headings get the ids slug
// makes, a link to another Markdown file of the page becomes its anchor, and
// the raw HTML the guides use (anchors, slots and SVG pictures) is drawn.
// Any other raw HTML is dropped, or shown as text when it sits inside a line.
// It is lrinfo.MD, made to record each link that goes nowhere.
type md struct {
	// source names the Markdown in an error, as site/mds/running.md.
	source string
	// dir is the folder of the checkout the Markdown is written from, as
	// site/mds, which its relative links start at.
	dir string
	// prefix goes before every heading id and in-page link, so two files on
	// one page cannot share an anchor.
	prefix string
	// demote moves every heading down that many levels, to h6 at most.
	demote int
	// files are the Markdown files a link may name, by their name or the end
	// of their path, as LRPS/README.md.
	files map[string]file
	// slots replace a line that is only <div data-slot="name"></div>, with a
	// blank line before and after it, as a block of raw HTML has.
	slots map[string]string
	// pictures are SVG files by their file name. A line that is only an
	// <img> of an .svg file named here, between blank lines, becomes that
	// SVG, drawn in the page, with the image's alt text as its label.
	pictures map[string]string
	// links records the links; nil records none.
	links *links
	// root is the checkout's top folder, or "". With one, a relative link
	// or picture that is no page of files and leads to no file under it is
	// recorded as dead.
	root string
}

// inline renders one line of text as inline HTML, with no paragraph around
// it: no line of it starts a heading, a list or any other block.
func (m md) inline(s string) string {
	src := []byte(s)
	g := m.goldmark(true)
	doc := g.Parser().Parse(text.NewReader(src))
	var b bytes.Buffer
	for p := doc.FirstChild(); p != nil; p = p.NextSibling() {
		if p != doc.FirstChild() {
			b.WriteString("\n")
		}
		for c := p.FirstChild(); c != nil; c = c.NextSibling() {
			_ = g.Renderer().Render(&b, src, c)
		}
	}
	return b.String()
}

// sections splits a file at its top-level "## " headings into one block
// each. The text before the first is returned rendered, as intro.
func (m md) sections(markdown string) (string, []block) {
	src := []byte(markdown)
	g := m.goldmark(false)
	doc := g.Parser().Parse(text.NewReader(src))
	parts := []ast.Node{ast.NewDocument()}
	var titles []string
	for n := doc.FirstChild(); n != nil; {
		next := n.NextSibling()
		if h, ok := n.(*ast.Heading); ok && h.Level == 2 {
			titles = append(titles, headingText(h, src))
			parts = append(parts, ast.NewDocument())
		} else {
			last := parts[len(parts)-1]
			last.AppendChild(last, n)
		}
		n = next
	}
	intro, _ := m.render(g, src, parts[0])
	var blocks []block
	for i, title := range titles {
		body, sub := m.render(g, src, parts[i+1])
		blocks = append(blocks, block{id: m.prefix + slug(title), title: stripInlines(title), html: body, sub: sub})
	}
	return intro, blocks
}

// html renders markdown, and lists its headings one level under a section's.
func (m md) html(markdown string) (string, []nav) {
	src := []byte(markdown)
	g := m.goldmark(false)
	return m.render(g, src, g.Parser().Parse(text.NewReader(src)))
}

func (m md) render(g goldmark.Markdown, src []byte, doc ast.Node) (string, []nav) {
	var sub []nav
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if h, ok := n.(*ast.Heading); ok && entering && h.Level+m.demote == 3 {
			title := headingText(h, src)
			sub = append(sub, nav{id: m.prefix + slug(title), label: stripInlines(title)})
		}
		return ast.WalkContinue, nil
	})
	var b bytes.Buffer
	_ = g.Renderer().Render(&b, src, doc)
	return b.String(), sub
}

// goldmark is the parser and renderer for m. With inline, every block of the
// text is a paragraph.
func (m md) goldmark(inline bool) goldmark.Markdown {
	exts := []goldmark.Extender{extension.Strikethrough, extension.Linkify}
	opts := []goldmark.Option{goldmark.WithRendererOptions(renderer.WithNodeRenderers(util.Prioritized(pageRenderer{m}, 100)))}
	if inline {
		opts = append(opts, goldmark.WithParser(parser.NewParser(
			parser.WithBlockParsers(util.Prioritized(parser.NewParagraphParser(), 1000)),
			parser.WithInlineParsers(parser.DefaultInlineParsers()...),
			parser.WithParagraphTransformers(parser.DefaultParagraphTransformers()...),
		)))
	} else {
		exts = append(exts, extension.Table, extension.TaskList)
	}
	return goldmark.New(append(opts, goldmark.WithExtensions(exts...))...)
}

// headingText is a heading's Markdown, as written: its id is the slug of it.
func headingText(h *ast.Heading, src []byte) string {
	return strings.TrimSpace(string(h.Lines().Value(src)))
}

// pageRenderer draws the nodes whose HTML the page needs its own way, ahead
// of goldmark's own renderer for the rest.
type pageRenderer struct{ m md }

func (r pageRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(ast.KindHeading, r.heading)
	reg.Register(ast.KindText, r.text)
	reg.Register(ast.KindLink, r.link)
	reg.Register(ast.KindAutoLink, r.autoLink)
	reg.Register(ast.KindImage, r.image)
	reg.Register(ast.KindFencedCodeBlock, r.code)
	reg.Register(ast.KindCodeBlock, r.code)
	reg.Register(ast.KindHTMLBlock, r.htmlBlock)
	reg.Register(ast.KindRawHTML, r.rawHTML)
	reg.Register(east.KindTable, r.table)
}

func (r pageRenderer) heading(w util.BufWriter, src []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	n := node.(*ast.Heading)
	level := strconv.Itoa(min(n.Level+r.m.demote, 6))
	if entering {
		_, _ = w.WriteString("<h" + level + " id=\"" + esc(r.m.prefix+slug(headingText(n, src))) + "\">")
	} else {
		_, _ = w.WriteString("</h" + level + ">\n")
	}
	return ast.WalkContinue, nil
}

func (r pageRenderer) text(w util.BufWriter, src []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	n := node.(*ast.Text)
	value := n.Segment.Value(src)
	if n.IsRaw() {
		ghtml.DefaultWriter.RawWrite(w, value)
		return ast.WalkContinue, nil
	}
	ghtml.DefaultWriter.Write(w, value)
	switch {
	case n.HardLineBreak():
		_, _ = w.WriteString("<br>\n")
	case n.SoftLineBreak():
		_ = w.WriteByte('\n')
	}
	return ast.WalkContinue, nil
}

// link keeps a link the page can follow, and draws only the text of one to
// a file that is not Markdown, which the site does not serve.
func (r pageRenderer) link(w util.BufWriter, _ []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	dest := string(node.(*ast.Link).Destination)
	href, ok := r.m.href(dest, entering)
	switch {
	case !ok:
	case entering:
		_, _ = w.WriteString("<a href=\"" + esc(href) + "\">")
	default:
		_, _ = w.WriteString("</a>")
	}
	return ast.WalkContinue, nil
}

func (r pageRenderer) autoLink(w util.BufWriter, src []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	n := node.(*ast.AutoLink)
	href, label := string(n.URL(src)), esc(string(n.Label(src)))
	if n.AutoLinkType == ast.AutoLinkEmail && !strings.HasPrefix(strings.ToLower(href), "mailto:") {
		href = "mailto:" + href
	}
	if outside(href) {
		label = "<a href=\"" + esc(href) + "\">" + label + "</a>"
	}
	_, _ = w.WriteString(label)
	return ast.WalkContinue, nil
}

// image draws only its alt text: the page shows no file. The guides draw
// their pictures with <img> lines, which pictures fills.
func (r pageRenderer) image(util.BufWriter, []byte, ast.Node, bool) (ast.WalkStatus, error) {
	return ast.WalkContinue, nil
}

func (r pageRenderer) code(w util.BufWriter, src []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	lang := ""
	if f, ok := node.(*ast.FencedCodeBlock); ok {
		lang = string(f.Language(src))
	}
	body := strings.TrimSuffix(string(node.Lines().Value(src)), "\n")
	_, _ = w.WriteString(codeOpen(lang) + html.EscapeString(body) + codeClose(lang) + "\n")
	return ast.WalkSkipChildren, nil
}

// htmlBlock draws the slots and pictures of a block of raw HTML, and drops
// the rest of it.
func (r pageRenderer) htmlBlock(w util.BufWriter, src []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkSkipChildren, nil
	}
	n := node.(*ast.HTMLBlock)
	lines := n.Lines().Sliced(0, n.Lines().Len())
	if n.HasClosure() {
		lines = append(lines, n.ClosureLine)
	}
	for _, seg := range lines {
		line := string(seg.Value(src))
		if name := slotName(line); name != "" {
			_, _ = w.WriteString(r.m.slots[name] + "\n")
		} else if figure := r.m.picture(line); figure != "" {
			_, _ = w.WriteString(figure + "\n")
		} else if src := htmlSrc.FindStringSubmatch(line); src != nil && !outside(src[1]) && !r.m.exists(src[1]) && r.m.links != nil {
			r.m.links.dead = append(r.m.links.dead, fmt.Sprintf("%s: %s: leads to no file", r.m.source, src[1]))
		}
	}
	return ast.WalkSkipChildren, nil
}

var anchorRE = regexp.MustCompile(`^<a id="([^"]+)">$`)

// rawHTML draws an <a id="x"></a> anchor, with prefix before its id, and
// drops a comment. Any other tag in a line is shown as the text it is.
func (r pageRenderer) rawHTML(w util.BufWriter, src []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkSkipChildren, nil
	}
	raw := rawText(node.(*ast.RawHTML), src)
	switch {
	case strings.HasPrefix(raw, "<!--"):
	case anchorRE.MatchString(raw) && rawOf(node.NextSibling(), src) == "</a>":
		_, _ = w.WriteString("<a id=\"" + esc(r.m.prefix+anchorRE.FindStringSubmatch(raw)[1]) + "\"></a>")
	case raw == "</a>" && node.PreviousSibling() != nil && anchorRE.MatchString(rawOf(node.PreviousSibling(), src)):
	default:
		_, _ = w.WriteString(html.EscapeString(raw))
	}
	return ast.WalkSkipChildren, nil
}

func rawText(n *ast.RawHTML, src []byte) string { return string(n.Segments.Value(src)) }

// rawOf is the raw HTML of a node, or "" for a node of any other kind.
func rawOf(n ast.Node, src []byte) string {
	if raw, ok := n.(*ast.RawHTML); ok {
		return rawText(raw, src)
	}
	return ""
}

// table wraps a table so a wide one scrolls on its own.
func (r pageRenderer) table(w util.BufWriter, _ []byte, _ ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		_, _ = w.WriteString("<div class=\"tablewrap\"><table>\n")
	} else {
		_, _ = w.WriteString("</table></div>\n")
	}
	return ast.WalkContinue, nil
}

// htmlSrc is the src of an <img> in a line of raw HTML.
var htmlSrc = regexp.MustCompile(`<img\b[^>]*\bsrc="([^"]+)"`)

var imgRE = regexp.MustCompile(`^<img src="([^"]+\.svg)" alt="([^"]*)"[^>]*>$`)

// picture is the SVG a line that is only an <img> of a known .svg file
// draws, as a figure the alt text captions, or "" for any other line. The
// caption is the picture's one label, so the SVG is hidden from a screen
// reader rather than named a second time.
func (m md) picture(line string) string {
	found := imgRE.FindStringSubmatch(strings.TrimSpace(line))
	if found == nil {
		return ""
	}
	svg, ok := m.pictures[path.Base(found[1])]
	if !ok {
		return ""
	}
	label := html.UnescapeString(found[2])
	svg = strings.Replace(svg, "<svg ", "<svg aria-hidden=\"true\" ", 1)
	return "<figure class=\"diagram\">" + strings.TrimSpace(svg) + "<figcaption>" + esc(label) + "</figcaption></figure>"
}

var langNames = map[string]string{"toml": "TOML", "json": "JSON", "markdown": "Markdown", "ini": "INI", "sh": "Shell", "bash": "Shell", "shell": "Shell", "go": "Go"}

// codeOpen starts a code block in lang, "" for plain text. A block in a
// language sits in a figure named for it, so a screen reader says what the
// block holds, and the build colours it. codeClose(lang) ends it.
func codeOpen(lang string) string {
	if lang == "" {
		return "<pre><code>"
	}
	name := langNames[lang]
	if name == "" {
		name = lang
	}
	return "<figure class=\"code\" aria-label=\"" + esc(name) + " code\"><pre><code class=\"language-" + esc(lang) + "\">"
}

// codeClose ends the code block codeOpen(lang) starts.
func codeClose(lang string) string {
	if lang == "" {
		return "</code></pre>"
	}
	return "</code></pre></figure>"
}

var slotRE = regexp.MustCompile(`^<div data-slot="([a-z -]+)"></div>$`)

// slotLine is the line md replaces with slots[name].
func slotLine(name string) string { return "<div data-slot=\"" + name + "\"></div>" }

func slotName(line string) string {
	if m := slotRE.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
		return m[1]
	}
	return ""
}

// sourceDirs are the folders of the checkout whose Markdown the page holds.
// A link into one of them that names no file of the page is dead.
var sourceDirs = []string{"site/mds/", "docs/LRPS/", "docs/reference/"}

// sitePages are the other pages of the site a guide may link by the path the
// spec page reaches them at, as ../docs/#harness for a recipe. Such a link
// stays as written, and the site's build holds its anchor against that page.
var sitePages = []string{"../docs/"}

// href is where a link goes on the page, and false when the page draws only
// its text. A link to a heading of this file, or to a Markdown file of
// files, becomes the anchor it has. One to a Markdown file of sourceDirs not
// in files is recorded as dead. One to any other file, as a contributor's
// doc, is drawn as text, as the site does not serve it. record is false on
// the link's closing call, so each link is recorded once.
func (m md) href(href string, record bool) (string, bool) {
	if outside(href) {
		return href, true
	}
	p, frag, _ := strings.Cut(href, "#")
	if slices.Contains(sitePages, p) {
		return href, true
	}
	if p == "" {
		anchor := m.prefix + frag
		if record && m.links != nil {
			m.links.inPage = append(m.links.inPage, inPage{m.source, href, anchor})
		}
		return "#" + anchor, true
	}
	f, ok := m.file(p)
	if !ok {
		switch {
		case !record || m.links == nil:
		case path.Ext(p) == ".md" && m.inSources(p):
			m.links.dead = append(m.links.dead, fmt.Sprintf("%s: %s: the page holds no such Markdown file", m.source, href))
		case !m.exists(p):
			m.links.dead = append(m.links.dead, fmt.Sprintf("%s: %s: leads to no file", m.source, href))
		}
		return "", false
	}
	if f.page != "" {
		return f.page, true
	}
	anchor := f.home
	if frag != "" && slug(frag) != f.home {
		anchor = f.prefix + frag
	}
	if record && m.links != nil {
		m.links.inPage = append(m.links.inPage, inPage{m.source, href, anchor})
	}
	return "#" + anchor, true
}

// inSources says whether a link's path, from dir, is in one of sourceDirs.
func (m md) inSources(p string) bool {
	to := path.Join(m.dir, p)
	for _, d := range sourceDirs {
		if strings.HasPrefix(to, d) {
			return true
		}
	}
	return false
}

// exists says whether a link's path, from dir, leads to a file or folder
// under root, and is true with no root. A path out of the checkout leads to
// none.
func (m md) exists(p string) bool {
	if m.root == "" {
		return true
	}
	to := path.Join(m.dir, p)
	if !filepath.IsLocal(filepath.FromSlash(to)) {
		return false
	}
	_, err := os.Stat(filepath.Join(m.root, filepath.FromSlash(to)))
	return err == nil
}

// file finds the Markdown file a link's path names: the key the path ends
// with, the longest when several do, so docs/LRPS/README.md is not the
// README.md at the top.
func (m md) file(p string) (file, bool) {
	best, found := "", false
	for k := range m.files {
		if (p == k || strings.HasSuffix(p, "/"+k)) && len(k) > len(best) {
			best, found = k, true
		}
	}
	return m.files[best], found
}

// outside is a link out of the site, which the page keeps as it is.
func outside(href string) bool {
	h := strings.ToLower(href)
	return strings.HasPrefix(h, "http://") || strings.HasPrefix(h, "https://") || strings.HasPrefix(h, "mailto:")
}

var linkRE = regexp.MustCompile(`\[([^]]+)\]\(([^)\s]+)\)`)

// stripInlines leaves the text of a heading's Markdown: no code marks, bold
// marks or links.
func stripInlines(s string) string {
	s = strings.ReplaceAll(s, "`", "")
	s = strings.ReplaceAll(s, "**", "")
	return linkRE.ReplaceAllString(s, "$1")
}

// slug is the anchor id of a heading, lrinfo.Slug, with which the spec makes
// its own links.
func slug(s string) string { return lrinfo.Slug(s) }

func esc(s string) string { return html.EscapeString(s) }
