// Package build builds the website from the site folder into an output
// folder: index.html (Home), docs/index.html, cheatsheet/index.html and
// guide/index.html. Each page is self-contained, its CSS and JS inlined, and
// links between pages are relative, so the site works from disk, under / and
// under a sub-path. The build checks the pages with linkcheck before it
// writes any: every link and anchor lands, and no page loads anything from
// another site but Latest.
//
// The site folder holds:
//
//	templates/layout.html          the head with the link previews' tags and the script that applies the saved look, the header and the footer of every page
//	templates/<page>/body.html     a page's body, run as an html/template inside the layout
//	static/site.css, static/site.js the shared look, the Theme button's dialog and the release label, on every page
//	static/<page>/*.css, *.js      a page's own styles and scripts
//	mds/                           Markdown the bodies render
//
// where <page> is landing, docs, cheatsheet or guide.
//
// # Adding to a page
//
// A page's body is templates/<page>/body.html. It gets a [Data], so it can
// link to another page as {{.Root}}docs/index.html and show {{.Version}}. The
// spec page's body comes from Go: Options.Guide returns it, guide.Body of the
// checkout in sitegen, and templates/guide/body.html places it with
// {{.Guide}}.
//
// Every .css and .js file in static/<page>/ is inlined on that page only,
// after site.css and site.js, in name order. Neither may hold </style or
// </script.
//
// {{markdown "name.md"}} renders site/mds/name.md with lrinfo.MD, keeping
// its relative links, such as ../guide/#steps.
// {{example "tidy/tidy.toml"}} shows docs/examples/tidy/tidy.toml as a
// highlighted block, its language from its extension.
//
// Code is highlighted at build time, so no page needs a tokeniser script:
// every <pre><code class="language-x"> of a body whose content is text,
// fenced blocks of Markdown included, gets the .tk-* spans of
// highlight.HTML. A block that already holds markup is left as it is.
package build

import (
	"bytes"
	"errors"
	"fmt"
	"html"
	"html/template"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/lrinfo"
	"github.com/SkyG-Org/Looprail/looprail/sitegen/highlight"
	"github.com/SkyG-Org/Looprail/looprail/sitegen/linkcheck"
)

// Options say where the site's sources are, where it goes and its version.
type Options struct {
	// Site is the site folder, which holds templates/, static/ and mds/.
	Site string
	// Out is the folder the pages are written to.
	Out string
	// Examples is the folder {{example}} reads, docs/examples.
	Examples string
	// Guide builds the spec page's body. sitegen passes guide.Body of the
	// checkout the site folder is in.
	Guide func() (template.HTML, error)
	// Version is a release's YYYY.M.D, or "" for a dev build.
	Version string
	// Served are the files served beside the pages that the build does not
	// write, such as install.sh, which the Nix package adds. A link to one
	// lands.
	Served []string
}

// Data is what the layout and every body get.
type Data struct {
	// Page is landing, docs, cheatsheet or guide.
	Page  string
	Title string
	// Description is the page's summary, for search results and link
	// previews.
	Description string
	// URL is the page's address on the site, at Address.
	URL string
	// Animation is the link previews' first picture, og.gif beside the
	// pages, and Image the still one, og.png, for those that take no GIF.
	Animation string
	Image     string
	// Root is the relative path from the page to the site's root: "" on
	// Home, "../" on the others.
	Root string
	// Version is the release's YYYY.M.D, or "dev". The header shows it under
	// the wordmark until the page has fetched the latest release.
	Version string
	Release bool
	// ReleaseURL is the release's GitHub page, or "" for a dev build.
	ReleaseURL string
	// Nav is the header's and the footer's links, the current one marked.
	Nav []Link
	// Guide is the spec page's body, from Options.Guide; empty on the others.
	Guide template.HTML
	CSS   template.CSS
	JS    template.JS
	// Body is the page's body, for the layout.
	Body template.HTML
}

// Link is an entry of the nav.
type Link struct {
	Label   string
	Href    string
	Current bool
}

type page struct {
	name, file, title, label, description string
}

var pages = []page{
	{"landing", "index.html", "Looprails", "Home",
		"Tired of agents skipping steps or eating a million tokens just to call a single shell script? Try Looprails!"},
	{"docs", "docs/index.html", "Looprails docs", "Docs",
		"Install looprail, run your first looprail and write your own."},
	{"cheatsheet", "cheatsheet/index.html", "Looprails cheatsheet", "Cheatsheet",
		"The commands and MCP tools that run, watch, answer and resume a looprail, on one page."},
	{"guide", "guide/index.html", "Looprails spec", "Spec",
		"The looprail file format, its load rules, the command line, the MCP tools and the protocols."},
}

// Address is the site's address, where Caddy serves it. Link previews need
// a page's and the picture's full address.
const Address = "https://looprails.skyg.ca/"

// Repo is the repository's GitHub page. A release's page is under it.
const Repo = "https://github.com/SkyG-Org/LoopRail"

// Latest is the one request a page makes to another site: the latest
// release, for the header's version label.
const Latest = "https://api.github.com/repos/SkyG-Org/LoopRail/releases/latest"

var release = regexp.MustCompile(`^\d{4}\.(?:[1-9]|1[0-2])\.(?:[1-9]|[12]\d|3[01])$`)

// Build writes the four pages to o.Out. It writes nothing when a page links
// a page or an anchor the site does not have, or loads anything from another
// site but Latest: its error then lists each such link with its page.
func Build(o Options) error {
	if o.Version != "" && !release.MatchString(o.Version) {
		return fmt.Errorf("version %q is not a release's YYYY.M.D", o.Version)
	}
	if o.Guide == nil {
		return errors.New("no Guide builds the spec page's body")
	}
	funcs := template.FuncMap{
		"markdown": func(name string) (template.HTML, error) { return markdown(o.Site, name) },
		"example":  func(name string) (template.HTML, error) { return example(o.Examples, name) },
	}
	layoutFile := filepath.Join(o.Site, "templates", "layout.html")
	layout, err := template.New("layout.html").Funcs(funcs).ParseFiles(layoutFile)
	if err != nil {
		return err
	}
	shared, err := static(filepath.Join(o.Site, "static"))
	if err != nil {
		return err
	}
	site := linkcheck.Site{Pages: map[string][]byte{}, Files: map[string][]byte{}}
	for _, p := range pages {
		out, err := render(o, p, layout, funcs, shared)
		if err != nil {
			return fmt.Errorf("page %s: %w", p.name, err)
		}
		site.Pages[p.file] = out
	}
	for _, f := range o.Served {
		site.Files[f] = nil
	}
	if problems := linkcheck.Check(site, []string{Latest}); len(problems) > 0 {
		lines := make([]string, len(problems))
		for i, p := range problems {
			lines[i] = p.String()
		}
		return fmt.Errorf("a page links what the site does not have, or loads from another site:\n%s", strings.Join(lines, "\n"))
	}
	for _, p := range pages {
		file := filepath.Join(o.Out, filepath.FromSlash(p.file))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(file, site.Pages[p.file], 0o644); err != nil {
			return err
		}
	}
	return nil
}

func render(o Options, p page, layout *template.Template, funcs template.FuncMap, shared assets) ([]byte, error) {
	own, err := static(filepath.Join(o.Site, "static", p.name))
	if err != nil {
		return nil, err
	}
	d := Data{
		Page:        p.name,
		Title:       p.title,
		Description: p.description,
		URL:         Address + strings.TrimSuffix(p.file, "index.html"),
		Animation:   Address + "og.gif",
		Image:       Address + "og.png",
		Version:     o.Version,
		Release:     o.Version != "",
		CSS:         template.CSS(shared.css + own.css),
		JS:          template.JS(shared.js + own.js),
	}
	if d.Release {
		d.ReleaseURL = Repo + "/releases/tag/looprail-" + d.Version
	} else {
		d.Version = "dev"
	}
	d.Root = strings.Repeat("../", strings.Count(p.file, "/"))
	for _, q := range pages {
		d.Nav = append(d.Nav, Link{Label: q.label, Href: d.Root + q.file, Current: q.name == p.name})
	}
	if p.name == "guide" {
		if d.Guide, err = o.Guide(); err != nil {
			return nil, err
		}
	}
	bodyFile := filepath.Join(o.Site, "templates", p.name, "body.html")
	body, err := template.New("body.html").Funcs(funcs).ParseFiles(bodyFile)
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	if err := body.Execute(&b, d); err != nil {
		return nil, err
	}
	d.Body = template.HTML(Highlight(b.String()))
	b.Reset()
	if err := layout.Execute(&b, d); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// assets are a folder's CSS and JS, each file's joined in name order.
type assets struct{ css, js string }

func static(dir string) (assets, error) {
	var a assets
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return a, nil
	}
	if err != nil {
		return a, err
	}
	for _, e := range entries {
		ext := filepath.Ext(e.Name())
		if e.IsDir() || (ext != ".css" && ext != ".js") {
			continue
		}
		src, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return a, err
		}
		text := strings.TrimRight(string(src), "\n") + "\n"
		lower := strings.ToLower(text)
		if ext == ".css" {
			if strings.Contains(lower, "</style") {
				return a, fmt.Errorf("%s holds </style", e.Name())
			}
			a.css += text
		} else {
			if strings.Contains(lower, "</script") {
				return a, fmt.Errorf("%s holds </script", e.Name())
			}
			a.js += text
		}
	}
	return a, nil
}

func read(dir, name string) (string, error) {
	if !filepath.IsLocal(filepath.FromSlash(name)) {
		return "", fmt.Errorf("%q is not a path inside %s", name, dir)
	}
	src, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
	return string(src), err
}

func markdown(site, name string) (template.HTML, error) {
	src, err := read(filepath.Join(site, "mds"), name)
	if err != nil {
		return "", err
	}
	out, _ := lrinfo.MD{Relative: true}.HTML(src)
	return template.HTML(out), nil
}

func example(examples, name string) (template.HTML, error) {
	src, err := read(examples, name)
	if err != nil {
		return "", err
	}
	lang := highlight.Lang(name)
	code := highlight.HTML(lang, strings.TrimSuffix(src, "\n"))
	return template.HTML(lrinfo.CodeOpen(lang) + code + lrinfo.CodeClose(lang)), nil
}

var codeBlock = regexp.MustCompile(`(<pre\b[^>]*>\s*<code\b[^>]*?\bclass="language-([A-Za-z0-9_+-]+)"[^>]*>)([^<]*)(</code>)`)

// Highlight gives every <pre><code class="language-x"> of page whose content
// is text the .tk-* spans of its language.
func Highlight(page string) string {
	return codeBlock.ReplaceAllStringFunc(page, func(block string) string {
		m := codeBlock.FindStringSubmatch(block)
		return m[1] + highlight.HTML(m[2], html.UnescapeString(m[3])) + m[4]
	})
}
