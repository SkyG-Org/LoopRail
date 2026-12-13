package guide

import (
	"html"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/anchor"
)

// nav is one entry of the contents. An entry with no id is a group, which
// the reader can fold, and one with only part is the heading of the groups
// after it.
type nav struct {
	id, label string
	sub       []nav
	part      string
	// closed folds a group until the reader opens it, or reads one of its
	// sections.
	closed bool
}

// block is one section of the page, its HTML rendered. sub lists the
// headings inside it, shown in the contents while the reader is in it.
type block struct {
	id, title, html string
	sub             []nav
}

// shell draws the contents and the search, which site/static/guide/guide.js
// drives, beside the sections, each ending in a pager.
func shell(toc []nav, blocks []block) string {
	subs := map[string][]nav{}
	for _, b := range blocks {
		subs[b.id] = b.sub
	}
	var b strings.Builder
	b.WriteString("<div class=\"guide\">\n<aside class=\"side\" id=\"side\" aria-label=\"Contents and search\">\n")
	b.WriteString("<div class=\"search\" role=\"search\"><input id=\"q\" type=\"search\" autocomplete=\"off\" spellcheck=\"false\" placeholder=\"Search the spec\" aria-label=\"Search this page\" aria-controls=\"results\"><kbd>/</kbd>\n")
	b.WriteString("<div id=\"results\" role=\"listbox\" aria-label=\"Search results\" hidden></div></div>\n")
	b.WriteString("<nav id=\"toc\" aria-label=\"Contents\">\n")
	for _, n := range toc {
		switch {
		case n.id != "":
			b.WriteString("<ol>\n" + navEntry(n, subs) + "</ol>\n")
		case n.part != "":
			b.WriteString("<p class=\"part\">" + esc(n.part) + "</p>\n")
		default:
			open := " open"
			if n.closed {
				open = ""
			}
			b.WriteString("<details class=\"group\" data-group=\"" + esc(anchor.Slug(n.label)) + "\"" + open + ">\n<summary>" + esc(n.label) + "</summary>\n<ol>\n")
			for _, s := range n.sub {
				b.WriteString(navEntry(s, subs))
			}
			b.WriteString("</ol>\n</details>\n")
		}
	}
	b.WriteString("</nav>\n</aside>\n<div class=\"content\" id=\"content\">\n")
	b.WriteString("<button class=\"btn menu\" id=\"menu\" type=\"button\" aria-controls=\"side\" aria-expanded=\"false\">Contents</button>\n")
	b.WriteString("<header class=\"intro\"><h1>The looprail spec</h1><p class=\"lead\">The guides, the file format and the reference of every interface, on one page, built from the code that speaks them.</p></header>\n")
	for i, s := range blocks {
		b.WriteString("<section id=\"" + esc(s.id) + "\" data-title=\"" + esc(s.title) + "\">\n<h2>" + esc(s.title) + "</h2>\n")
		b.WriteString(s.html)
		b.WriteString("\n" + pager(blocks, i) + "</section>\n")
	}
	b.WriteString("</div>\n</div>\n")
	return b.String()
}

// pager links a section to the one before it and the one after it, so the
// page reads in order without the contents.
func pager(blocks []block, i int) string {
	if len(blocks) < 2 {
		return ""
	}
	var b strings.Builder
	b.WriteString("<nav class=\"pager\" aria-label=\"Previous and next section\">")
	if i > 0 {
		b.WriteString("<a class=\"prev\" href=\"#" + esc(blocks[i-1].id) + "\"><span>Previous</span>" + esc(blocks[i-1].title) + "</a>")
	}
	if i+1 < len(blocks) {
		b.WriteString("<a class=\"next\" href=\"#" + esc(blocks[i+1].id) + "\"><span>Next</span>" + esc(blocks[i+1].title) + "</a>")
	}
	b.WriteString("</nav>\n")
	return b.String()
}

func navEntry(n nav, subs map[string][]nav) string {
	var b strings.Builder
	b.WriteString("<li><a href=\"#" + esc(n.id) + "\">" + esc(n.label) + "</a>")
	if sub := subs[n.id]; len(sub) > 0 {
		b.WriteString("\n<ol class=\"sub\">\n")
		for _, s := range sub {
			b.WriteString("<li><a href=\"#" + esc(s.id) + "\">" + esc(s.label) + "</a></li>\n")
		}
		b.WriteString("</ol>\n")
	}
	b.WriteString("</li>\n")
	return b.String()
}

// esc escapes s for HTML text or an attribute value.
func esc(s string) string { return html.EscapeString(s) }
