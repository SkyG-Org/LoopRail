package build

import (
	"html/template"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		file := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// site writes a site folder whose landing body is landing, and returns its
// options.
func site(t *testing.T, landing string, extra map[string]string) Options {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"site/templates/layout.html":           "<style>{{.CSS}}</style>{{.Body}}<script>{{.JS}}</script>",
		"site/templates/landing/body.html":     landing,
		"site/templates/docs/body.html":        "docs",
		"site/templates/cheatsheet/body.html":  "cheatsheet",
		"site/templates/guide/body.html":       "{{.Guide}}",
		"site/static/site.css":                 "/* shared */",
		"site/static/site.js":                  "// shared",
		"examples/tidy/tidy.toml":              "name = \"tidy\"\n",
		"site/mds/intro.md":                    "# Intro\n\nSee [the spec](guide/#steps).\n\n```toml\nx = 1\n```\n",
		"site/static/landing/b.css":            "/* b */",
		"site/static/landing/a.css":            "/* a */",
		"site/static/landing/a.js":             "// a",
		"site/static/docs/only-on-docs.css":    "/* docs */",
		"site/static/landing/notes.txt":        "not inlined",
		"site/static/landing/nested/inner.css": "/* nested */",
	}
	for k, v := range extra {
		files[k] = v
	}
	write(t, dir, files)
	return Options{
		Site:     filepath.Join(dir, "site"),
		Out:      filepath.Join(dir, "out"),
		Examples: filepath.Join(dir, "examples"),
		Guide:    func() (template.HTML, error) { return `<h2 id="steps">The spec</h2>`, nil },
	}
}

func landing(t *testing.T, o Options) string {
	t.Helper()
	if err := Build(o); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(o.Out, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestAPageInlinesTheSharedThenItsOwnFilesInNameOrder(t *testing.T) {
	page := landing(t, site(t, "", nil))
	want := "<style>/* shared */\n/* a */\n/* b */\n</style><script>// shared\n// a\n</script>"
	if page != want {
		t.Errorf("got %q, want %q", page, want)
	}
}

func TestTheHelpersRenderMarkdownAndExamplesHighlighted(t *testing.T) {
	page := landing(t, site(t, `{{markdown "intro.md"}}{{example "tidy/tidy.toml"}}{{.Root}}|{{.Version}}`, nil))
	for _, want := range []string{
		`<h1 id="intro">Intro</h1>`,
		`<a href="guide/#steps">the spec</a>`,
		`<code class="language-toml"><span class="tk-k">x</span> = <span class="tk-n">1</span></code>`,
		`<code class="language-toml"><span class="tk-k">name</span> = <span class="tk-s">&#34;tidy&#34;</span></code>`,
		"|dev",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %s:\n%s", want, page)
		}
	}
}

func TestABuildRefuses(t *testing.T) {
	for name, c := range map[string]struct {
		body    string
		extra   map[string]string
		version string
		noGuide bool
	}{
		"a version that is not a release's":   {version: "2026.12.07"},
		"a Markdown file outside mds/":        {body: `{{markdown "../templates/layout.html"}}`},
		"an example outside docs/examples/":   {body: `{{example "../site/mds/intro.md"}}`},
		"a script that closes its own script": {extra: map[string]string{"site/static/site.js": "x = '</script>'"}},
		"no Guide for the spec page":          {noGuide: true},
	} {
		t.Run(name, func(t *testing.T) {
			o := site(t, c.body, c.extra)
			o.Version = c.version
			if c.noGuide {
				o.Guide = nil
			}
			if err := Build(o); err == nil {
				t.Error("the build passed")
			}
		})
	}
}

func TestHighlightLeavesMarkupAndUnknownBlocksAlone(t *testing.T) {
	in := `<pre><code class="language-toml"><span>x</span></code></pre><pre><code>a = 1</code></pre>`
	if got := Highlight(in); got != in {
		t.Errorf("Highlight changed %s to %s", in, got)
	}
}

// The build checks the pages before it writes any: a dead link or anchor, or
// a load from another site, fails it with the page and the link, and a link
// to a file the package serves beside the pages lands.
func TestTheBuildFailsOnADeadLinkAndWritesNothing(t *testing.T) {
	for name, c := range map[string]struct{ body, want string }{
		"an anchor the spec page lacks": {`<a href="guide/#nowhere">x</a>`, `index.html: guide/#nowhere: guide/index.html has no id "nowhere"`},
		"a page the site lacks":         {`<a href="faq/">x</a>`, "index.html: faq/: lands on faq/index.html"},
		"a load from another site":      {`<img src="https://example.com/a.png">`, "index.html: https://example.com/a.png: the page loads it from another site"},
	} {
		t.Run(name, func(t *testing.T) {
			o := site(t, c.body, nil)
			err := Build(o)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("the build gave %v, want an error naming %s", err, c.want)
			}
			if _, err := os.Stat(o.Out); !os.IsNotExist(err) {
				t.Errorf("the build wrote %s: %v", o.Out, err)
			}
		})
	}
	o := site(t, `<a href="install.sh">install.sh</a> <a href="guide/">Spec</a> <script>fetch("`+Latest+`")</script>`, nil)
	o.Served = []string{"install.sh"}
	if err := Build(o); err != nil {
		t.Errorf("a link to a served file, or the one allowed fetch, failed the build: %v", err)
	}
}
