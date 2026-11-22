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
