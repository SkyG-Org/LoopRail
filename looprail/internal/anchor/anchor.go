// Package anchor makes the anchor id of a Markdown heading. It is the one
// slug looprail has: the pages lrinfo and the site's guide render give each
// heading the id Slug makes, and the spec generator writes its links with it,
// so a link it checks is to an id the page has. It imports no looprail
// package, so any of them can use it.
package anchor

import (
	"regexp"
	"strings"
)

var linkRE = regexp.MustCompile(`\[([^]]+)\]\(([^)\s]+)\)`)

// StripInlines leaves the text of a heading's Markdown: no code marks, bold
// marks or links.
func StripInlines(s string) string {
	s = strings.ReplaceAll(s, "`", "")
	s = strings.ReplaceAll(s, "**", "")
	s = linkRE.ReplaceAllString(s, "$1")
	return s
}

var nonSlug = regexp.MustCompile(`[^a-z0-9_-]+`)

// Slug is the anchor id of a heading, from its Markdown as written.
func Slug(s string) string {
	s = strings.ToLower(StripInlines(s))
	s = strings.NewReplacer(".", "", "'", "", "’", "").Replace(s)
	s = strings.Trim(nonSlug.ReplaceAllString(s, "-"), "-")
	return s
}
