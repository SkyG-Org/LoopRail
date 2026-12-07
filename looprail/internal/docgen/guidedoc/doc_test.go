package guidedoc

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/mcpserver"
)

// The marked copies of the examples are current. The reference pages are
// never written, and the guide, docs/looprail.html, is not committed, so
// neither is among the files.
func TestGeneratedGuideIsCurrent(t *testing.T) {
	t.Chdir("../../..")
	files, err := Files()
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range files {
		if strings.HasPrefix(path, ReferenceDir+"/") || path == PageFile {
			t.Errorf("Files holds %s, which is not committed", path)
		}
		got, err := os.ReadFile(path)
		if err != nil {
			t.Errorf("%s: %v; run go run ./cmd/looprail-gen from looprail/", path, err)
			continue
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s is out of date: run go run ./cmd/looprail-gen from looprail/", path)
		}
	}
}

// Adding a made-up event and a made-up tool argument adds the event's page,
// a line to the protocol's index and a row to the tool's page, changes no
// other page, and leaves every page within the limits.
func TestAMadeUpItemGrowsNoPagePastALimit(t *testing.T) {
	proto, err := events.Protocol()
	if err != nil {
		t.Fatal(err)
	}
	tools, err := mcpserver.Catalog()
	if err != nil {
		t.Fatal(err)
	}
	cmds := helpCommands(t)
	before, err := referencePages(tools, mcpserver.States(), proto, cmds)
	if err != nil {
		t.Fatal(err)
	}
	what := strings.Repeat("A made-up text of the longest a description may be. ", 4)[:200]
	madeUp := events.Message{Name: "made_up", Direction: events.DirEvent, Summary: "A made-up event happened.",
		Details: []string{what, what, what, what, what, what},
		Example: `{"event":"made_up","note":"x"}`,
		Fields:  []events.MessageField{{Name: "event", Type: "string", Description: "Always made_up."}, {Name: "note", Type: "string", Description: what}}}
	tools = slices.Clone(tools)
	tools[0].Args = append(slices.Clone(tools[0].Args), mcpserver.Arg{Name: "made_up", Type: "string", What: what})
	after, err := referencePages(tools, mcpserver.States(), append(slices.Clone(proto), madeUp), cmds)
	if err != nil {
		t.Fatalf("a made-up event or argument breaks a limit: %v", err)
	}
	changed := map[string]bool{
		filepath.Join(ReferenceDir, "protocol/events/made_up.md"): true,
		filepath.Join(ReferenceDir, "protocol/README.md"):         true,
		filepath.Join(ReferenceDir, "mcp", tools[0].Name+".md"):   true,
	}
	for path := range changed {
		if bytes.Equal(before[path], after[path]) {
			t.Errorf("%s did not change", path)
		}
	}
	if len(after) != len(before)+1 {
		t.Errorf("%d pages after, %d before", len(after), len(before))
	}
	for path, text := range before {
		if !changed[path] && !bytes.Equal(text, after[path]) {
			t.Errorf("%s changed", path)
		}
	}
}

// Every reference page has a place on the guide page, so a link to it
// resolves to an anchor, and one with none fails the build, as the
// telemetry page once did, which the first-run notice links to.
func TestEveryReferencePageHasAPlaceOnThePage(t *testing.T) {
	proto, err := events.Protocol()
	if err != nil {
		t.Fatal(err)
	}
	tools, err := mcpserver.Catalog()
	if err != nil {
		t.Fatal(err)
	}
	cmds := helpCommands(t)
	pages, err := referencePages(tools, mcpserver.States(), proto, cmds)
	if err != nil {
		t.Fatal(err)
	}
	files := pageFiles(tools, proto, cmds)
	if err := checkPlaced(pages, files); err != nil {
		t.Fatal(err)
	}
	delete(files, telemetryPage)
	if err := checkPlaced(pages, files); err == nil || !strings.Contains(err.Error(), "telemetry.md") {
		t.Errorf("with no place for the telemetry page, want an error naming it, got %v", err)
	}
}

func TestPageProblems(t *testing.T) {
	long := strings.Repeat("word ", 51)
	for _, tt := range []struct {
		name, text, want string
	}{
		{"a long page", strings.Repeat("a\n", 301), "301 lines, over 300"},
		{"a long cell", "| a | " + strings.Repeat("x", 301) + " |\n", "line 1: a table cell of 301 characters"},
		{"a long line", strings.Repeat("ab. ", 151) + "\n", "line 1: a line of 604 characters"},
		{"a long sentence", "Short. " + long + "end.\n", "line 1: a sentence of 52 words"},
		{"a long sentence in a cell", "| a | " + long + " |\n", "line 1: a sentence of 51 words"},
		{"fenced code", "```\n" + strings.Repeat("x", 700) + "\n```\n", ""},
		{"a short page", strings.Repeat("a\n", 300), ""},
	} {
		got := strings.Join(pageProblems(tt.text), "; ")
		if tt.want == "" && got != "" || !strings.Contains(got, tt.want) {
			t.Errorf("%s: want %q, got %q", tt.name, tt.want, got)
		}
	}
}

func TestEveryExampleLoads(t *testing.T) {
	t.Chdir("../../..")
	if err := loadExamples(); err != nil {
		t.Fatal(err)
	}
}

func TestShowFilesCopiesEachFileIn(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "ex"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ex", "a.toml"), []byte("a = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	doc := "Intro\n\n<!-- BEGIN generated file ex/a.toml -->\nstale\n<!-- END generated file ex/a.toml -->\n\nEnd\n"
	md := filepath.Join(dir, "doc.md")
	if err := os.WriteFile(md, []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := showFiles(md)
	if err != nil {
		t.Fatal(err)
	}
	want := "Intro\n\n<!-- BEGIN generated file ex/a.toml -->\n```toml\na = 1\n```\n<!-- END generated file ex/a.toml -->\n\nEnd\n"
	if string(got) != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if err := os.WriteFile(md, []byte("<!-- BEGIN generated file ex/a.toml -->\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := showFiles(md); err == nil {
		t.Error("a marker with no end is accepted")
	}
}

func TestThePageSplitsTheGuideFromTheSpec(t *testing.T) {
	t.Chdir("../../..")
	b, err := Page()
	if err != nil {
		t.Fatal(err)
	}
	page := string(b)
	guide, specPart, ok := strings.Cut(page, `<p class="part">Specification</p>`)
	if !ok || !strings.Contains(guide, `<p class="part">User guide</p>`) {
		t.Fatal("the contents have no User guide and Specification parts")
	}
	for _, id := range []string{"quickstart", "glossary", "install", "agent-setup"} {
		if !strings.Contains(guide, `href="#`+id+`"`) {
			t.Errorf("the user guide does not list the section %s", id)
		}
	}
	if !strings.Contains(specPart, `<details class="group" data-group="load-rules">`) {
		t.Error("the load rules are not folded")
	}
}
