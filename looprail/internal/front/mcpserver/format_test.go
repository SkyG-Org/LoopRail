package mcpserver

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// fullRun is the run of the full status of rv.
func fullRun(rv runView) RunOutput { return runStatus(rv, view{}).Runs[0] }

// question is an open question of a step.
func question(id, step string) *model.Request {
	return &model.Request{ID: id, Kind: model.KindQuestion, Step: step, Path: step}
}

// The steps carry everything a table of them shows: the times, the
// elapsed time at the answer, the model, the tokens, the brief and the
// summaries, with the run's total tokens, and a for_each step its items.
func TestAScriptStepShowsItsRuntimeAndItsLog(t *testing.T) {
	now := time.Date(2026, 11, 11, 12, 0, 0, 0, time.UTC)
	start := now.Add(-time.Minute)
	s := &model.Step{Name: "count", Kind: "script", Status: model.Running, Started: &start,
		Input: "runtime helper: tally.py", OutputLog: "steps/count/output.log"}
	got := stepOutput(s, now, false)
	if got.Kind != "script" || got.Input != s.Input || got.OutputLog != s.OutputLog {
		t.Errorf("kind %q input %q log %q", got.Kind, got.Input, got.OutputLog)
	}
}

func TestStatusCarriesWhatTheStepTableShowed(t *testing.T) {
	start := time.Now().Add(-3 * time.Minute)
	m := &model.Run{Changes: &events.Changes{Added: 4, FilesRead: 2}, Steps: []*model.Step{
		{Name: "code", Status: "running", Started: &start, Model: "claude-agent-acp opus", Brief: "/w/briefs/code.md", Input: "brief code.md", Output: "a|b",
			Tokens: &events.Tokens{In: 120400, Out: 6100, Context: 38200}, Loops: 2, Retry: 2, Feedback: "use the fixture", Waiting: "a slot", Error: "boom\nmore",
			Log: "logs/0001/code~2", SessionWhy: "a new session", Tools: 14, Failover: "a person skipped the failure"},
		{Name: "fix", Status: "passed", Tokens: &events.Tokens{In: 900, Out: 50}, Accepted: ptr(true),
			Items: []*model.Item{{Index: 0, Label: `"a"`, Status: "passed"}, {Index: 1, Label: `"b"`, Status: "passed"}, {Index: 2, Status: "failed", Error: "x\ny"}}},
		{Name: "ship", Status: "pending"},
	}}
	run := fullRun(fixture(runRunning, Facts{}, m))
	code, fix, ship := run.Steps[0], run.Steps[1], run.Steps[2]
	if code.Started == nil || code.Elapsed != "3m00s" || code.Model != "claude-agent-acp opus" || code.Brief != "/w/briefs/code.md" || code.Input != "brief code.md" || code.Output != "a|b" {
		t.Errorf("code %+v", code)
	}
	if *code.Tokens != (events.Tokens{In: 120400, Out: 6100, Context: 38200}) || code.Loops != 2 || len(code.Retries) != 2 || code.Retries[1] != "use the fixture" ||
		code.Waiting != "a slot" || code.Error != "boom" {
		t.Errorf("code's notes %+v", code)
	}
	if code.Log != "logs/0001/code~2" || code.Session != "a new session" || code.Tools != 14 || code.Failover != "a person skipped the failure" {
		t.Errorf("code's pointers %+v", code)
	}
	if !*fix.Accepted || len(fix.Items) != 3 || fix.Items[1].Label != `"b"` || fix.Items[2].Error != "x" || ship.Elapsed != "" || ship.Started != nil || ship.Tokens != nil {
		t.Errorf("fix %+v, ship %+v", fix, ship)
	}
	if *run.Tokens != (events.Tokens{In: 121300, Out: 6150, Context: 38200}) || run.Changes.Added != 4 || run.Done != 1 || run.Total != 3 {
		t.Errorf("run %+v", run)
	}
}

// The status carries what the run event says of the run: its session and
// those before, its pause, its controls, its operator, its inputs, how to
// resume it and the signals it keeps.
func TestStatusCarriesWhatTheRunEventSays(t *testing.T) {
	m := model.New()
	m.Apply(&events.Run{State: events.RunStarting})
	m.Apply(&events.Done{Exit: 1, End: runCancelled})
	m.Apply(&events.Run{State: events.RunStarting})
	m.Apply(&events.Run{State: events.RunRunning, Pause: "paused", Controls: true, Operator: true, Inputs: map[string]map[string]any{"": {"slug": "x"}}})
	run := fullRun(fixture(runRunning, Facts{}, m))
	if run.Session != 2 || len(run.Sessions) != 1 || run.Sessions[0].End != runCancelled || run.Pause != "paused" || !run.Controls || !run.Ask || run.Inputs[""]["slug"] != "x" {
		t.Errorf("run %+v", run)
	}
	m.Apply(&events.Run{State: events.RunDone, Resume: "looprail run --continue x", Signals: []events.SignalKeeper{{Step: "gate"}}})
	m.Apply(&events.Done{Exit: 1, End: runFailed})
	ended := fullRun(runView{facts: Facts{ID: "r-1"}, m: m, state: runState(m, Facts{}, false)})
	if ended.State != runFailed || ended.End != runFailed || ended.Resume != "looprail run --continue x" || len(ended.Signals) != 1 || ended.Signals[0].Step != "gate" {
		t.Errorf("ended %+v", ended)
	}
}

func TestLastOutputDropsColourAndHarnessNoise(t *testing.T) {
	got := readableOutput([]string{
		"looprail: run folder /r",
		"[session/create] sessionId=690c phase=settings durationMs=16 totalMs=17",
		"[session/query] sessionId=690c resume=none apiType=native baseUrl=native",
		`time=2026-11-11T16:44:53.387-05:00 level=INFO msg="connection closed" cause="peer connection closed"`,
		`time=2026-11-11T16:44:53.387-05:00 level=ERROR msg="write failed"`,
		"\x1b[1;36m==> docs\x1b[0m",
		"\x1b[1;32mok\x1b[0m",
	})
	want := []string{"looprail: run folder /r", `time=2026-11-11T16:44:53.387-05:00 level=ERROR msg="write failed"`, "==> docs", "ok"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

func TestStatusGivesTheViewCommands(t *testing.T) {
	run := fullRun(fixture(runRunning, Facts{ID: "code-1", Dir: "/p/.looprail/runs/code-1"}, nil))
	if f := run.Follow; f == nil || f.Terminal != "looprail runs status --watch '/p/.looprail/runs/code-1'" || f.Browser != "looprail runs status --web '/p/.looprail/runs/code-1'" {
		t.Errorf("follow %+v", run.Follow)
	}
}

func TestStatusForAStepListsItsFilesAndCommands(t *testing.T) {
	files := &events.Files{Read: []string{"a.go", "b.go"}, ReadDropped: 3, Edited: []string{"a.go"}, Commands: []string{"go test ./..."}}
	rv := fixture(runRunning, Facts{ID: "code-1", Dir: "/p/.looprail/runs/code-1"}, &model.Run{Steps: []*model.Step{
		{Name: "code", Status: "running", Changes: &events.Changes{Added: 2, FilesEdited: 1, FilesRead: 5}, Files: files},
		{Name: "review", Status: "passed", Files: files},
	}})
	res, _ := runResult(rv, view{step: "code"})
	if j := blocks(res)[0]; strings.Count(j, `"files"`) != 1 || !strings.Contains(j, `"read_dropped": 3`) || !strings.Contains(j, `"go test ./..."`) {
		t.Errorf("the data does not carry the files of only the named step:\n%s", j)
	}
	if strings.Contains(blocks(statusResult(rv))[0], `"files"`) {
		t.Error("a status for no step lists files")
	}
	var cursor uint64 = 1
	if out := runStatus(rv, view{step: "review", since: &cursor}); len(out.Runs[0].Steps) != 2 || out.Runs[0].Steps[1].Files == nil {
		t.Errorf("a since answer for a step that ended lacks it: %+v", out.Runs[0].Steps)
	}
	if out := runStatus(rv, view{step: "nope"}); out.Runs[0].Missing != "nope" {
		t.Errorf("a step the run lacks: %+v", out.Runs[0])
	}
}

func TestStatusCarriesAFailureWithItsChoicesAndReply(t *testing.T) {
	q := question("q1", "gate")
	q.Choices = []string{"retry", "skip", "stop", "feedback", "ask"}
	q.Failure = &events.Failure{Error: "rejected", Summary: "could not generate summary", Reply: "The fixture is missing.\n", Output: "\x1b[1mFAIL\x1b[0m\n", Log: "/runs/x/logs/0001/gate~1"}
	got := fullRun(fixture(runNeedsInput, Facts{ID: "code-1"}, &model.Run{Requests: []*model.Request{q}})).Pending[0]
	if got.Ask != "step gate failed: rejected" || got.Failure.Summary != "could not generate summary" || got.Failure.Reply != "The fixture is missing.\n" ||
		got.Failure.Log != "/runs/x/logs/0001/gate~1" || got.Failure.Output != "FAIL" || len(got.Choices) != 5 {
		t.Errorf("request %+v, failure %+v", got, got.Failure)
	}
	if got.Answer != `{"run_id":"code-1","id":"q1","action":"<retry|skip|stop|feedback|ask>"}` {
		t.Errorf("answer %s", got.Answer)
	}
}

func operatorRun() (Facts, *model.Run) {
	q := question("q1", "test")
	q.Choices = []string{"retry", "skip", "stop", "fix"}
	q.Failure = &events.Failure{Error: "exit 1", Operator: &events.OperatorResponse{Verdict: events.VerdictAnswer,
		WhatHappened: "TestLogin could not open its fixture.", LikelyCause: "testdata/login.json was never copied.", Confidence: "high",
		Recommended: &events.Recommendation{Choice: "fix", Evidence: "open .tmp/login.json: no such file"},
		Fix:         &events.FixProposal{Number: 1, Kind: "shell", Description: "Copy the fixture.", Commands: []string{"cp testdata/login.json .tmp/"}}}}
	return Facts{ID: "code-1", Dir: "/r"}, &model.Run{Operator: &model.Operator{State: "running"},
		Steps:    []*model.Step{{Name: "test", Status: "failed", Note: "The fixture\nis missing."}},
		Requests: []*model.Request{q}}
}

func TestStatusCarriesTheOperatorsNoteResponseAndFix(t *testing.T) {
	f, m := operatorRun()
	out := runStatus(fixture(runNeedsInput, f, m), view{})
	run := out.Runs[0]
	if run.Steps[0].OperatorNote != "The fixture is missing." || run.Operator == nil || run.Operator.State != "running" {
		t.Errorf("run %+v", run)
	}
	q := run.Pending[0]
	if op := q.Failure.Operator; op == nil || op.WhatHappened != "TestLogin could not open its fixture." || op.Confidence != "high" || op.Fix.Commands[0] != "cp testdata/login.json .tmp/" {
		t.Errorf("the operator's response %+v", q.Failure.Operator)
	}
	want := `{"action":"fix","id":"q1","run_id":"code-1"}`
	if q.Recommended != want || !strings.Contains(out.Next, "If the user takes its recommendation, call provide_looprail_input "+want+".") {
		t.Errorf("recommended %q, next %q", q.Recommended, out.Next)
	}
}

func TestStatusNamesTheRunsTitle(t *testing.T) {
	f, m := operatorRun()
	m.Design = &events.Design{Looprail: "code"}
	if run := fullRun(fixture(runNeedsInput, f, m)); run.Title != "" || run.Looprail != "code" {
		t.Errorf("no title: %+v", run)
	}
	m.Title, m.TitleBy = "Fix flaky\ntrail test", events.TitleByOperator
	if run := fullRun(fixture(runNeedsInput, f, m)); run.Title != "Fix flaky trail test" {
		t.Errorf("the operator's title: %q", run.Title)
	}
}

func TestStatusCarriesAFailedOperatorAndTheQuestionStands(t *testing.T) {
	f, m := operatorRun()
	m.Operator = &model.Operator{State: "failed", Error: "the harness exited"}
	m.Requests[0].Failure.Operator = nil
	m.Requests[0].Choices = m.Requests[0].Choices[:3]
	out := runStatus(fixture(runNeedsInput, f, m), view{})
	run := out.Runs[0]
	if run.Operator.State != "failed" || run.Operator.Error != "the harness exited" || run.Pending[0].Answer != `{"run_id":"code-1","id":"q1","action":"<retry|skip|stop>"}` {
		t.Errorf("run %+v", run)
	}
	if run.Pending[0].Recommended != "" || strings.Contains(out.Next, "recommends") {
		t.Errorf("a question with no response carries a recommendation: %+v, %s", run.Pending[0], out.Next)
	}
}

func TestAnEndedRunWithAnOperatorNamesReflect(t *testing.T) {
	for _, state := range []string{runPassed, runFailed, runCancelled, runInterrupted} {
		rv := fixture(state, Facts{ID: "r1"}, &model.Run{Operator: &model.Operator{State: "stopped"}})
		if next := nextStep(rv); !strings.Contains(next, `call reflect {"run_id":"r1"}`) || strings.Contains(next, "nothing more to call") {
			t.Errorf("%s: %s", state, next)
		}
		rv.m.Operator = nil
		if next := nextStep(rv); strings.Contains(next, "reflect") {
			t.Errorf("%s with no operator: %s", state, next)
		}
	}
	rv := fixture(runRunning, Facts{ID: "r1"}, &model.Run{Operator: &model.Operator{State: "running"}})
	if next := nextStep(rv); strings.Contains(next, "reflect") {
		t.Errorf("a live run: %s", next)
	}
}

// An agent's question carries its kind, its options or its form's schema,
// its attachments and the operator's proposal, with the calls that answer
// it, decline it and give the proposal.
func TestStatusCarriesAnAgentsQuestionAndTheCallsThatAnswerIt(t *testing.T) {
	agentQ := func(id, kind string) *model.Request {
		q := question(id, "code")
		q.Ask, q.Source, q.QuestionKind = "Which?", events.SourceAgent, kind
		return q
	}
	choice := agentQ("q1", "choice")
	choice.Choices = []string{"api", "ui"}
	choice.Options = []events.Option{{ID: "api", Label: "The API"}, {ID: "ui"}}
	choice.Attachments = []events.Attachment{{Path: "/w/plan.md", Size: 12, Type: "text/markdown"}}
	choice.Proposal = &events.Proposal{Value: "api", Evidence: "the plan names it"}
	form := agentQ("q2", "form")
	form.Schema = json.RawMessage(`{"type":"object","properties":{"n":{"type":"integer"}},"required":["n"]}`)
	multi := agentQ("q4", "multi_choice")
	multi.Options = choice.Options
	rv := fixture(runNeedsInput, Facts{ID: "code-1", Dir: "/r"}, &model.Run{Requests: []*model.Request{choice, form, agentQ("q3", "confirm"), multi, agentQ("q5", "")}})
	out := runStatus(rv, view{})
	p := out.Runs[0].Pending
	if p[0].QuestionKind != "choice" || p[0].Options[0].Label != "The API" || p[0].Attachments[0].Path != "/w/plan.md" || p[0].Proposal.Evidence != "the plan names it" {
		t.Errorf("q1 %+v", p[0])
	}
	if schema, ok := p[1].Schema.(map[string]any); !ok || schema["type"] != "object" {
		t.Errorf("q2's schema %#v", p[1].Schema)
	}
	for i, want := range []string{
		`{"run_id":"code-1","id":"q1","values":"<api|ui>"}`,
		`{"run_id":"code-1","id":"q2","values":{"<field>": <value>, ...}}`,
		`{"run_id":"code-1","id":"q3","values":<true|false>}`,
		`{"run_id":"code-1","id":"q4","values":["<api|ui>", ...]}`,
		`{"run_id":"code-1","id":"q5","text":"..."}`,
	} {
		if p[i].Answer != want {
			t.Errorf("%s answer %s, want %s", p[i].ID, p[i].Answer, want)
		}
	}
	if p[0].Decline != `{"action":"decline","id":"q1","run_id":"code-1"}` || p[0].Proposed != `{"id":"q1","run_id":"code-1","values":"api"}` {
		t.Errorf("q1's calls %+v", p[0])
	}
	if !strings.Contains(out.Next, `only the user decides to give it. If the user takes its proposal, call provide_looprail_input {"id":"q1","run_id":"code-1","values":"api"}.`) {
		t.Errorf("next %s", out.Next)
	}
}

// The checkpoint and proceed questions are checkpoint requests, each
// asked in words and answered by its id; the inputs form carries its
// fields as its schema.
func TestStatusCarriesTheRequestsBeforeTheSteps(t *testing.T) {
	saved := time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC)
	m := model.New()
	m.Apply(&events.Inputs{Fields: []events.Field{{Name: "who"}}})
	rv := fixture(runAwaitingInputs, Facts{ID: "r-1"}, m)
	if p := fullRun(rv).Pending; len(p) != 1 || p[0].Kind != "inputs" || p[0].Answer != `{"run_id":"r-1","inputs":{...}}` || p[0].Schema == nil {
		t.Errorf("inputs %+v", p)
	}
	m.Apply(&events.Checkpoint{Saved: saved, Finished: []string{"plan"}})
	p := fullRun(fixture(runNeedsInput, Facts{ID: "r-1"}, m)).Pending
	if len(p) != 1 || p[0].Kind != "checkpoint" || p[0].ID != "checkpoint" || !strings.Contains(p[0].Ask, "saved 2026-11-02T10:00:00Z, with plan finished") {
		t.Errorf("checkpoint %+v", p)
	}
	m.Apply(&events.Proceed{Why: "the brief changed"})
	p = fullRun(fixture(runNeedsInput, Facts{ID: "r-1"}, m)).Pending
	if len(p) != 1 || p[0].Kind != "checkpoint" || p[0].ID != "proceed" || p[0].Answer != `{"continue":true,"id":"proceed","run_id":"r-1"}` ||
		!strings.Contains(p[0].Ask, "the brief changed") {
		t.Errorf("proceed %+v", p)
	}
}

func TestStatusOfARunAnotherProcessRunsGivesTheCallAndTheTerminalCommand(t *testing.T) {
	q := question("q1", "gate")
	q.Ask, q.Choices = "Go on?", []string{"retry", "stop"}
	rv := fixture(runNeedsInput, Facts{ID: "code-1", Dir: "/runs/code-1", Foreign: true, PID: 42, Note: "run by process 42, which this server did not start: it reports and answers the run, and only that process can cancel or resume it"},
		&model.Run{Design: &events.Design{Looprail: "code"}, Requests: []*model.Request{q}})
	out := runStatus(rv, view{})
	run := out.Runs[0]
	if !strings.HasPrefix(run.Note, "run by process 42") || !run.Foreign || run.PID != 42 || run.Pending[0].Terminal != "looprail runs answer /runs/code-1 --id q1 <retry | stop> [text]" {
		t.Errorf("run %+v", run)
	}
	if !strings.Contains(out.Next, `provide_looprail_input {"run_id":"code-1","id":"q1"`) || !strings.Contains(out.Next, "terminal command") {
		t.Errorf("next %s", out.Next)
	}
}

// A failed run gives its last output and names the steps that hit a usage
// limit in every view, so the user hears why it failed and when to resume.
func TestAFailedRunGivesItsLastOutputAndWhenToResume(t *testing.T) {
	var cursor uint64 = 3
	rv := fixture(runFailed, Facts{Resumable: true, Output: []string{"\x1b[1mquota\x1b[0m"}},
		&model.Run{Steps: []*model.Step{{Name: "code", Status: "failed", Outcome: "limited"}}})
	for name, v := range map[string]view{"brief": {detail: DetailBrief}, "since": {since: &cursor}, "normal": {detail: DetailNormal}} {
		out := runStatus(rv, v)
		run := out.Runs[0]
		if len(run.LastOutput) != 1 || run.LastOutput[0] != "quota" || run.Limited[0] != "code" || run.Steps[0].Outcome != "limited" {
			t.Errorf("%s: %+v", name, run)
		}
		if !strings.Contains(out.Next, "Steps code hit a usage limit or an API error: tell the user to resume once the limit resets or the provider recovers.") {
			t.Errorf("%s next: %s", name, out.Next)
		}
	}
}

// The operator's operator_command question tells the caller that
// run_edited takes the command to run as its text, both from this server
// and from a terminal when another process runs the run.
func TestTheOperatorsCommandQuestionSaysRunEditedTakesTheCommand(t *testing.T) {
	q := &model.Request{ID: "1-3", Kind: model.KindQuestion, About: events.AboutOperatorCommand, Ask: "The operator asks you to run a command.",
		Choices: []string{"run", "run_edited", "decline"}}
	out := runStatus(fixture(runNeedsInput, Facts{ID: "code-1", Dir: "/r"}, &model.Run{Requests: []*model.Request{q}}), view{})
	want := `{"run_id":"code-1","id":"1-3","action":"<run|run_edited|decline>","text":"<with run_edited only: the command to run in its place>"}`
	if got := out.Runs[0].Pending[0]; got.Answer != want || got.About != events.AboutOperatorCommand {
		t.Errorf("pending %+v, want answer %s", got, want)
	}
	if !strings.Contains(out.Next, want) {
		t.Errorf("next %s", out.Next)
	}
	foreign := runStatus(fixture(runNeedsInput, Facts{ID: "code-1", Dir: "/runs/code-1", Foreign: true}, &model.Run{Requests: []*model.Request{q}}), view{})
	if got := foreign.Runs[0].Pending[0].Terminal; got != "looprail runs answer /runs/code-1 --id 1-3 run. Or, to run your own command in its place: looprail runs answer /runs/code-1 --id 1-3 run_edited --text '<your command>'. Or, to run nothing: looprail runs answer /runs/code-1 --id 1-3 decline" {
		t.Errorf("terminal %s", got)
	}
}

// The operator's latest status update carries its estimate in words,
// finished once the run ended, and unknown with no estimate or once its
// latest end passed, which keeps the times it gave.
func TestStatusCarriesTheOperatorsStatusUpdate(t *testing.T) {
	now := time.Now()
	f, m := operatorRun()
	rv := fixture(runNeedsInput, f, m)
	rv.posted = now
	m.Operator.Status = &events.Operator{Kind: "status", Headline: "Fixing the fixture", Confidence: "medium",
		ETA: &events.ETA{From: now.Add(12 * time.Minute), To: now.Add(20 * time.Minute), Basis: "2 steps left"}}
	op := runOutput(rv, view{}, now).Operator
	if u := op.Status; u == nil || u.Headline != "Fixing the fixture" || u.Estimate != "about 12 to 20 min more" || u.Confidence != "medium" || u.ETA.Basis != "2 steps left" || !u.Posted.Equal(now) {
		t.Errorf("status update %+v", op.Status)
	}
	// A run that ended has no estimate, though the update's end lies ahead.
	exit := 1
	m.Exit = &exit
	if u := runOutput(rv, view{}, now).Operator.Status; u.Estimate != model.EstimateEnded {
		t.Errorf("the update of a run that ended says %q", u.Estimate)
	}
	m.Exit = nil
	m.Operator.Status = &events.Operator{Kind: "status", Headline: "Fixing the fixture", Confidence: "medium",
		ETA: &events.ETA{From: now.Add(-30 * time.Minute), To: now.Add(-time.Minute), Basis: "2 steps left", Source: events.ETAOperator}}
	if u := runOutput(rv, view{}, now).Operator.Status; u.Estimate != "unknown" || u.ETA == nil || u.ETA.Source != events.ETAOperator {
		t.Errorf("an update whose estimate ran out %+v", u)
	}
	m.Operator.Status = &events.Operator{Kind: "status", Headline: "Unsure", Confidence: "low"}
	if u := runOutput(rv, view{}, now).Operator.Status; u.Estimate != "unknown" || u.ETA != nil {
		t.Errorf("an update with no estimate %+v", u)
	}
	m.Operator.Status = nil
	if runOutput(rv, view{}, now).Operator.Status != nil {
		t.Error("a run with no update shows one")
	}
}

// A human step's typed question carries its kind and the call that answers
// it with values, but no decline; another process's run gives the command
// with --value.
func TestStatusCarriesAStepsTypedQuestion(t *testing.T) {
	q := question("q1", "pick")
	q.Ask, q.QuestionKind = "Which?", "multi_choice"
	q.Options = []events.Option{{ID: "1412", Group: "Worth doing", Selected: true}, {ID: "1398"}}
	m := &model.Run{Requests: []*model.Request{q}}
	out := runStatus(fixture(runNeedsInput, Facts{ID: "pick-1", Dir: "/r"}, m), view{})
	p := out.Runs[0].Pending[0]
	if p.QuestionKind != "multi_choice" || p.Decline != "" || p.Answer != `{"run_id":"pick-1","id":"q1","values":["<1412|1398>", ...]}` || p.Options[0].Group != "Worth doing" {
		t.Errorf("q1 %+v", p)
	}
	if strings.Contains(out.Next, "leave it to the agent") {
		t.Errorf("next %s", out.Next)
	}
	if got := runStatus(fixture(runNeedsInput, Facts{ID: "pick-1", Dir: "/r", Foreign: true}, m), view{}).Runs[0].Pending[0].Terminal; got != `looprail runs answer /r --id q1 --value '["<option id>", ...]'` {
		t.Errorf("terminal %s", got)
	}
}

// A run whose steps at work only wait shows its waits apart from pending,
// and next never asks to answer them.
func TestAWaitingRunShowsItsWaitsAndAsksForNoAnswer(t *testing.T) {
	since := time.Now().Add(-2 * time.Minute)
	m := &model.Run{Steps: []*model.Step{{Name: "devqueue", Path: "devqueue", Kind: "wait", Status: "running", Started: &since, Input: "waiting for: the device test"}},
		Waits: []*model.Wait{{ID: "q1", Step: "devqueue", Path: "devqueue", Description: "the device test", Until: "file", Since: &since}}}
	rv := fixture(runWaiting, Facts{}, m)
	out := runStatus(rv, view{})
	run := out.Runs[0]
	if len(run.Pending) != 0 || len(run.Waiting) != 1 || run.Waiting[0].Description != "the device test" || run.Waiting[0].Until != "file" || run.Waiting[0].Waited != "2m00s" {
		t.Errorf("pending %+v, waiting %+v", run.Pending, run.Waiting)
	}
	if run.Steps[0].Waiting != "the device test" || run.Steps[0].Ended != "" {
		t.Errorf("step %+v", run.Steps[0])
	}
	// Once it settles, the step says how its wait ended, as every front
	// end words it.
	failed := stepOutput(&model.Step{Name: "devqueue", Kind: "wait", Status: "failed", Error: "the device test failed\nmore"}, time.Now(), false)
	if failed.Ended != "its condition failed: the device test failed" {
		t.Errorf("a failed wait ended %q", failed.Ended)
	}
	if strings.Contains(out.Next, "provide_looprail_input") || !strings.Contains(out.Next, "get_looprail_status") {
		t.Errorf("next %s", out.Next)
	}
	if TaskStatus(rv.state) != "working" || taskMessage(rv, rv.state) != "waiting: devqueue waiting for: the device test" || runLogLevel(rv.state) != "" {
		t.Errorf("task %s %q", TaskStatus(rv.state), taskMessage(rv, rv.state))
	}
}

// A wait on until.api gives its attempt, the time left of its timeout and
// what its requests met, so a poll that gets a 503 shows it.
func TestAWaitShowsWhatItMet(t *testing.T) {
	now := time.Now()
	since, ends := now.Add(-40*time.Minute), now.Add(50*time.Minute)
	w := waitOutput(&model.Wait{ID: "q1", Step: "ci", Description: "the CI build", Until: "api", Since: &since, Attempt: 2, Attempts: 3,
		Timeout: "90m", TimeoutAt: &ends, API: &events.WaitAPI{Requests: 9, Status: 503, Unanswered: 3, MaxUnanswered: 5}}, now)
	if w.Attempt != 2 || w.Attempts != 3 || w.Timeout != "90m" || w.TimeoutLeft != "50m00s" || w.Waited != "40m00s" || w.TakesSignal {
		t.Errorf("wait %+v", w)
	}
	if w.API == nil || w.API.Status != 503 || w.API.Unanswered != 3 || w.API.MaxUnanswered != 5 || w.API.Requests != 9 {
		t.Errorf("api %+v", w.API)
	}
	if s := waitOutput(&model.Wait{ID: "q2", Step: "gate", Until: "signal", TakesSignal: true}, now); !s.TakesSignal || s.API != nil || s.TimeoutLeft != "" {
		t.Errorf("signal wait %+v", s)
	}
}

// The state of a run comes from its events and how its process ended: a
// done event says how it ended, but a cancel wins over a failure; a
// process that ended with no done event passed when it exited 0, and is
// interrupted when it left a checkpoint, else failed.
func TestTheRunStateComesFromItsEventsAndItsProcess(t *testing.T) {
	m := model.New()
	if got := runState(m, Facts{Live: true}, false); got != runRunning {
		t.Errorf("a live run with no event is %s", got)
	}
	if got := runState(m, Facts{}, true); got != runRunning {
		t.Errorf("a run whose last events are still read is %s", got)
	}
	for _, c := range []struct {
		f    Facts
		want string
	}{
		{Facts{Exit: ptr(0)}, runPassed},
		{Facts{Exit: ptr(1), Cancelled: true, Checkpoint: true}, runCancelled},
		{Facts{Exit: ptr(1), Checkpoint: true}, runInterrupted},
		{Facts{Exit: ptr(1)}, runFailed},
		{Facts{StartErr: "no runner"}, runFailed},
	} {
		if got := runState(m, c.f, false); got != c.want {
			t.Errorf("%+v: %s, want %s", c.f, got, c.want)
		}
	}
	m.Apply(&events.Done{Exit: 1, End: runFailed})
	if got := runState(m, Facts{Cancelled: true}, false); got != runCancelled {
		t.Errorf("a cancelled run whose done event says failed is %s", got)
	}
	if got := runState(m, Facts{Live: true}, false); got != runRunning {
		t.Errorf("a run whose done event came while the server's runner of it ends is %s", got)
	}
	if got := runState(m, Facts{Live: true, Foreign: true}, false); got != runFailed {
		t.Errorf("a run whose done event came while another process ends is %s", got)
	}
	m.Apply(&events.Done{Exit: 1, End: runInterrupted})
	if got := runState(m, Facts{}, false); got != runInterrupted {
		t.Errorf("a run whose done event says interrupted is %s", got)
	}
}

// The status names a ticket's item by the title the operator gave its run,
// and each step inside it by that title in place of the item's index; an
// item with no title keeps its index, and the run keeps its own title.
func TestStatusNamesATicketStepByItsTitle(t *testing.T) {
	m := model.New()
	zero, one := 0, 1
	for _, ev := range []any{
		&events.Step{Event: "step", Step: "single-ticket", Status: "running", Loops: 1},
		&events.Step{Event: "step", Step: "single-ticket", Item: &zero, Status: "running", Loops: 1},
		&events.Step{Event: "step", Step: "single-ticket", Item: &one, Status: "running", Loops: 1},
		&events.Step{Event: "step", Step: "single-ticket[0]/code", Status: "running", Loops: 1},
		&events.Step{Event: "step", Step: "single-ticket[1]/code", Status: "running", Loops: 1},
		&events.Operator{Event: "operator", Kind: "title", Step: "single-ticket", Item: &zero, Text: "#1563"},
	} {
		m.Apply(ev)
	}
	out := runOutput(fixture(runRunning, Facts{}, m), view{}, time.Now())
	if out.Title != "" {
		t.Errorf("an item run's title titled the run: %q", out.Title)
	}
	shown := map[string]string{}
	for _, s := range out.Steps {
		shown[s.Name] = s.Shown
		if s.Name == "single-ticket" {
			if len(s.Items) != 2 || s.Items[0].Title != "#1563" || s.Items[1].Title != "" {
				t.Errorf("the items %+v", s.Items)
			}
		}
	}
	if shown["single-ticket[0]/code"] != "single-ticket[#1563]/code" || shown["single-ticket[1]/code"] != "" || shown["single-ticket"] != "" {
		t.Errorf("the steps show as %q", shown)
	}
}
