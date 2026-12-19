package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/install"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
)

var lineNow = time.Date(2026, 11, 11, 12, 0, 0, 0, time.UTC)

func ago(d time.Duration) *time.Time {
	t := lineNow.Add(-d)
	return &t
}

// writeLiveRun writes a run folder under scope's runs folder. A live run holds
// its run lock until the test ends.
func writeLiveRun(t *testing.T, scope, id string, st rundir.State, live bool) string {
	t.Helper()
	dir := filepath.Join(rundir.RunsDir(scope), id)
	b, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, rundir.StateFile), string(b))
	if live {
		lock, err := rundir.Hold(dir, rundir.RunLock)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { lock.Close() })
	}
	return dir
}

func ticketRun() rundir.State {
	return rundir.State{Looprail: "single-ticket", Started: *ago(time.Hour), Steps: []engine.StepState{
		{Name: "worktree", Status: engine.Passed, Started: ago(time.Hour), Finished: ago(59 * time.Minute)},
		{Name: "plan", Status: engine.Skipped},
		{Name: "code", Status: engine.Passed, Started: ago(50 * time.Minute), Finished: ago(10 * time.Minute), Model: "claude opus", Tokens: &engine.Tokens{In: 120000, Out: 10000}},
		{Name: "review", Status: engine.Running, Started: ago(2*time.Minute + 10*time.Second), Model: "claude sonnet", Tokens: &engine.Tokens{Context: 30000}},
		{Name: "docs", Status: engine.Pending},
	}}
}

func docsRun() rundir.State {
	return rundir.State{Looprail: "docs-sync", Started: *ago(time.Minute), Steps: []engine.StepState{
		{Name: "diff", Status: engine.Passed, Started: ago(time.Minute), Finished: ago(50 * time.Second)},
		{Name: "write", Status: engine.Running, Started: ago(50 * time.Second)},
		{Name: "push", Status: engine.Pending},
	}}
}

func sessionJSON(project string) string {
	b, _ := json.Marshal(map[string]any{"cwd": filepath.Join(project, "sub"), "workspace": map[string]string{"current_dir": filepath.Join(project, "sub"), "project_dir": project}})
	return string(b)
}

func statusLineFor(t *testing.T, stdin, home string) string {
	t.Helper()
	var out bytes.Buffer
	writeStatusLine(strings.NewReader(stdin), &out, home, lineNow)
	return out.String()
}

func TestStatusLine(t *testing.T) {
	project, home := t.TempDir(), t.TempDir()
	if got := statusLineFor(t, sessionJSON(project), home); got != "" {
		t.Errorf("no runs: %q", got)
	}
	writeLiveRun(t, project, "single-ticket-1", ticketRun(), true)
	finished := docsRun()
	exit := 0
	finished.Exit, finished.Finished = &exit, ago(0)
	writeLiveRun(t, project, "docs-sync-done", finished, false)
	writeLiveRun(t, project, "docs-sync-dead", docsRun(), false)
	if got, want := statusLineFor(t, sessionJSON(project), home), "⚙ single-ticket 3/5 · review (claude sonnet) 2m10s · 160.0k tok\n"; got != want {
		t.Errorf("one run:\n got %q\nwant %q", got, want)
	}
	writeLiveRun(t, project, "docs-sync-1", docsRun(), true)
	if got, want := statusLineFor(t, sessionJSON(project), home), "⚙ 2 runs: single-ticket 3/5, docs-sync 1/3\n"; got != want {
		t.Errorf("two runs:\n got %q\nwant %q", got, want)
	}
}

// scriptRuns are the state.json of a run, read while its script step count
// ran on its runtime, each with the golden status line it keeps: a recorded
// run on the runtime jq, and the same run on a runtime named a:b, whose
// name holds a colon.
var scriptRuns = []struct{ state, golden string }{
	{"testdata/statusline/script/state.json", "testdata/statusline/script.txt"},
	{"testdata/statusline/script-colon/state.json", "testdata/statusline/script-colon.txt"},
}

// The status line of a run whose script step runs names the step's
// runtime, as it names an agent step's model.
func TestStatusLineOfAScriptStepKeepsItsGolden(t *testing.T) {
	for _, c := range scriptRuns {
		t.Run(filepath.Base(c.golden), func(t *testing.T) {
			b, err := os.ReadFile(c.state)
			if err != nil {
				t.Fatal(err)
			}
			var st rundir.State
			if err := json.Unmarshal(b, &st); err != nil {
				t.Fatal(err)
			}
			project, home := t.TempDir(), t.TempDir()
			writeLiveRun(t, project, "tally-1", st, true)
			var out bytes.Buffer
			writeStatusLine(strings.NewReader(sessionJSON(project)), &out, home, st.Started.Add(10*time.Second))
			got := out.String()
			if *updateHelp {
				writeFile(t, c.golden, got)
			}
			want, err := os.ReadFile(c.golden)
			if err != nil {
				t.Fatal(err)
			}
			if got != string(want) {
				t.Errorf("the status line differs from %s; run with -update and check the diff:\n got %q\nwant %q", c.golden, got, want)
			}
		})
	}
}

func TestStatusLineCountsGlobalRunsOfTheProject(t *testing.T) {
	t.Setenv(rundir.RunDirEnv, t.TempDir())
	project, home, other := t.TempDir(), t.TempDir(), t.TempDir()
	mine := docsRun()
	mine.File = filepath.Join(project, ".agents/looprails/docs-sync.toml")
	writeLiveRun(t, home, "docs-sync-1", mine, true)
	theirs := ticketRun()
	theirs.File = filepath.Join(other, "single-ticket.toml")
	writeLiveRun(t, home, "single-ticket-1", theirs, true)
	if got, want := statusLineFor(t, `{"cwd": "`+project+`"}`, home), "⚙ 2 runs: single-ticket 3/5, docs-sync 1/3\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestStatusLineSharedRunDir(t *testing.T) {
	project, home := t.TempDir(), t.TempDir()
	t.Setenv(rundir.RunDirEnv, t.TempDir())
	writeLiveRun(t, project, "single-ticket-1", ticketRun(), true)
	if got, want := statusLineFor(t, `{"cwd": "`+project+`"}`, home), "⚙ single-ticket 3/5 · review (claude sonnet) 2m10s · 160.0k tok\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestStatusLineFromASubfolder(t *testing.T) {
	project, home := t.TempDir(), t.TempDir()
	writeLiveRun(t, project, "single-ticket-1", ticketRun(), true)
	sub := filepath.Join(project, "example", "cmd")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if got, want := statusLineFor(t, `{"cwd": "`+sub+`"}`, home), "⚙ single-ticket 3/5 · review (claude sonnet) 2m10s · 160.0k tok\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestStatusLineBadInput(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	project := t.TempDir()
	writeLiveRun(t, project, "single-ticket-1", ticketRun(), true)
	for _, stdin := range []string{"", "not json", "[1, 2]", `{"cwd": 3}`, `{}`} {
		var out, errOut bytes.Buffer
		code := Run(t.Context(), []string{"statusline"}, strings.NewReader(stdin), &out, &errOut)
		if code != 0 || out.Len() != 0 || errOut.Len() != 0 {
			t.Errorf("%q: exit %d, stdout %q, stderr %q", stdin, code, out.String(), errOut.String())
		}
	}
}

func hookFor(t *testing.T, in map[string]any, home string) string {
	t.Helper()
	b, _ := json.Marshal(in)
	var out bytes.Buffer
	writeHook(bytes.NewReader(b), &out, home, lineNow)
	if out.Len() == 0 {
		return ""
	}
	var msg map[string]string
	if err := json.Unmarshal(out.Bytes(), &msg); err != nil || len(msg) != 1 {
		t.Fatalf("hook printed %q: %v", out.String(), err)
	}
	return msg["systemMessage"]
}

const ticketMessage = "⚙ single-ticket single-ticket-1: running, 3/5 steps done, 160.0k tok\n" +
	"  ok passed   worktree  1m00s\n" +
	"  -- skipped  plan      -\n" +
	"  ok passed   code      40m00s  claude opus\n" +
	"  .. running  review    2m10s   claude sonnet\n" +
	"     pending  docs      -"

func TestHookRunIDInToolInput(t *testing.T) {
	project, home := t.TempDir(), t.TempDir()
	writeLiveRun(t, project, "single-ticket-1", ticketRun(), true)
	got := hookFor(t, map[string]any{
		"tool_name":     "mcp__looprail__get_looprail_status",
		"tool_input":    map[string]any{"run_id": "single-ticket-1", "wait_seconds": 60},
		"tool_response": []any{map[string]any{"type": "text", "text": "Run single-ticket-1 is running."}},
		"cwd":           project,
	}, home)
	if got != ticketMessage {
		t.Errorf("got\n%s\nwant\n%s", got, ticketMessage)
	}
}

func TestHookRunIDInToolResponse(t *testing.T) {
	project, home := t.TempDir(), t.TempDir()
	writeLiveRun(t, project, "single-ticket-1", ticketRun(), true)
	got := hookFor(t, map[string]any{
		"tool_name":  "mcp__looprail__start_looprail",
		"tool_input": map[string]any{"file": "single-ticket.toml"},
		"tool_response": []any{
			map[string]any{"type": "text", "text": "Run single-ticket-1 (single-ticket) is running."},
			map[string]any{"type": "text", "text": `{"run_id": "single-ticket-1", "state": "running"}`},
		},
		"cwd": project,
	}, home)
	if got != ticketMessage {
		t.Errorf("got\n%s\nwant\n%s", got, ticketMessage)
	}
}

func TestHookRunIDInTextOnlyResponse(t *testing.T) {
	project, home := t.TempDir(), t.TempDir()
	writeLiveRun(t, project, "single-ticket-1", ticketRun(), true)
	got := hookFor(t, map[string]any{
		"tool_name":  "mcp__looprail__start_looprail",
		"tool_input": map[string]any{"file": "single-ticket.toml"},
		"tool_response": []any{
			map[string]any{"type": "text", "text": "## Show the user\nRun single-ticket-1 (single-ticket) is running.\nSteps:\n"},
		},
		"cwd": project,
	}, home)
	if got != ticketMessage {
		t.Errorf("got\n%s\nwant\n%s", got, ticketMessage)
	}
}

// A looprail's own tool answers with a titled head line, which names the
// run in no way the hook reads, and the machine line, which it reads.
func TestHookRunIDInTheMachineLine(t *testing.T) {
	project, home := t.TempDir(), t.TempDir()
	writeLiveRun(t, project, "single-ticket-1", ticketRun(), true)
	got := hookFor(t, map[string]any{
		"tool_name":  "mcp__looprail__looprail_single_ticket",
		"tool_input": map[string]any{"issue": 7},
		"tool_response": []any{
			map[string]any{"type": "text", "text": "## Show the user\nRun single-ticket-1 (single-ticket): Fix (the) login is running.\nSteps: 3/5 done\n"},
			map[string]any{"type": "text", "text": "looprail-run: single-ticket-1 running 3/5\ncursor: 4\n"},
		},
		"cwd": project,
	}, home)
	if got != ticketMessage {
		t.Errorf("got\n%s\nwant\n%s", got, ticketMessage)
	}
	if !regexp.MustCompile(install.HookMatcher).MatchString("mcp__looprail__looprail_single_ticket") {
		t.Errorf("the hook's matcher %s leaves out a looprail's own tool", install.HookMatcher)
	}
	for _, tool := range []string{"resume_looprail", "cancel_looprail"} {
		if !regexp.MustCompile(install.HookMatcher).MatchString("mcp__looprail__" + tool) {
			t.Errorf("the hook's matcher %s leaves out %s", install.HookMatcher, tool)
		}
	}
}

func TestHookFromASubfolder(t *testing.T) {
	t.Setenv(rundir.RunDirEnv, t.TempDir())
	home := t.TempDir()
	project := filepath.Join(home, "project")
	writeLiveRun(t, project, "single-ticket-1", ticketRun(), true)
	writeLiveRun(t, home, "docs-sync-1", docsRun(), true)
	sub := filepath.Join(project, "example", "cmd")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	got := hookFor(t, map[string]any{
		"tool_name":  "mcp__looprail__get_looprail_status",
		"tool_input": map[string]any{"run_id": "single-ticket-1"},
		"cwd":        sub,
	}, home)
	if got != ticketMessage {
		t.Errorf("named run:\n got\n%s\nwant\n%s", got, ticketMessage)
	}
	got = hookFor(t, map[string]any{"tool_name": "mcp__looprail__get_looprail_status", "cwd": sub}, home)
	if want := "⚙ single-ticket-1: single-ticket 3/5 · review (claude sonnet) 2m10s · 160.0k tok\n⚙ docs-sync-1: docs-sync 1/3 · write 50s"; got != want {
		t.Errorf("every run: got %q, want %q", got, want)
	}
}

func TestHookEveryRun(t *testing.T) {
	t.Setenv(rundir.RunDirEnv, t.TempDir())
	project, home := t.TempDir(), t.TempDir()
	writeLiveRun(t, project, "single-ticket-1", ticketRun(), true)
	writeLiveRun(t, project, "docs-sync-dead", docsRun(), false)
	got := hookFor(t, map[string]any{
		"tool_name":     "mcp__looprail__get_looprail_status",
		"tool_input":    map[string]any{},
		"tool_response": []any{map[string]any{"type": "text", "text": `[{"run_id": "docs-sync-dead"}]`}},
		"cwd":           project,
	}, home)
	if want := "⚙ single-ticket-1: single-ticket 3/5 · review (claude sonnet) 2m10s · 160.0k tok"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestHookBadInput(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	project := t.TempDir()
	writeLiveRun(t, project, "single-ticket-1", ticketRun(), true)
	for _, stdin := range []string{"", "not json", `{"cwd": "` + project + `", "tool_input": {"run_id": "nope"}}`} {
		var out, errOut bytes.Buffer
		code := Run(t.Context(), []string{"hook", "post-tool-use"}, strings.NewReader(stdin), &out, &errOut)
		if code != 0 || out.Len() != 0 || errOut.Len() != 0 {
			t.Errorf("%q: exit %d, stdout %q, stderr %q", stdin, code, out.String(), errOut.String())
		}
	}
	if _, err := os.Stat(filepath.Join(rundir.RunsDir(project), "nope")); err == nil {
		t.Error("the hook made a run folder")
	}
}

// updateRun is ticketRun whose operator posted a status update with an
// estimate from at, or none when at is nil.
func updateRun(at *time.Time) rundir.State {
	st := ticketRun()
	u := &engine.StatusUpdate{Posted: *ago(time.Minute), Headline: "The review runs; the code passed", Confidence: "medium"}
	if at != nil {
		u.ETA = &engine.ETA{From: at.Add(12 * time.Minute), To: at.Add(20 * time.Minute), Basis: "2 steps left", Source: events.ETAOperator}
	}
	st.Operator = &rundir.OperatorState{State: rundir.OperatorRunning, Status: u}
	return st
}

// The hook and looprail runs status show the operator's latest status update,
// with its estimate, confidence and source, marked as its own, and unknown with no
// estimate; a run whose operator posted none shows nothing of it.
func TestStatusShowsTheOperatorsUpdate(t *testing.T) {
	project, home := t.TempDir(), t.TempDir()
	writeLiveRun(t, project, "single-ticket-1", updateRun(&lineNow), true)
	got := hookFor(t, map[string]any{"tool_name": "mcp__looprail__get_looprail_status", "tool_input": map[string]any{"run_id": "single-ticket-1"}, "cwd": project}, home)
	want := "operator's update: The review runs; the code passed; about 12 to 20 min more (medium confidence, operator's own)\n"
	if !strings.Contains(got, "tok\n"+want) {
		t.Errorf("the hook's message lacks %q:\n%s", want, got)
	}

	now := time.Now()
	// A run that ended has no estimate, though its update's end lies ahead.
	ended := updateRun(&now)
	exit := 1
	ended.Exit, ended.Finished = &exit, &now
	for id, c := range map[string]struct {
		st   rundir.State
		want string
	}{
		"with-eta":    {updateRun(&now), "\n" + want},
		"without-eta": {updateRun(nil), "\noperator's update: The review runs; the code passed; unknown\n"},
		"ended":       {ended, "\noperator's update: The review runs; the code passed; finished\n"},
		"no-update":   {ticketRun(), ""},
	} {
		writeLiveRun(t, project, id, c.st, false)
		var out, errOut strings.Builder
		if code := Run(t.Context(), []string{"status", "--project", project, id}, nil, &out, &errOut); code != 0 {
			t.Fatalf("%s: exit %d: %s", id, code, errOut.String())
		}
		if c.want == "" && strings.Contains(out.String(), "operator's update") || !strings.Contains(out.String(), c.want) {
			t.Errorf("%s: status lacks %q:\n%s", id, c.want, out.String())
		}
	}
}

// looprail runs status says a paused run is paused while its process owns
// the folder, and not once the process died or the run ended, in its text
// and in its --json.
func TestStatusOfAPausedRun(t *testing.T) {
	project := t.TempDir()
	paused := func() rundir.State {
		st := ticketRun()
		st.Pause = engine.Paused
		return st
	}
	ended := paused()
	exit := 1
	ended.Exit, ended.Finished = &exit, ago(0)
	for _, c := range []struct {
		id    string
		st    rundir.State
		live  bool
		want  string
		pause string
	}{
		{"paused", paused(), true, "single-ticket: paused (a person paused it: no step runs until they resume it)\n", engine.Paused},
		{"died-paused", paused(), false, "single-ticket: not finished (still running, or its process died)\n", ""},
		{"ended-paused", ended, true, "single-ticket: finished, exit 1\n", ""},
	} {
		writeLiveRun(t, project, c.id, c.st, c.live)
		var out, errOut strings.Builder
		if code := Run(t.Context(), []string{"status", "--project", project, c.id}, nil, &out, &errOut); code != 0 {
			t.Fatalf("%s: exit %d: %s", c.id, code, errOut.String())
		}
		if !strings.HasPrefix(out.String(), c.want) {
			t.Errorf("%s: status starts %q, want %q", c.id, strings.SplitAfter(out.String(), "\n")[0], c.want)
		}
		out.Reset()
		if code := Run(t.Context(), []string{"status", "--json", "--project", project, c.id}, nil, &out, &errOut); code != 0 {
			t.Fatalf("%s: --json exit %d: %s", c.id, code, errOut.String())
		}
		var report statusReport
		if err := json.Unmarshal([]byte(out.String()), &report); err != nil {
			t.Fatalf("%s: --json: %v", c.id, err)
		}
		if report.State.Pause != c.pause {
			t.Errorf("%s: --json pause %q, want %q", c.id, report.State.Pause, c.pause)
		}
	}
}

// A record an older looprail wrote, with no end, reads failed with its exit
// code.
func TestStatusLineOfARecordWithNoEnd(t *testing.T) {
	project, home := t.TempDir(), t.TempDir()
	st := ticketRun()
	exit := 1
	st.Exit, st.Finished = &exit, ago(0)
	writeLiveRun(t, project, "single-ticket-1", st, false)
	got := hookFor(t, map[string]any{"tool_name": "mcp__looprail__get_looprail_status", "tool_input": map[string]any{"run_id": "single-ticket-1"}, "cwd": project}, home)
	if !strings.HasPrefix(got, "⚙ single-ticket single-ticket-1: failed (exit 1), ") {
		t.Errorf("got %q", got)
	}
}
