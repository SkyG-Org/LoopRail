package lrinfo

import (
	"bytes"
	"cmp"
	_ "embed"
	"encoding/base64"
	"html"
	"image"
	"image/color"
	"image/jpeg"
	"path"
	"regexp"
	"strings"
)

//go:embed page.css
var pageCSS string

//go:embed page.js
var pageJS string

// Nav is one entry of a page's contents. An entry with no ID is a group, which
// the reader can fold, and one with only Part is the heading of the groups
// after it.
type Nav struct {
	ID    string
	Label string
	Sub   []Nav
	// Part starts a part of the contents, such as the user guide, above the
	// groups that follow it.
	Part string
	// Closed folds a group until the reader opens it, or reads one of its
	// sections.
	Closed bool
}

// Block is one section of a page. HTML is already rendered. Sub lists the
// headings inside it, shown in the contents while the reader is in the section.
type Block struct {
	ID    string
	Title string
	HTML  string
	Sub   []Nav
}

// Link is a link out of the page.
type Link struct {
	Label string
	Href  string
}

// Doc is one self-contained HTML page: the styles, the sections and the script
// that searches them and marks the reader's place in the contents.
type Doc struct {
	Title string
	Brand string
	Lead  string
	// Icon is the product's mark as a data URI, such as one from Icon.
	Icon string
	// Favicon is the browser tab's icon as a URL. With none, Icon is.
	Favicon string
	// Picture is the same picture, larger, from Picture. With it the page opens
	// on a banner that shows it.
	Picture string
	// Starts are the banner's links to the sections most readers want first.
	Starts []Link
	// Other is the sibling guide, linked from the top bar.
	Other Link
	// Bar are links of the top bar to sections of the page, such as its
	// quickstart and glossary.
	Bar []Link
	// SearchPrefix is left off the start of a title when the search matches
	// it, for titles that all start the same way.
	SearchPrefix string
	// Nav groups the blocks. A block's own Sub is added under its entry.
	Nav    []Nav
	Blocks []Block
}

// Page renders the document.
func Page(d Doc) string {
	subs := map[string][]Nav{}
	for _, block := range d.Blocks {
		subs[block.ID] = block.Sub
	}
	var b strings.Builder
	b.WriteString("<!DOCTYPE html>\n<html lang=\"en\">\n<head>\n<meta charset=\"utf-8\">\n<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n")
	b.WriteString("<title>" + Esc(d.Title) + "</title>\n")
	mark, face := "<span class=\"mark\"></span>", ""
	if favicon := cmp.Or(d.Favicon, d.Icon); favicon != "" {
		b.WriteString("<link rel=\"icon\" href=\"" + favicon + "\">\n")
	}
	if d.Icon != "" {
		mark = "<img class=\"mark\" src=\"" + d.Icon + "\" alt=\"\">"
		face = "<img class=\"face\" src=\"" + d.Icon + "\" alt=\"\">"
	}
	b.WriteString("<style>\n")
	b.WriteString(pageCSS)
	b.WriteString("\n</style>\n")
	b.WriteString("<script>try{var t=localStorage.getItem(\"guide-theme\");if(t)document.documentElement.setAttribute(\"data-theme\",t)}catch(e){}</script>\n")
	b.WriteString("</head>\n<body")
	if d.SearchPrefix != "" {
		b.WriteString(" data-search-prefix=\"" + Esc(d.SearchPrefix) + "\"")
	}
	b.WriteString(">\n<a class=\"skip\" href=\"#content\">Skip to content</a>\n")
	b.WriteString("<header class=\"bar\">\n<button id=\"menu\" class=\"icon\" type=\"button\" aria-label=\"Contents\" aria-expanded=\"false\">&#9776;</button>\n")
	b.WriteString("<a class=\"brand\" href=\"#top\">" + mark + Esc(d.Brand) + "</a>\n")
	b.WriteString("<div class=\"search\"><input id=\"q\" type=\"search\" autocomplete=\"off\" spellcheck=\"false\" placeholder=\"Search\" aria-label=\"Search this guide\" aria-controls=\"results\"><kbd>/</kbd>\n")
	b.WriteString("<div id=\"results\" role=\"listbox\" hidden></div></div>\n")
	for _, l := range d.Bar {
		b.WriteString("<a class=\"other\" href=\"" + Esc(l.Href) + "\">" + Esc(l.Label) + "</a>\n")
	}
	if d.Other.Href != "" {
		b.WriteString("<a class=\"other\" href=\"" + Esc(d.Other.Href) + "\">" + Esc(d.Other.Label) + "</a>\n")
	}
	b.WriteString("<button id=\"theme\" class=\"icon\" type=\"button\" aria-label=\"Switch between light and dark\">&#9680;</button>\n</header>\n")
	b.WriteString("<div class=\"layout\">\n<nav id=\"toc\" aria-label=\"Contents\">\n")
	for _, n := range d.Nav {
		switch {
		case n.ID != "":
			b.WriteString("<ol>\n" + navEntry(n, subs) + "</ol>\n")
		case n.Part != "" && n.Label == "":
			b.WriteString("<p class=\"part\">" + Esc(n.Part) + "</p>\n")
		default:
			open := " open"
			if n.Closed {
				open = ""
			}
			b.WriteString("<details class=\"group\" data-group=\"" + Esc(Slug(n.Label)) + "\"" + open + ">\n<summary>" + Esc(n.Label) + "</summary>\n<ol>\n")
			for _, s := range n.Sub {
				b.WriteString(navEntry(s, subs))
			}
			b.WriteString("</ol>\n</details>\n")
		}
	}
	b.WriteString("</nav>\n<main id=\"content\">\n")
	b.WriteString(hero(d, face))
	for i, block := range d.Blocks {
		b.WriteString("<section id=\"" + Esc(block.ID) + "\" data-title=\"" + Esc(block.Title) + "\">\n<h2>" + Esc(block.Title) + "</h2>\n")
		b.WriteString(block.HTML)
		b.WriteString("\n" + pager(d.Blocks, i) + "</section>\n")
	}
	b.WriteString("<p class=\"foot\">Generated from the code. Do not edit this file.</p>\n</main>\n</div>\n<script>\n")
	b.WriteString(pageJS)
	b.WriteString("\n</script>\n</body>\n</html>\n")
	return b.String()
}

func hero(d Doc, face string) string {
	words := "<div class=\"words\"><h1>" + Esc(d.Title) + "</h1><p class=\"lead\">" + Esc(d.Lead) + "</p>"
	if len(d.Starts) > 0 {
		words += "<p class=\"starts\">"
		for _, l := range d.Starts {
			words += "<a href=\"" + Esc(l.Href) + "\">" + Esc(l.Label) + "</a>"
		}
		words += "</p>"
	}
	words += "</div>"
	if d.Picture == "" {
		return "<div class=\"hero\" id=\"top\">" + face + words + "</div>\n"
	}
	return "<div class=\"hero banner\" id=\"top\">" + words + "<img class=\"picture\" src=\"" + d.Picture + "\" alt=\"\"></div>\n"
}

// pager links a section to the one before it and the one after it, so the
// page reads in order without the contents.
func pager(blocks []Block, i int) string {
	if len(blocks) < 2 {
		return ""
	}
	var b strings.Builder
	b.WriteString("<nav class=\"pager\" aria-label=\"Previous and next section\">")
	if i > 0 {
		b.WriteString("<a class=\"prev\" href=\"#" + Esc(blocks[i-1].ID) + "\"><span>Previous</span>" + Esc(blocks[i-1].Title) + "</a>")
	}
	if i+1 < len(blocks) {
		b.WriteString("<a class=\"next\" href=\"#" + Esc(blocks[i+1].ID) + "\"><span>Next</span>" + Esc(blocks[i+1].Title) + "</a>")
	}
	b.WriteString("</nav>\n")
	return b.String()
}

func navEntry(n Nav, subs map[string][]Nav) string {
	var b strings.Builder
	b.WriteString("<li><a href=\"#" + Esc(n.ID) + "\">" + Esc(n.Label) + "</a>")
	if sub := subs[n.ID]; len(sub) > 0 {
		b.WriteString("\n<ol class=\"sub\">\n")
		for _, s := range sub {
			b.WriteString("<li><a href=\"#" + Esc(s.ID) + "\">" + Esc(s.Label) + "</a></li>\n")
		}
		b.WriteString("</ol>\n")
	}
	b.WriteString("</li>\n")
	return b.String()
}

// Icon is a picture as a small JPEG data URI, so a page carries it without
// carrying the whole file.
func Icon(jpegFile []byte) (string, error) { return Picture(jpegFile, 128) }

// Picture is a picture as a square JPEG data URI of that many pixels a side.
func Picture(jpegFile []byte, side int) (string, error) {
	src, err := jpeg.Decode(bytes.NewReader(jpegFile))
	if err != nil {
		return "", err
	}
	box := src.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, side, side))
	for y := 0; y < side; y++ {
		for x := 0; x < side; x++ {
			x0, x1 := box.Min.X+x*box.Dx()/side, box.Min.X+(x+1)*box.Dx()/side
			y0, y1 := box.Min.Y+y*box.Dy()/side, box.Min.Y+(y+1)*box.Dy()/side
			var r, g, bl, n uint32
			for sy := y0; sy < max(y1, y0+1); sy++ {
				for sx := x0; sx < max(x1, x0+1); sx++ {
					cr, cg, cb, _ := src.At(sx, sy).RGBA()
					r, g, bl, n = r+cr>>8, g+cg>>8, bl+cb>>8, n+1
				}
			}
			out.SetRGBA(x, y, color.RGBA{R: uint8(r / n), G: uint8(g / n), B: uint8(bl / n), A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, out, &jpeg.Options{Quality: 88}); err != nil {
		return "", err
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}

// Esc escapes text for HTML.
func Esc(s string) string { return html.EscapeString(s) }

// File says where a Markdown file sits on the page, so a link to it becomes
// an anchor: Home when the link names no heading, Prefix before one it names.
type File struct {
	Home   string
	Prefix string
}

// MD renders the small subset of Markdown the guides use: headings,
// paragraphs, lists, tables, fenced code and inline code, bold, links.
type MD struct {
	// Prefix goes before every heading id and in-page link, so two files on
	// one page cannot share an anchor.
	Prefix string
	// Demote moves every heading down that many levels.
	Demote int
	// Files are the Markdown files this page holds, by their name or the
	// end of their path, as spec/README.md.
	Files map[string]File
	// Slots replace a line that is only <div data-slot="name"></div>.
	Slots map[string]string
	// Rewrite changes prose before it is rendered: running text and the
	// titles of sections and headings, never code. Nil leaves it as it is.
	Rewrite func(string) string
	// Pictures are SVG files by their file name. A line that is only an
	// <img> of an .svg file named here becomes that SVG, drawn in the page,
	// with the image's alt text as its label.
	Pictures map[string]string
}

func (m MD) rewrite(s string) string {
	if m.Rewrite == nil {
		return s
	}
	return m.Rewrite(s)
}

// Inline renders one line of text: code spans, bold and links.
func (m MD) Inline(s string) string { return m.inlines(s) }

// Sections splits a file at its "## " headings into one block each. The text
// before the first is returned rendered, as intro.
func (m MD) Sections(markdown string) (string, []Block) {
	type part struct {
		title string
		body  []string
	}
	parts := []part{{}}
	fenced := false
	for _, line := range strings.Split(markdown, "\n") {
		if strings.HasPrefix(line, "```") {
			fenced = !fenced
		}
		if !fenced && strings.HasPrefix(line, "## ") {
			parts = append(parts, part{title: strings.TrimSpace(line[3:])})
			continue
		}
		last := &parts[len(parts)-1]
		last.body = append(last.body, line)
	}
	intro, _ := m.HTML(strings.Join(parts[0].body, "\n"))
	var blocks []Block
	for _, p := range parts[1:] {
		body, sub := m.HTML(strings.Join(p.body, "\n"))
		blocks = append(blocks, Block{ID: m.Prefix + Slug(p.title), Title: m.rewrite(stripInlines(p.title)), HTML: body, Sub: sub})
	}
	return intro, blocks
}

// HTML renders markdown, and lists its headings one level under a section's.
func (m MD) HTML(markdown string) (string, []Nav) {
	var b strings.Builder
	var nav []Nav
	lines := strings.Split(markdown, "\n")
	for i := 0; i < len(lines); {
		line := lines[i]
		switch {
		case strings.TrimSpace(line) == "":
			i++
		case strings.HasPrefix(line, "```"):
			lang := strings.TrimPrefix(line, "```")
			var body []string
			i++
			for i < len(lines) && !strings.HasPrefix(lines[i], "```") {
				body = append(body, lines[i])
				i++
			}
			if i < len(lines) {
				i++
			}
			b.WriteString(CodeOpen(strings.TrimSpace(lang)))
			b.WriteString(html.EscapeString(strings.Join(body, "\n")))
			b.WriteString("</code></pre>\n")
		case strings.HasPrefix(line, "|"):
			var rows []string
			for i < len(lines) && strings.HasPrefix(lines[i], "|") {
				rows = append(rows, lines[i])
				i++
			}
			b.WriteString(m.tableHTML(rows))
		case heading(line) > 0:
			level := heading(line)
			text := strings.TrimSpace(line[level:])
			id := m.Prefix + Slug(text)
			level += m.Demote
			if level == 3 {
				nav = append(nav, Nav{ID: id, Label: m.rewrite(stripInlines(text))})
			}
			if level > 6 {
				level = 6
			}
			b.WriteString("<h" + itoa(level) + " id=\"" + id + "\">" + m.inlines(text) + "</h" + itoa(level) + ">\n")
			i++
		case strings.HasPrefix(strings.TrimSpace(line), "- ") || numbered(line):
			tag := "ul"
			if numbered(line) {
				tag = "ol"
			}
			b.WriteString("<" + tag + ">\n")
			for i < len(lines) && (strings.HasPrefix(strings.TrimSpace(lines[i]), "- ") || numbered(lines[i]) || (strings.TrimSpace(lines[i]) != "" && strings.HasPrefix(lines[i], "  "))) {
				item := strings.TrimSpace(lines[i])
				item = strings.TrimPrefix(item, "- ")
				if n := numberedStart(item); n > 0 {
					item = strings.TrimSpace(item[n:])
				}
				i++
				for i < len(lines) && strings.HasPrefix(lines[i], "   ") && !strings.HasPrefix(strings.TrimSpace(lines[i]), "- ") && !numbered(lines[i]) {
					item += " " + strings.TrimSpace(lines[i])
					i++
				}
				b.WriteString("<li>" + m.inlines(item) + "</li>\n")
			}
			b.WriteString("</" + tag + ">\n")
		case slot(line) != "":
			b.WriteString(m.Slots[slot(line)] + "\n")
			i++
		case m.picture(line) != "":
			b.WriteString(m.picture(line) + "\n")
			i++
		case rawHTML(line):
			i++
		default:
			var para []string
			for i < len(lines) && strings.TrimSpace(lines[i]) != "" && heading(lines[i]) == 0 && !strings.HasPrefix(lines[i], "```") && !strings.HasPrefix(lines[i], "|") && !strings.HasPrefix(strings.TrimSpace(lines[i]), "- ") && !numbered(lines[i]) && !rawHTML(lines[i]) {
				para = append(para, strings.TrimSpace(lines[i]))
				i++
			}
			b.WriteString("<p>" + m.inlines(strings.Join(para, " ")) + "</p>\n")
		}
	}
	return b.String(), nav
}

var imgRE = regexp.MustCompile(`^<img src="([^"]+\.svg)" alt="([^"]*)"[^>]*>$`)

// picture is the SVG a line that is only an <img> of a known .svg file
// draws, as a figure the alt text labels, or "" for any other line.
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
	svg = strings.Replace(svg, "<svg ", "<svg role=\"img\" aria-label=\""+Esc(label)+"\" ", 1)
	return "<figure class=\"diagram\">" + strings.TrimSpace(svg) + "<figcaption>" + Esc(label) + "</figcaption></figure>"
}

var langNames = map[string]string{"toml": "TOML", "json": "JSON", "markdown": "Markdown", "ini": "INI", "sh": "Shell", "bash": "Shell", "go": "Go"}

// CodeOpen starts a code block in lang, "" for plain text: a figure named
// for its language, so a screen reader says what the block holds.
func CodeOpen(lang string) string {
	if lang == "" {
		return "<pre><code>"
	}
	name := langNames[lang]
	if name == "" {
		name = lang
	}
	return "<pre role=\"figure\" aria-label=\"" + Esc(name) + " code\"><code class=\"language-" + Esc(lang) + "\">"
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

func heading(line string) int {
	n := 0
	for n < len(line) && line[n] == '#' {
		n++
	}
	if n >= 1 && n <= 4 && n < len(line) && line[n] == ' ' {
		return n
	}
	return 0
}

func numbered(line string) bool {
	return numberedStart(strings.TrimSpace(line)) > 0
}

func numberedStart(s string) int {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i > 0 && i+1 < len(s) && s[i] == '.' && s[i+1] == ' ' {
		return i + 1
	}
	return 0
}

func rawHTML(line string) bool {
	s := strings.TrimSpace(line)
	return strings.HasPrefix(s, "<!--") || strings.HasPrefix(s, "<img ") || slot(s) != ""
}

var anchor = regexp.MustCompile(`<a id="([^"]+)"></a>`)

// inlines renders code spans and the text around them. Bold is toggled across
// the text pieces, so **a sentence with `code` in it** comes out bold.
func (m MD) inlines(s string) string {
	var b strings.Builder
	strong := false
	text := func(t string) {
		for i, p := range strings.Split(t, "**") {
			if i > 0 {
				if strong {
					b.WriteString("</strong>")
				} else {
					b.WriteString("<strong>")
				}
				strong = !strong
			}
			b.WriteString(m.format(p))
		}
	}
	for {
		i := strings.Index(s, "`")
		if i < 0 {
			text(s)
			break
		}
		if loc := codeLinkRE.FindStringSubmatchIndex(s); loc != nil && loc[0] < i {
			text(s[:loc[0]])
			b.WriteString(m.link(s[loc[2]:loc[3]], s[loc[4]:loc[5]]))
			s = s[loc[1]:]
			continue
		}
		text(s[:i])
		j := strings.Index(s[i+1:], "`")
		if j < 0 {
			text(s[i:])
			break
		}
		b.WriteString("<code>" + html.EscapeString(s[i+1:i+1+j]) + "</code>")
		s = s[i+2+j:]
	}
	if strong {
		b.WriteString("</strong>")
	}
	return b.String()
}

var linkRE = regexp.MustCompile(`\[([^]]+)\]\(([^)\s]+)\)`)

// codeLinkRE is a link whose text holds code, which inlines renders before
// the code span would split it.
var codeLinkRE = regexp.MustCompile("\\[([^]]*`[^]]*)\\]\\(([^)\\s]+)\\)")

// link renders a link whose text holds code: the text rendered as inlines,
// and only the text when the link would be dead on the page.
func (m MD) link(label, href string) string {
	label = m.inlines(label)
	href = m.href(href)
	if !safeHref(href) {
		return label
	}
	return "<a href=\"" + html.EscapeString(href) + "\">" + label + "</a>"
}

func (m MD) format(s string) string {
	anchors := anchor.FindAllStringSubmatch(s, -1)
	s = anchor.ReplaceAllString(s, "\x00")
	s = html.EscapeString(m.rewrite(s))
	s = linkRE.ReplaceAllStringFunc(s, func(found string) string {
		parts := linkRE.FindStringSubmatch(found)
		href := m.href(html.UnescapeString(parts[2]))
		if !safeHref(href) {
			return parts[1]
		}
		return "<a href=\"" + html.EscapeString(href) + "\">" + parts[1] + "</a>"
	})
	for _, a := range anchors {
		s = strings.Replace(s, "\x00", "<a id=\""+m.Prefix+a[1]+"\"></a>", 1)
	}
	return s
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
	if frag == "" || Slug(frag) == file.Home {
		return "#" + file.Home
	}
	return "#" + file.Prefix + frag
}

// file finds the Markdown file a link's path names: the key the path ends
// with, the longest when several do, so docs/spec/README.md is not the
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

// safeHref keeps in-page anchors and absolute web links. A relative path is
// not kept: a shared page has no such file, so its link would be dead.
func safeHref(href string) bool {
	h := strings.ToLower(href)
	return strings.HasPrefix(h, "http://") || strings.HasPrefix(h, "https://") || strings.HasPrefix(h, "mailto:") || strings.HasPrefix(h, "#")
}

func stripInlines(s string) string {
	s = strings.ReplaceAll(s, "`", "")
	s = strings.ReplaceAll(s, "**", "")
	s = linkRE.ReplaceAllString(s, "$1")
	return s
}

func (m MD) tableHTML(rows []string) string {
	var b strings.Builder
	b.WriteString("<div class=\"tablewrap\"><table>\n")
	body := false
	for n, row := range rows {
		cells := splitRow(row)
		if n == 1 && isRule(cells) {
			continue
		}
		tag := "td"
		if n == 0 {
			b.WriteString("<thead>\n")
			tag = "th"
		} else if !body {
			b.WriteString("<tbody>\n")
			body = true
		}
		b.WriteString("<tr>")
		for _, c := range cells {
			b.WriteString("<" + tag + ">" + m.inlines(c) + "</" + tag + ">")
		}
		b.WriteString("</tr>\n")
		if n == 0 {
			b.WriteString("</thead>\n")
		}
	}
	if body {
		b.WriteString("</tbody>\n")
	}
	b.WriteString("</table></div>\n")
	return b.String()
}

func splitRow(row string) []string {
	row = strings.TrimSpace(row)
	row = strings.Trim(row, "|")
	parts := strings.Split(row, "|")
	out := make([]string, len(parts))
	for i, p := range parts {
		out[i] = strings.TrimSpace(p)
	}
	return out
}

func isRule(cells []string) bool {
	if len(cells) == 0 {
		return false
	}
	for _, c := range cells {
		c = strings.Trim(c, "-: ")
		if c != "" {
			return false
		}
	}
	return true
}

var nonSlug = regexp.MustCompile(`[^a-z0-9_-]+`)

// Slug is the anchor id of a heading. The spec generator's slug must match it,
// or the links it checks break.
func Slug(s string) string {
	s = strings.ToLower(stripInlines(s))
	s = strings.NewReplacer(".", "", "'", "", "’", "").Replace(s)
	s = strings.Trim(nonSlug.ReplaceAllString(s, "-"), "-")
	return s
}

func itoa(n int) string {
	return string(rune('0' + n))
}
