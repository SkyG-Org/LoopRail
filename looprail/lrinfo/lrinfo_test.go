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
spec_version = "1.0.0"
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
		`{"name":"slug","type":"string","description":"The slug.","required":true,"min_length":1,"max_length":40,"schema":{"maxLength":40,"minLength":1,"type":"string"}},` +
		`{"name":"count","type":"int","description":"The count.","required":false,"default":2,"min":1,"max":5,"schema":{"maximum":5,"minimum":1,"type":"integer"}},` +
		`{"name":"mode","type":"enum","description":"The mode.","required":false,"default":"a","values":["a","b"],"schema":{"enum":["a","b"],"type":"string"}}],` +
		`"Limits":[{"key":"agent.claude-agent-acp","max":2},{"key":"shell"}]}`
	if string(got) != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

func TestDescribeRefusesAnInvalidFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wf.toml")
	os.WriteFile(path, []byte("[metadata]\nspec_version = \"1.0.0\"\nname = \"x\"\n\n[[step.a]]\nkind = \"nope\"\ndescription = \"Runs a.\"\n"), 0o644)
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
	const doc = "## old title\n\nold text `old`\n\n### old heading\n\n- *old* [old](#old)\n\n```\nold\n```\n"
	rewrite := func(s string) string { return strings.ReplaceAll(s, "old", "new") }
	_, blocks := MD{Rewrite: rewrite}.Sections(doc)
	if len(blocks) != 1 || blocks[0].Title != "new title" || len(blocks[0].Sub) != 1 || blocks[0].Sub[0].Label != "new heading" {
		t.Fatalf("blocks %+v", blocks)
	}
	for _, want := range []string{
		"<p>new text <code>old</code></p>",
		`<h3 id="old-heading">new heading</h3>`,
		`<li><em>new</em> <a href="#old">new</a></li>`,
		"<pre><code>old</code></pre>",
	} {
		if !strings.Contains(blocks[0].HTML, want) {
			t.Errorf("no %q in %q", want, blocks[0].HTML)
		}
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
