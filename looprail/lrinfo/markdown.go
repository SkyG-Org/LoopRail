package lrinfo

import (
	"bytes"
	"html"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/anchor"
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

// Nav is one heading of a section, as HTML and Sections list them under it.
type Nav struct {
	ID    string
	Label string
}

// Block is one section of a page, from Sections. HTML is already rendered,
// and Sub lists the headings inside it.
type Block struct {
	ID    string
	Title string
	HTML  string
	Sub   []Nav
}

// Esc escapes s for HTML text or an attribute value.
func Esc(s string) string { return html.EscapeString(s) }

// File says where a Markdown file sits on the page, so a link to it becomes
// an anchor: Home when the link names no heading, Prefix before one it names.
type File struct {
	Home   string
	Prefix string
}

// MD renders Markdown for a page with goldmark: CommonMark and the GitHub
// tables, strikethrough, task lists and bare links. Headings get the ids Slug
// makes, links are kept only when they work on a shared page, and the raw HTML
// the guides use (anchors, slots and SVG pictures) is drawn. Any other raw HTML
// is dropped, or shown as text when it sits inside a line.
type MD struct {
	// Prefix goes before every heading id and in-page link, so two files on
	// one page cannot share an anchor.
	Prefix string
	// Demote moves every heading down that many levels, to h6 at most.
	Demote int
	// Files are the Markdown files this page holds, by their name or the
	// end of their path, as LRPS/README.md.
	Files map[string]File
	// Slots replace a line that is only <div data-slot="name"></div>, with
	// a blank line before and after it, as a block of raw HTML has.
	Slots map[string]string
	// Rewrite changes prose before it is rendered: running text and the
	// titles of sections and headings, never code. Nil leaves it as it is.
	Rewrite func(string) string
	// Pictures are SVG files by their file name. A line that is only an
	// <img> of an .svg file named here, between blank lines, becomes that
	// SVG, drawn in the page, with the image's alt text as its label.
	Pictures map[string]string
	// Breaks draws each line break inside a paragraph as one, a <br>.
	Breaks bool
	// NewTab opens every link in a new tab, with no opener and no referrer.
	NewTab bool
	// ShowHTML shows a block of raw HTML as the text it is, in a paragraph,
	// rather than dropping it. Slots and Pictures are then not drawn.
	ShowHTML bool
	// Relative keeps a relative link, such as ../guide/#steps, for a page
	// served beside the pages and files it links.
	Relative bool
	// Link, when set, says where a link goes in place of Files, Prefix and
	// Relative: dest is the href it draws, and ok false draws only the link's
	// text. entering is true on the link's opening call and false on its
	// closing one, so a Link that records links records each once. Link is
	// also called, entering, with the src of an <img> in a block of raw HTML
	// that draws no slot and no picture, so it can check that src; nothing is
	// drawn for it.
	Link func(href string, entering bool) (dest string, ok bool)
}

// a is the tag that opens a link to href.
func (m MD) a(href string) string {
	if m.NewTab {
		return "<a href=\"" + Esc(href) + "\" rel=\"noopener noreferrer\" target=\"_blank\">"
	}
	return "<a href=\"" + Esc(href) + "\">"
}

func (m MD) rewrite(s string) string {
	if m.Rewrite == nil {
		return s
	}
	return m.Rewrite(s)
}

// Inline renders one line of text as inline HTML, with no paragraph around
// it: no line of it starts a heading, a list or any other block.
func (m MD) Inline(s string) string {
	src := []byte(s)
	md := m.goldmark(true)
	doc := md.Parser().Parse(text.NewReader(src))
	var b bytes.Buffer
	for p := doc.FirstChild(); p != nil; p = p.NextSibling() {
		if p != doc.FirstChild() {
			b.WriteString("\n")
		}
		for c := p.FirstChild(); c != nil; c = c.NextSibling() {
			_ = md.Renderer().Render(&b, src, c)
		}
	}
	return b.String()
}

// Sections splits a file at its top-level "## " headings into one block
// each. The text before the first is returned rendered, as intro.
func (m MD) Sections(markdown string) (string, []Block) {
	src := []byte(markdown)
	md := m.goldmark(false)
	doc := md.Parser().Parse(text.NewReader(src))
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
	intro, _ := m.render(md, src, parts[0])
	var blocks []Block
	for i, title := range titles {
		body, sub := m.render(md, src, parts[i+1])
		blocks = append(blocks, Block{ID: m.Prefix + anchor.Slug(title), Title: m.rewrite(anchor.StripInlines(title)), HTML: body, Sub: sub})
	}
	return intro, blocks
}

// HTML renders markdown, and lists its headings one level under a section's.
func (m MD) HTML(markdown string) (string, []Nav) {
	src := []byte(markdown)
	md := m.goldmark(false)
	return m.render(md, src, md.Parser().Parse(text.NewReader(src)))
}

func (m MD) render(md goldmark.Markdown, src []byte, doc ast.Node) (string, []Nav) {
	var nav []Nav
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if h, ok := n.(*ast.Heading); ok && entering && h.Level+m.Demote == 3 {
			title := headingText(h, src)
			nav = append(nav, Nav{ID: m.Prefix + anchor.Slug(title), Label: m.rewrite(anchor.StripInlines(title))})
		}
		return ast.WalkContinue, nil
	})
	var b bytes.Buffer
	_ = md.Renderer().Render(&b, src, doc)
	return b.String(), nav
}

// goldmark is the parser and renderer for m. With inline, every block of
// the text is a paragraph.
func (m MD) goldmark(inline bool) goldmark.Markdown {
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

// headingText is a heading's Markdown, as written: its id is the Slug of it.
func headingText(h *ast.Heading, src []byte) string {
	return strings.TrimSpace(string(h.Lines().Value(src)))
}

// pageRenderer draws the nodes whose HTML the page needs its own way, ahead
// of goldmark's own renderer for the rest.
type pageRenderer struct{ m MD }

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
	level := strconv.Itoa(min(n.Level+r.m.Demote, 6))
	if entering {
		_, _ = w.WriteString("<h" + level + " id=\"" + Esc(r.m.Prefix+anchor.Slug(headingText(n, src))) + "\">")
	} else {
		_, _ = w.WriteString("</h" + level + ">\n")
	}
	return ast.WalkContinue, nil
}

// text is running text, which Rewrite changes. Code spans draw their own
// text, so it never reaches here.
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
	ghtml.DefaultWriter.Write(w, []byte(r.m.rewrite(string(value))))
	switch {
	case n.HardLineBreak():
		_, _ = w.WriteString("<br>\n")
	case n.SoftLineBreak() && r.m.Breaks:
		_, _ = w.WriteString("<br>\n")
	case n.SoftLineBreak():
		_ = w.WriteByte('\n')
	}
	return ast.WalkContinue, nil
}

// link keeps a link the page can follow, and draws only the text of one
// that would be dead, or that Link turns down.
func (r pageRenderer) link(w util.BufWriter, _ []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	dest := string(node.(*ast.Link).Destination)
	var href string
	var ok bool
	if r.m.Link != nil {
		href, ok = r.m.Link(dest, entering)
	} else {
		href = r.m.href(dest)
		ok = r.m.keep(href)
	}
	switch {
	case !ok:
	case entering:
		_, _ = w.WriteString(r.m.a(href))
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
	href, label := string(n.URL(src)), Esc(string(n.Label(src)))
	if n.AutoLinkType == ast.AutoLinkEmail && !strings.HasPrefix(strings.ToLower(href), "mailto:") {
		href = "mailto:" + href
	}
	if safeHref(href) {
		label = r.m.a(href) + label + "</a>"
	}
	_, _ = w.WriteString(label)
	return ast.WalkContinue, nil
}

// image draws only its alt text: a shared page has no file to show. The
// guides draw their pictures with <img> lines, which Pictures fills.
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
	_, _ = w.WriteString(CodeOpen(lang) + html.EscapeString(body) + CodeClose(lang) + "\n")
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
	if r.m.ShowHTML {
		text := make([]string, len(lines))
		for i, seg := range lines {
			text[i] = html.EscapeString(strings.TrimRight(string(seg.Value(src)), "\r\n"))
		}
		_, _ = w.WriteString("<p>" + strings.Join(text, "<br>\n") + "</p>\n")
		return ast.WalkSkipChildren, nil
	}
	for _, seg := range lines {
		line := string(seg.Value(src))
		if name := slot(line); name != "" {
			_, _ = w.WriteString(r.m.Slots[name] + "\n")
		} else if figure := r.m.picture(line); figure != "" {
			_, _ = w.WriteString(figure + "\n")
		} else if img := imgSrcRE.FindStringSubmatch(line); img != nil && r.m.Link != nil {
			_, _ = r.m.Link(img[1], true)
		}
	}
	return ast.WalkSkipChildren, nil
}

// imgSrcRE is the src of an <img> in a line of raw HTML.
var imgSrcRE = regexp.MustCompile(`<img\b[^>]*\bsrc="([^"]+)"`)

var anchorRE = regexp.MustCompile(`^<a id="([^"]+)">$`)

// rawHTML draws an <a id="x"></a> anchor, with Prefix before its id, and
// drops a comment. Any other tag in a line is shown as the text it is.
func (r pageRenderer) rawHTML(w util.BufWriter, src []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkSkipChildren, nil
	}
	raw := rawText(node.(*ast.RawHTML), src)
	switch {
	case strings.HasPrefix(raw, "<!--"):
	case anchorRE.MatchString(raw) && rawOf(node.NextSibling(), src) == "</a>":
		_, _ = w.WriteString("<a id=\"" + Esc(r.m.Prefix+anchorRE.FindStringSubmatch(raw)[1]) + "\"></a>")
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

var imgRE = regexp.MustCompile(`^<img src="([^"]+\.svg)" alt="([^"]*)"[^>]*>$`)

// picture is the SVG a line that is only an <img> of a known .svg file
// draws, as a figure the alt text captions, or "" for any other line. The
// caption is the picture's one label, so the SVG is hidden from a screen
// reader rather than named a second time.
func (m MD) picture(line string) string {
	found := imgRE.FindStringSubmatch(strings.TrimSpace(line))
	if found == nil {
		return ""
	}
	svg, ok := m.Pictures[path.Base(found[1])]
	if !ok {
		return ""
	}
	label := html.UnescapeString(found[2])
	svg = strings.Replace(svg, "<svg ", "<svg aria-hidden=\"true\" ", 1)
	return "<figure class=\"diagram\">" + strings.TrimSpace(svg) + "<figcaption>" + Esc(label) + "</figcaption></figure>"
}

var langNames = map[string]string{"toml": "TOML", "json": "JSON", "markdown": "Markdown", "ini": "INI", "sh": "Shell", "bash": "Shell", "shell": "Shell", "go": "Go"}

// CodeOpen starts a code block in lang, "" for plain text. A block in a
// language sits in a figure named for it, so a screen reader says what the
// block holds. CodeClose(lang) ends what CodeOpen(lang) starts.
func CodeOpen(lang string) string {
	if lang == "" {
		return "<pre><code>"
	}
	name := langNames[lang]
	if name == "" {
		name = lang
	}
	return "<figure class=\"code\" aria-label=\"" + Esc(name) + " code\"><pre><code class=\"language-" + Esc(lang) + "\">"
}

// CodeClose ends the code block CodeOpen(lang) starts.
func CodeClose(lang string) string {
	if lang == "" {
		return "</code></pre>"
	}
	return "</code></pre></figure>"
}

var slotRE = regexp.MustCompile(`^<div data-slot="([a-z -]+)"></div>$`)

// Slot is the line MD.HTML replaces with Slots[name].
func Slot(name string) string { return "<div data-slot=\"" + name + "\"></div>" }

func slot(line string) string {
	if m := slotRE.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
		return m[1]
	}
	return ""
}

// href turns a link to a heading of this file, or to a Markdown file the page
// holds, into the anchor it has on the page, so a shared copy of the page does
// not point at a file that is not there.
func (m MD) href(href string) string {
	path, frag, _ := strings.Cut(href, "#")
	if path == "" {
		return "#" + m.Prefix + frag
	}
	file, ok := m.file(path)
	if !ok {
		return href
	}
	if frag == "" || anchor.Slug(frag) == file.Home {
		return "#" + file.Home
	}
	return "#" + file.Prefix + frag
}

// file finds the Markdown file a link's path names: the key the path ends
// with, the longest when several do, so docs/LRPS/README.md is not the
// README.md at the top.
func (m MD) file(path string) (File, bool) {
	best, found := "", false
	for k := range m.Files {
		if (path == k || strings.HasSuffix(path, "/"+k)) && len(k) > len(best) {
			best, found = k, true
		}
	}
	return m.Files[best], found
}

// keep says whether the page keeps a link to href: one safeHref keeps, or,
// with Relative, a path with no scheme and no host.
func (m MD) keep(href string) bool {
	if safeHref(href) {
		return true
	}
	if !m.Relative || href == "" || strings.HasPrefix(href, "//") {
		return false
	}
	u, err := url.Parse(href)
	return err == nil && u.Scheme == "" && u.Host == ""
}

// safeHref keeps in-page anchors and absolute web links. A relative path is
// not kept: a shared page has no such file, so its link would be dead.
func safeHref(href string) bool {
	h := strings.ToLower(href)
	return strings.HasPrefix(h, "http://") || strings.HasPrefix(h, "https://") || strings.HasPrefix(h, "mailto:") || strings.HasPrefix(h, "#")
}

// Slug is the anchor id of a heading. There is one slug, in internal/anchor,
// which the spec generator writes its links with too.
func Slug(s string) string { return anchor.Slug(s) }
