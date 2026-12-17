package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// scriptedRun is a live run folder whose runner is the test: it reads each
// reply the server appends, decodes it as the --std protocol does, and
// answers it with the events a runner would write.
type scriptedRun struct {
	t      *testing.T
	dir    string
	runs   *fakeRuns
	w      *rundir.EventsWriter
	claim  *rundir.Claim
	ended  sync.Once
	mu     sync.Mutex
	got    []events.Line
	answer func(r *scriptedRun, l events.Line)
}

func newScriptedRun(t *testing.T, answer func(*scriptedRun, events.Line)) *scriptedRun {
	t.Helper()
	dir := t.TempDir()
	claim, err := rundir.ClaimRun(dir)
	if err != nil {
		t.Fatal(err)
	}
	w, err := rundir.OpenEvents(dir)
	if err != nil {
		t.Fatal(err)
	}
	r := &scriptedRun{t: t, dir: dir, w: w, claim: claim, answer: answer,
		runs: newFakeRuns(Facts{ID: "r-1", Dir: dir, Events: dir, Live: true, Gen: 1})}
	t.Cleanup(r.end)
	return r
}

func (r *scriptedRun) write(lines ...string) {
	for _, l := range lines {
		if err := r.w.Write([]byte(l)); err != nil {
			r.t.Error(err)
		}
	}
}

// end ends the run's process: it releases the folder, and the server's
// facts say no process runs it.
func (r *scriptedRun) end() {
	r.ended.Do(func() {
		r.w.Close()
		r.claim.Release()
		r.runs.set(Facts{ID: "r-1", Dir: r.dir, Events: r.dir, Gen: 1})
	})
}

// serve answers each reply as it comes, until stop closes.
func (r *scriptedRun) serve(stop <-chan struct{}) {
	seen := 0
	for {
		select {
		case <-stop:
			return
		case <-time.After(10 * time.Millisecond):
		}
		b, _ := os.ReadFile(filepath.Join(r.dir, rundir.RepliesFile))
		lines := bytes.Split(bytes.TrimSpace(b), []byte("\n"))
		for ; seen < len(lines) && len(lines[seen]) > 0; seen++ {
			l, err := events.Decode(lines[seen])
			if err != nil || l.Direction != events.DirReply {
				r.t.Errorf("reply %s does not decode: %v", lines[seen], err)
				continue
			}
			r.mu.Lock()
			r.got = append(r.got, l)
			r.mu.Unlock()
			r.answer(r, l)
		}
	}
}

func (r *scriptedRun) replies() []events.Line {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]events.Line(nil), r.got...)
}

// callStatus calls a tool that answers with a status, and gives its run.
func callStatus(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) RunOutput {
	t.Helper()
	res := callTool(t, cs, name, args)
	var out StatusOutput
	b, _ := json.Marshal(res.StructuredContent)
	if err := json.Unmarshal(b, &out); err != nil || len(out.Runs) != 1 {
		t.Fatalf("%s: %v %s", name, err, b)
	}
	return out.Runs[0]
}

// callRefused calls a tool that refuses, and gives what it says.
func callRefused(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) string {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if !res.IsError {
		t.Fatalf("%s was not refused: %v", name, res.Content)
	}
	return res.Content[0].(*mcp.TextContent).Text
}

func pendingIDs(run RunOutput) string {
	var ids []string
	for _, p := range run.Pending {
		ids = append(ids, p.ID)
	}
	return strings.Join(ids, " ")
}

// A run that asks every kind of request, from the offer to update its files
// to a question, is answered through provide_looprail_input, and pauses,
// resumes, takes a title, has an operator turn stopped, a question put to
// its operator and a reflect refused, is paused and resumed again, takes a
// signal, and is cancelled through the tools: each tool appends the reply
// of its kind, as its events type, and answers once the run took it. Each
// tool sends the replies its Answer names, and no other.
func TestEachReplyGoesToALiveRunAsItsType(t *testing.T) {
	queued := `"queued":"2026-12-01T10:00:00Z"`
	run := newScriptedRun(t, func(r *scriptedRun, l events.Line) {
		switch v := l.Value.(type) {
		case *events.MigrateReply:
			// The confirmation opening closes the offer.
			r.write(`{"event":"confirm","file":"a.toml","inputs":[{"name":"v","schema":{"type":"integer"},"source":"required"}]}`)
		case *events.ConfirmReply:
			r.write(`{"event":"inputs","fields":[{"name":"v","schema":{"type":"integer"}}]}`)
		case *events.InputsReply:
			r.write(`{"event":"checkpoint","dir":"/runs/r-1","saved":"2026-12-01T09:00:00Z","finished":["a"]}`)
		case *events.ContinueReply:
			if v.Question == events.QuestionCheckpoint {
				r.write(`{"event":"proceed","dir":"/runs/r-1","why":"the brief changed"}`)
				return
			}
			r.write(`{"event":"authorize","id":"authorize-1","file":"a.toml","redirect":"http://127.0.0.1:33418/callback","servers":[{"name":"tracker","url":"https://mcp.example.com/mcp","state":"failed","error":"access_denied"}]}`)
		case *events.AuthorizeReply:
			r.write(`{"event":"closed","id":"`+v.Authorize.Form+`"}`,
				`{"event":"run","state":"running","controls":true,"operator":true}`,
				`{"event":"operator_work","queue":[{"id":"t1","kind":"note",`+queued+`}]}`,
				`{"event":"question","id":"q1","step":"a","ask":"Go on?"}`,
				`{"event":"question","id":"q2","step":"b","ask":"Which?"}`)
		case *events.AnswerReply:
			if v.Answer == "q2" {
				// Another front end answered q2 first.
				r.write(`{"event":"error","error":"not waiting","id":"q2","reply":"` + v.ID + `"}`)
				return
			}
			r.write(`{"event":"closed","id":"` + v.Answer + `","reply":"` + v.ID + `"}`)
		case *events.ControlReply:
			switch v.Control {
			case events.ControlPause:
				r.write(`{"event":"run","state":"running","controls":true,"operator":true,"pause":"paused"}`)
			case events.ControlResume:
				r.write(`{"event":"run","state":"running","controls":true,"operator":true}`)
			case events.ControlKill:
				r.write(`{"event":"done","exit":1,"end":"cancelled"}`)
				r.end()
			}
		case *events.SignalReply:
			r.write(`{"event":"signal","signal":"` + v.Signal + `","outcome":"taken","reply":"` + v.ID + `"}`)
		case *events.TitleReply:
			r.write(`{"event":"run","state":"running","controls":true,"operator":true,"title":"` + v.Title + `","title_by":"person"}`)
		case *events.OperatorReply:
			switch v.Operator {
			case events.OperatorStop:
				// The stop's answer comes once the turn's event is read: the
				// emptied queue comes before it, so that answer shows it.
				r.write(`{"event":"operator_work"}`,
					`{"event":"operator_turn","turn":{"id":"`+v.Turn+`","kind":"note",`+queued+`,"ended":"2026-12-01T10:01:00Z","outcome":"stopped"}}`)
				return
			case events.OperatorReflect:
				// A runner refuses a reflect until the run ended.
				r.write(`{"event":"error","error":"refused","message":"the run is still going","reply":"` + v.ID + `"}`)
				return
			}
			folder, _ := operator.Open(r.dir)
			os.MkdirAll(folder.TurnDir(1), 0o755)
			os.MkdirAll(filepath.Dir(folder.AnswerPath(1)), 0o755)
			os.WriteFile(folder.AnswerPath(1), []byte("It waits on q1.\n"), 0o644)
			os.WriteFile(filepath.Join(folder.TurnDir(1), "turn.json"), []byte(`{"n":1,"kind":"answer","ask":"`+v.Question+`",`+queued+`,"ended":"2026-12-01T10:02:00Z","outcome":"done","result":"It waits on q1.\n"}`), 0o644)
			r.write(`{"event":"operator_turn","turn":{"id":"t2","kind":"answer","ask":"` + v.Question + `",` + queued + `,"ended":"2026-12-01T10:02:00Z","outcome":"done","dir":"operator/turns/1","reply":"` + v.ID + `"}}`)
		}
	})
	// The run's record and its looprail, with an operator, which reflect
	// loads before it sends the runner its reply.
	op := "[metadata]\nspec_version = \"1.0.0\"\nname = \"op\"\n\n[operator]\nagent = { name = \"ops\" }\n\n[agents.ops]\nlifetime = \"run\"\n\n" +
		"[[agents.ops.llm]]\ncommand = [\"true\"]\n\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"true\"]\n"
	runRecord, _ := json.Marshal(rundir.State{Looprail: "op", File: "op.toml", Project: run.dir})
	if err := errors.Join(os.WriteFile(filepath.Join(run.dir, "op.toml"), []byte(op), 0o644),
		os.WriteFile(filepath.Join(run.dir, rundir.StateFile), runRecord, 0o644)); err != nil {
		t.Fatal(err)
	}
	run.write(`{"event":"run","state":"starting"}`,
		`{"event":"migrate","file":"a.toml","from_version":"0.9.0","to_version":"1.0.0","files":[{"path":"a.toml","version":"0.9.0","automatic":1,"by_hand":0,"diff":"-a\n+b\n"}]}`)
	stop := make(chan struct{})
	defer close(stop)
	go run.serve(stop)
	_, cs := resourceSession(t, run.runs, 0)
	id := map[string]any{"run_id": "r-1"}
	with := func(kv ...any) map[string]any {
		args := map[string]any{"run_id": "r-1"}
		for i := 0; i < len(kv); i += 2 {
			args[kv[i].(string)] = kv[i+1]
		}
		return args
	}
	// sent are the replies each tool sent the run, by their names: each
	// write tool answers once the run took its reply, so the replies read
	// since the last call are this call's.
	sent, seen := map[string][]string{}, 0
	record := func(name string) {
		got := run.replies()
		for _, l := range got[seen:] {
			if !slices.Contains(sent[name], l.Name) {
				sent[name] = append(sent[name], l.Name)
			}
		}
		seen = len(got)
	}
	status := func(name string, args map[string]any) RunOutput {
		defer record(name)
		return callStatus(t, cs, name, args)
	}
	refused := func(name string, args map[string]any) string {
		defer record(name)
		return callRefused(t, cs, name, args)
	}
	tool := func(name string, args map[string]any) *mcp.CallToolResult {
		defer record(name)
		return callTool(t, cs, name, args)
	}

	// The offer to update the files: its request carries the offer and the
	// call that answers it, and an argument of another kind is refused.
	reqs := asValue(t, tool("get_looprail_requests", with("id", "migrate")).Content[0].(*mcp.TextContent).Text).(map[string]any)["request"].(map[string]any)
	if reqs["answer"] != `{"run_id":"r-1","id":"migrate","action":"<update|cancel>"}` || reqs["migrate"] == nil {
		t.Errorf("the migrate request is %v", reqs)
	}
	if msg := refused("provide_looprail_input", with("id", "migrate", "continue", true)); !strings.Contains(msg, "is a migrate request") {
		t.Errorf("continue to the migrate request: %s", msg)
	}
	if got := status("provide_looprail_input", with("id", "migrate", "action", "update")); pendingIDs(got) != "confirm" {
		t.Errorf("after the update, pending %q", pendingIDs(got))
	}
	// The confirmation, answered with no id, as the only request it fits.
	if got := status("provide_looprail_input", with("confirm", map[string]any{"start": true, "inputs": map[string]any{"v": 3}})); pendingIDs(got) != "inputs" {
		t.Errorf("after the confirmation, pending %q", pendingIDs(got))
	}
	if got := status("provide_looprail_input", with("inputs", map[string]any{"v": 3})); pendingIDs(got) != "checkpoint" {
		t.Errorf("after the inputs, pending %q", pendingIDs(got))
	}
	if got := status("provide_looprail_input", with("id", "checkpoint", "continue", true)); pendingIDs(got) != "proceed" {
		t.Errorf("after the checkpoint, pending %q", pendingIDs(got))
	}
	if got := status("provide_looprail_input", with("id", "proceed", "continue", true)); pendingIDs(got) != "authorize-1" || got.Pending[0].Authorize == nil || !strings.Contains(got.Pending[0].Ask, "access_denied") {
		t.Errorf("after the proceed, pending %q: %+v", pendingIDs(got), got.Pending)
	}
	status("provide_looprail_input", with("authorize", map[string]any{"action": "retry"}))
	// The run event that starts the steps comes before the questions.
	waitfor.WaitFor(t, "the questions", func() bool {
		got := status("get_looprail_status", with("wait_seconds", 0))
		return pendingIDs(got) == "q1 q2" && got.Controls
	})
	if got := status("provide_looprail_input", with("id", "q1", "text", "yes")); pendingIDs(got) != "q2" {
		t.Errorf("after q1, pending %q", pendingIDs(got))
	}
	if msg := refused("provide_looprail_input", with("id", "q2", "text", "x")); !strings.Contains(msg, "another front end answered it first") {
		t.Errorf("an answer another front end gave first: %s", msg)
	}

	if got := status("control_looprail_run", with("control", "pause")); got.Pause != "paused" {
		t.Errorf("after the pause, pause %q", got.Pause)
	}
	if got := status("control_looprail_run", with("control", "resume")); got.Pause != "" {
		t.Errorf("after the resume, pause %q", got.Pause)
	}
	if got := status("set_looprail_title", with("title", "Ship it")); got.Title != "Ship it" || got.TitleBy != "person" {
		t.Errorf("after the title, title %q by %q", got.Title, got.TitleBy)
	}
	if msg := refused("stop_operator_turn", with("turn", "t9")); !strings.Contains(msg, "has t1") {
		t.Errorf("a turn the operator has not: %s", msg)
	}
	status("stop_operator_turn", with("turn", "t1"))
	if op := asValue(t, tool("get_looprail_operator", id).Content[0].(*mcp.TextContent).Text).(map[string]any); len(op["queue"].([]any)) != 0 || len(op["turns"].([]any)) != 1 {
		t.Errorf("after the stop, the operator is %v", op)
	}
	ask := tool("ask_operator", map[string]any{"run_id": "r-1", "question": "Why?"})
	if got := ask.Content[0].(*mcp.TextContent).Text; got != "It waits on q1.\n" {
		t.Errorf("ask_operator answered %q", got)
	}
	// The reflect goes to the runner, which refuses it while the run goes.
	if msg := refused("reflect", id); !strings.Contains(msg, "still going") {
		t.Errorf("reflect on the live run: %s", msg)
	}
	if got := status("control_looprail_run", with("control", "pause")); got.Pause != "paused" {
		t.Errorf("after the second pause, pause %q", got.Pause)
	}
	res := tool("resume_looprail", id)
	if last := res.Content[len(res.Content)-2].(*mcp.TextContent).Text; last != resumedByReply {
		t.Errorf("resume_looprail says %q", last)
	}
	if sig := asValue(t, tool("signal_looprail", with("step", "a")).Content[1].(*mcp.TextContent).Text).(map[string]any); sig["outcome"] != "taken" {
		t.Errorf("the signal is %v", sig)
	}

	res = tool("cancel_looprail", id)
	if last := res.Content[len(res.Content)-2].(*mcp.TextContent).Text; last != cancelledByReply {
		t.Errorf("cancel_looprail says %q", last)
	}

	var kinds []string
	for _, l := range run.replies() {
		kinds = append(kinds, fmt.Sprintf("%s %s", l.Name, reflect.TypeOf(l.Value).Elem().Name()))
	}
	want := []string{"migrate MigrateReply", "confirm ConfirmReply", "inputs InputsReply", "continue ContinueReply", "continue ContinueReply",
		"authorize AuthorizeReply", "answer AnswerReply", "answer AnswerReply", "control ControlReply", "control ControlReply", "title TitleReply",
		"operator OperatorReply", "operator OperatorReply", "operator OperatorReply", "control ControlReply", "control ControlReply",
		"signal SignalReply", "control ControlReply"}
	if !reflect.DeepEqual(kinds, want) {
		t.Errorf("the replies are\n%q\nwant\n%q", kinds, want)
	}
	if got := run.replies(); len(got) == len(want) {
		if c := got[1].Value.(*events.ConfirmReply).Confirm; c == nil || !c.Start || fmt.Sprint(c.Inputs["v"]) != "3" {
			t.Errorf("the confirm reply holds %+v", c)
		}
		if c := got[5].Value.(*events.AuthorizeReply).Authorize; c == nil || c.Form != "authorize-1" || c.Action != events.AuthorizeRetry {
			t.Errorf("the authorize reply holds %+v", c)
		}
		if c := got[13].Value.(*events.OperatorReply); c.Operator != events.OperatorReflect {
			t.Errorf("reflect sent %+v", c)
		}
		if c := got[len(got)-1].Value.(*events.ControlReply); c.Control != events.ControlKill {
			t.Errorf("cancel sent %+v", c)
		}
	}
	for _, p := range sentProblems(Answers(), sent) {
		t.Error(p)
	}
}

// sentProblems is each reply a tool sent that its Answer does not name,
// and each reply an Answer names that its tool did not send, by sent, the
// replies each tool sent the run: Answer.Replies, which the replies check
// of front/parity reads, are what the tools send.
func sentProblems(answers []Answer, sent map[string][]string) []string {
	var out []string
	for _, a := range answers {
		for _, r := range a.Replies {
			if !slices.Contains(sent[a.Name], r) {
				out = append(out, fmt.Sprintf("the Answer of %s says it sends the reply %s, which it did not send", a.Name, r))
			}
		}
		for _, r := range sent[a.Name] {
			if !slices.Contains(a.Replies, r) {
				out = append(out, fmt.Sprintf("%s sent the reply %s, which its Answer does not name", a.Name, r))
			}
		}
	}
	slices.Sort(out)
	return out
}

// A tool that sends a reply its Answer does not name fails, and so does an
// Answer that names a reply its tool did not send.
func TestAToolWhoseRepliesDifferFromItsAnswerFails(t *testing.T) {
	sent := map[string][]string{"set_looprail_title": {"title", "control"}, "control_looprail_run": nil}
	answers := slices.DeleteFunc(Answers(), func(a Answer) bool {
		return a.Name != "set_looprail_title" && a.Name != "control_looprail_run"
	})
	want := []string{
		"set_looprail_title sent the reply control, which its Answer does not name",
		"the Answer of control_looprail_run says it sends the reply control, which it did not send",
	}
	if got := sentProblems(answers, sent); !slices.Equal(got, want) {
		t.Errorf("problems\n%q\nwant\n%q", got, want)
	}
}

// A run event that shows an earlier person's title, such as one a pause
// sends before the run reads the title reply, does not end the wait.
func TestTitleWaitEndsOnlyOnTheTitleAsked(t *testing.T) {
	run := func(title, by string) *events.Run {
		return &events.Run{Event: "run", Title: title, TitleBy: by}
	}
	cases := []struct {
		name, asked string
		ev          any
		want        bool
	}{
		{"an earlier person's title", "New title", run("Old title", events.TitleByPerson), false},
		{"the title asked", "New title", run("New title", events.TitleByPerson), true},
		{"the title asked, cleaned", "  New\ttitle\n", run("New title", events.TitleByPerson), true},
		{"the operator's title", "New title", run("New title", events.TitleByOperator), false},
		{"not a run event", "New title", &events.Done{}, false},
		{"a clear, a person's title stands", "", run("Old title", events.TitleByPerson), false},
		{"a clear, the operator's title", " \n", run("Op title", events.TitleByOperator), true},
		{"a clear, no title", "", run("", ""), true},
	}
	for _, c := range cases {
		if got := titleTook(owner{}.CleanTitle(c.asked))(c.ev); got != c.want {
			t.Errorf("%s: titleTook(%q) = %v, want %v", c.name, c.asked, got, c.want)
		}
	}
}
