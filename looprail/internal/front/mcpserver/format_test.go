package mcpserver

import (
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/supervisor"
)

// fullRun is the run of the full status of st.
func fullRun(st supervisor.Status) RunOutput { return runStatus(st, view{}).Runs[0] }

// The steps carry everything a table of them shows: the times, the
// elapsed time at the answer, the model, the tokens, the brief and the
// summaries, with the run's total tokens.
func TestStatusCarriesWhatTheStepTableShowed(t *testing.T) {
	start := time.Now().Add(-3 * time.Minute)
	accepted := true
	run := fullRun(supervisor.Status{ID: "r-1", State: supervisor.Running, Changes: &engine.Changes{Added: 4, FilesRead: 2}, Steps: []supervisor.Step{
		{Name: "code", Status: "running", Started: &start, Model: "claude-agent-acp opus", Brief: "/w/briefs/code.md", Input: "brief code.md", Output: "a|b",
			Tokens: &supervisor.Tokens{In: 120400, Out: 6100, Context: 38200}, Loops: 2, Retries: []string{"", "use the fixture"}, Waiting: "a slot", Error: "boom\nmore"},
		{Name: "fix", Status: "passed", Tokens: &supervisor.Tokens{In: 900, Out: 50}, Accepted: &accepted, Items: map[string]int{"passed": 3}},
		{Name: "ship", Status: "pending"},
	}})
	code, fix, ship := run.Steps[0], run.Steps[1], run.Steps[2]
	if code.Started == nil || code.Elapsed != "3m00s" || code.Model != "claude-agent-acp opus" || code.Brief != "/w/briefs/code.md" || code.Input != "brief code.md" || code.Output != "a|b" {
		t.Errorf("code %+v", code)
	}
	if *code.Tokens != (supervisor.Tokens{In: 120400, Out: 6100, Context: 38200}) || code.Loops != 2 || len(code.Retries) != 2 || code.Waiting != "a slot" || code.Error != "boom" {
		t.Errorf("code's notes %+v", code)
	}
	if !*fix.Accepted || fix.Items["passed"] != 3 || ship.Elapsed != "" || ship.Started != nil || ship.Tokens != nil {
		t.Errorf("fix %+v, ship %+v", fix, ship)
	}
	if *run.Tokens != (supervisor.Tokens{In: 121300, Out: 6150, Context: 38200}) || run.Changes.Added != 4 || run.Done != 1 || run.Total != 3 {
		t.Errorf("run %+v", run)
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
	run := fullRun(supervisor.Status{ID: "code-1", State: supervisor.Running, Dir: "/p/.looprail/runs/code-1"})
	if f := run.Follow; f == nil || f.Terminal != "looprail runs status --watch '/p/.looprail/runs/code-1'" || f.Browser != "looprail runs status --web '/p/.looprail/runs/code-1'" {
		t.Errorf("follow %+v", run.Follow)
	}
}

func TestStatusForAStepListsItsFilesAndCommands(t *testing.T) {
	files := &engine.Files{Read: []string{"a.go", "b.go"}, ReadDropped: 3, Edited: []string{"a.go"}, Commands: []string{"go test ./..."}}
	st := supervisor.Status{ID: "code-1", State: supervisor.Running, Dir: "/p/.looprail/runs/code-1", Steps: []supervisor.Step{
		{Name: "code", Status: "running", Changes: &engine.Changes{Added: 2, FilesEdited: 1, FilesRead: 5}, Files: files},
		{Name: "review", Status: "passed", Files: files},
	}}
	res := stepStatusResult(st, "code")
	if j := blocks(res)[0]; strings.Count(j, `"files"`) != 1 || !strings.Contains(j, `"read_dropped": 3`) || !strings.Contains(j, `"go test ./..."`) {
		t.Errorf("the data does not carry the files of only the named step:\n%s", j)
	}
	if strings.Contains(blocks(statusResult(st))[0], `"files"`) {
		t.Error("a status for no step lists files")
	}
	var cursor uint64 = 1
	if out := runStatus(st, view{step: "review", since: &cursor}); len(out.Runs[0].Steps) != 2 || out.Runs[0].Steps[1].Files == nil {
		t.Errorf("a since answer for a step that ended lacks it: %+v", out.Runs[0].Steps)
	}
	if out := runStatus(st, view{step: "nope"}); out.Runs[0].Missing != "nope" {
		t.Errorf("a step the run lacks: %+v", out.Runs[0])
	}
}

func TestStatusCarriesAFailureWithItsChoicesAndReply(t *testing.T) {
	st := supervisor.Status{ID: "code-1", State: supervisor.NeedsInput, Pending: []supervisor.Request{{ID: "q1", Kind: supervisor.KindQuestion, Step: "gate",
		Choices: []string{engine.ActionRetry, engine.ActionSkip, engine.ActionStop, engine.ActionFeedback, engine.ActionAsk},
		Failure: &engine.Failure{Error: "rejected", Summary: "could not generate summary", Reply: "The fixture is missing.\n", Output: "\x1b[1mFAIL\x1b[0m\n", Log: "/runs/x/logs/0001/gate~1"}}}}
	q := fullRun(st).Pending[0]
	if q.Ask != "step gate failed: rejected" || q.Failure.Summary != "could not generate summary" || q.Failure.Reply != "The fixture is missing.\n" ||
		q.Failure.Log != "/runs/x/logs/0001/gate~1" || q.Failure.Output != "FAIL" || len(q.Choices) != 5 {
		t.Errorf("request %+v, failure %+v", q, q.Failure)
	}
	if q.Answer != `{"run_id":"code-1","id":"q1","action":"<retry|skip|stop|feedback|ask>"}` {
		t.Errorf("answer %s", q.Answer)
	}
}

func operatorStatus() supervisor.Status {
	return supervisor.Status{ID: "code-1", State: supervisor.NeedsInput, Dir: "/r", Operator: &supervisor.Operator{State: "running"},
		Steps: []supervisor.Step{{Name: "test", Status: "failed", OperatorNote: "The fixture\nis missing."}},
		Pending: []supervisor.Request{{ID: "q1", Kind: supervisor.KindQuestion, Step: "test",
			Choices: []string{engine.ActionRetry, engine.ActionSkip, engine.ActionStop, engine.ActionFix},
			Failure: &engine.Failure{Error: "exit 1", Operator: &engine.OperatorResponse{Verdict: engine.VerdictAnswer,
				WhatHappened: "TestLogin could not open its fixture.", LikelyCause: "testdata/login.json was never copied.", Confidence: "high",
				Recommended: &engine.Recommendation{Choice: engine.ActionFix, Evidence: "open .tmp/login.json: no such file"},
				Fix:         &engine.FixProposal{Number: 1, Kind: "shell", Description: "Copy the fixture.", Commands: []string{"cp testdata/login.json .tmp/"}}}}}}}
}

func TestStatusCarriesTheOperatorsNoteResponseAndFix(t *testing.T) {
	out := runStatus(operatorStatus(), view{})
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
	st := operatorStatus()
	st.Looprail = "code"
	if run := fullRun(st); run.Title != "" || run.Looprail != "code" {
		t.Errorf("no title: %+v", run)
	}
	st.Operator.Title = "Fix flaky\ntrail test"
	if run := fullRun(st); run.Title != "Fix flaky trail test" {
		t.Errorf("the operator's title: %q", run.Title)
	}
	st.Title, st.TitleBy = "Ship the release", "person"
	if run := fullRun(st); run.Title != "Ship the release" {
		t.Errorf("a person's title: %q", run.Title)
	}
}

func TestStatusCarriesAFailedOperatorAndTheQuestionStands(t *testing.T) {
	st := operatorStatus()
	st.Operator = &supervisor.Operator{State: "failed", Error: "the harness exited"}
	st.Pending[0].Failure.Operator = nil
	st.Pending[0].Choices = st.Pending[0].Choices[:3]
	out := runStatus(st, view{})
	run := out.Runs[0]
	if run.Operator.State != "failed" || run.Operator.Error != "the harness exited" || run.Pending[0].Answer != `{"run_id":"code-1","id":"q1","action":"<retry|skip|stop>"}` {
		t.Errorf("run %+v", run)
	}
	if run.Pending[0].Recommended != "" || strings.Contains(out.Next, "recommends") {
		t.Errorf("a question with no response carries a recommendation: %+v, %s", run.Pending[0], out.Next)
	}
}

func TestAnEndedRunWithAnOperatorNamesReflect(t *testing.T) {
	for _, state := range []supervisor.State{supervisor.Passed, supervisor.Failed, supervisor.Cancelled, supervisor.Interrupted} {
		st := supervisor.Status{ID: "r1", State: state, Operator: &supervisor.Operator{State: "stopped"}}
		if next := nextStep(st); !strings.Contains(next, `call reflect {"run_id":"r1"}`) || strings.Contains(next, "nothing more to call") {
			t.Errorf("%s: %s", state, next)
		}
		st.Operator = nil
		if next := nextStep(st); strings.Contains(next, "reflect") {
			t.Errorf("%s with no operator: %s", state, next)
		}
	}
	live := supervisor.Status{ID: "r1", State: supervisor.Running, Operator: &supervisor.Operator{State: "running"}}
	if next := nextStep(live); strings.Contains(next, "reflect") {
		t.Errorf("a live run: %s", next)
	}
}

// An agent's question carries its kind, its options or its form's schema,
// its attachments and the operator's proposal, with the calls that answer
// it, decline it and give the proposal.
func TestStatusCarriesAnAgentsQuestionAndTheCallsThatAnswerIt(t *testing.T) {
	agent := func(id, kind string) supervisor.Request {
		return supervisor.Request{ID: id, Kind: supervisor.KindQuestion, Step: "code", Ask: "Which?", Source: engine.SourceAgent, QuestionKind: kind}
	}
	choice := agent("q1", engine.QuestionChoice)
	choice.Choices = []string{"api", "ui"}
	choice.Options = []engine.Option{{ID: "api", Label: "The API"}, {ID: "ui"}}
	choice.Attachments = []engine.Attachment{{Path: "/w/plan.md", Size: 12, Type: "text/markdown"}}
	choice.Proposal = &engine.Proposal{Value: "api", Evidence: "the plan names it"}
	form := agent("q2", engine.QuestionForm)
	form.Schema = []byte(`{"type":"object","properties":{"n":{"type":"integer"}},"required":["n"]}`)
	multi := agent("q4", engine.QuestionMultiChoice)
	multi.Options = choice.Options
	st := supervisor.Status{ID: "code-1", State: supervisor.NeedsInput, Dir: "/r",
		Pending: []supervisor.Request{choice, form, agent("q3", engine.QuestionConfirm), multi, agent("q5", "")}}
	out := runStatus(st, view{})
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

func TestStatusOfARunAnotherProcessRunsSaysTheServerCannotAnswerIt(t *testing.T) {
	st := supervisor.Status{ID: "code-1", Looprail: "code", Dir: "/runs/code-1", State: supervisor.NeedsInput, Foreign: true, PID: 42,
		Note:    "run by process 42, which this server did not start",
		Pending: []supervisor.Request{{ID: "q1", Kind: supervisor.KindQuestion, Step: "gate", Ask: "Go on?", Choices: []string{"retry", "stop"}}}}
	out := runStatus(st, view{})
	run := out.Runs[0]
	if !strings.HasPrefix(run.Note, "run by process 42") || !run.Foreign || run.PID != 42 || run.Pending[0].Terminal != "looprail runs answer /runs/code-1 --id q1 <retry | stop> [text]" {
		t.Errorf("run %+v", run)
	}
	if !strings.Contains(out.Next, "this server cannot answer it") || strings.Contains(out.Next, "provide_looprail_input") {
		t.Errorf("next %s", out.Next)
	}
}

// A failed run gives its last output and names the steps that hit a usage
// limit in every view, so the user hears why it failed and when to resume.
func TestAFailedRunGivesItsLastOutputAndWhenToResume(t *testing.T) {
	var cursor uint64 = 3
	st := supervisor.Status{ID: "r-1", State: supervisor.Failed, Resumable: true, Limited: []string{"code"}, Output: []string{"\x1b[1mquota\x1b[0m"},
		Steps: []supervisor.Step{{Name: "code", Status: "failed", Outcome: "limited"}}}
	for name, v := range map[string]view{"brief": {detail: DetailBrief}, "since": {since: &cursor}, "normal": {detail: DetailNormal}} {
		out := runStatus(st, v)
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
	q := supervisor.Request{ID: "1-3", Kind: supervisor.KindQuestion, About: engine.AboutOperatorCommand, Ask: "The operator asks you to run a command.",
		Choices: []string{engine.CommandRun, engine.CommandRunEdited, engine.CommandDecline}}
	out := runStatus(supervisor.Status{ID: "code-1", State: supervisor.NeedsInput, Dir: "/r", Pending: []supervisor.Request{q}}, view{})
	want := `{"run_id":"code-1","id":"1-3","action":"<run|run_edited|decline>","text":"<with run_edited only: the command to run in its place>"}`
	if got := out.Runs[0].Pending[0]; got.Answer != want || got.About != engine.AboutOperatorCommand {
		t.Errorf("pending %+v, want answer %s", got, want)
	}
	if !strings.Contains(out.Next, want) {
		t.Errorf("next %s", out.Next)
	}
	foreign := runStatus(supervisor.Status{ID: "code-1", State: supervisor.NeedsInput, Dir: "/runs/code-1", Foreign: true, Pending: []supervisor.Request{q}}, view{})
	if got := foreign.Runs[0].Pending[0].Terminal; got != "looprail runs answer /runs/code-1 --id 1-3 run. Or, to run your own command in its place: looprail runs answer /runs/code-1 --id 1-3 run_edited --text '<your command>'. Or, to run nothing: looprail runs answer /runs/code-1 --id 1-3 decline" {
		t.Errorf("terminal %s", got)
	}
}

// The operator's latest status update carries its estimate in words, and
// unknown with no estimate or once its latest end passed, which keeps the
// times it gave.
func TestStatusCarriesTheOperatorsStatusUpdate(t *testing.T) {
	now := time.Now()
	st := operatorStatus()
	st.Operator.Status = &engine.StatusUpdate{Posted: now, Headline: "Fixing the fixture", Confidence: "medium",
		ETA: &engine.ETA{From: now.Add(12 * time.Minute), To: now.Add(20 * time.Minute), Basis: "2 steps left"}}
	op := runOutput(st, view{}, now).Operator
	if u := op.Status; u == nil || u.Headline != "Fixing the fixture" || u.Estimate != "about 12 to 20 min more" || u.Confidence != "medium" || u.ETA.Basis != "2 steps left" {
		t.Errorf("status update %+v", op.Status)
	}
	st.Operator.Status = &engine.StatusUpdate{Posted: now.Add(-time.Hour), Headline: "Fixing the fixture", Confidence: "medium",
		ETA: &engine.ETA{From: now.Add(-30 * time.Minute), To: now.Add(-time.Minute), Basis: "2 steps left", Source: events.ETAOperator}}
	if u := runOutput(st, view{}, now).Operator.Status; u.Estimate != "unknown" || u.ETA == nil || u.ETA.Source != events.ETAOperator {
		t.Errorf("an update whose estimate ran out %+v", u)
	}
	st.Operator.Status = &engine.StatusUpdate{Posted: now, Headline: "Unsure", Confidence: "low"}
	if u := runOutput(st, view{}, now).Operator.Status; u.Estimate != "unknown" || u.ETA != nil {
		t.Errorf("an update with no estimate %+v", u)
	}
	st.Operator.Status = nil
	if runOutput(st, view{}, now).Operator.Status != nil {
		t.Error("a run with no update shows one")
	}
}

// A human step's typed question carries its kind and the call that answers
// it with values, but no decline; another process's run gives the command
// with --value.
func TestStatusCarriesAStepsTypedQuestion(t *testing.T) {
	q := supervisor.Request{ID: "q1", Kind: supervisor.KindQuestion, Step: "pick", Ask: "Which?", QuestionKind: engine.QuestionMultiChoice,
		Options: []engine.Option{{ID: "1412", Group: "Worth doing", Selected: true}, {ID: "1398"}}}
	st := supervisor.Status{ID: "pick-1", State: supervisor.NeedsInput, Dir: "/r", Pending: []supervisor.Request{q}}
	out := runStatus(st, view{})
	p := out.Runs[0].Pending[0]
	if p.QuestionKind != "multi_choice" || p.Decline != "" || p.Answer != `{"run_id":"pick-1","id":"q1","values":["<1412|1398>", ...]}` || p.Options[0].Group != "Worth doing" {
		t.Errorf("q1 %+v", p)
	}
	if strings.Contains(out.Next, "leave it to the agent") {
		t.Errorf("next %s", out.Next)
	}
	st.Foreign = true
	if got := runStatus(st, view{}).Runs[0].Pending[0].Terminal; got != `looprail runs answer /r --id q1 --value '["<option id>", ...]'` {
		t.Errorf("terminal %s", got)
	}
}

// A run whose steps at work only wait shows its waits apart from pending,
// and next never asks to answer them.
func TestAWaitingRunShowsItsWaitsAndAsksForNoAnswer(t *testing.T) {
	since := time.Now().Add(-2 * time.Minute)
	st := supervisor.Status{ID: "r-1", State: supervisor.Waiting, Pending: []supervisor.Request{},
		Steps:   []supervisor.Step{{Name: "devqueue", Kind: "wait", Status: "running", Started: &since, Input: "waiting for: the device test"}},
		Waiting: []supervisor.Wait{{ID: "q1", Step: "devqueue", Description: "the device test", Until: "file", Since: &since}}}
	out := runStatus(st, view{})
	run := out.Runs[0]
	if len(run.Pending) != 0 || len(run.Waiting) != 1 || run.Waiting[0].Description != "the device test" || run.Waiting[0].Until != "file" || run.Waiting[0].Waited != "2m00s" {
		t.Errorf("pending %+v, waiting %+v", run.Pending, run.Waiting)
	}
	if run.Steps[0].Waiting != "the device test" || run.Steps[0].Ended != "" {
		t.Errorf("step %+v", run.Steps[0])
	}
	// Once it settles, the step says how its wait ended, as every front
	// end words it.
	failed := stepOutput(supervisor.Step{Name: "devqueue", Kind: "wait", Status: "failed", Error: "the device test failed\nmore"}, time.Now())
	if failed.Ended != "its condition failed: the device test failed" {
		t.Errorf("a failed wait ended %q", failed.Ended)
	}
	if strings.Contains(out.Next, "provide_looprail_input") || !strings.Contains(out.Next, "get_looprail_status") {
		t.Errorf("next %s", out.Next)
	}
	if TaskStatus(st.State) != "working" || taskMessage(st, st.State) != "waiting: devqueue waiting for: the device test" || runLogLevel(st.State) != "" {
		t.Errorf("task %s %q", TaskStatus(st.State), taskMessage(st, st.State))
	}
}

// A wait on until.api gives its attempt, the time left of its timeout and
// what its requests met, so a poll that gets a 503 shows it.
func TestAWaitShowsWhatItMet(t *testing.T) {
	now := time.Now()
	since, ends := now.Add(-40*time.Minute), now.Add(50*time.Minute)
	w := waitOutput(supervisor.Wait{ID: "q1", Step: "ci", Description: "the CI build", Until: "api", Since: &since, Attempt: 2, Attempts: 3,
		Timeout: "90m", TimeoutAt: &ends, API: &engine.WaitAPI{Requests: 9, Status: 503, Unanswered: 3, MaxUnanswered: 5}}, now)
	if w.Attempt != 2 || w.Attempts != 3 || w.Timeout != "90m" || w.TimeoutLeft != "50m00s" || w.Waited != "40m00s" || w.TakesSignal {
		t.Errorf("wait %+v", w)
	}
	if w.API == nil || w.API.Status != 503 || w.API.Unanswered != 3 || w.API.MaxUnanswered != 5 || w.API.Requests != 9 {
		t.Errorf("api %+v", w.API)
	}
	if s := waitOutput(supervisor.Wait{ID: "q2", Step: "gate", Until: "signal", TakesSignal: true}, now); !s.TakesSignal || s.API != nil || s.TimeoutLeft != "" {
		t.Errorf("signal wait %+v", s)
	}
}
