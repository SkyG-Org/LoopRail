package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/acptest"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/mcpserver"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/supervisor"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// operatorPlays writes the plays of a fake operator for the run in dir to
// plays: its answer to a question, which it journals as respond does, and
// its reflection.
func operatorPlays(t *testing.T, dir, plays, answer, reflection string) {
	t.Helper()
	line, err := json.Marshal(operator.Entry{Kind: operator.EntryResponse, Response: &operator.Response{WhatHappened: answer}})
	if err != nil {
		t.Fatal(err)
	}
	respond := acptest.PlayCall{Tool: "mcp__" + operator.ToolsServerName + "__respond", Append: filepath.Join(dir, operator.Dir, "turns", "{turn}", "journal.jsonl"), Line: string(line)}
	acptest.WritePlays(t, plays, acptest.Plays{TurnFile: filepath.Join(dir, operator.Dir, "turns", "current-{mcp:"+operator.SessionEnv+"}.json"), Plays: []acptest.Play{
		{When: "## Question", Calls: []acptest.PlayCall{respond}},
		{When: "## Reflection", Reply: reflection},
	}})
}

// answeredHere says the operator session that took the latest turn
// answering ask, in the run folder dir, was one of this process: each
// session's id starts with the process id of the looprail that opened it.
func answeredHere(t *testing.T, dir, ask string) bool {
	t.Helper()
	f, err := operator.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	turns, err := f.Turns()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range slices.Backward(turns) {
		if r.Kind == operator.TurnAnswer && r.Ask == ask {
			return strings.HasPrefix(r.Session, strconv.Itoa(os.Getpid())+"-")
		}
	}
	t.Fatalf("no turn answered %q", ask)
	return false
}

// waitOperatorIdle waits until the operator of the run in dir runs and
// queues no turn after the turn that answered ask: the last operator_work
// event shows no turn, and an earlier one showed that turn. The operator
// publishes every turn it queues, so an idle event from before the ask
// does not count. A run that ends with a turn still queued asks a person
// whether to finish it, and waits for an answer the test does not give.
func waitOperatorIdle(t *testing.T, dir, ask string) {
	t.Helper()
	var asked bool
	var last string
	idle := waitfor.Until(func() bool {
		b, err := os.ReadFile(filepath.Join(dir, rundir.EventsFile))
		if err != nil {
			return false
		}
		asked, last = false, ""
		var work events.OperatorWork
		for line := range strings.Lines(string(b)) {
			var w events.OperatorWork
			if json.Unmarshal([]byte(line), &w) != nil || w.Event != "operator_work" {
				continue
			}
			work, last = w, strings.TrimSpace(line)
			asked = asked || slices.ContainsFunc(slices.Concat(w.Running, w.Queue), func(r events.Turn) bool { return r.Ask == ask })
		}
		return asked && len(work.Running) == 0 && len(work.Queue) == 0
	})
	if !idle {
		t.Fatalf("the operator was not idle after the turn that answered %q: an operator_work event showed that turn: %v; the last operator_work event: %s", ask, asked, last)
	}
}

func readText(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestAskAndReflectOnARunAndAfterIt(t *testing.T) {
	shared, project, work := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv(rundir.RunDirEnv, shared)
	dir := filepath.Join(shared, "flaky-1")
	plays, log := filepath.Join(work, "plays.json"), filepath.Join(work, "agent.log")
	const reflection = "# Reflection\n\n| step | time |\n| --- | --- |\n| ci | 1s |\n"
	operatorPlays(t, dir, plays, "ci failed on its first try.", reflection)
	path := filepath.Join(project, "flaky.toml")
	writeFile(t, path, fmt.Sprintf(`
[metadata]
spec_version = "1.0.0"
name = "flaky"

[operator]
agent = { name = "watcher" }

[[step.ci]]
kind = "shell"
description = "Fails the first time."
run = ["if [ -f %[2]s/tried ]; then touch %[2]s/passed; else touch %[2]s/tried; exit 1; fi"]
%[1]s
`, namedAgent("watcher", agentVector(t, "-play", plays, "-log", log), ""), work))
	_, wait := runInAnotherAt(t, dir, project, path)
	waitOpen(t, dir, 1)

	code, out, errOut := cli("ask", dir, "What", "is", "going", "on?")
	if code != 0 || !strings.Contains(out, "ci failed on its first try.") {
		harness, _ := os.ReadFile(filepath.Join(dir, operator.Dir, "harness.log"))
		t.Fatalf("ask the live run: exit %d, %q %s\nthe operator's harness: %s", code, out, errOut, harness)
	}
	answer := filepath.Join(dir, operator.Dir, "answers", "1.md")
	if got := readText(t, answer); got != out || !strings.Contains(errOut, answer) {
		t.Errorf("answers/1.md %q, printed %q, stderr %s", got, out, errOut)
	}
	if answeredHere(t, dir, "What is going on?") {
		t.Error("the live run's question was answered by a session of the asking process, not of the run's")
	}
	if code, _, errOut := cli("reflect", dir); code != 1 || !strings.Contains(errOut, "still going") {
		t.Errorf("reflect on the live run: exit %d, %s", code, errOut)
	}
	if exists(filepath.Join(dir, operator.Dir, "reflection.md")) {
		t.Error("reflect on the live run wrote a reflection")
	}

	waitOperatorIdle(t, dir, "What is going on?")
	if code, out, errOut := cli("answer", dir, "stop"); code != 0 {
		t.Fatalf("answer stop: exit %d, %s %s", code, out, errOut)
	}
	wait()

	code, out, errOut = cli("ask", dir, "And now?")
	if code != 0 || !strings.Contains(out, "ci failed on its first try.") {
		t.Fatalf("ask the ended run: exit %d, %q %s", code, out, errOut)
	}
	if got := readText(t, filepath.Join(dir, operator.Dir, "answers", "2.md")); got != out {
		t.Errorf("answers/2.md %q, printed %q", got, out)
	}
	if !answeredHere(t, dir, "And now?") {
		t.Error("the ended run's question was not answered here")
	}

	code, out, errOut = cli("reflect", dir)
	written := filepath.Join(dir, operator.Dir, "reflection.md")
	if code != 0 || out != reflection || !strings.Contains(errOut, written) || !strings.Contains(errOut, "new run") {
		t.Fatalf("reflect on the ended run: exit %d, %q %s", code, out, errOut)
	}
	if got := readText(t, written); got != reflection {
		t.Errorf("reflection.md %q", got)
	}
	page, err := logs.Search(dir, logs.Query{}, logs.OnlyProducer(logs.OperatorProducer))
	if err != nil || !slices.ContainsFunc(page.Records, func(r logs.Record) bool {
		var d logs.OperatorData
		return json.Unmarshal(r.Data, &d) == nil && d.Event == engine.OperatorReflect
	}) {
		t.Errorf("the run's log holds no operator.reflect: %+v %v", page.Records, err)
	}

	t.Chdir(t.TempDir())
	var errb bytes.Buffer
	if code := Run(t.Context(), []string{"runs", "resume", "--std", "flaky-1"}, strings.NewReader(""), io.Discard, &errb); code != 0 {
		t.Errorf("runs resume after the reflection: exit %d: %s", code, errb.String())
	}
	if !exists(filepath.Join(work, "passed")) {
		t.Error("the resumed run did not run ci again")
	}
}

func TestAskAndReflectNeedAnOperator(t *testing.T) {
	dir, _, wait := runInAnother(t, `
[metadata]
spec_version = "1.0.0"
name = "plain"

[[step.a]]
kind = "shell"
description = "Runs a."
run = ["true"]
`)
	if err := wait(); err != nil {
		t.Fatalf("the run: %v", err)
	}
	for _, args := range [][]string{{"ask", dir, "Why?"}, {"reflect", dir}} {
		if code, _, errOut := cli(args...); code != 1 || !strings.Contains(errOut, "no enabled operator") {
			t.Errorf("%s with no operator: exit %d, %s", args[0], code, errOut)
		}
	}
	for _, args := range [][]string{{"ask", dir}, {"reflect"}, {"reflect", dir, "extra"}} {
		if code, _, errOut := cli(args...); code != 2 || !strings.Contains(errOut, "usage") {
			t.Errorf("%v: exit %d, %s", args, code, errOut)
		}
	}
	if code, _, _ := cli("ask", filepath.Join(t.TempDir(), "none"), "Why?"); code != 2 {
		t.Errorf("ask a folder that is no run: exit %d", code)
	}
}

func TestHelpDescribesAskAndReflect(t *testing.T) {
	for name, want := range map[string][]string{
		"ask":     {"looprail runs ask", "<question>", "--project", "operator/answers/<n>.md"},
		"reflect": {"looprail runs reflect", "--project", "operator/reflection.md", "resume is refused"},
	} {
		code, out, _ := cli("help", name)
		for _, w := range want {
			if code != 0 || !strings.Contains(out, w) {
				t.Errorf("help %s: exit %d, no %q in:\n%s", name, code, w, out)
			}
		}
		code, out, _ = cli("help", "--json", name)
		var got struct {
			Commands []struct {
				Arguments []struct {
					Name string `json:"name"`
				} `json:"arguments"`
				ExitCodes []struct {
					Code int `json:"code"`
				} `json:"exit_codes"`
			} `json:"commands"`
		}
		if err := json.Unmarshal([]byte(out), &got); code != 0 || err != nil || len(got.Commands) != 1 {
			t.Fatalf("help --json %s: exit %d, %v\n%s", name, code, err, out)
		}
		var codes []int
		for _, e := range got.Commands[0].ExitCodes {
			codes = append(codes, e.Code)
		}
		if fmt.Sprint(codes) != "[0 1 2]" || got.Commands[0].Arguments[0].Name != "run" {
			t.Errorf("help --json %s: %+v", name, got.Commands[0])
		}
	}
}

func TestMCPAskOperatorAndReflect(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	project, work := t.TempDir(), t.TempDir()
	plays, log := filepath.Join(work, "plays.json"), filepath.Join(work, "agent.log")
	acptest.WritePlays(t, plays, acptest.Plays{})
	writeProjectLooprail(t, project, "op.toml", fmt.Sprintf(`
[metadata]
spec_version = "1.0.0"
name = "op"

[operator]
agent = { name = "watcher" }

[[step.approve]]
kind = "human"
description = "Asks for approval."
ask = "Ship it?"
%s`, namedAgent("watcher", agentVector(t, "-play", plays, "-log", log), "")))
	h := startMCP(t, project)
	st := h.start(map[string]any{"file": ".agents/looprails/op.toml"})
	const reflection = "# Reflection\n\nThe run asked once and passed.\n"
	// The run folder is known only now: the plays are swapped in whole, as
	// the run's first turn may be reading them.
	next := filepath.Join(work, "plays.next")
	operatorPlays(t, st.Dir, next, "The run waits on approve.", reflection)
	if err := os.Rename(next, plays); err != nil {
		t.Fatal(err)
	}
	waitfor.WaitFor(t, "the question", func() bool {
		st = h.status(st.ID)
		return len(st.Pending) == 1
	})

	res := h.call("ask_operator", map[string]any{"run_id": st.ID, "question": "What is going on?"})
	answer := resultText(res, 0)
	if res.IsError || !strings.Contains(answer, "The run waits on approve.") {
		t.Fatalf("ask_operator on the live run: %v %q\nstderr: %s", res.IsError, answer, h.stderr)
	}
	path := filepath.Join(st.Dir, operator.Dir, "answers", "1.md")
	if got := readText(t, path); got != answer || !strings.Contains(resultText(res, 1), path) {
		t.Errorf("answers/1.md %q, the tool said %q and %q", got, answer, resultText(res, 1))
	}
	if answeredHere(t, st.Dir, "What is going on?") {
		t.Error("the live run's question was answered by a session of the server, not of the run's")
	}
	if msg := h.fails("reflect", map[string]any{"run_id": st.ID}); !strings.Contains(msg, "still going") {
		t.Errorf("reflect on the live run: %s", msg)
	}

	h.provide(map[string]any{"run_id": st.ID, "id": st.Pending[0].ID, "text": "yes"})
	st = h.waitState(st.ID, supervisor.Passed)
	var ended mcpserver.StatusOutput
	next = h.ok("get_looprail_status", map[string]any{"run_id": st.ID, "wait_seconds": 0}, &ended)
	if !strings.Contains(ended.Next, "call reflect "+`{"run_id":"`+st.ID+`"}`) {
		t.Errorf("the ended run's Next names no reflect:\n%s", next)
	}
	res = h.call("reflect", map[string]any{"run_id": st.ID})
	written := filepath.Join(st.Dir, operator.Dir, "reflection.md")
	if res.IsError || resultText(res, 0) != reflection || !strings.Contains(resultText(res, 1), written) {
		t.Fatalf("reflect on the ended run: %v %q %q", res.IsError, resultText(res, 0), resultText(res, 1))
	}
	if got := readText(t, written); got != reflection {
		t.Errorf("reflection.md %q", got)
	}
	res = h.call("ask_operator", map[string]any{"run_id": st.ID, "question": "And now?"})
	if res.IsError || readText(t, filepath.Join(st.Dir, operator.Dir, "answers", "2.md")) != resultText(res, 0) {
		t.Errorf("ask_operator on the ended run: %v %q", res.IsError, resultText(res, 0))
	}
}

// TestAskGoesToTheRepliesOfARunner asks the operator of a run --std, which
// a runner runs, and checks the question went to its replies.jsonl as an
// operator reply, and the answer came from the runner's own operator.
func TestAskGoesToTheRepliesOfARunner(t *testing.T) {
	project, work := t.TempDir(), t.TempDir()
	dir := filepath.Join(t.TempDir(), "run")
	plays, log := filepath.Join(work, "plays.json"), filepath.Join(work, "agent.log")
	operatorPlays(t, dir, plays, "ci fails on purpose.", "# Reflection\n")
	path := filepath.Join(project, "fails.toml")
	writeFile(t, path, fmt.Sprintf(`
[metadata]
spec_version = "1.0.0"
name = "fails"

[operator]
agent = { name = "watcher" }

[[step.ci]]
kind = "shell"
description = "Fails."
run = ["exit 1"]
%s`, namedAgent("watcher", agentVector(t, "-play", plays, "-log", log), "")))
	_, wait := runInAnotherAt(t, dir, project, path)
	waitOpen(t, dir, 1)
	if !rundir.RunnerRuns(dir) {
		t.Fatal("run --std is not run by a runner")
	}

	code, out, errOut := cli("ask", dir, "Why?")
	if code != 0 || !strings.Contains(out, "ci fails on purpose.") {
		t.Fatalf("ask: exit %d, %q %s", code, out, errOut)
	}
	if answer := filepath.Join(dir, operator.Dir, "answers", "1.md"); readText(t, answer) != out || !strings.Contains(errOut, answer) {
		t.Errorf("printed %q, stderr %s", out, errOut)
	}
	replies := repliesOf(t, dir, "cli")
	if len(replies) != 1 || replies[0]["operator"] != "ask" || replies[0]["question"] != "Why?" || replies[0]["id"] == nil {
		t.Errorf("the replies of ask: %v", replies)
	}
	if answeredHere(t, dir, "Why?") {
		t.Error("the question was answered by a session of the asking process, not of the runner's")
	}
	if code, _, errOut := cli("reflect", dir); code != 1 || !strings.Contains(errOut, "still going") {
		t.Errorf("reflect on the live run: exit %d, %s", code, errOut)
	}
	waitOperatorIdle(t, dir, "Why?")
	if code, out, errOut := cli("answer", dir, "stop"); code != 0 {
		t.Fatalf("answer stop: exit %d, %s %s", code, out, errOut)
	}
	wait()
}

// status, answer, ask and reflect are runs commands, and their old names
// still call them, with the same output and exit code. Only the old status
// takes --dir.
func TestRunsCommandsKeepTheirOldNames(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state-run")
	if err := os.CopyFS(dir, os.DirFS(stateRunDir)); err != nil {
		t.Fatal(err)
	}
	none := filepath.Join(t.TempDir(), "none")
	for _, args := range [][]string{
		{"status", "--json", dir},
		{"status", none},
		{"answer", none, "retry"},
		{"answer"},
		{"ask", none, "Why?"},
		{"reflect", none},
	} {
		oldCode, oldOut, oldErr := cli(args...)
		code, out, errOut := cli(append([]string{"runs"}, args...)...)
		if oldCode != code || oldOut != out || !strings.HasSuffix(oldErr, errOut) {
			t.Errorf("%v: exit %d, %q, %q; runs %v: exit %d, %q, %q", args, oldCode, oldOut, oldErr, args, code, out, errOut)
		}
	}
	_, want, _ := cli("runs", "status", "--json", dir)
	if code, out, _ := cli("status", "--json", "--dir", dir); code != 0 || out != want {
		t.Errorf("status --dir: exit %d, %q, want %q", code, out, want)
	}
	if code, _, errOut := cli("runs", "status", "--dir", dir); code != 2 || !strings.Contains(errOut, "-dir") {
		t.Errorf("runs status --dir: exit %d, %s", code, errOut)
	}

	_, overview, _ := cli("help")
	aliases := map[string][]AliasDoc{}
	for _, name := range []string{"status", "answer", "ask", "reflect"} {
		if !strings.Contains(overview, "  runs "+name+" ") || strings.Contains(overview, "\n  "+name+" ") {
			t.Errorf("the overview lists %s, not runs %s:\n%s", name, name, overview)
		}
		_, out, _ := cli("help", "--json", "runs", name)
		var got struct {
			Commands []struct {
				Name    string     `json:"name"`
				Aliases []AliasDoc `json:"aliases"`
			} `json:"commands"`
		}
		if err := json.Unmarshal([]byte(out), &got); err != nil || len(got.Commands) != 1 {
			t.Fatalf("help --json runs %s: %v\n%s", name, err, out)
		}
		aliases[got.Commands[0].Name] = got.Commands[0].Aliases
	}
	want90, want180 := "2027-03-06", "2027-06-04"
	for path, until := range map[string]string{"runs status": want180, "runs answer": want180, "runs ask": want90, "runs reflect": want90} {
		old := strings.TrimPrefix(path, "runs ")
		if a := aliases[path]; len(a) != 1 || a[0].Name != old || a[0].Until != until || a[0].Removed {
			t.Errorf("%s: aliases %+v, want %s until %s", path, a, old, until)
		}
	}
}
