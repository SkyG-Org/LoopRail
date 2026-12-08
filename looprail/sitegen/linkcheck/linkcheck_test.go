package linkcheck

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const latest = "https://api.github.com/repos/SkyG-Org/LoopRail/releases/latest"

// site is a good site, with body added to the body of one of its pages or to
// one of its served files.
func site(page, body string) Site {
	pages := map[string]string{
		"index.html": `<h1 id="top">Home</h1>
<link rel="stylesheet" href="static/site.css"><script src="static/site.js"></script>
<img src="logo.svg" srcset="logo.svg 1x, data:image/png;base64,AA== 2x">
<a href="docs/">Docs</a> <a href="docs/#install">Install</a> <a href="#top">Top</a>
<a href="cheatsheet/">Cheatsheet</a> <a href="install.sh">install.sh</a>
<a href="https://github.com/SkyG-Org/LoopRail">GitHub</a> <a href="mailto:a@example.com">Mail</a>
<style>/* url(https://example.com/x.png) */ .x { background: url(data:image/png;base64,AA==) }</style>
<script>fetch("` + latest + `");
var html = '<a href="nowhere/">x</a><img src="gone.png">';</script>`,
		"docs/index.html": `<h2 id="install">Install</h2>
<a href="../">Home</a> <a href="../cheatsheet/#keys">Keys</a> <a href="#install">Install</a>
<a href="../guide/#kinds">Kinds</a> <a href="../install.sh">install.sh</a> <a href="?q=1#">Here</a>
<svg><use href="#install"></use></svg><script src="../static/site.js"></script>`,
		"cheatsheet/index.html": `<h2 id="keys">Keys</h2><a href="../docs/index.html#install">Install</a>`,
		"guide/index.html":      `<h2 id="kinds">Kinds</h2><a href="./#kinds">Kinds</a> <a href="..">Home</a>`,
	}
	files := map[string]string{
		"install.sh":      "#!/bin/sh\necho https://example.com/not-a-script-of-a-page\n",
		"logo.svg":        "<svg></svg>",
		"static/site.css": `/* @import "https://example.com/x.css"; */ .logo { background: url(../logo.svg) }`,
		"static/site.js":  `fetch("` + latest + `").then(r => r.json());`,
	}
	if _, ok := files[page]; ok {
		files[page] += body
	} else {
		pages[page] += body
	}
	s := Site{Pages: map[string][]byte{}, Files: map[string][]byte{}}
	for p, b := range pages {
		s.Pages[p] = []byte("<!doctype html><html><head><title>t</title></head><body>" + b + "</body></html>")
	}
	for f, b := range files {
		s.Files[f] = []byte(b)
	}
	return s
}

func TestCheck(t *testing.T) {
	cases := []struct {
		name, page, body string
		// link is the one link reported, or empty when the site passes.
		link string
	}{
		{name: "good site", page: "index.html"},
		{"dead page link", "index.html", `<a href="spec/">Spec</a>`, "spec/"},
		{"link to a folder with no slash", "index.html", `<a href="docs">Docs</a>`, "docs"},
		{"dead anchor on the same page", "docs/index.html", `<a href="#nope">x</a>`, "#nope"},
		{"dead anchor on another page", "index.html", `<a href="docs/#nope">x</a>`, "docs/#nope"},
		{"link from another folder depth", "docs/index.html", `<a href="cheatsheet/">x</a>`, "cheatsheet/"},
		{"link above the root", "index.html", `<a href="../docs/">x</a>`, "../docs/"},
		{"dead link inside noscript", "index.html", `<noscript><a href="gone.html">x</a></noscript>`, "gone.html"},
		{"missing image", "index.html", `<img src="missing.png">`, "missing.png"},
		{"outside src", "index.html", `<img src="https://example.com/a.png">`, "https://example.com/a.png"},
		{"outside script src", "guide/index.html", `<script src="//cdn.example.com/a.js"></script>`, "//cdn.example.com/a.js"},
		{"outside srcset", "index.html", `<img src="logo.svg" srcset="logo.svg 1x, https://example.com/b.png 2x">`, "https://example.com/b.png"},
		{"outside stylesheet", "index.html", `<link rel="stylesheet" href="https://fonts.example.com/a.css">`, "https://fonts.example.com/a.css"},
		{"outside css url", "docs/index.html", `<style>body { background: url("https://example.com/c.png") }</style>`, "https://example.com/c.png"},
		{"outside css import", "docs/index.html", `<style>@import 'https://example.com/d.css';</style>`, "https://example.com/d.css"},
		{"outside url in a style attribute", "docs/index.html", `<p style="background: url(https://example.com/e.png)">x</p>`, "https://example.com/e.png"},
		{"outside link is a link", "docs/index.html", `<a href="https://example.com/">x</a>`, ""},
		{"allowed fetch", "guide/index.html", `<script>fetch('` + latest + `')</script>`, ""},
		{"fetch of a link the page shows", "guide/index.html", `<a href="https://example.com/r">r</a><script>location = "https://example.com/r";</script>`, ""},
		{"fetch not allowed", "guide/index.html", `<script>fetch("https://api.example.com/x").then(r => r)</script>`, "https://api.example.com/x"},
		{"fetch of a link another page shows", "guide/index.html", `<script>fetch("https://github.com/SkyG-Org/LoopRail")</script>`, "https://github.com/SkyG-Org/LoopRail"},
		{"root-absolute link", "index.html", `<a href="/docs/">Docs</a>`, "/docs/"},
		{"root-absolute stylesheet", "guide/index.html", `<link rel="stylesheet" href="/static/site.css">`, "/static/site.css"},
		{"fetch in an event handler", "guide/index.html", `<button onclick="fetch('https://api.example.com/x')">x</button>`, "https://api.example.com/x"},
		{"fetch in a javascript: URL", "guide/index.html", `<a href=" JavaScript:fetch('https://api.example.com/x')">x</a>`, "https://api.example.com/x"},
		{"fetch of a URL built from parts", "guide/index.html", `<script>fetch("https://" + host + "/x")</script>`, "https://"},
		{"fetch with escaped slashes", "guide/index.html", `<script>fetch("https:\/\/api.example.com\/x")</script>`, "https://api.example.com/x"},
		{"fetch with an upper-case scheme", "guide/index.html", `<script>fetch("HTTPS://api.example.com/x")</script>`, "https://api.example.com/x"},
		{"protocol-relative fetch", "guide/index.html", `<script>fetch("//api.example.com/x")</script>`, "//api.example.com/x"},
		{"protocol-relative import with escaped slashes", "guide/index.html", `<script>import('\/\/cdn.example.com/a.js')</script>`, "//cdn.example.com/a.js"},
		{"protocol-relative URL built from parts", "guide/index.html", "<script>fetch(`//` + host + `/x`)</script>", "//"},
		{"protocol-relative link the page shows", "guide/index.html", `<a href="//example.com/r">r</a><script>location = '//example.com/r';</script>`, ""},
		{"script comment is not a URL", "guide/index.html", "<script>// fetch the release\nlet a = 4 // 2;</script>", ""},
		{"allowed fetch with escaped slashes", "guide/index.html", `<script>fetch("` + strings.ReplaceAll(latest, "/", `\/`) + `")</script>`, ""},
		{"served stylesheet imports from another site", "static/site.css", `@import url("https://fonts.example.com/f.css");`, "https://fonts.example.com/f.css"},
		{"served stylesheet loads a missing file", "static/site.css", `.x { background: url(logo.svg) }`, "logo.svg"},
		{"served script fetch not allowed", "static/site.js", `fetch("https://api.example.com/y");`, "https://api.example.com/y"},
		{"served script protocol-relative fetch", "static/site.js", `fetch("//api.example.com/y");`, "//api.example.com/y"},
		{"served script goes to a link a loading page shows", "static/site.js", `location = "https://github.com/SkyG-Org/LoopRail";`, ""},
		{"served script of a missing file", "index.html", `<script src="static/gone.js"></script>`, "static/gone.js"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := site(c.page, c.body+c.body)
			problems := Check(s, []string{latest})
			if c.link == "" {
				if len(problems) != 0 {
					t.Fatalf("got %v, want none", problems)
				}
				return
			}
			if len(problems) != 1 || problems[0].Page != c.page || problems[0].Link != c.link || problems[0].Why == "" {
				t.Fatalf("got %v, want one problem of %s on %s", problems, c.link, c.page)
			}
		})
	}
}

func TestCheckReportsEveryPageInOrder(t *testing.T) {
	s := site("index.html", `<a href="a/">x</a>`)
	s.Pages["docs/index.html"] = append(s.Pages["docs/index.html"], `<a href="b/">x</a>`...)
	var got []string
	for _, p := range Check(s, nil) {
		got = append(got, p.String())
	}
	want := []string{
		"docs/index.html: b/: lands on docs/b/index.html, which the site does not have",
		"index.html: a/: lands on a/index.html, which the site does not have",
		"index.html: https://api.github.com/repos/SkyG-Org/LoopRail/releases/latest: a script holds it, and it is neither an allowed fetch nor a link the page shows",
		"static/site.js: https://api.github.com/repos/SkyG-Org/LoopRail/releases/latest: a script holds it, and it is neither an allowed fetch nor a link the page shows",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// The build wires the checker in, so the checker depends on no part of it.
func TestImportsNoBuild(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	const mod = "github.com/SkyG-Org/Looprail/looprail/"
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), f, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range parsed.Imports {
			imported, _ := strconv.Unquote(imp.Path.Value)
			rest, ok := strings.CutPrefix(imported, mod)
			if !ok {
				continue
			}
			for _, banned := range []string{"sitegen/build", "internal/docgen"} {
				if rest == banned || strings.HasPrefix(rest, banned+"/") {
					t.Errorf("%s imports %s", f, imported)
				}
			}
		}
	}
}
