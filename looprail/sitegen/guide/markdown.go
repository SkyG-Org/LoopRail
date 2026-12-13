package guide

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/anchor"
	"github.com/SkyG-Org/Looprail/looprail/lrinfo"
)

// md renders Markdown for the page with lrinfo.MD, whose Link is href, so a
// link goes where the page holds it and one that goes nowhere is recorded.
// prefix, demote, slots and pictures are lrinfo.MD's Prefix, Demote, Slots
// and Pictures.
type md struct {
	// source names the Markdown in an error, as site/mds/running.md.
	source string
	// dir is the folder of the checkout the Markdown is written from, as
	// site/mds, which its relative links start at.
	dir      string
	prefix   string
	demote   int
	slots    map[string]string
	pictures map[string]string
	// files are the Markdown files a link may name, by their name or the end
	// of their path, as LRPS/README.md.
	files map[string]file
	// links records the links; nil records none.
	links *links
	// root is the checkout's top folder, or "". With one, a relative link
	// or picture that is no page of files and leads to no file under it is
	// recorded as dead.
	root string
}

func (m md) lr() lrinfo.MD {
	return lrinfo.MD{Prefix: m.prefix, Demote: m.demote, Slots: m.slots, Pictures: m.pictures, Link: m.href}
}

// inline renders one line of text as inline HTML, with no paragraph around it.
func (m md) inline(s string) string { return m.lr().Inline(s) }

// sections splits a file at its top-level "## " headings into one block
// each. The text before the first is returned rendered, as intro.
func (m md) sections(markdown string) (string, []block) {
	intro, sections := m.lr().Sections(markdown)
	var blocks []block
	for _, s := range sections {
		blocks = append(blocks, block{id: s.ID, title: s.Title, html: s.HTML, sub: navs(s.Sub)})
	}
	return intro, blocks
}

// html renders markdown, and lists its headings one level under a section's.
func (m md) html(markdown string) (string, []nav) {
	body, sub := m.lr().HTML(markdown)
	return body, navs(sub)
}

func navs(in []lrinfo.Nav) []nav {
	var out []nav
	for _, n := range in {
		out = append(out, nav{id: n.ID, label: n.Label})
	}
	return out
}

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
		id := m.prefix + frag
		if record && m.links != nil {
			m.links.inPage = append(m.links.inPage, inPage{m.source, href, id})
		}
		return "#" + id, true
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
	id := f.home
	if frag != "" && anchor.Slug(frag) != f.home {
		id = f.prefix + frag
	}
	if record && m.links != nil {
		m.links.inPage = append(m.links.inPage, inPage{m.source, href, id})
	}
	return "#" + id, true
}

// inSources says whether a link's path, from dir, is in one of sourceDirs.
func (m md) inSources(p string) bool {
	to := path.Join(m.dir, p)
	return slices.ContainsFunc(sourceDirs, func(d string) bool { return strings.HasPrefix(to, d) })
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
