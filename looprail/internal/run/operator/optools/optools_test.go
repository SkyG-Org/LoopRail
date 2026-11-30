package optools

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/askhuman"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/scripting"
)

func TestNamesAreTheTicketsTools(t *testing.T) {
	want := []string{
		"run.status", "run.events", "run.question", "run.capacity", "run.inputs", "run.outputs", "run.file", "run.brief",
		"log.read", "log.search", "log.summary", "log.fix",
		"repo.list", "repo.read", "repo.git_status", "repo.git_log", "repo.git_diff",
		"session.transcript", "notes.read", "notes.write", "notes.title", "script.write", "script.run", "script.list",
		"propose.answer", "propose.value", "propose.fix_step", "propose.loop_change", "request_access", "give_up", "respond",
	}
	if got := Names(true); !slices.Equal(got, want) {
		t.Errorf("Names(true) = %v\nwant %v", got, want)
	}
	noGit := slices.DeleteFunc(slices.Clone(want), func(n string) bool { return strings.HasPrefix(n, "repo.git_") })
	if got := Names(false); !slices.Equal(got, noGit) {
		t.Errorf("Names(false) = %v\nwant %v", got, noGit)
	}
	if got := Name("repo.git_status"); got != "repo_git_status" {
		t.Errorf("Name(repo.git_status) = %q", got)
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

func TestRepoTools(t *testing.T) {
	f := newFixture(t)
	c := connect(t, f.runDir)

	var list listOut
	c.call("repo.list", nil, &list)
	var names []string
	for _, e := range list.Entries {
		names = append(names, e.Name)
	}
	if want := []string{".looprail/", "briefs/", "escape", "inside", fixtureFile, "src/"}; !slices.Equal(names, want) {
		t.Errorf("repo.list = %v, want %v", names, want)
	}

	var read readOut
	c.call("repo.read", map[string]any{"path": "src/main.go", "from": 3, "to": 3}, &read)
	if len(read.Lines.Lines) != 1 || read.Lines.Lines[0] != (Line{N: 3, Text: "func main() {}"}) {
		t.Errorf("repo.read = %+v", read)
	}
	c.call("repo.read", map[string]any{"path": "inside"}, &read)
	if read.Total != 3 {
		t.Errorf("repo.read of a symlink inside = %+v", read)
	}
	for _, p := range []string{"../secret.txt", "src/../../secret.txt", "escape", f.outside} {
		if msg := c.fails("repo.read", map[string]any{"path": p}); strings.Contains(msg, "outside") {
			t.Errorf("repo.read %s read the file outside: %s", p, msg)
		}
	}
	c.fails("repo.list", map[string]any{"path": ".."})
	c.fails("repo.read", map[string]any{"path": "src/main.go", "from": 1, "to": 501})
}

func TestGitTools(t *testing.T) {
	f := newFixture(t)
	gitInit(t, f.project)
	writeFile(t, filepath.Join(f.project, "src", "main.go"), "package main\n\nfunc main() { panic(1) }\n")
	c := connect(t, f.runDir)

	var lines Lines
	c.call("repo.git_status", nil, &lines)
	text := joinText(lines)
	if !strings.Contains(text, " M src/main.go") {
		t.Errorf("repo.git_status:\n%s", text)
	}
	c.call("repo.git_log", nil, &lines)
	if len(lines.Lines) != 1 || !strings.HasSuffix(lines.Lines[0].Text, "\tfirst") {
		t.Errorf("repo.git_log = %+v", lines)
	}
	c.call("repo.git_diff", map[string]any{"path": "src"}, &lines)
	if text := joinText(lines); !strings.Contains(text, "+func main() { panic(1) }") {
		t.Errorf("repo.git_diff:\n%s", text)
	}
	c.call("repo.git_diff", map[string]any{"from": "HEAD", "to": "main"}, &lines)
	if lines.Total != 0 {
		t.Errorf("repo.git_diff HEAD main = %+v", lines)
	}
	for _, rev := range []string{"--output=/tmp/x", "HEAD --stat", "a..b", "nope"} {
		c.fails("repo.git_diff", map[string]any{"from": rev})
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
	want := []operator.Script{{Name: "count", Runs: []int{1}}, {Name: "spin", Runs: []int{1}}}
	if !reflect.DeepEqual(list.Scripts, want) {
		t.Errorf("script.list = %+v", list.Scripts)
	}
	var kinds []operator.EntryKind
	for _, e := range journal(t, f.runDir, turn) {
		kinds = append(kinds, e.Kind)
	}
	if want := []operator.EntryKind{operator.EntryScriptWritten, operator.EntryScriptRun, operator.EntryScriptWritten, operator.EntryScriptRun}; !slices.Equal(kinds, want) {
		t.Errorf("journal kinds = %v, want %v", kinds, want)
	}
	c.fails("script.run", map[string]any{"name": "missing"})
	c.fails("script.write", map[string]any{"name": "../x", "source": "def main(input):\n    return 1\n"})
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
	gitInit(t, f.project)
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
		{"log.read", map[string]any{"step": "code"}}, {"log.search", map[string]any{"pattern": "line"}},
		{"log.summary", map[string]any{"step": "code"}}, {"log.fix", map[string]any{"n": 1}},
		{"repo.list", map[string]any{"path": "src"}}, {"repo.read", map[string]any{"path": "src/main.go"}},
		{"repo.read", map[string]any{"path": "escape"}},
		{"repo.git_status", nil}, {"repo.git_log", nil}, {"repo.git_diff", nil},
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
	for _, call := range calls {
		c.try(call.name, call.args)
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
