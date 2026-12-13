package guide

import (
	"fmt"
	"strings"
)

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

// file says where a Markdown file sits, so a link to it becomes an anchor:
// home when the link names no heading, prefix before one it names. A file
// with a page is on another page of the site, which page names relative to
// this one, as ../docs/: a link to it goes to that page, with no anchor, as
// the anchors of the docs page are not settled yet.
type file struct {
	home, prefix, page string
}

// sourceDirs are the folders of the checkout whose Markdown the page holds.
// A link into one of them that names no file of the page is dead.
var sourceDirs = []string{"site/mds/", "docs/LRPS/", "docs/reference/"}

// sitePages are the other pages of the site a guide may link by the path the
// spec page reaches them at, as ../docs/#harness for a recipe. Such a link
// stays as written, and the site's build holds its anchor against that page.
var sitePages = []string{"../docs/"}

// outside is a link out of the site, which the page keeps as it is.
func outside(href string) bool {
	h := strings.ToLower(href)
	return strings.HasPrefix(h, "http://") || strings.HasPrefix(h, "https://") || strings.HasPrefix(h, "mailto:")
}
