package lrinfo

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDescribeListsTheStaticInputs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wf.toml")
	os.WriteFile(path, []byte(`
[metadata]
spec_version = "0.1.0"
name = "demo"
description = "Does a thing."

[inputs.static]
slug = { type = "string", description = "The slug.", min_length = 1, max_length = 40 }
count = { type = "int", description = "The count.", min = 1, max = 5, default = 2 }
mode = { type = "enum", description = "The mode.", values = ["a", "b"], default = "a" }

[inputs.derived]
branch = "x-{{ inputs.slug }}"

[limits.agent.claude-agent-acp]
max_parallel = 2

[[step.hello]]
kind = "shell"
description = "Runs hello."
run = ["echo {{ inputs.slug }}"]
`), 0o644)
	w, err := Describe(path)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(w)
	want := `{"Name":"demo","Description":"Does a thing.","Inputs":[` +
		`{"name":"slug","type":"string","description":"The slug.","required":true,"min_length":1,"max_length":40},` +
		`{"name":"count","type":"int","description":"The count.","required":false,"default":2,"min":1,"max":5},` +
		`{"name":"mode","type":"enum","description":"The mode.","required":false,"default":"a","values":["a","b"]}],` +
		`"Limits":[{"key":"agent.claude-agent-acp","max":2},{"key":"shell"}]}`
	if string(got) != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

func TestDescribeRefusesAnInvalidFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wf.toml")
	os.WriteFile(path, []byte("[metadata]\nspec_version = \"0.1.0\"\nname = \"x\"\n\n[[step.a]]\nkind = \"nope\"\ndescription = \"Runs a.\"\n"), 0o644)
	if _, err := Describe(path); err == nil || !strings.Contains(err.Error(), "kind") {
		t.Fatalf("err = %v", err)
	}
}

func TestSpecIsStable(t *testing.T) {
	a, err := Spec()
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := Spec(); string(a) != string(b) || !strings.Contains(string(a), "# ") {
		t.Fatalf("spec starts %q", a[:min(len(a), 40)])
	}
}

func TestRewriteChangesProseAndNotCode(t *testing.T) {
	const doc = "## old title\n\nold text `old`\n\n### old heading\n"
	rewrite := func(s string) string { return strings.ReplaceAll(s, "old", "new") }
	_, blocks := MD{Rewrite: rewrite}.Sections(doc)
	if len(blocks) != 1 || blocks[0].Title != "new title" || len(blocks[0].Sub) != 1 || blocks[0].Sub[0].Label != "new heading" {
		t.Fatalf("blocks %+v", blocks)
	}
	if !strings.Contains(blocks[0].HTML, "<p>new text <code>old</code></p>") {
		t.Errorf("html %q", blocks[0].HTML)
	}
	_, blocks = MD{}.Sections(doc)
	if blocks[0].Title != "old title" || blocks[0].Sub[0].Label != "old heading" || !strings.Contains(blocks[0].HTML, "<p>old text ") {
		t.Errorf("without Rewrite: %+v", blocks[0])
	}
}

func TestSearchPrefixIsOnThePage(t *testing.T) {
	if page := Page(Doc{SearchPrefix: "/tool "}); !strings.Contains(page, `<body data-search-prefix="/tool ">`) {
		t.Error("the page does not carry the search prefix")
	}
	if page := Page(Doc{}); !strings.Contains(page, "<body>\n") {
		t.Error("a page with no search prefix has an attribute for one")
	}
}

func TestMigrationsAreTheSpecPages(t *testing.T) {
	all, err := Migrations()
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range all {
		page, err := SpecPageText(m.Page)
		if err != nil || string(page) != string(m.Text) {
			t.Errorf("%s is not the page %s: %v", m.To, m.Page, err)
		}
	}
	if SpecVersion == "" {
		t.Error("no spec version")
	}
}

func TestAnImgOfADrawingShowsItInline(t *testing.T) {
	svg := `<svg class="lrd"><title>Steps</title></svg>`
	m := MD{Pictures: map[string]string{"assets/steps.svg": svg + "\n"}}
	got, _ := m.HTML(`<img src="../assets/steps.svg" alt="How a **step** moves">` + "\n\n<img src=\"../assets/looprails.jpg\" alt=\"LoopRail\">\n")
	want := "<figure class=\"diagram\">\n" + svg + "\n<figcaption>How a <strong>step</strong> moves</figcaption>\n</figure>\n"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got, _ := (MD{}).HTML(`<img src="assets/steps.svg" alt="x">`); got != "" {
		t.Errorf("an <img> of no drawing the page has shows %q", got)
	}
}

func TestTablesAndCodeAreNoTabStopsUntilTheyScroll(t *testing.T) {
	got, _ := MD{}.HTML("| a |\n|---|\n| b |\n\n```toml\nx = 1\n```\n\n```\nplain\n```\n")
	if strings.Contains(got, "tabindex") || strings.Contains(got, "aria-label") || strings.Contains(got, "role=") {
		t.Errorf("the markup itself makes a stop or a region, which only the script does once a box scrolls: %q", got)
	}
	for _, want := range []string{`<div class="tablewrap"><table>`, `<pre><code class="language-toml">`, "<pre><code>plain"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in %q", want, got)
		}
	}
}

func TestPageFoldsGroupsAndLinksSections(t *testing.T) {
	page := Page(Doc{
		Links: []Link{{Label: "Glossary", Href: "#b"}},
		Nav: []Nav{
			{Label: "Guide", Sub: []Nav{{Label: "Start", Sub: []Nav{{ID: "a", Label: "A"}}}}},
			{Label: "Rules", Closed: true, Sub: []Nav{{ID: "b", Label: "B"}}},
		},
		Blocks: []Block{{ID: "a", Title: "A"}, {ID: "b", Title: "B"}},
	})
	for _, want := range []string{
		`<nav class="links" aria-label="Shortcuts"><a href="#b">Glossary</a></nav>`,
		"<p class=\"part\">Guide</p>\n<details class=\"group\" data-group=\"Start\" open>\n<summary>Start</summary>",
		"<details class=\"group\" data-group=\"Rules\">\n<summary>Rules</summary>",
		`<a class="next" rel="next" href="#b"><span>Next</span>B</a>`,
		`<a class="prev" rel="prev" href="#a"><span>Previous</span>A</a>`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page has no %q", want)
		}
	}
	if strings.Contains(page, `rel="prev" href="#b"`) || strings.Contains(page, `href="#a"><span>Next`) {
		t.Error("a section links back to itself or past the ends")
	}
}
