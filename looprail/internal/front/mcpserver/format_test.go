package mcpserver

import (
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/supervisor"
)

func TestStatusShowsTheStepTable(t *testing.T) {
	start := time.Now().Add(-3 * time.Minute)
	var b strings.Builder
	writeStepTable(&b, []supervisor.Step{
		{Name: "code", Status: "running", Started: &start, Model: "claude-agent-acp opus", Brief: "/w/briefs/code.md", Input: "brief code.md", Output: "a|b", Tokens: &supervisor.Tokens{In: 120400, Out: 6100, Context: 38200}},
		{Name: "fix", Status: "passed", Tokens: &supervisor.Tokens{In: 900, Out: 50}},
		{Name: "ship", Status: "pending"},
	}, time.Now())
	got := b.String()
	for _, want := range []string{"| Step | Status | Elapsed | Model | Tokens | Brief | Input | Output |", "3m00s", "claude-agent-acp opus",
		"| 120.4k in / 6.1k out, 38.2k context |", "| 900 in / 50 out |", "[code.md](file:///w/briefs/code.md)", `a\|b`, "| ship | pending | - | - | - | - | - | - |",
		"Tokens spent: 121.3k in / 6.2k out, 38.2k context"} {
		if !strings.Contains(got, want) {
			t.Errorf("table lacks %q:\n%s", want, got)
		}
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
	var b strings.Builder
	writeStatus(&b, supervisor.Status{ID: "code-1", State: supervisor.Running, Dir: "/p/.looprail/runs/code-1"})
	got := b.String()
	for _, want := range []string{"looprail status --watch '/p/.looprail/runs/code-1'", "looprail status --web '/p/.looprail/runs/code-1'"} {
		if !strings.Contains(got, want) {
			t.Errorf("status lacks %q:\n%s", want, got)
		}
	}
}

func TestStatusForAStepListsItsFilesAndCommands(t *testing.T) {
	files := &engine.Files{Read: []string{"a.go", "b.go"}, ReadDropped: 3, Edited: []string{"a.go"}, Commands: []string{"go test ./..."}}
	st := supervisor.Status{ID: "code-1", State: supervisor.Running, Dir: "/p/.looprail/runs/code-1", Steps: []supervisor.Step{
		{Name: "code", Status: "running", Changes: &engine.Changes{Added: 2, FilesEdited: 1, FilesRead: 5}, Files: files},
		{Name: "review", Status: "passed", Files: files},
	}}
	res := stepStatusResult(st, "code")
	got := res.Content[0].(*mcp.TextContent).Text
	for _, want := range []string{"Step code: running, changes +2 -0, 1 file edited, 5 files read.", "Files read (5):\n- a.go\n- b.go\n- … and 3 more not listed\n",
		"Files edited (1):\n- a.go\n", "Commands run (1):\n- go test ./...\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("status lacks %q:\n%s", want, got)
		}
	}
	if j := res.Content[1].(*mcp.TextContent).Text; strings.Count(j, `"files"`) != 1 {
		t.Errorf("the JSON carries the files of more than the named step:\n%s", j)
	}
	plain := statusResult(st)
	if strings.Contains(plain.Content[0].(*mcp.TextContent).Text, "Files read") || strings.Contains(plain.Content[1].(*mcp.TextContent).Text, `"files"`) {
		t.Error("a status for no step lists files")
	}
}

func TestStatusShowsAFailureWithItsChoicesAndReply(t *testing.T) {
	var b strings.Builder
	writeRequest(&b, "code-1", supervisor.Request{ID: "q1", Kind: supervisor.KindQuestion, Step: "gate",
		Choices: []string{engine.ActionRetry, engine.ActionSkip, engine.ActionStop, engine.ActionFeedback, engine.ActionAsk},
		Failure: &engine.Failure{Error: "rejected", Summary: "could not generate summary", Reply: "The fixture is missing.\n", Log: "/runs/x/logs/0001/gate~1"}})
	got := b.String()
	for _, want := range []string{"step gate failed", "  Explanation: could not generate summary\n", "  The agent replied:\n    The fixture is missing.\n",
		"  Log folder: /runs/x/logs/0001/gate~1\n",
		"  Choices: retry, skip, stop, feedback, ask\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("status lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "nvestigat") {
		t.Errorf("status offers investigate:\n%s", got)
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

func TestStatusShowsTheOperatorsNoteResponseAndFix(t *testing.T) {
	var b strings.Builder
	writeStatus(&b, operatorStatus())
	got := b.String()
	for _, want := range []string{
		"| test | failed (the operator's note: The fixture is missing.) |",
		"Operator: running.\n",
		"  The operator investigated and responded. It recommends; the user decides.\n  What happened:\n    TestLogin could not open its fixture.\n",
		"  Likely cause (confidence high):\n    testdata/login.json was never copied.\n",
		"  Recommended answer: fix\n",
		"  Fix step fix-1 (shell), which the choice fix runs, in this run only: Copy the fixture.\n  Its commands:\n    cp testdata/login.json .tmp/\n",
		"  Access it did not have:\n    none\n",
		"  Choices: retry, skip, stop, fix\n",
		`If the user takes its recommendation, call provide_looprail_input {"action":"fix","id":"q1","run_id":"code-1"}.`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("status lacks %q:\n%s", want, got)
		}
	}
	if strings.Index(got, "What happened") > strings.Index(got, "Choices:") {
		t.Errorf("the response is not above the choices:\n%s", got)
	}
}

func TestStatusHeaderShowsTheRunsTitle(t *testing.T) {
	st := operatorStatus()
	st.Looprail = "code"
	var plain strings.Builder
	writeStatus(&plain, st)
	if !strings.Contains(plain.String(), "## Show the user\nRun code-1 (code) is needs_input.\n") {
		t.Errorf("the header with no title:\n%s", plain.String())
	}
	st.Operator.Title = "Fix flaky\ntrail test"
	var titled strings.Builder
	writeStatus(&titled, st)
	if !strings.Contains(titled.String(), "## Show the user\nRun code-1 (code): Fix flaky trail test is needs_input.\n") {
		t.Errorf("the header with a title:\n%s", titled.String())
	}
	st.Title, st.TitleBy = "Ship the release", "person"
	var person strings.Builder
	writeStatus(&person, st)
	if !strings.Contains(person.String(), "## Show the user\nRun code-1 (code): Ship the release is needs_input.\n") {
		t.Errorf("the header with a person's title:\n%s", person.String())
	}
}

func TestStatusShowsAFailedOperatorAndTheQuestionStands(t *testing.T) {
	st := operatorStatus()
	st.Operator = &supervisor.Operator{State: "failed", Error: "the harness exited"}
	st.Pending[0].Failure.Operator = nil
	st.Pending[0].Choices = st.Pending[0].Choices[:3]
	var b strings.Builder
	writeStatus(&b, st)
	got := b.String()
	for _, want := range []string{"The operator failed: the harness exited. Its failure questions stand; answer them as before.\n",
		"Waiting for an answer to question q1: step test failed.", `"action":"<retry|skip|stop>"`} {
		if !strings.Contains(got, want) {
			t.Errorf("status lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "recommends") {
		t.Errorf("a question with no response shows a recommendation:\n%s", got)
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

func TestStatusSaysAStoppedInvestigationWasStopped(t *testing.T) {
	st := operatorStatus()
	st.Pending[0].Choices = []string{engine.ActionRetry, engine.ActionSkip, engine.ActionStop}
	st.Pending[0].Failure.Operator = &engine.OperatorResponse{Verdict: engine.VerdictStopped, WhatHappened: "A person stopped the operator before it answered."}
	var b strings.Builder
	writeStatus(&b, st)
	got := b.String()
	if !strings.Contains(got, "  A person stopped the operator's investigation before it answered: answer as with no operator.\n") || strings.Contains(got, "investigated and") || strings.Contains(got, "What happened") {
		t.Errorf("the stopped investigation shows as:\n%s", got)
	}
}

// An agent's question shows its kind, its options or its form's fields,
// its attachments and the operator's proposal, with the calls that answer
// it, decline it and give the proposal.
func TestStatusShowsAnAgentsQuestionAndTheCallsThatAnswerIt(t *testing.T) {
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
	var b strings.Builder
	writeStatus(&b, st)
	got := b.String()
	for _, want := range []string{
		"Waiting for an answer to question q1, which the agent of step code asks: Which?\n  kind: choice (answer with one option's id, or decline)\n  options:\n    - api: The API\n    - ui\n",
		"  attachments:\n    - /w/plan.md (12 bytes, text/markdown)\n",
		"  the operator proposes: \"api\" (it proposes; a person decides)\n    evidence: the plan names it\n",
		`  Answer with provide_looprail_input {"run_id":"code-1","id":"q1","values":"<api|ui>"}.`,
		`  Or leave it to the agent with provide_looprail_input {"action":"decline","id":"q1","run_id":"code-1"}`,
		`  To give the operator's proposal, only if the user takes it: provide_looprail_input {"id":"q1","run_id":"code-1","values":"api"}`,
		"  fields:\n    - n (integer, required)\n",
		`{"run_id":"code-1","id":"q2","values":{"<field>": <value>, ...}}`,
		`{"run_id":"code-1","id":"q3","values":<true|false>}`,
		`{"run_id":"code-1","id":"q4","values":["<api|ui>", ...]}`,
		`{"run_id":"code-1","id":"q5","text":"..."}`,
		`only the user decides to give it. If the user takes its proposal, call provide_looprail_input {"id":"q1","run_id":"code-1","values":"api"}.`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("status lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "Choices:") {
		t.Errorf("an agent's question lists its choices as a failure's:\n%s", got)
	}
}

func TestStatusOfARunAnotherProcessRunsSaysTheServerCannotAnswerIt(t *testing.T) {
	st := supervisor.Status{ID: "code-1", Looprail: "code", Dir: "/runs/code-1", State: supervisor.NeedsInput, Foreign: true, PID: 42,
		Note:    "run by process 42, which this server did not start",
		Pending: []supervisor.Request{{ID: "q1", Kind: supervisor.KindQuestion, Step: "gate", Ask: "Go on?", Choices: []string{"retry", "stop"}}}}
	var b strings.Builder
	writeStatus(&b, st)
	got := b.String()
	for _, want := range []string{"Note: run by process 42", "looprail answer /runs/code-1 --id q1 <retry | stop> [text]", "this server cannot answer it"} {
		if !strings.Contains(got, want) {
			t.Errorf("status lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "provide_looprail_input") {
		t.Errorf("status offers provide_looprail_input for a run the server cannot answer:\n%s", got)
	}
}
