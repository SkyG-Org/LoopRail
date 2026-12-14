package optools

import (
	"context"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/askhuman"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/scripting"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

func TestNamesAreTheTicketsTools(t *testing.T) {
	want := []string{
		"run.status", "run.events", "run.question", "run.capacity", "run.inputs", "run.outputs", "run.file", "run.brief",
		"run.progress", "run.timing", "run.eta", "step.activity", "run.limits", "run.outline",
		"log.read", "log.search", "log.summary", "log.fix",
		"fs.glob", "fs.grep", "fs.tree", "fs.stat", "fs.read",
		"os.processes", "os.resources", "os.which", "os.env_names",
		"git.status", "git.log", "git.diff", "git.show", "git.blame", "git.grep", "git.ls_files", "git.branches", "git.worktrees", "git.state",
		"session.transcript", "notes.read", "notes.write", "notes.title", "status.post", "report.post", "script.write", "script.run", "script.list",
		"propose.answer", "propose.value", "propose.fix_step", "propose.loop_change", "request_access", "give_up", "respond",
		"operator.request_command", "operator.command_result",
	}
	if got := Names(true); !slices.Equal(got, want) {
		t.Errorf("Names(true) = %v\nwant %v", got, want)
	}
	noGit := slices.DeleteFunc(slices.Clone(want), func(n string) bool { return strings.HasPrefix(n, "git.") })
	if got := Names(false); !slices.Equal(got, noGit) {
		t.Errorf("Names(false) = %v\nwant %v", got, noGit)
	}
	if got := Name("git.ls_files"); got != "git_ls_files" {
		t.Errorf("Name(git.ls_files) = %q", got)
	}
}

func TestServerListsItsTools(t *testing.T) {
	for _, git := range []bool{false, true} {
		f := newFixture(t)
		if git {
			gitInit(t, f.project)
		}
		c := connect(t, f.runDir)
		if c.srv.Git() != git {
			t.Errorf("git %v: Git() = %v", git, c.srv.Git())
		}
		res, err := c.sess.ListTools(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		var got, want []string
		for _, tool := range res.Tools {
			got = append(got, tool.Name)
		}
		for _, n := range Names(git) {
			want = append(want, Name(n))
		}
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("git %v: tools %v\nwant %v", git, got, want)
		}
		for _, tool := range res.Tools {
			if strings.Contains(tool.Name, "_") && !strings.Contains(tool.Description, "written _") &&
				!slices.Contains([]string{"request_access", "give_up"}, tool.Name) {
				t.Errorf("%s does not say its dot is written _: %s", tool.Name, tool.Description)
			}
		}
	}
}

func TestNewNeedsARunRecord(t *testing.T) {
	if _, err := New(t.Context(), t.TempDir()); err == nil {
		t.Error("New on a folder with no state.json did not fail")
	}
}

func TestRunTools(t *testing.T) {
	f := newFixture(t)
	c := connect(t, f.runDir)

	var status statusOut
	c.call("run.status", map[string]any{"limit": 1}, &status)
	if status.Looprail != "loop" || status.Total != 2 || len(status.Steps) != 1 || status.Next != 1 {
		t.Fatalf("run.status page 1 = %+v", status)
	}
	code := status.Steps[0]
	if code.Name != "code" || code.Status != "failed" || code.Error != "the agent stopped" || code.Elapsed != 90 ||
		code.Note != "It stopped early." || code.Tokens.In != 1200 {
		t.Errorf("run.status code = %+v", code)
	}
	c.call("run.status", map[string]any{"offset": 1}, &status)
	if len(status.Steps) != 1 || status.Steps[0].Name != "test" || status.Next != 0 || status.Steps[0].Accepted == nil {
		t.Errorf("run.status page 2 = %+v", status)
	}

	var events eventsOut
	c.call("run.events", map[string]any{"limit": 2}, &events)
	if len(events.Events) != 2 || events.Events[1].Kind != "question" || events.Older == "" || events.Newer != "" {
		t.Fatalf("run.events newest = %+v", events)
	}
	first := events.Events[0].ID
	c.call("run.events", map[string]any{"before": first}, &events)
	if len(events.Events) != 1 || events.Events[0].Text != "running" {
		t.Errorf("run.events before = %+v", events)
	}
	c.call("run.events", map[string]any{"kind": "question"}, &events)
	if len(events.Events) != 1 {
		t.Errorf("run.events kind = %+v", events)
	}

	var q questionOut
	c.call("run.question", nil, &q)
	if len(q.Open) != 1 || q.Open[0].ID != "1-1" || q.Open[0].Failure.Summary != "The tests were never run." ||
		!slices.Contains(q.Open[0].Choices, "feedback") {
		t.Errorf("run.question = %+v", q)
	}

	var capacity capacityOut
	c.call("run.capacity", nil, &capacity)
	if capacity.Limits["agent"].InUse != 1 || !slices.Equal(capacity.Pending, []string{"test"}) {
		t.Errorf("run.capacity = %+v", capacity)
	}

	var values valuesOut
	c.call("run.inputs", map[string]any{"limit": 1}, &values)
	if values.Total != 2 || len(values.Values) != 1 || values.Values[0].Name != "issue" || values.Next != 1 {
		t.Errorf("run.inputs = %+v", values)
	}
	c.call("run.outputs", map[string]any{"step": "code"}, &values)
	if len(values.Values) != 1 || values.Values[0].Name != "summary" {
		t.Errorf("run.outputs = %+v", values)
	}
	if msg := c.fails("run.outputs", map[string]any{"step": "nope"}); !strings.Contains(msg, "code, test") {
		t.Errorf("run.outputs of no step: %s", msg)
	}

	var file fileOut
	c.call("run.file", nil, &file)
	if file.Total != 3 || file.Lines.Lines[1].Text != `spec_version = "1.0.0"` || file.Changed {
		t.Errorf("run.file = %+v", file)
	}
	writeFile(t, filepath.Join(f.project, fixtureFile), fixtureLoop+"# edited\n")
	c.call("run.file", nil, &file)
	if !file.Changed {
		t.Error("run.file does not see the file changed")
	}

	var brief briefOut
	c.call("run.brief", map[string]any{"step": "code", "from": 2}, &brief)
	if len(brief.Lines.Lines) != 1 || brief.Lines.Lines[0] != (Line{N: 2, Text: "Run the tests."}) {
		t.Errorf("run.brief = %+v", brief)
	}
}

func TestLogTools(t *testing.T) {
	f := newFixture(t)
	c := connect(t, f.runDir)

	var page logOut
	c.call("log.read", map[string]any{"step": "code", "max": 500}, &page)
	if page.Total != codeLines+1 || len(page.Lines.Lines) != 500 || page.Next != 501 || page.More == "" {
		t.Fatalf("log.read page 1: total %d, %d lines, next %d", page.Total, len(page.Lines.Lines), page.Next)
	}
	if l := page.Lines.Lines[0]; l.N != 1 || !strings.HasSuffix(l.Text, "agent message: line 1") {
		t.Errorf("log.read line 1 = %+v", l)
	}
	c.call("log.read", map[string]any{"step": "code", "from": page.Next}, &page)
	if len(page.Lines.Lines) != codeLines+1-500 || page.Next != 0 ||
		!strings.HasSuffix(page.Lines.Lines[len(page.Lines.Lines)-1].Text, "FAIL: fixture missing") {
		t.Errorf("log.read page 2 = %+v", page)
	}
	if msg := c.fails("log.read", map[string]any{"step": "code", "max": 501}); !strings.Contains(msg, "500") {
		t.Errorf("log.read of 501 lines: %s", msg)
	}
	if msg := c.fails("log.read", map[string]any{"step": "code", "loop": 3}); !strings.Contains(msg, "loop 0") {
		t.Errorf("log.read of a loop with no log: %s", msg)
	}

	var found searchOut
	c.call("log.search", map[string]any{"step": "code", "pattern": `^line 5\d$`, "max": 4}, &found)
	if len(found.Matches) != 4 || found.Matches[0].N != 50 || found.Matches[0].Step != "code" || found.Next != 4 {
		t.Fatalf("log.search = %+v", found)
	}
	c.call("log.search", map[string]any{"pattern": `(?i)fail:`}, &found)
	if len(found.Matches) != 1 || found.Matches[0].N != codeLines+1 || found.Next != 0 {
		t.Errorf("log.search of every step = %+v", found)
	}
	c.fails("log.search", map[string]any{"pattern": `(`})

	var summary summaryOut
	c.call("log.summary", map[string]any{"step": "code"}, &summary)
	if len(summary.Summaries) != 2 || summary.Summaries[1].From != "steps/code/0/failure-summary.md" ||
		!strings.Contains(summary.Summaries[1].Text, "never run") {
		t.Errorf("log.summary = %+v", summary)
	}

	c.call("log.fix", map[string]any{"n": 1}, &page)
	if page.Step != "fix-1" || len(page.Lines.Lines) != 1 || !strings.Contains(page.Lines.Lines[0].Text, "cp testdata") {
		t.Errorf("log.fix = %+v", page)
	}

	c.call("session.transcript", map[string]any{"step": "code", "max": 500}, &page)
	if page.Total != codeLines+1-codeLines/10 {
		t.Errorf("session.transcript holds %d lines, want the agent's %d", page.Total, codeLines+1-codeLines/10)
	}
	for _, l := range page.Lines.Lines {
		if !strings.Contains(l.Text, " agent ") {
			t.Fatalf("session.transcript holds %q", l.Text)
		}
	}
}

func joinText(l Lines) string {
	var b strings.Builder
	for _, line := range l.Lines {
		b.WriteString(line.Text + "\n")
	}
	return b.String()
}

func TestNotesTools(t *testing.T) {
	f := newFixture(t)
	c := connect(t, f.runDir)
	args := map[string]any{"step": "code", "text": "It stopped.", "issues": []string{"no tests"}}
	if msg := c.fails("notes.write", args); !strings.Contains(msg, "no operator turn") {
		t.Errorf("notes.write with no turn: %s", msg)
	}
	turn := startTurn(t, f.runDir, operator.TurnNote)
	c.call("notes.write", args, nil)
	c.call("notes.write", map[string]any{"text": "The run started."}, nil)
	b, err := os.ReadFile(filepath.Join(f.runDir, "operator", "notes.md"))
	if err != nil || !strings.Contains(string(b), "## step code\n\nIt stopped.\n\nIssues seen:\n\n- no tests\n") {
		t.Errorf("notes.md = %q, %v", b, err)
	}
	entries := journal(t, f.runDir, turn)
	if len(entries) != 2 || entries[0].Kind != operator.EntryNote || entries[0].Note.Step != "code" || entries[1].Note.Step != "" {
		t.Errorf("journal = %+v", entries)
	}
	var notes notesOut
	c.call("notes.read", nil, &notes)
	if notes.Total != 2 || notes.Notes[0].Issues[0] != "no tests" {
		t.Errorf("notes.read = %+v", notes)
	}
}

// TestNotesTitleSetsAndReplacesTheTitle leaves the cut and the control
// characters to the operator package's TestTitleIsSetReplacedAndCut and
// TestTitleDropsControlCharacters, and checks what the tool adds: the
// refusal with no turn, the path it answers with, and a journal entry per
// title holding the cleaned text.
func TestNotesTitleSetsAndReplacesTheTitle(t *testing.T) {
	f := newFixture(t)
	c := connect(t, f.runDir)
	if msg := c.fails("notes.title", map[string]any{"title": "x"}); !strings.Contains(msg, "no operator turn") {
		t.Errorf("notes.title with no turn: %s", msg)
	}
	turn := startTurn(t, f.runDir, operator.TurnNote)
	var out titleOut
	c.call("notes.title", map[string]any{"title": " Fix flaky\ntrail test "}, &out)
	if out.Title != "Fix flaky trail test" || out.Path != "operator/title.txt" {
		t.Errorf("notes.title = %+v", out)
	}
	c.call("notes.title", map[string]any{"title": "Issue #1"}, &out)
	if out.Title != "Issue #1" {
		t.Errorf("notes.title again = %+v", out)
	}
	b, err := os.ReadFile(filepath.Join(f.runDir, "operator", "title.txt"))
	if err != nil || string(b) != "Issue #1\n" {
		t.Errorf("title.txt = %q, %v", b, err)
	}
	entries := journal(t, f.runDir, turn)
	if len(entries) != 2 || entries[0].Kind != operator.EntryTitle || entries[0].Title.Text != "Fix flaky trail test" || entries[1].Title.Text != "Issue #1" {
		t.Errorf("journal = %+v", entries)
	}
	if msg := c.fails("notes.title", map[string]any{"title": " "}); !strings.Contains(msg, "needs text") {
		t.Errorf("an empty title: %s", msg)
	}
}

// While a person's title stands, notes.title writes nothing, records no
// title in the journal, and answers that a person set the title, with it;
// once the person's title is cleared it sets the title again.
func TestNotesTitleLeavesAPersonsTitleAlone(t *testing.T) {
	f := newFixture(t)
	c := connect(t, f.runDir)
	turn := startTurn(t, f.runDir, operator.TurnNote)
	if err := os.WriteFile(filepath.Join(f.runDir, rundir.TitleFile), []byte("Ship the release\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out titleOut
	c.call("notes.title", map[string]any{"title": "Fix flaky trail test"}, &out)
	if out.Title != "Ship the release" || out.Path != "" || !strings.Contains(out.Done, "a person set the run's title") {
		t.Errorf("notes.title over a person's title = %+v", out)
	}
	if _, err := os.Stat(filepath.Join(f.runDir, "operator", "title.txt")); !os.IsNotExist(err) {
		t.Errorf("notes.title wrote title.txt over a person's title: %v", err)
	}
	if entries := journal(t, f.runDir, turn); len(entries) != 0 {
		t.Errorf("journal = %+v", entries)
	}
	if err := os.Remove(filepath.Join(f.runDir, rundir.TitleFile)); err != nil {
		t.Fatal(err)
	}
	c.call("notes.title", map[string]any{"title": "Fix flaky trail test"}, &out)
	if out.Title != "Fix flaky trail test" || out.Path != "operator/title.txt" || out.Done != "" {
		t.Errorf("notes.title once the person's title was cleared = %+v", out)
	}
}

// TestTheToolsHideTheSecretsTheyAreGiven gives the server a secret as the
// run's operator does, and finds it hidden in the note, the proposal and the
// response the tools write.
func TestTheToolsHideTheSecretsTheyAreGiven(t *testing.T) {
	t.Setenv("OPTOOLS_TOKEN", "s3cret-value")
	t.Setenv(operator.SecretsEnv, "OPTOOLS_TOKEN")
	f := newFixture(t)
	c := connect(t, f.runDir)
	turn := startTurn(t, f.runDir, operator.TurnInvestigation)
	c.call("notes.write", map[string]any{"step": "code", "text": "It sent s3cret-value.", "issues": []string{"leaks s3cret-value"}}, nil)
	c.call("notes.title", map[string]any{"title": "Log in with s3cret-value"}, nil)
	c.call("propose.fix_step", map[string]any{"kind": "shell", "description": "Log in with s3cret-value.", "run": []string{"login s3cret-value"}}, nil)
	c.call("respond", map[string]any{"what_happened": "It sent s3cret-value.", "likely_cause": "s3cret-value is in the brief.", "how_sure": "high"}, nil)
	for _, rel := range []string{"notes.md", "title.txt", "proposals/1.toml", filepath.Join("turns", strconv.Itoa(turn.N), "journal.jsonl")} {
		b, err := os.ReadFile(filepath.Join(f.runDir, "operator", rel))
		if err != nil || strings.Contains(string(b), "s3cret-value") || !strings.Contains(string(b), "[env.OPTOOLS_TOKEN]") {
			t.Errorf("%s = %q, %v", rel, b, err)
		}
	}
}

func TestScriptTools(t *testing.T) {
	t.Setenv("OPTOOLS_TOKEN", "s3cret-value")
	t.Setenv("OPTOOLS_QUOTED", "q\"b\\c'\nd")
	t.Setenv(operator.SecretsEnv, "OPTOOLS_TOKEN,OPTOOLS_QUOTED")
	f := newFixture(t)
	c := connect(t, f.runDir)
	turn := startTurn(t, f.runDir, operator.TurnInvestigation)

	var written scriptWriteOut
	c.call("script.write", map[string]any{"name": "bad", "source": "def main(input):\n    return (\n"}, &written)
	if written.Valid || len(written.Problems) == 0 || written.Problems[0].Line != 3 || written.Problems[0].Column == 0 {
		t.Errorf("script.write of a syntax error = %+v", written)
	}
	if _, err := os.Stat(filepath.Join(f.runDir, "operator", "scripts", "bad.star")); err == nil {
		t.Error("script.write saved a script that is not valid")
	}

	src := "def main(input):\n    print(\"counting\")\n    return {\"n\": len(input[\"lines\"]), \"big\": 12345678901}\n"
	c.call("script.write", map[string]any{"name": "count", "source": src}, &written)
	if !written.Valid || written.Path != "operator/scripts/count.star" {
		t.Fatalf("script.write = %+v", written)
	}
	var ran struct {
		Run    int             `json:"run"`
		Value  json.RawMessage `json:"value"`
		Prints []string        `json:"prints"`
		Steps  uint64          `json:"steps"`
		Error  *scriptError    `json:"error"`
	}
	c.call("script.run", map[string]any{"name": "count", "input": map[string]any{"lines": []string{"a", "b"}}}, &ran)
	if ran.Run != 1 || string(ran.Value) != `{"big":12345678901,"n":2}` || !slices.Equal(ran.Prints, []string{"counting"}) || ran.Steps == 0 {
		t.Errorf("script.run = %+v, value %s", ran, ran.Value)
	}
	folder, _ := operator.Open(f.runDir)
	rec, err := folder.ReadScriptRun("count", 1)
	if err != nil || string(rec.Result) != `{"big":12345678901,"n":2}` || !strings.Contains(string(rec.Input), `"lines"`) {
		t.Errorf("scripts/count.1.json = %+v, %v", rec, err)
	}

	// A script saved with a secret keeps it hidden on disk and runs with
	// its value; an [env.X] for no secret stays as written.
	src = "def main(input):\n    print(\"s3cret-value\")\n    return {\"n\": len(\"s3cret-value\"), \"same\": \"[env.OPTOOLS_TOKEN]\" == \"s3cret-value\", \"other\": \"[env.NOT_SECRET]\"}\n"
	c.call("script.write", map[string]any{"name": "secret", "source": src}, &written)
	if b, err := os.ReadFile(filepath.Join(f.runDir, "operator", "scripts", "secret.star")); err != nil ||
		strings.Contains(string(b), "s3cret-value") || !strings.Contains(string(b), "[env.OPTOOLS_TOKEN]") {
		t.Errorf("scripts/secret.star = %q, %v", b, err)
	}
	raw, isErr := c.try("script.run", map[string]any{"name": "secret"})
	ran.Prints = nil
	if err := json.Unmarshal([]byte(raw), &ran); isErr || err != nil || string(ran.Value) != `{"n":12,"other":"[env.NOT_SECRET]","same":true}` || !slices.Equal(ran.Prints, []string{"[env.OPTOOLS_TOKEN]"}) || strings.Contains(raw, "s3cret-value") {
		t.Errorf("script.run of a script with a secret = %s", raw)
	}
	if b, err := os.ReadFile(filepath.Join(f.runDir, "operator", "scripts", "secret.1.json")); err != nil || strings.Contains(string(b), "s3cret-value") {
		t.Errorf("scripts/secret.1.json = %q, %v", b, err)
	}

	// A secret with quotes, a backslash and a line break is escaped for the
	// string literal it lands in, in either quote, so it compiles and holds
	// the value exactly.
	src = "def main(input):\n    a, b = \"[env.OPTOOLS_QUOTED]\", '[env.OPTOOLS_QUOTED]'\n    return {\"n\": len(a), \"lines\": len(a.split(\"\\n\")), \"same\": a == b}\n"
	c.call("script.write", map[string]any{"name": "quoted", "source": src}, &written)
	raw, isErr = c.try("script.run", map[string]any{"name": "quoted"})
	ran.Prints = nil
	if err := json.Unmarshal([]byte(raw), &ran); isErr || err != nil || string(ran.Value) != `{"lines":2,"n":8,"same":true}` {
		t.Errorf("script.run of a script with a quoted secret = %s", raw)
	}

	c.srv.scriptOpts = []scripting.Option{scripting.WithMaxSteps(1000)}
	c.call("script.write", map[string]any{"name": "spin", "source": "def main(input):\n    n = 0\n    for i in range(1000000):\n        n += i\n    return n\n"}, nil)
	c.call("script.run", map[string]any{"name": "spin"}, &ran)
	if ran.Error == nil || ran.Error.Limit != scripting.LimitSteps || ran.Error.Kind != "limit" || ran.Run != 1 {
		t.Errorf("script.run over the step limit = %+v", ran)
	}
	if rec, err := folder.ReadScriptRun("spin", 1); err != nil || !strings.Contains(rec.Error, "steps") {
		t.Errorf("scripts/spin.1.json = %+v, %v", rec, err)
	}

	var list scriptsOut
	c.call("script.list", nil, &list)
	want := []operator.Script{{Name: "count", Runs: []int{1}}, {Name: "quoted", Runs: []int{1}}, {Name: "secret", Runs: []int{1}}, {Name: "spin", Runs: []int{1}}}
	if !reflect.DeepEqual(list.Scripts, want) {
		t.Errorf("script.list = %+v", list.Scripts)
	}
	var kinds []operator.EntryKind
	for _, e := range journal(t, f.runDir, turn) {
		kinds = append(kinds, e.Kind)
	}
	if want := []operator.EntryKind{operator.EntryScriptWritten, operator.EntryScriptRun, operator.EntryScriptWritten, operator.EntryScriptRun,
		operator.EntryScriptWritten, operator.EntryScriptRun, operator.EntryScriptWritten, operator.EntryScriptRun}; !slices.Equal(kinds, want) {
		t.Errorf("journal kinds = %v, want %v", kinds, want)
	}
	c.fails("script.run", map[string]any{"name": "missing"})
	c.fails("script.write", map[string]any{"name": "../x", "source": "def main(input):\n    return 1\n"})
}

// TestAnEmptySecretIsNamed runs a script that uses a secret set to empty
// twice, and finds it named once with a warning that the script ran without
// it, and no warning for a script whose secrets all have a value. A fix step
// that reads it, and one that is unset, has them named the same way.
func TestAnEmptySecretIsNamed(t *testing.T) {
	t.Setenv("OPTOOLS_TOKEN", "s3cret-value")
	t.Setenv("OPTOOLS_EMPTY", "")
	t.Setenv(operator.SecretsEnv, "OPTOOLS_TOKEN,OPTOOLS_EMPTY,OPTOOLS_UNSET")
	f := newFixture(t)
	c := connect(t, f.runDir)
	startTurn(t, f.runDir, operator.TurnInvestigation)

	src := "def main(input):\n    return len(\"[env.OPTOOLS_EMPTY]\" + '[env.OPTOOLS_EMPTY]' + \"[env.OPTOOLS_TOKEN]\")\n"
	c.call("script.write", map[string]any{"name": "empty", "source": src}, nil)
	var ran scriptRunOut
	c.call("script.run", map[string]any{"name": "empty"}, &ran)
	if !slices.Equal(ran.EmptySecrets, []string{"OPTOOLS_EMPTY"}) || !strings.Contains(ran.Warning, "ran without") {
		t.Errorf("script.run with an empty secret = %+v", ran)
	}

	c.call("script.write", map[string]any{"name": "full", "source": "def main(input):\n    return len(\"[env.OPTOOLS_TOKEN]\")\n"}, nil)
	if raw, isErr := c.try("script.run", map[string]any{"name": "full"}); isErr || strings.Contains(raw, "empty_secrets") || strings.Contains(raw, "warning") {
		t.Errorf("script.run with no empty secret = %s", raw)
	}

	var proposed fixOut
	c.call("propose.fix_step", map[string]any{"kind": "shell", "description": "d",
		"run": []string{"login '[env.OPTOOLS_EMPTY]' s3cret-value $OPTOOLS_UNSET", "echo \"${OPTOOLS_EMPTY:-x}\""}}, &proposed)
	if !slices.Equal(proposed.EmptySecrets, []string{"OPTOOLS_EMPTY", "OPTOOLS_UNSET"}) || !strings.Contains(proposed.Warning, "runs without") {
		t.Errorf("propose.fix_step with empty secrets = %+v", proposed)
	}
}

func TestProposeTools(t *testing.T) {
	f := newFixture(t)
	c := connect(t, f.runDir)
	turn := startTurn(t, f.runDir, operator.TurnInvestigation)

	if msg := c.fails("propose.answer", map[string]any{"choice": "fix"}); !strings.Contains(msg, "retry, skip, stop, feedback, ask") {
		t.Errorf("propose.answer fix: %s", msg)
	}
	c.call("propose.answer", map[string]any{"choice": "retry", "text": "after the fix", "evidence": []string{"line 601"}}, nil)

	fix := map[string]any{"kind": "shell", "description": "Copy the fixture.", "run": []string{"cp testdata/fixture.json .tmp/"}}
	var proposed fixOut
	c.call("propose.fix_step", fix, &proposed)
	if proposed.N != 1 || proposed.Path != "operator/proposals/1.toml" {
		t.Errorf("propose.fix_step = %+v", proposed)
	}
	folder, _ := operator.Open(f.runDir)
	p, err := folder.ReadProposal(1)
	if err != nil || p.Kind != operator.ProposalShell || p.Commands[0] != "cp testdata/fixture.json .tmp/" {
		t.Errorf("proposals/1.toml = %+v, %v", p, err)
	}
	if msg := c.fails("propose.fix_step", fix); !strings.Contains(msg, "already proposed") {
		t.Errorf("a second propose.fix_step: %s", msg)
	}
	if msg := c.fails("propose.loop_change", map[string]any{"diff": "-a\n+b\n", "reason": "faster"}); !strings.Contains(msg, "reflection") {
		t.Errorf("propose.loop_change in an investigation: %s", msg)
	}
	c.fails("respond", map[string]any{"what_happened": "It failed."})

	var end endOut
	c.call("respond", map[string]any{"what_happened": "The test failed.", "likely_cause": "No fixture.", "how_sure": "high"}, &end)
	if !strings.Contains(end.Sections, "Access I did not have:\n- none\n") || !strings.Contains(end.Sections, "Recommended answer: retry, with: after the fix") ||
		!strings.Contains(end.Sections, "Fix step: 1") {
		t.Errorf("respond sections:\n%s", end.Sections)
	}
	entries := journal(t, f.runDir, turn)
	var kinds []operator.EntryKind
	for _, e := range entries {
		kinds = append(kinds, e.Kind)
	}
	if want := []operator.EntryKind{operator.EntryAnswer, operator.EntryFixProposal, operator.EntryResponse}; !slices.Equal(kinds, want) {
		t.Fatalf("journal kinds = %v, want %v", kinds, want)
	}
	if r := entries[2].Response; r.Answer != "retry" || r.Fix != 1 || r.HowSure != "high" {
		t.Errorf("response = %+v", r)
	}
	if msg := c.fails("give_up", map[string]any{"looked_at": []string{"the log"}}); !strings.Contains(msg, "already ended") {
		t.Errorf("give_up after respond: %s", msg)
	}

	// A new turn may propose a fix step of its own, and records access it
	// did not have in its response.
	turn = startTurn(t, f.runDir, operator.TurnInvestigation)
	c.call("propose.fix_step", fix, &proposed)
	if proposed.N != 2 {
		t.Errorf("the next turn's fix step is %d, want 2", proposed.N)
	}
	c.call("request_access", map[string]any{"what": "the CI logs", "why": "the test passes locally"}, nil)
	c.call("give_up", map[string]any{"looked_at": []string{"the log"}, "would_help": []string{"the CI logs"}}, &end)
	if !strings.Contains(end.Sections, "Access I did not have:\n- the CI logs: the test passes locally\n") {
		t.Errorf("give_up sections:\n%s", end.Sections)
	}
	if entries := journal(t, f.runDir, turn); entries[len(entries)-1].Kind != operator.EntryGiveUp {
		t.Errorf("journal = %+v", entries)
	}

	turn = startTurn(t, f.runDir, operator.TurnReflection)
	c.call("propose.loop_change", map[string]any{"diff": "-a\n+b\n", "reason": "faster"}, nil)
	if entries := journal(t, f.runDir, turn); len(entries) != 1 || entries[0].LoopChange.Reason != "faster" {
		t.Errorf("journal = %+v", entries)
	}
	c.fails("propose.answer", map[string]any{"choice": "retry"})
}

func TestProposeValueChecksTheValueAgainstTheQuestion(t *testing.T) {
	f := newFixture(t)
	c := connect(t, f.runDir)
	turn := startTurn(t, f.runDir, operator.TurnProposal)
	folder, _ := operator.Open(f.runDir)
	q := askhuman.Request{Prompt: "Ship it?", Kind: askhuman.KindConfirm}
	if err := folder.WriteQuestion(turn.N, q); err != nil {
		t.Fatal(err)
	}
	if msg := c.fails("propose.value", map[string]any{"value": "maybe"}); !strings.Contains(msg, "does not fit this confirm question") {
		t.Errorf("a value of the wrong shape: %s", msg)
	}
	if msg := c.fails("propose.answer", map[string]any{"choice": "retry"}); !strings.Contains(msg, "investigation") {
		t.Errorf("propose.answer in a proposal turn: %s", msg)
	}
	c.call("request_access", map[string]any{"what": "the plan"}, nil)
	c.call("propose.value", map[string]any{"value": "yes", "text": "ship", "evidence": []string{"the tests pass"}}, nil)
	if msg := c.fails("propose.value", map[string]any{"value": true}); !strings.Contains(msg, "already ended") {
		t.Errorf("a second propose.value: %s", msg)
	}
	entries := journal(t, f.runDir, turn)
	if len(entries) != 2 || entries[1].Kind != operator.EntryProposedAnswer || entries[1].Proposed.Value != true ||
		entries[1].Proposed.Text != "ship" || entries[1].Proposed.Evidence != "the tests pass" {
		t.Errorf("journal = %+v", entries)
	}

	turn = startTurn(t, f.runDir, operator.TurnProposal)
	if err := folder.WriteQuestion(turn.N, q); err != nil {
		t.Fatal(err)
	}
	c.call("give_up", map[string]any{"looked_at": []string{"the log"}}, nil)
	if entries := journal(t, f.runDir, turn); len(entries) != 1 || entries[0].Kind != operator.EntryGiveUp {
		t.Errorf("journal = %+v", entries)
	}
	startTurn(t, f.runDir, operator.TurnInvestigation)
	if msg := c.fails("propose.value", map[string]any{"value": true}); !strings.Contains(msg, "proposal") {
		t.Errorf("propose.value in an investigation: %s", msg)
	}
}

func TestToolsChangeNothingOutsideTheOperatorFolder(t *testing.T) {
	f := newFixture(t)
	worktrees(t, f)
	writeFile(t, filepath.Join(f.project, "src", "main.go"), "package main\n\nfunc main() { panic(1) }\n")
	operatorDir := filepath.Join(f.runDir, operator.Dir)
	before := tree(t, filepath.Dir(f.project), operatorDir)

	c := connect(t, f.runDir)
	startTurn(t, f.runDir, operator.TurnInvestigation)
	calls := []struct {
		name string
		args any
	}{
		{"run.status", nil}, {"run.events", nil}, {"run.question", nil}, {"run.capacity", nil}, {"run.inputs", nil},
		{"run.outputs", map[string]any{"step": "code"}}, {"run.file", nil}, {"run.brief", map[string]any{"step": "code"}},
		{"run.progress", nil}, {"run.timing", nil}, {"run.eta", nil}, {"step.activity", map[string]any{"step": "code"}}, {"run.limits", nil}, {"run.outline", nil},
		{"log.read", map[string]any{"step": "code"}}, {"log.search", map[string]any{"pattern": "line"}},
		{"log.summary", map[string]any{"step": "code"}}, {"log.fix", map[string]any{"n": 1}},
		{"fs.tree", map[string]any{"path": "src"}}, {"fs.read", map[string]any{"path": "src/main.go"}},
		{"fs.read", map[string]any{"path": "escape"}}, {"fs.glob", map[string]any{"pattern": "**/*.go"}},
		{"fs.grep", map[string]any{"pattern": "main"}}, {"fs.stat", map[string]any{"path": "escape"}},
		{"os.processes", nil}, {"os.resources", nil}, {"os.which", map[string]any{"name": "git"}}, {"os.env_names", nil},
		{"git.status", nil}, {"git.log", nil}, {"git.diff", nil}, {"git.show", map[string]any{"rev": "HEAD"}},
		{"git.blame", map[string]any{"path": "src/main.go"}}, {"git.grep", map[string]any{"pattern": "main"}},
		{"git.ls_files", nil}, {"git.branches", nil}, {"git.worktrees", nil}, {"git.state", nil},
		{"session.transcript", map[string]any{"step": "code"}},
		{"notes.write", map[string]any{"step": "code", "text": "x"}}, {"notes.read", nil},
		{"notes.title", map[string]any{"title": "x"}},
		{"script.write", map[string]any{"name": "s", "source": "def main(input):\n    return input\n"}},
		{"script.run", map[string]any{"name": "s", "input": []int{1}}}, {"script.list", nil},
		{"propose.answer", map[string]any{"choice": "skip"}},
		{"propose.fix_step", map[string]any{"kind": "agent", "description": "d", "brief": "b"}},
		{"propose.loop_change", map[string]any{"diff": "d", "reason": "r"}},
		{"request_access", map[string]any{"what": "w"}},
		{"respond", map[string]any{"what_happened": "w", "likely_cause": "c", "how_sure": "low"}},
		{"give_up", map[string]any{"looked_at": []string{"l"}}},
	}
	for _, wt := range []string{".worktrees/t", "../wt"} {
		calls = append(calls, []struct {
			name string
			args any
		}{
			{"fs.tree", map[string]any{"worktree": wt}}, {"fs.read", map[string]any{"worktree": wt, "path": "src/main.go"}},
			{"fs.grep", map[string]any{"worktree": wt, "pattern": "main"}},
			{"git.status", map[string]any{"worktree": wt}}, {"git.log", map[string]any{"worktree": wt}},
			{"git.diff", map[string]any{"worktree": wt}}, {"git.diff", map[string]any{"worktree": wt, "from": "main", "to": "HEAD"}},
			{"git.state", map[string]any{"worktree": wt}},
		}...)
	}
	for _, call := range calls {
		c.try(call.name, call.args)
	}
	startTurn(t, f.runDir, operator.TurnStatus)
	if text, isErr := c.try("status.post", map[string]any{"headline": "h", "confidence": "low"}); isErr {
		t.Errorf("status.post in a status turn: %s", text)
	}
	startTurn(t, f.runDir, operator.TurnReport)
	if text, isErr := c.try("report.post", map[string]any{"v": 1, "title": "t", "body": []any{}}); isErr {
		t.Errorf("report.post in a report turn: %s", text)
	}
	after := tree(t, filepath.Dir(f.project), operatorDir)
	for path, was := range before {
		if now, ok := after[path]; !ok {
			t.Errorf("%s was removed", path)
		} else if now != was {
			t.Errorf("%s changed: %s, now %s", path, was, now)
		}
	}
	for path := range after {
		if _, ok := before[path]; !ok {
			t.Errorf("%s was made", path)
		}
	}
	if _, err := os.Stat(filepath.Join(operatorDir, "proposals", "1.toml")); err != nil {
		t.Errorf("the calls wrote no proposal: %v", err)
	}
}

// TestAToolJournalsToItsSessionsTurn serves the tools of the session that
// SessionEnv names, marks a turn in it and another in a second session,
// and finds a note journalled to the server's own session's turn only.
func TestAToolJournalsToItsSessionsTurn(t *testing.T) {
	f := newFixture(t)
	t.Setenv(operator.SessionEnv, "7-2")
	folder, err := operator.Open(f.runDir)
	if err != nil {
		t.Fatal(err)
	}
	mine, err := folder.NewTurn(operator.TurnNote)
	if err != nil {
		t.Fatal(err)
	}
	other, err := folder.NewTurn(operator.TurnInvestigation)
	if err != nil {
		t.Fatal(err)
	}
	if err := folder.SetCurrent("7-2", mine); err != nil {
		t.Fatal(err)
	}
	if err := folder.SetCurrent("7-3", other); err != nil {
		t.Fatal(err)
	}
	c := connect(t, f.runDir)
	c.call("notes.write", map[string]any{"step": "code", "text": "It passed."}, nil)
	if entries := journal(t, f.runDir, mine); len(entries) != 1 || entries[0].Kind != operator.EntryNote {
		t.Errorf("the session's turn journalled %+v", entries)
	}
	if entries := journal(t, f.runDir, other); len(entries) != 0 {
		t.Errorf("the other session's turn journalled %+v", entries)
	}
}

// toolCalls are, for each tool, the arguments of a call with its defaults
// and of one with its largest page, on the large fixture. reads says the
// call must succeed.
var toolCalls = map[string]struct {
	defaults, most []map[string]any
	reads          bool
}{
	"run.status":          {defaults: []map[string]any{nil}, most: []map[string]any{{"limit": 200}}, reads: true},
	"run.events":          {defaults: []map[string]any{nil}, most: []map[string]any{{"limit": 200}}, reads: true},
	"run.question":        {defaults: []map[string]any{nil}, reads: true},
	"run.capacity":        {defaults: []map[string]any{nil}, reads: true},
	"run.inputs":          {defaults: []map[string]any{nil}, most: []map[string]any{{"limit": 200}}, reads: true},
	"run.outputs":         {defaults: []map[string]any{{"step": bigStep}, {"step": eachStep}}, most: []map[string]any{{"step": bigStep, "limit": 200}, {"step": eachStep, "limit": 200}}, reads: true},
	"run.file":            {defaults: []map[string]any{nil}, most: []map[string]any{{"max": 500}}, reads: true},
	"run.brief":           {defaults: []map[string]any{{"step": "code"}}, most: []map[string]any{{"step": "code", "max": 500}}, reads: true},
	"run.progress":        {defaults: []map[string]any{nil}, reads: true},
	"run.timing":          {defaults: []map[string]any{nil}, most: []map[string]any{{"limit": 200}}, reads: true},
	"run.eta":             {defaults: []map[string]any{nil}, reads: true},
	"step.activity":       {defaults: []map[string]any{{"step": noisyStep}}, reads: true},
	"run.limits":          {defaults: []map[string]any{nil}, reads: true},
	"run.outline":         {defaults: []map[string]any{nil}, most: []map[string]any{{"all": true}}, reads: true},
	"log.read":            {defaults: []map[string]any{{"step": noisyStep}}, most: []map[string]any{{"step": noisyStep, "max": 500}}, reads: true},
	"log.search":          {defaults: []map[string]any{{"pattern": "noise"}}, most: []map[string]any{{"pattern": "noise", "max": 200}}, reads: true},
	"log.summary":         {defaults: []map[string]any{{"step": "code"}}, reads: true},
	"log.fix":             {defaults: []map[string]any{{"n": 1}}, most: []map[string]any{{"n": 1, "max": 500}}, reads: true},
	"fs.glob":             {defaults: []map[string]any{{"pattern": "**"}}, most: []map[string]any{{"pattern": "**", "max": 200}}, reads: true},
	"fs.grep":             {defaults: []map[string]any{{"pattern": "b"}}, most: []map[string]any{{"pattern": "b", "max": 200, "context": 10}}, reads: true},
	"fs.tree":             {defaults: []map[string]any{nil, {"path": manyDir}}, most: []map[string]any{{"path": manyDir, "max": 200}, {"depth": 20, "max": 200}}, reads: true},
	"fs.stat":             {defaults: []map[string]any{{"path": bigFile}}, reads: true},
	"fs.read":             {defaults: []map[string]any{{"path": bigFile}}, most: []map[string]any{{"path": bigFile, "to": 500}, {"path": bigFile, "tail": 500}}, reads: true},
	"os.processes":        {defaults: []map[string]any{nil}, most: []map[string]any{{"max": 200}}, reads: true},
	"os.resources":        {defaults: []map[string]any{nil}, reads: true},
	"os.which":            {defaults: []map[string]any{{"name": "git"}}, reads: true},
	"os.env_names":        {defaults: []map[string]any{nil}, reads: true},
	"git.status":          {defaults: []map[string]any{nil}, most: []map[string]any{{"max": 500}}, reads: true},
	"git.log":             {defaults: []map[string]any{nil}, most: []map[string]any{{"n": 200, "stat": true, "max": 500}}, reads: true},
	"git.diff":            {defaults: []map[string]any{nil}, most: []map[string]any{{"max": 500}}, reads: true},
	"git.show":            {defaults: []map[string]any{{"rev": "HEAD"}, {"rev": "HEAD", "path": bigFile}}, most: []map[string]any{{"rev": "HEAD", "max": 500}}, reads: true},
	"git.blame":           {defaults: []map[string]any{{"path": bigFile}}, most: []map[string]any{{"path": bigFile, "to": 500}}, reads: true},
	"git.grep":            {defaults: []map[string]any{{"pattern": "b"}}, most: []map[string]any{{"pattern": "b", "max": 200}}, reads: true},
	"git.ls_files":        {defaults: []map[string]any{nil}, most: []map[string]any{{"others": true, "max": 500}}, reads: true},
	"git.branches":        {defaults: []map[string]any{nil}, most: []map[string]any{{"remote": true, "max": 200}}, reads: true},
	"git.worktrees":       {defaults: []map[string]any{nil}, most: []map[string]any{{"max": 200}}, reads: true},
	"git.state":           {defaults: []map[string]any{nil}, reads: true},
	"session.transcript":  {defaults: []map[string]any{{"step": noisyStep}}, most: []map[string]any{{"step": noisyStep, "max": 500}}, reads: true},
	"notes.read":          {defaults: []map[string]any{nil}, most: []map[string]any{{"limit": 200}}, reads: true},
	"notes.write":         {defaults: []map[string]any{{"text": "x"}}},
	"notes.title":         {defaults: []map[string]any{{"title": "x"}}},
	"status.post":         {defaults: []map[string]any{{"headline": "x", "confidence": "low"}}},
	"report.post":         {defaults: []map[string]any{{"v": 1, "title": "x", "body": []any{}}}},
	"script.write":        {defaults: []map[string]any{{"name": "s", "source": "def main(input):\n    return input\n"}}},
	"script.run":          {defaults: []map[string]any{{"name": bigScript}}, reads: true},
	"script.list":         {defaults: []map[string]any{nil}, most: []map[string]any{{"limit": 200}}, reads: true},
	"propose.answer":      {defaults: []map[string]any{{"choice": "retry"}}},
	"propose.value":       {defaults: []map[string]any{{"value": "x"}}},
	"propose.fix_step":    {defaults: []map[string]any{{"kind": "agent", "description": "d", "brief": "b"}}},
	"propose.loop_change": {defaults: []map[string]any{{"diff": "d", "reason": "r"}}},
	"request_access":      {defaults: []map[string]any{{"what": "w"}}},
	"give_up":             {defaults: []map[string]any{{"looked_at": []string{strings.Repeat("l", 100<<10)}}}},
	"respond":             {defaults: []map[string]any{{"what_happened": strings.Repeat("w", 100<<10), "likely_cause": "c", "how_sure": "low"}}},
}

// TestEveryToolResultFitsTheCap calls every tool on a run past every cap,
// with its defaults and with its largest page, and finds each result at
// most 64 KB of text.
func TestEveryToolResultFitsTheCap(t *testing.T) {
	f := newLargeFixture(t)
	c := connect(t, f.runDir)
	for _, name := range Names(true) {
		calls, ok := toolCalls[name]
		if !ok {
			t.Errorf("%s has no calls in toolCalls", name)
			continue
		}
		for _, args := range append(calls.defaults, calls.most...) {
			text, isErr := c.try(name, args)
			if calls.reads && isErr {
				t.Errorf("%s %v failed: %s", name, args, text)
			}
			if len(text) > maxResultBytes {
				t.Errorf("%s %v sent %d bytes", name, args, len(text))
			}
		}
	}
}

// TestAListStopsAtThePageCapAndSaysHowToGetTheRest pages through each long
// list of the paging fixture: a page stops at the cap and says how to get
// the rest, and following it returns every item exactly once. Each list
// runs in parallel on its own fixture, since every call adds a line to the
// turn's tools.jsonl.
func TestAListStopsAtThePageCapAndSaysHowToGetTheRest(t *testing.T) {
	type page struct {
		Total  int             `json:"total"`
		Steps  int             `json:"total_steps"`
		Next   int             `json:"next_offset"`
		More   string          `json:"more"`
		Values []valueView     `json:"values"`
		Status []stepView      `json:"steps"`
		Notes  []operator.Note `json:"notes"`
		List   []entryView     `json:"entries"`
		Op     map[string]any  `json:"operator"`
	}
	keys := func(p page) []string {
		var out []string
		for _, v := range p.Values {
			if v.Item != nil {
				out = append(out, strconv.Itoa(*v.Item))
			} else {
				out = append(out, v.Name)
			}
		}
		for _, s := range p.Status {
			out = append(out, s.Name)
		}
		for i, n := range p.Notes {
			out = append(out, strconv.Itoa(i)+n.Text[:20])
		}
		for _, e := range p.List {
			out = append(out, e.Name)
		}
		return out
	}
	for _, tc := range []struct {
		test, name string
		args       map[string]any
		// values is set for a list of values, one of which must be past
		// maxValueBytes, so the list still checks that a value is cut.
		values bool
	}{
		{"outputs", "run.outputs", map[string]any{"step": bigStep}, true},
		{"entries", "run.outputs", map[string]any{"step": eachStep}, true},
		{"inputs", "run.inputs", map[string]any{}, true},
		{"status", "run.status", map[string]any{}, false},
		{"notes", "notes.read", map[string]any{}, false},
		{"files", "fs.tree", map[string]any{"path": manyDir}, false},
	} {
		t.Run(tc.test, func(t *testing.T) {
			t.Parallel()
			c := connect(t, newPagingFixture(t).runDir)
			seen := map[string]int{}
			total, pages, cut := 0, 0, false
			for offset := 0; ; {
				args := maps.Clone(tc.args)
				args["offset"] = offset
				var p page
				c.call(tc.name, args, &p)
				pages++
				total = max(p.Total, p.Steps)
				if pages == 1 && (p.Next == 0 || p.More == "" || p.Next >= defaultItems) {
					t.Errorf("%s %v: the first page did not stop at the cap: next %d, more %q", tc.name, tc.args, p.Next, p.More)
				}
				if _, ok := p.Op["notes"]; ok {
					t.Errorf("run.status holds the operator's notes")
				}
				for _, v := range p.Values {
					if s, ok := v.Value.(string); ok && strings.Contains(s, "… (cut: ") {
						cut = true
					}
				}
				for _, k := range keys(p) {
					seen[k]++
				}
				if p.Next == 0 {
					break
				}
				if !strings.Contains(p.More, "offset = "+strconv.Itoa(p.Next)) {
					t.Errorf("%s: more %q, next %d", tc.name, p.More, p.Next)
				}
				offset = p.Next
			}
			if tc.values && !cut {
				t.Errorf("%s %v: no value is past %d bytes, so none was cut", tc.name, tc.args, maxValueBytes)
			}
			if tc.name == "notes.read" {
				// Notes are told apart by their place, which restarts each page.
				return
			}
			if len(seen) != total {
				t.Errorf("%s %v: %d items of %d in %d pages", tc.name, tc.args, len(seen), total, pages)
			}
			for k, n := range seen {
				if n != 1 {
					t.Errorf("%s: %s %d times", tc.name, k, n)
				}
			}
		})
	}

	t.Run("events", func(t *testing.T) {
		t.Parallel()
		f := newPagingFixture(t)
		c := connect(t, f.runDir)
		all, err := logs.Search(f.runDir, logs.Query{}, logs.OnlyProducer(logs.RunProducer))
		if err != nil {
			t.Fatal(err)
		}
		seen := map[string]int{}
		args := map[string]any{}
		for pages := 1; ; pages++ {
			var p eventsOut
			c.call("run.events", args, &p)
			if pages == 1 && (p.Older == "" || len(p.Events) >= defaultItems) {
				t.Errorf("run.events: the first page did not stop at the cap: %d events, older %q", len(p.Events), p.Older)
			}
			for _, e := range p.Events {
				seen[e.ID]++
			}
			if p.Older == "" {
				break
			}
			before, _, _ := strings.Cut(strings.TrimPrefix(p.Older, "call run_events with before = "), " ")
			args = map[string]any{"before": before}
		}
		if len(seen) != len(all.Records) {
			t.Errorf("run.events: %d events of %d", len(seen), len(all.Records))
		}
		for id, n := range seen {
			if n != 1 {
				t.Errorf("run.events: %s %d times", id, n)
			}
		}
	})
}

// TestTheBackstopCutsAResultPastTheCap serves a tool whose result is 200 KB
// and finds it sent cut, as text that ends with the cut line.
func TestTheBackstopCutsAResultPastTheCap(t *testing.T) {
	f := newFixture(t)
	c := connectWith(t, f.runDir, func(s *Server, m *mcp.Server) {
		typed(func(context.Context, struct{}) (any, error) {
			return map[string]string{"text": strings.Repeat("a", 200<<10)}, nil
		})(s, m, "huge", "A huge result.")
	})
	res, err := c.sess.CallTool(t.Context(), &mcp.CallToolParams{Name: "huge"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Content) != 1 || res.StructuredContent != nil || res.IsError {
		t.Fatalf("the result %+v", res)
	}
	text := res.Content[0].(*mcp.TextContent).Text
	if len(text) > maxResultBytes || !strings.HasSuffix(text, cutResult) || !strings.HasPrefix(text, `{"text":"aaa`) {
		t.Errorf("the result is %d bytes: %q…%q", len(text), text[:20], text[len(text)-100:])
	}
}

// TestAToolRecordsItsResultSize marks a turn, calls a tool that succeeds
// and one that fails, and finds a line of each in the turn's tools.jsonl;
// with no turn marked, a call writes nothing.
func TestAToolRecordsItsResultSize(t *testing.T) {
	f := newFixture(t)
	c := connect(t, f.runDir)
	c.call("run.status", nil, nil)
	if found, _ := filepath.Glob(filepath.Join(f.runDir, operator.Dir, "turns", "*", operator.ToolsFile)); len(found) != 0 {
		t.Errorf("a call with no turn wrote %v", found)
	}
	turn := startTurn(t, f.runDir, operator.TurnInvestigation)
	text, _ := c.try("run.status", nil)
	c.fails("run.outputs", map[string]any{"step": "nope"})
	b, err := os.ReadFile(filepath.Join(f.runDir, operator.Dir, "turns", strconv.Itoa(turn.N), operator.ToolsFile))
	if err != nil {
		t.Fatal(err)
	}
	var calls []operator.ToolCall
	for line := range strings.Lines(string(b)) {
		var call operator.ToolCall
		if err := json.Unmarshal([]byte(line), &call); err != nil {
			t.Fatal(err)
		}
		calls = append(calls, call)
	}
	if len(calls) != 2 || calls[0].Tool != "run_status" || calls[0].Bytes != len(text) || calls[0].FullBytes != len(text) || calls[0].Error ||
		calls[0].At.IsZero() || calls[1].Tool != "run_outputs" || !calls[1].Error || calls[1].Bytes == 0 {
		t.Errorf("tools.jsonl = %+v", calls)
	}

	f = newLargeFixture(t)
	c = connect(t, f.runDir)
	folder, _ := operator.Open(f.runDir)
	cur, err := folder.Current("")
	if err != nil {
		t.Fatal(err)
	}
	text, _ = c.try("script.run", map[string]any{"name": bigScript})
	b, err = os.ReadFile(filepath.Join(folder.TurnDir(cur.N), operator.ToolsFile))
	if err != nil {
		t.Fatal(err)
	}
	var call operator.ToolCall
	if err := json.Unmarshal(b, &call); err != nil || call.Bytes != len(text) || call.FullBytes != len(text) {
		t.Errorf("tools.jsonl of script.run = %s, sent %d bytes", b, len(text))
	}
}

// TestWrapUpClosesTheReadToolsButNotRespond marks a turn wrap_up and finds
// run.status closed, and notes.write, respond and give_up open.
func TestWrapUpClosesTheReadToolsButNotRespond(t *testing.T) {
	f := newFixture(t)
	c := connect(t, f.runDir)
	folder, _ := operator.Open(f.runDir)
	for _, end := range []string{"respond", "give_up"} {
		turn := startTurn(t, f.runDir, operator.TurnInvestigation)
		turn.WrapUp = true
		if err := folder.SetCurrent("", turn); err != nil {
			t.Fatal(err)
		}
		if msg := c.fails("run.status", nil); msg != wrapUpText {
			t.Errorf("run.status once wrapping up: %s", msg)
		}
		c.call("notes.write", map[string]any{"step": "code", "text": "It stopped."}, nil)
		args := map[string]any{"looked_at": []string{"the log"}}
		if end == "respond" {
			args = map[string]any{"what_happened": "It failed.", "likely_cause": "No fixture.", "how_sure": "high"}
		}
		c.call(end, args, nil)
	}
}

// worktrees makes the fixture's working folder a git repository with a
// worktree inside it, .worktrees/t on branch t, whose src/main.go changed,
// and one outside it, ../wt on branch wt, with a commit of its own. It
// returns the outside worktree's path.
func worktrees(t *testing.T, f fixture) string {
	t.Helper()
	gitInit(t, f.project)
	outside := filepath.Join(filepath.Dir(f.project), "wt")
	gitRun(t, f.project, "worktree", "add", "-q", "-b", "t", ".worktrees/t")
	gitRun(t, f.project, "worktree", "add", "-q", "-b", "wt", outside)
	writeFile(t, filepath.Join(f.project, ".worktrees", "t", "src", "main.go"), "package main\n\nfunc main() { panic(2) }\n")
	writeFile(t, filepath.Join(outside, "wt.txt"), "made in wt\n")
	gitRun(t, outside, "add", "wt.txt")
	gitRun(t, outside, "commit", "-q", "-m", "in wt")
	return outside
}

func TestGitToolsReadAListedWorktree(t *testing.T) {
	f := newFixture(t)
	outside := worktrees(t, f)
	c := connect(t, f.runDir)

	var out gitOut
	c.call("git.status", nil, &out)
	if text := joinText(out.Lines); strings.Contains(text, "src/main.go") || !strings.HasPrefix(text, "## main") || out.Worktree != "" {
		t.Errorf("git.status of the working folder %q:\n%s", out.Worktree, text)
	}
	c.call("git.status", map[string]any{"worktree": ".worktrees/t"}, &out)
	if text := joinText(out.Lines); !strings.Contains(text, " M src/main.go") || !strings.HasPrefix(text, "## t") || out.Worktree != ".worktrees/t" {
		t.Errorf("git.status of .worktrees/t %q:\n%s", out.Worktree, text)
	}
	c.call("git.diff", map[string]any{"worktree": ".worktrees/t"}, &out)
	if text := joinText(out.Lines); !strings.Contains(text, "+func main() { panic(2) }") {
		t.Errorf("git.diff of .worktrees/t:\n%s", text)
	}
	c.call("git.diff", nil, &out)
	if out.Total != 0 {
		t.Errorf("git.diff of the working folder: %+v", out)
	}

	c.call("git.log", map[string]any{"worktree": "../wt"}, &out)
	if len(out.Lines.Lines) != 2 || !strings.HasSuffix(out.Lines.Lines[0].Text, "\tin wt") || out.Worktree == "" || !strings.HasSuffix(out.Worktree, "wt") {
		t.Errorf("git.log of ../wt = %+v", out)
	}
	c.call("git.status", map[string]any{"worktree": outside}, &out)
	if text := joinText(out.Lines); !strings.HasPrefix(text, "## wt") {
		t.Errorf("git.status of %s:\n%s", outside, text)
	}
	c.call("git.log", nil, &out)
	if len(out.Lines.Lines) != 1 {
		t.Errorf("git.log of the working folder = %+v", out)
	}
}

func TestFsToolsReadAWorktreeOutsideTheWorkingFolder(t *testing.T) {
	f := newFixture(t)
	outside := worktrees(t, f)
	if err := os.Symlink(f.outside, filepath.Join(outside, "escape")); err != nil {
		t.Fatal(err)
	}
	c := connect(t, f.runDir)
	for _, name := range []string{"../wt", outside} {
		var tree treeOut
		c.call("fs.tree", map[string]any{"worktree": name, "depth": 1}, &tree)
		var names []string
		for _, e := range tree.Entries {
			names = append(names, e.Name)
		}
		if want := []string{".git", "escape", fixtureFile, "src/", "wt.txt"}; !slices.Equal(names, want) || tree.Worktree == "" {
			t.Errorf("fs.tree of %s = %v in %q, want %v", name, names, tree.Worktree, want)
		}
		for p, want := range map[string]string{"wt.txt": "made in wt", "escape": "outside", f.outside: "outside", "../project/src/main.go": "package main"} {
			var read readOut
			c.call("fs.read", map[string]any{"worktree": name, "path": p, "to": 1}, &read)
			if len(read.Lines.Lines) != 1 || read.Lines.Lines[0].Text != want {
				t.Errorf("fs.read of %s in %s = %+v, want %q", p, name, read, want)
			}
		}
	}
}

func TestAWorktreeIsAGitWorkTree(t *testing.T) {
	f := newFixture(t)
	worktrees(t, f)
	base := filepath.Dir(f.project)
	gone := filepath.Join(base, "gone")
	gitRun(t, f.project, "worktree", "add", "-q", "-b", "gone", gone)
	if err := os.RemoveAll(gone); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(base, filepath.Join(f.project, "parent")); err != nil {
		t.Fatal(err)
	}
	// git lists each worktree by its path with no symlink in it, the
	// pruned one not at all.
	real, err := filepath.EvalSymlinks(base)
	if err != nil {
		t.Fatal(err)
	}
	want := "is no git work tree; the working folder's worktrees are ., .worktrees/t, " + filepath.Join(real, "wt")
	c := connect(t, f.runDir)
	for _, name := range []string{"..", "parent", "../gone", gone, "nope"} {
		for _, tool := range []string{"fs.tree", "git.status"} {
			if msg := c.fails(tool, map[string]any{"worktree": name}); !strings.HasSuffix(msg, want) {
				t.Errorf("%s in %s: %s", tool, name, msg)
			}
		}
	}
	for _, name := range []string{"src", f.runDir, ".looprail/runs/loop-1"} {
		var out gitOut
		c.call("git.status", map[string]any{"worktree": name}, &out)
		if !strings.HasPrefix(joinText(out.Lines), "## main") {
			t.Errorf("git.status in %s = %+v", name, out)
		}
	}

	f = newFixture(t)
	other := filepath.Join(t.TempDir(), "other")
	writeFile(t, filepath.Join(other, fixtureFile), fixtureLoop)
	writeFile(t, filepath.Join(other, "src", "main.go"), "package other\n")
	gitInit(t, other)
	c = connect(t, f.runDir)
	if msg := c.fails("fs.tree", map[string]any{"worktree": ".worktrees/t"}); !strings.HasSuffix(msg, `".worktrees/t" is no git work tree`) {
		t.Errorf("a worktree with no git repository: %s", msg)
	}
	var read readOut
	c.call("fs.read", map[string]any{"worktree": other, "path": "src/main.go"}, &read)
	if read.Total != 1 || read.Worktree != other {
		t.Errorf("fs.read in a git work tree that is no worktree of the working folder = %+v", read)
	}
}

// With a step, notes.title titles that for_each item's run of a looprail
// step in its own operator folder, records the run it titles in the
// journal, leaves the run's own title alone, and leaves a person's title of
// that run alone too.
func TestNotesTitleTitlesALooprailStepsItemRun(t *testing.T) {
	f := newFixture(t)
	st, err := rundir.Read(f.runDir)
	if err != nil {
		t.Fatal(err)
	}
	st.Steps = append(st.Steps, engine.StepState{Name: "single-ticket", Kind: spec.KindLooprail, Status: engine.Running, Loops: 1,
		Items: []engine.ItemState{{Index: 0, Status: engine.Running}}})
	child := filepath.Join(f.runDir, "steps", "single-ticket", "1", "items", "0", "run")
	for dir, s := range map[string]rundir.State{f.runDir: st, child: {Looprail: "ticket-single", Inputs: map[string]any{"issue": 1563}}} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(s)
		if err := os.WriteFile(filepath.Join(dir, rundir.StateFile), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	c := connect(t, f.runDir)
	turn := startTurn(t, f.runDir, operator.TurnNote)
	var out titleOut
	c.call("notes.title", map[string]any{"title": "#1563", "step": "single-ticket[0]"}, &out)
	if out.Title != "#1563" || out.Path != "steps/single-ticket/1/items/0/run/operator/title.txt" {
		t.Errorf("notes.title of an item's run = %+v", out)
	}
	if got := rundir.RunTitle(child); got != "#1563" {
		t.Errorf("the item run's title = %q", got)
	}
	if _, err := os.Stat(filepath.Join(f.runDir, "operator", "title.txt")); !os.IsNotExist(err) {
		t.Errorf("titling an item's run wrote the run's own title: %v", err)
	}
	entries := journal(t, f.runDir, turn)
	if len(entries) != 1 || entries[0].Title.Text != "#1563" || entries[0].Title.Run != "single-ticket[0]" {
		t.Errorf("journal = %+v", entries)
	}
	if msg := c.fails("notes.title", map[string]any{"title": "x", "step": "code[0]"}); !strings.Contains(msg, "no looprail step") {
		t.Errorf("notes.title of an agent step: %s", msg)
	}
	// Titled again, as a run of waves on its next wave, the run takes the
	// new title, and the name shown for it changes with it.
	c.call("notes.title", map[string]any{"title": "wave 2", "step": "single-ticket[0]"}, &out)
	if runs := rundir.TitledRuns(f.runDir); out.Title != "wave 2" || len(runs) != 1 || runs[0].Shown != "single-ticket[wave 2]" {
		t.Errorf("notes.title again = %+v, the titled runs %+v", out, runs)
	}
	if err := os.WriteFile(filepath.Join(child, rundir.TitleFile), []byte("the login fix\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c.call("notes.title", map[string]any{"title": "#9", "step": "single-ticket[0]"}, &out)
	if out.Title != "the login fix" || out.Done == "" || rundir.RunTitle(child) != "the login fix" {
		t.Errorf("notes.title over a person's title of the item's run = %+v", out)
	}
}
