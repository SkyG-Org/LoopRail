package lrinfo

import (
	"strings"
	"testing"
)

func TestContentsHaveFoldingGroupsUnderParts(t *testing.T) {
	page := Page(Doc{
		Nav: []Nav{
			{Part: "User guide"},
			{Label: "Overview", Sub: []Nav{{ID: "a", Label: "A"}}},
			{Part: "Specification"},
			{Label: "Load rules", Closed: true, Sub: []Nav{{ID: "b", Label: "B"}}},
		},
		Blocks: []Block{{ID: "a", Title: "A"}, {ID: "b", Title: "B"}},
	})
	for _, want := range []string{
		`<p class="part">User guide</p>`,
		`<details class="group" data-group="overview" open>` + "\n<summary>Overview</summary>",
		`<p class="part">Specification</p>`,
		`<details class="group" data-group="load-rules">` + "\n<summary>Load rules</summary>",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page has no %q", want)
		}
	}
}

func TestEachSectionLinksToItsNeighbours(t *testing.T) {
	page := Page(Doc{Blocks: []Block{{ID: "a", Title: "A"}, {ID: "b", Title: "B"}, {ID: "c", Title: "C"}}})
	sections := strings.Split(page, "<section ")[1:]
	if len(sections) != 3 {
		t.Fatalf("%d sections", len(sections))
	}
	if strings.Contains(sections[0], `class="prev"`) || !strings.Contains(sections[0], `<a class="next" href="#b">`) {
		t.Errorf("the first section's pager: %s", sections[0])
	}
	if !strings.Contains(sections[1], `<a class="prev" href="#a">`) || !strings.Contains(sections[1], `<a class="next" href="#c">`) {
		t.Errorf("the middle section's pager: %s", sections[1])
	}
	if !strings.Contains(sections[2], `<a class="prev" href="#b">`) || strings.Contains(sections[2], `class="next"`) {
		t.Errorf("the last section's pager: %s", sections[2])
	}
	if page := Page(Doc{Blocks: []Block{{ID: "a", Title: "A"}}}); strings.Contains(page, `class="pager"`) {
		t.Error("a page of one section has a pager")
	}
}

func TestTheBarLinksToSections(t *testing.T) {
	page := Page(Doc{Bar: []Link{{Label: "Glossary", Href: "#glossary"}}})
	if !strings.Contains(page, `<a class="other" href="#glossary">Glossary</a>`) {
		t.Error("the bar has no Glossary link")
	}
}

func TestAnSVGImageIsDrawnInThePage(t *testing.T) {
	md := MD{Pictures: map[string]string{"flow.svg": `<svg xmlns="http://www.w3.org/2000/svg"><rect/></svg>`}}
	got, _ := md.HTML(`<img src="../assets/diagrams/flow.svg" alt="A &amp; B">`)
	want := `<figure class="diagram"><svg role="img" aria-label="A &amp; B" xmlns="http://www.w3.org/2000/svg"><rect/></svg><figcaption>A &amp; B</figcaption></figure>`
	if !strings.Contains(got, want) {
		t.Errorf("got %q", got)
	}
	if got, _ := md.HTML(`<img src="other.svg" alt="x">`); got != "" {
		t.Errorf("an unknown picture is drawn: %q", got)
	}
	if got, _ := md.HTML(`<img src="logo.jpg" alt="x">`); got != "" {
		t.Errorf("a picture that is not SVG is drawn: %q", got)
	}
}

func TestACodeBlockNamesItsLanguage(t *testing.T) {
	got, _ := MD{}.HTML("```toml\na = 1\n```\n\n```\nplain\n```")
	if !strings.Contains(got, `<pre role="figure" aria-label="TOML code"><code class="language-toml">a = 1</code></pre>`) {
		t.Errorf("a TOML block: %q", got)
	}
	if !strings.Contains(got, "<pre><code>plain</code></pre>") {
		t.Errorf("a plain block: %q", got)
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
