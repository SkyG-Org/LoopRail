// Package linkcheck checks a built site: every internal link and anchor
// lands, and no page loads anything from another site.
package linkcheck

import (
	"bytes"
	"fmt"
	"maps"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Site is a built site, by the paths it serves, relative to its root. The
// site is served both at a host's root and under a subpath, so a link that
// starts at the root, such as "/docs/", is dead on one of them.
type Site struct {
	// Pages are the HTML pages, such as "index.html" and "docs/index.html".
	Pages map[string][]byte
	// Files are the other files served beside the pages, such as
	// "install.sh", with what they hold. A stylesheet (.css) is checked as a
	// page's <style> is, and a script (.js or .mjs) as a page's <script>.
	Files map[string][]byte
}

// Problem is a link or a request of a page, or of a served stylesheet or
// script, that fails.
type Problem struct {
	// Page is the page or the served file that holds the link.
	Page string
	Link string
	Why  string
}

func (p Problem) String() string {
	return fmt.Sprintf("%s: %s: %s", p.Page, p.Link, p.Why)
}

// Check returns every problem of the site's pages, in the order of the
// pages' paths and of the links in each page, then those of its served
// stylesheets and scripts, in the order of their paths.
//
// A script may hold the URLs of fetches and of the links its page shows, and
// no other http URL. A page's scripts are its <script> elements, its on*
// attributes and its javascript: URLs. The links a served script's page
// shows are those of the pages that load it.
func Check(site Site, fetches []string) []Problem {
	c := checker{
		site:    site,
		fetches: fetches,
		ids:     map[string]map[string]bool{},
		shown:   map[string]map[string]bool{},
		loaders: map[string][]string{},
	}
	paths := slices.Sorted(maps.Keys(site.Pages))
	docs := map[string]*html.Node{}
	for _, p := range paths {
		doc, err := html.ParseWithOptions(bytes.NewReader(site.Pages[p]), html.ParseOptionEnableScripting(false))
		if err != nil {
			c.report(p, "", "does not parse: "+err.Error())
			continue
		}
		docs[p] = doc
		c.ids[p] = ids(doc)
	}
	for _, p := range paths {
		if doc, ok := docs[p]; ok {
			c.page(p, doc)
		}
	}
	for _, f := range slices.Sorted(maps.Keys(site.Files)) {
		switch path.Ext(f) {
		case ".css":
			c.css(f, string(site.Files[f]))
		case ".js", ".mjs":
			shown := map[string]bool{}
			for _, p := range c.loaders[f] {
				maps.Copy(shown, c.shown[p])
			}
			c.script(f, string(site.Files[f]), shown)
		}
	}
	return c.problems
}

type checker struct {
	site    Site
	fetches []string
	ids     map[string]map[string]bool
	// shown are the links each page shows.
	shown map[string]map[string]bool
	// loaders are the pages that load each served script.
	loaders  map[string][]string
	problems []Problem
}

func (c *checker) report(page, link, why string) {
	p := Problem{Page: page, Link: link, Why: why}
	if !slices.Contains(c.problems, p) {
		c.problems = append(c.problems, p)
	}
}

func (c *checker) served(target string) bool {
	_, page := c.site.Pages[target]
	_, file := c.site.Files[target]
	return page || file
}

func ids(doc *html.Node) map[string]bool {
	found := map[string]bool{}
	for n := range doc.Descendants() {
		if id, ok := attr(n, "id"); ok && n.Type == html.ElementNode {
			found[id] = true
		}
	}
	return found
}

func attr(n *html.Node, key string) (string, bool) {
	for _, a := range n.Attr {
		if a.Namespace == "" && a.Key == key {
			return a.Val, true
		}
	}
	return "", false
}

// page checks one page's links, what it loads and its scripts.
func (c *checker) page(page string, doc *html.Node) {
	var scripts []string
	shown := map[string]bool{}
	c.shown[page] = shown
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			scripts = append(scripts, c.attrs(page, n, shown)...)
			switch n.DataAtom {
			case atom.Script:
				if src, ok := attr(n, "src"); ok {
					c.loadsScript(page, src)
				}
				scripts = append(scripts, text(n))
				return
			case atom.Style:
				c.css(page, text(n))
				return
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(doc)
	for _, script := range scripts {
		c.script(page, script, shown)
	}
}

// loadsScript notes that page loads the served script at src.
func (c *checker) loadsScript(page, src string) {
	u, err := url.Parse(strings.TrimSpace(src))
	if err != nil || u.Scheme != "" || u.Host != "" {
		return
	}
	if target, ok := resolve(page, u.Path); ok && !slices.Contains(c.loaders[target], page) {
		c.loaders[target] = append(c.loaders[target], page)
	}
}

// script checks the http URLs a script of page holds against the allowed
// fetches and the links shown.
func (c *checker) script(page, script string, shown map[string]bool) {
	for _, u := range scriptURLs(script) {
		switch {
		case u == "http://" || u == "https://":
			c.report(page, u, "a script builds a URL from parts, which cannot be checked")
		case !slices.Contains(c.fetches, u) && !shown[u] && !namespaces[u]:
			c.report(page, u, "a script holds it, and it is neither an allowed fetch nor a link the page shows")
		}
	}
}

// attrs checks the links of an element and what it loads, and gives the
// scripts its attributes hold.
func (c *checker) attrs(page string, n *html.Node, shown map[string]bool) []string {
	var scripts []string
	for _, a := range n.Attr {
		if a.Namespace == "" && strings.HasPrefix(a.Key, "on") {
			scripts = append(scripts, a.Val)
			continue
		}
		if code, ok := javascript(a.Val); ok {
			scripts = append(scripts, code)
			continue
		}
		switch {
		case a.Key == "href" && (n.Data == "a" || n.Data == "area"):
			shown[a.Val] = true
			c.link(page, a.Val)
		case a.Key == "href":
			c.load(page, a.Val)
		case a.Namespace != "":
		case a.Key == "srcset":
			for _, u := range srcset(a.Val) {
				c.load(page, u)
			}
		case a.Key == "style":
			c.css(page, a.Val)
		case a.Key == "src", a.Key == "poster", a.Key == "data" && n.DataAtom == atom.Object:
			c.load(page, a.Val)
		}
	}
	return scripts
}

// javascript gives the code of a javascript: URL.
func javascript(v string) (string, bool) {
	const scheme = "javascript:"
	v = strings.TrimLeft(v, " \t\n\f\r")
	if len(v) < len(scheme) || !strings.EqualFold(v[:len(scheme)], scheme) {
		return "", false
	}
	return v[len(scheme):], true
}

// link checks a link a person follows. One to another site is fine. One
// inside the site lands on a file of it and, on a page, on an id of it.
func (c *checker) link(page, raw string) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		c.report(page, raw, "does not parse as a URL")
		return
	}
	if u.Scheme != "" || u.Host != "" {
		return
	}
	target, ok := resolve(page, u.Path)
	switch {
	case strings.HasPrefix(u.Path, "/"):
		c.report(page, raw, rootAbsolute)
	case !ok:
		c.report(page, raw, "climbs above the site's root")
	case !c.served(target):
		c.report(page, raw, "lands on "+target+", which the site does not have")
	case u.Fragment != "" && c.ids[target] != nil && !c.ids[target][u.Fragment]:
		c.report(page, raw, fmt.Sprintf("%s has no id %q", target, u.Fragment))
	}
}

// load checks what the page loads: it comes from the site, and names a file
// of it.
func (c *checker) load(page, raw string) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		c.report(page, raw, "does not parse as a URL")
		return
	}
	switch {
	case u.Scheme == "data", u.Scheme == "blob", u.Scheme == "about":
		return
	case u.Scheme != "" || u.Host != "":
		c.report(page, raw, "the page loads it from another site")
		return
	}
	target, ok := resolve(page, u.Path)
	switch {
	case strings.HasPrefix(u.Path, "/"):
		c.report(page, raw, rootAbsolute)
	case !ok:
		c.report(page, raw, "climbs above the site's root")
	case !c.served(target):
		c.report(page, raw, "loads "+target+", which the site does not have")
	}
}

// rootAbsolute is why a path that starts at "/" fails: the site is also
// served under a subpath, where "/" is not the site's root.
const rootAbsolute = "starts at /, which is not the site's root where the site is served under a subpath"

// resolve gives the file of the site that a link's path names from page. A
// path to a folder names its index.html. It is false for a path that climbs
// above the site's root.
func resolve(page, p string) (string, bool) {
	if p == "" {
		return page, true
	}
	var segs []string
	if !strings.HasPrefix(p, "/") {
		segs = strings.Split(page, "/")
		segs = segs[:len(segs)-1]
	}
	parts := strings.Split(p, "/")
	for _, s := range parts {
		switch s {
		case "", ".":
		case "..":
			if len(segs) == 0 {
				return "", false
			}
			segs = segs[:len(segs)-1]
		default:
			segs = append(segs, s)
		}
	}
	switch parts[len(parts)-1] {
	case "", ".", "..":
		segs = append(segs, "index.html")
	}
	return strings.Join(segs, "/"), true
}

func text(n *html.Node) string {
	var b strings.Builder
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if child.Type == html.TextNode {
			b.WriteString(child.Data)
		}
	}
	return b.String()
}

// srcset gives the URLs of a srcset's candidates.
func srcset(s string) []string {
	var urls []string
	for {
		s = strings.TrimLeft(s, " \t\n\f\r,")
		if s == "" {
			return urls
		}
		end := strings.IndexAny(s, " \t\n\f\r")
		if end < 0 {
			end = len(s)
		}
		u := s[:end]
		s = s[end:]
		if trimmed := strings.TrimRight(u, ","); trimmed != u {
			urls = append(urls, trimmed)
			continue
		}
		urls = append(urls, u)
		if comma := strings.IndexByte(s, ','); comma >= 0 {
			s = s[comma:]
		} else {
			s = ""
		}
	}
}

var (
	cssComment = regexp.MustCompile(`(?s)/\*.*?\*/`)
	cssURL     = regexp.MustCompile(`(?i)url\(\s*(?:"([^"]*)"|'([^']*)'|([^)'"\s]*))\s*\)`)
	cssImport  = regexp.MustCompile(`(?i)@import\s+(?:"([^"]*)"|'([^']*)'|())`)
)

// css checks what CSS loads, with url() and @import.
func (c *checker) css(page, css string) {
	css = cssComment.ReplaceAllString(css, "")
	for _, re := range []*regexp.Regexp{cssURL, cssImport} {
		for _, m := range re.FindAllStringSubmatch(css, -1) {
			if u := m[1] + m[2] + m[3]; u != "" {
				c.load(page, u)
			}
		}
	}
}

// slash is a slash in a script, as it is or escaped as "\/", "/" or
// "\x2f".
const slash = `(?:/|\\/|\\u002[fF]|\\x2[fF])`

var (
	scriptURL    = regexp.MustCompile(`(?i)https?:` + slash + slash + `(?:[^\s"'` + "`" + `<>\\]|` + slash + `)*`)
	escapedSlash = regexp.MustCompile(`(?i)` + slash)
)

// scriptURLs gives the http URLs a script holds, in any case of the scheme
// and with escaped slashes, as plain URLs with a lower-case scheme. A URL the
// script builds from parts, such as "https://" + host, gives just "https://".
func scriptURLs(script string) []string {
	var urls []string
	for _, u := range scriptURL.FindAllString(script, -1) {
		u = escapedSlash.ReplaceAllString(strings.TrimRight(u, ".,;:!?)]}"), "/")
		scheme, rest, _ := strings.Cut(u, ":")
		urls = append(urls, strings.ToLower(scheme)+":"+rest)
	}
	return urls
}

// namespaces are the URLs that name an XML namespace. A script that builds
// an element holds them, and nothing fetches them.
var namespaces = map[string]bool{
	"http://www.w3.org/1999/xhtml":         true,
	"http://www.w3.org/2000/svg":           true,
	"http://www.w3.org/1999/xlink":         true,
	"http://www.w3.org/1998/Math/MathML":   true,
	"http://www.w3.org/XML/1998/namespace": true,
	"http://www.w3.org/2000/xmlns/":        true,
}
