package lrinfo

import (
	"path"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/anchor"
)

func TestAnSVGImageIsDrawnInThePage(t *testing.T) {
	md := MD{Pictures: map[string]string{"flow.svg": `<svg xmlns="http://www.w3.org/2000/svg"><rect/></svg>`}}
	want := `<figure class="diagram"><svg aria-hidden="true" xmlns="http://www.w3.org/2000/svg"><rect/></svg><figcaption>A &amp; B</figcaption></figure>`
	got, _ := md.HTML("Before.\n\n<img src=\"../assets/diagrams/flow.svg\" alt=\"A &amp; B\">\n\nAfter.")
	if want := "<p>Before.</p>\n" + want + "\n<p>After.</p>\n"; got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	if got, _ := md.HTML(`<img src="other.svg" alt="x">`); got != "" {
		t.Errorf("an unknown picture is drawn: %q", got)
	}
	if got, _ := md.HTML(`<img src="logo.jpg" alt="x">`); got != "" {
		t.Errorf("a picture that is not SVG is drawn: %q", got)
	}
}

func TestACodeBlockNamesItsLanguage(t *testing.T) {
	got, _ := MD{}.HTML("```toml\na = \"<b>\"\n```\n\n```\nplain\n```\n\n    indented")
	for _, want := range []string{
		`<figure class="code" aria-label="TOML code"><pre><code class="language-toml">a = &#34;&lt;b&gt;&#34;</code></pre></figure>`,
		"<pre><code>plain</code></pre>",
		"<pre><code>indented</code></pre>",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in %q", want, got)
		}
	}
}

func TestCodeCloseEndsWhatCodeOpenStarts(t *testing.T) {
	for _, lang := range []string{"", "toml", "json", "rust"} {
		block := CodeOpen(lang) + "x" + CodeClose(lang)
		for _, tag := range []string{"figure", "pre", "code"} {
			if open, closed := strings.Count(block, "<"+tag), strings.Count(block, "</"+tag+">"); open != closed {
				t.Errorf("%q opens %d <%s> and closes %d: %q", lang, open, tag, closed, block)
			}
		}
		if lang != "" && strings.Count(block, "<figure") != 1 {
			t.Errorf("a block in %q is not in one figure: %q", lang, block)
		}
		if strings.Contains(block, "role=") {
			t.Errorf("a block in %q sets a role: %q", lang, block)
		}
	}
}

func TestALinkMayHoldCode(t *testing.T) {
	md := MD{Files: map[string]File{"glossary.md": {Home: "glossary", Prefix: "glossary-"}}}
	got := md.Inline("see [`needs` and more](glossary.md#needs), `[a](b)` and [plain](#x)")
	want := `see <a href="#glossary-needs"><code>needs</code> and more</a>, <code>[a](b)</code> and <a href="#x">plain</a>`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if got := md.Inline("[`tidy`](examples/tidy.toml)"); got != "<code>tidy</code>" {
		t.Errorf("a dead link with code: %s", got)
	}
}

func TestOnlyLinksThePageCanFollowAreKept(t *testing.T) {
	md := MD{Prefix: "p-", Files: map[string]File{
		"README.md":      {Home: "summary"},
		"LRPS/README.md": {Home: "format", Prefix: "format-"},
	}}
	for in, want := range map[string]string{
		"[a](#here)":                       `<a href="#p-here">a</a>`,
		"[a](../README.md)":                `<a href="#summary">a</a>`,
		"[a](docs/LRPS/README.md#steps)":   `<a href="#format-steps">a</a>`,
		"[a](https://example.com/x)":       `<a href="https://example.com/x">a</a>`,
		"[a](mailto:x@example.com)":        `<a href="mailto:x@example.com">a</a>`,
		"[a](other.md)":                    "a",
		"[a](javascript:alert(1))":         "a",
		"see https://example.com/y here":   `see <a href="https://example.com/y">https://example.com/y</a> here`,
		"<ftp://example.com/z>":            "ftp://example.com/z",
		"![a picture](../assets/logo.jpg)": "a picture",
	} {
		if got := md.Inline(in); got != want {
			t.Errorf("%s: got %s, want %s", in, got, want)
		}
	}
}

func TestRelativeKeepsAPathButNoOtherScheme(t *testing.T) {
	md := MD{Relative: true}
	for in, want := range map[string]string{
		"[a](../guide/#steps)":       `<a href="../guide/#steps">a</a>`,
		"[a](install.sh)":            `<a href="install.sh">a</a>`,
		"[a](#here)":                 `<a href="#here">a</a>`,
		"[a](https://example.com/x)": `<a href="https://example.com/x">a</a>`,
		"[a](javascript:alert(1))":   "a",
		"[a](//example.com/x)":       "a",
		"[a](data:text/html,x)":      "a",
	} {
		if got := md.Inline(in); got != want {
			t.Errorf("%s: got %s, want %s", in, got, want)
		}
	}
}

func TestHeadingsHaveSlugIDsAndDemote(t *testing.T) {
	md := MD{Prefix: "g-", Demote: 1}
	got, nav := md.HTML("## The `run` command\n\ntext\n\n#### Deep\n\n##### Deeper\n\n### Fourth")
	for _, want := range []string{
		`<h3 id="g-the-run-command">The <code>run</code> command</h3>`,
		`<h5 id="g-deep">Deep</h5>`,
		`<h6 id="g-deeper">Deeper</h6>`,
		`<h4 id="g-fourth">Fourth</h4>`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in %q", want, got)
		}
	}
	if len(nav) != 1 || nav[0].ID != "g-the-run-command" || nav[0].Label != "The run command" {
		t.Errorf("nav %+v", nav)
	}
}

func TestSectionsSplitAtTopHeadingsOutsideCode(t *testing.T) {
	intro, blocks := MD{Prefix: "x-"}.Sections("Intro.\n\n## One **bold**\n\n```\n## not a heading\n```\n\n- ## nor this\n\n## Two\n\n### Sub\n")
	if intro != "<p>Intro.</p>\n" {
		t.Errorf("intro %q", intro)
	}
	if len(blocks) != 2 || blocks[0].ID != "x-one-bold" || blocks[0].Title != "One bold" || blocks[1].ID != "x-two" {
		t.Fatalf("blocks %+v", blocks)
	}
	if !strings.Contains(blocks[0].HTML, "<pre><code>## not a heading</code></pre>") || !strings.Contains(blocks[0].HTML, "<li>") {
		t.Errorf("first block %q", blocks[0].HTML)
	}
	if len(blocks[1].Sub) != 1 || blocks[1].Sub[0].ID != "x-sub" {
		t.Errorf("second block's headings %+v", blocks[1].Sub)
	}
}

func TestRawHTMLIsDrawnOnlyWhereThePageKnowsIt(t *testing.T) {
	md := MD{Prefix: "p-", Slots: map[string]string{"tools": "<div class=\"tools\"></div>"}}
	got, _ := md.HTML("<!-- a comment\nover lines -->\n\n" +
		"<a id=\"example-one\"></a>**One.** Run `x` <file> <b>bold</b><!-- inline -->\n\n" +
		Slot("tools") + "\n\n" +
		"<script>alert(1)</script>\n\n" +
		"<details><summary>x</summary></details>\n")
	for _, want := range []string{
		`<p><a id="p-example-one"></a><strong>One.</strong> Run <code>x</code> &lt;file&gt; &lt;b&gt;bold&lt;/b&gt;</p>`,
		`<div class="tools"></div>`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in %q", want, got)
		}
	}
	for _, unwanted := range []string{"comment", "inline", "<script", "alert", "<details", "<summary"} {
		if strings.Contains(got, unwanted) {
			t.Errorf("%q is in %q", unwanted, got)
		}
	}
}

// Breaks, NewTab and ShowHTML each change what is drawn on their own: on,
// the page draws what the switch says; off, it draws what it would
// without it, whatever the others are.
func TestEachSwitchWorksOnItsOwn(t *testing.T) {
	for _, c := range []struct {
		name string
		// set sets the switch to on.
		set func(m *MD, on bool)
		in  string
		// on is what in draws with only the switch on, off what it draws
		// with every switch on but it.
		on, off string
	}{
		{name: "Breaks", set: func(m *MD, on bool) { m.Breaks = on }, in: "one\ntwo",
			on: "<p>one<br>\ntwo</p>\n", off: "<p>one\ntwo</p>\n"},
		{name: "NewTab", set: func(m *MD, on bool) { m.NewTab = on }, in: "[x](https://example.com)",
			on: `<p><a href="https://example.com" rel="noopener noreferrer" target="_blank">x</a></p>` + "\n", off: `<p><a href="https://example.com">x</a></p>` + "\n"},
		{name: "ShowHTML", set: func(m *MD, on bool) { m.ShowHTML = on }, in: "<div onclick=\"x()\">\n<script>alert(1)</script>\n</div>",
			on: "<p>&lt;div onclick=&#34;x()&#34;&gt;<br>\n&lt;script&gt;alert(1)&lt;/script&gt;<br>\n&lt;/div&gt;</p>\n", off: ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			var on MD
			c.set(&on, true)
			if got, _ := on.HTML(c.in); got != c.on {
				t.Errorf("on, %q draws %q, want %q", c.in, got, c.on)
			}
			off := MD{Breaks: true, NewTab: true, ShowHTML: true}
			c.set(&off, false)
			if got, _ := off.HTML(c.in); got != c.off {
				t.Errorf("off, %q draws %q, want %q", c.in, got, c.off)
			}
		})
	}
}

func TestATableIsWrapped(t *testing.T) {
	got, _ := MD{}.HTML("| A | B |\n| --- | --- |\n| `x` | a \\| b |\n")
	want := "<div class=\"tablewrap\"><table>\n<thead>\n<tr>\n<th>A</th>\n<th>B</th>\n</tr>\n</thead>\n<tbody>\n<tr>\n<td><code>x</code></td>\n<td>a | b</td>\n</tr>\n</tbody>\n</table></div>\n"
	if got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

func TestCommonMarkAndGFMSyntax(t *testing.T) {
	got, _ := MD{}.HTML("Some *italic*, _also_, **bold** and ~~gone~~ text, a snake_case_name and 2 * 3.\n\n" +
		"> A quote\n> over two lines.\n\n" +
		"---\n\n" +
		"- outer\n  - inner\n  - inner two\n- outer two\n\n" +
		"1. first\n2. second\n\n" +
		"- [ ] to do\n- [x] done\n")
	for _, want := range []string{
		"<em>italic</em>", "<em>also</em>", "<strong>bold</strong>", "<del>gone</del>",
		"a snake_case_name and 2 * 3.",
		"<blockquote>\n<p>A quote\nover two lines.</p>\n</blockquote>",
		"<hr>",
		"<ul>\n<li>outer\n<ul>\n<li>inner</li>\n<li>inner two</li>\n</ul>\n</li>\n<li>outer two</li>\n</ul>",
		"<ol>\n<li>first</li>\n<li>second</li>\n</ol>",
		`<li><input disabled="" type="checkbox"> to do</li>`,
		`<li><input checked="" disabled="" type="checkbox"> done</li>`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in %q", want, got)
		}
	}
}

func TestInlineHasNoBlocks(t *testing.T) {
	for in, want := range map[string]string{
		"Starts a **run**.":       "Starts a <strong>run</strong>.",
		"# not a heading":         "# not a heading",
		"- not a list":            "- not a list",
		"one\n\ntwo":              "one\ntwo",
		"`a` *b* ~~c~~ <x>":       "<code>a</code> <em>b</em> <del>c</del> &lt;x&gt;",
		"| not | a | table |\n|-": "| not | a | table |\n|-",
	} {
		if got := (MD{}).Inline(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

var (
	hrefRE    = regexp.MustCompile(`href="([^"]+)"`)
	idRE      = regexp.MustCompile(`\sid="([^"]+)"`)
	headingRE = regexp.MustCompile(`^#{1,6} +(.+?)[ \t]*$`)
)

func idsOf(html string) map[string]bool {
	ids := map[string]bool{}
	for _, m := range idRE.FindAllStringSubmatch(html, -1) {
		ids[m[1]] = true
	}
	return ids
}

// headingsOf is the text of each heading of md outside a code fence, as
// written.
func headingsOf(md string) []string {
	var out []string
	fence := ""
	for line := range strings.SplitSeq(md, "\n") {
		trimmed := strings.TrimLeft(line, " ")
		if fence != "" {
			if strings.HasPrefix(trimmed, fence) {
				fence = ""
			}
			continue
		}
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			fence = trimmed[:3]
			continue
		}
		if m := headingRE.FindStringSubmatch(line); m != nil {
			out = append(out, m[1])
		}
	}
	return out
}

// headingIDs fails for each heading of md, as written, whose slug is no id
// of have, so a link written with the slug reaches every heading.
func headingIDs(t *testing.T, name, md string, have map[string]bool) {
	t.Helper()
	headings := headingsOf(md)
	if len(headings) == 0 {
		t.Errorf("%s has no heading", name)
	}
	for _, h := range headings {
		if id := anchor.Slug(h); !have[id] {
			t.Errorf("%s has the heading %q, and no id %q", name, h, id)
		}
	}
}

// The spec writes its links with the slug MD names each heading with, so
// every heading of every page, LRP and migration guide, and of the document
// of them all, has the id anchor.Slug makes of it as written, and every link
// goes to an id the rendered page has, whatever its heading holds.
func TestEverySpecLinkGoesToAnIDTheRenderedPageHas(t *testing.T) {
	html, ids := map[string]string{}, map[string]map[string]bool{}
	for _, p := range SpecPages() {
		text, err := SpecPageText(p.Name)
		if err != nil {
			t.Fatal(err)
		}
		html[p.Path], _ = MD{Relative: true}.HTML(string(text))
		ids[p.Path] = idsOf(html[p.Path])
		headingIDs(t, p.Path, string(text), ids[p.Path])
	}
	for from, body := range html {
		for _, m := range hrefRE.FindAllStringSubmatch(body, -1) {
			file, frag, _ := strings.Cut(m[1], "#")
			if safeHref(m[1]) && file != "" || frag == "" {
				continue
			}
			to := from
			if file != "" {
				to = path.Join(path.Dir(from), file)
			}
			if have, ok := ids[to]; !ok || !have[frag] {
				t.Errorf("%s links %s, and %s has no id %q", from, m[1], to, frag)
			}
		}
	}
	all, err := SpecAll()
	if err != nil {
		t.Fatal(err)
	}
	body, _ := MD{}.HTML(string(all))
	have := idsOf(body)
	headingIDs(t, "the whole spec", string(all), have)
	for _, m := range hrefRE.FindAllStringSubmatch(body, -1) {
		if frag, ok := strings.CutPrefix(m[1], "#"); ok && !have[frag] {
			t.Errorf("the whole spec links %s, and has no id %q", m[1], frag)
		}
	}
}

// Link decides each link once, on its opening call, and sees the src of an
// <img> no picture draws.
func TestLinkDecidesWhereALinkGoes(t *testing.T) {
	var seen []string
	md := MD{Link: func(href string, entering bool) (string, bool) {
		if entering {
			seen = append(seen, href)
		}
		return "#to-" + href, href != "gone.md"
	}}
	got, _ := md.HTML("[a](here.md) and [b](gone.md).\n\n<img src=\"pic.png\" alt=\"x\">\n")
	if want := "<p><a href=\"#to-here.md\">a</a> and b.</p>\n"; got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	if want := []string{"here.md", "gone.md", "pic.png"}; !slices.Equal(seen, want) {
		t.Errorf("Link saw %q, want %q", seen, want)
	}
}
