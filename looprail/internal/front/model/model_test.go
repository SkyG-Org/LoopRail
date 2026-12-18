package model

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// replay applies each line, as events.jsonl holds it, to a new model, and
// returns it with what the last line changed.
func replay(t *testing.T, lines ...string) (*Run, Change) {
	t.Helper()
	m := New()
	var c Change
	for _, l := range lines {
		line, err := events.Decode([]byte(l))
		if err != nil {
			t.Fatalf("%s: %v", l, err)
		}
		c = m.Apply(line)
	}
	return m, c
}

// at is a time of the replays, s seconds in.
func at(s int) string { return fmt.Sprintf(`"2026-11-20T01:00:%02dZ"`, s) }

// summary is a step's runs as a test states them: each attempt as
// kind:loop:status, then the step's own loop:status.
func summary(s *Step) string {
	var parts []string
	for _, a := range s.Attempts {
		parts = append(parts, fmt.Sprintf("%s:%d:%s", a.Kind, a.Loop, a.Status))
	}
	return strings.Join(append(parts, fmt.Sprintf("%d:%s", s.Loops, s.Status)), " ")
}

func ids(rs []*Request) []string {
	out := []string{}
	for _, r := range rs {
		out = append(out, r.ID)
	}
	return out
}

const design = `{"event":"design","looprail":"change","path":"/w/change.toml","steps":[` +
	`{"step":"code","kind":"agent"},{"step":"check","kind":"shell-gate","needs":["code"],"on_fail":"code"},` +
	`{"step":"test","kind":"shell","for_each":"{{ inputs.pkgs }}"},{"step":"review","kind":"looprail","for_each":"{{ inputs.parts }}","runs":{"looprail":"review","path":"/w/review.toml"}},` +
	`{"step":"review/check","kind":"agent-gate"}]}`

// A step that fails, is asked about and is retried by a person keeps the
// failed run as an attempt, with its output and log, and the retry runs
// on with the person's feedback.
func TestARetryKeepsTheFailedRun(t *testing.T) {
	m, _ := replay(t, design,
		`{"event":"run","state":"starting"}`,
		`{"event":"run","state":"running","dir":"/w/runs/x","logs":"logs","checkpoint":"checkpoint.json"}`,
		`{"event":"step","step":"code","status":"running","loops":1,"started_at":`+at(0)+`,"log":"logs/0001/code~1","model":"claude opus"}`,
		`{"event":"step","step":"code","status":"failed","loops":1,"started_at":`+at(0)+`,"finished_at":`+at(1)+`,"error":"exit 1\nmore","output":"FAIL","log":"logs/0001/code~1"}`,
		`{"event":"question","id":"q1","step":"code","ask":"Step code failed. Continue, or stop?","choices":["retry","skip","stop"],"failure":{"error":"exit 1","log":"logs/0001/code~1"}}`,
		`{"event":"closed","id":"q1","reply":"r1"}`,
		`{"event":"step","step":"code","status":"pending","loops":1,"retry":1,"feedback":"use the fixture"}`,
		`{"event":"step","step":"code","status":"running","loops":1,"retry":1,"feedback":"use the fixture","started_at":`+at(2)+`,"log":"logs/0002/code~1"}`,
	)
	s := m.Step("code")
	if got := summary(s); got != "retry:1:failed 1:running" {
		t.Fatalf("code's runs %s", got)
	}
	a := s.Attempts[0]
	if a.Output != "FAIL" || a.Error != "exit 1\nmore" || a.Log != "logs/0001/code~1" || a.Decision != "failed: exit 1" || a.Retry != 0 || a.Session != 1 {
		t.Errorf("the failed run %+v", a)
	}
	if s.Output != "" || s.Error != "" || s.Log != "logs/0002/code~1" || s.Retry != 1 || s.Decision != `retried by a person: retry 1, saying "use the fixture"` {
		t.Errorf("the retry %+v", s)
	}
	if s.Kind != "agent" || s.Path != "code" || s.Model != "" {
		t.Errorf("code is %q at %q with model %q", s.Kind, s.Path, s.Model)
	}
	if len(m.Requests) != 0 {
		t.Errorf("open %v", ids(m.Requests))
	}
	if r := s.Runs(); len(r) != 2 || r[0].N != 1 || r[1].N != 1 || r[1].Retry != 1 || r[1].Attempt != -1 {
		t.Errorf("runs %+v", r)
	}
	if n, _ := s.Backs(); n != 0 {
		t.Errorf("a person's retry counted as %d send-backs", n)
	}
}

// A gate that rejects sends its run back: the step it returns to keeps the
// run that passed as an iteration, the gate its failed run, and a run a
// send-back cut short while it ran is named in Cut, with none of its
// items kept.
func TestASendBackKeepsEachRun(t *testing.T) {
	m, _ := replay(t, design,
		`{"event":"step","step":"code","status":"running","loops":1,"started_at":`+at(0)+`}`,
		`{"event":"step","step":"code","status":"passed","loops":1,"started_at":`+at(0)+`,"finished_at":`+at(1)+`,"output":"one"}`,
		`{"event":"step","step":"check","status":"running","loops":1,"started_at":`+at(1)+`}`,
		`{"event":"step","step":"check","status":"failed","loops":1,"accepted":false,"outcome":"rejected","error":"tests fail","started_at":`+at(1)+`,"finished_at":`+at(2)+`}`,
		`{"event":"step","step":"code","status":"pending","loops":1}`,
		`{"event":"step","step":"check","status":"pending","loops":1}`,
		`{"event":"step","step":"code","status":"running","loops":2,"started_at":`+at(3)+`}`,
		`{"event":"step","step":"code","status":"passed","loops":2,"started_at":`+at(3)+`,"finished_at":`+at(4)+`,"output":"two"}`,
		`{"event":"step","step":"check","status":"running","loops":2,"started_at":`+at(4)+`}`,
		`{"event":"step","step":"check","status":"passed","loops":2,"accepted":true,"started_at":`+at(4)+`,"finished_at":`+at(5)+`}`,
		`{"event":"step","step":"test","status":"running","loops":1,"started_at":`+at(0)+`}`,
		`{"event":"step","step":"test","item":0,"status":"running","loops":1,"label":"\"api\"","started_at":`+at(0)+`}`,
		`{"event":"step","step":"test","status":"pending","loops":1}`,
		`{"event":"step","step":"test","status":"running","loops":2,"started_at":`+at(6)+`}`,
	)
	code, check, test := m.Step("code"), m.Step("check"), m.Step("test")
	if got := summary(code); got != "iteration:1:passed 2:passed" || code.Attempts[0].Output != "one" || code.Output != "two" {
		t.Errorf("code's runs %s, output %q", got, code.Output)
	}
	if code.Decision != "runs again: run 2" || code.Attempts[0].Decision != "" {
		t.Errorf("code decided %q", code.Decision)
	}
	if got := summary(check); got != "retry:1:failed 2:passed" || check.Decision != "accepted" || check.Attempts[0].Decision != "failed: tests fail" {
		t.Errorf("check's runs %s, decided %q", got, check.Decision)
	}
	if n, more := check.Backs(); n != 1 || more {
		t.Errorf("check sent its run back %d times", n)
	}
	if !slices.Equal(test.Cut, []int{1}) || test.Attempts != nil || test.Items != nil || !test.Again() {
		t.Errorf("the cut run of test left cut %v, attempts %+v, items %+v", test.Cut, test.Attempts, test.Items)
	}
}

// A for_each step's items each keep their label, status, outputs and log;
// an item that fails and is retried keeps its failed try, and one the
// engine cancelled when another failed is stopped.
func TestAForEachStepKeepsItsFailedItems(t *testing.T) {
	m, _ := replay(t, design,
		`{"event":"step","step":"test","status":"running","loops":1,"started_at":`+at(0)+`}`,
		`{"event":"step","step":"test","item":0,"status":"running","loops":1,"label":"\"api\"","started_at":`+at(0)+`,"log":"logs/0001/test~1~0","output_log":"logs/0001/test~1~0/output.log"}`,
		`{"event":"step","step":"test","item":1,"status":"running","loops":1,"label":"{\"name\":\"web\",\"zone\":\"eu-west\"}","started_at":`+at(0)+`}`,
		`{"event":"step","step":"test","item":2,"status":"running","loops":1,"label":"\"db\"","started_at":`+at(0)+`}`,
		`{"event":"step","step":"test","item":0,"status":"passed","loops":1,"started_at":`+at(0)+`,"finished_at":`+at(1)+`,"outputs":{"ok":true},"tools":3}`,
		`{"event":"step","step":"test","item":1,"status":"failed","loops":1,"error":"exit 2","output":"FAIL web","started_at":`+at(0)+`,"finished_at":`+at(2)+`}`,
		`{"event":"step","step":"test","item":2,"status":"failed","loops":1,"error":"context canceled","started_at":`+at(0)+`,"finished_at":`+at(2)+`}`,
		`{"event":"question","id":"q1","step":"test","item":1,"ask":"Item 1 failed.","choices":["retry","skip","stop"],"failure":{"error":"exit 2"}}`,
		`{"event":"step","step":"test","item":1,"status":"running","loops":1,"started_at":`+at(3)+`}`,
	)
	s := m.Step("test")
	if len(s.Items) != 3 {
		t.Fatalf("items %+v", s.Items)
	}
	api, web, db := s.Items[0], s.Items[1], s.Items[2]
	if api.Status != Passed || api.Outputs["ok"] != true || api.Log != "logs/0001/test~1~0" || api.OutputLog == "" || api.Tools != 3 || Label(api.Label, 0) != "api" {
		t.Errorf("api %+v", api)
	}
	if web.Status != Running || len(web.Attempts) != 1 || web.Attempts[0].Output != "FAIL web" || web.Attempts[0].Kind != KindRetry || web.Output != "" {
		t.Errorf("web %+v", web)
	}
	if Label(web.Label, 1) != "web" || Label("", 4) != "item 4" {
		t.Errorf("web is labelled %q", Label(web.Label, 1))
	}
	if !db.Stopped() || web.Stopped() {
		t.Errorf("db stopped %v, web stopped %v", db.Stopped(), web.Stopped())
	}
	if len(m.Requests) != 0 {
		t.Errorf("the retried item's question is still open: %v", ids(m.Requests))
	}
	if s.Status != Running || s.Attempts != nil {
		t.Errorf("the step %s", summary(s))
	}
}

// The steps of a looprail step's run are named by its item and drawn at
// one path, with the design's kind; a question of one of them makes its
// path, and its parent's item, ask.
func TestAChildRunIsDrawnAtItsPath(t *testing.T) {
	m, _ := replay(t, design,
		`{"event":"step","step":"review","status":"running","loops":1,"started_at":`+at(0)+`}`,
		`{"event":"step","step":"review","item":0,"status":"running","loops":1,"label":"\"a\"","started_at":`+at(0)+`}`,
		`{"event":"step","step":"review","item":1,"status":"running","loops":1,"label":"\"b\"","started_at":`+at(0)+`}`,
		`{"event":"step","step":"review[0]/check","status":"passed","loops":1,"accepted":true,"started_at":`+at(0)+`,"finished_at":`+at(1)+`,"outputs":{"verdict":"pass"}}`,
		`{"event":"step","step":"review[1]/check","status":"failed","loops":1,"accepted":false,"error":"nope","started_at":`+at(0)+`,"finished_at":`+at(1)+`}`,
		`{"event":"question","id":"q1","step":"review[1]/check","ask":"Step review[1]/check failed.","choices":["retry","skip","stop"],"failure":{"error":"nope"}}`,
	)
	a, b := m.Step("review[0]/check"), m.Step("review[1]/check")
	if a.Path != "review/check" || a.Kind != "agent-gate" || a.Decision != "accepted" || a.Outputs["verdict"] != "pass" {
		t.Errorf("review[0]/check %+v", a)
	}
	if got := m.Executions("review/check"); len(got) != 2 || got[1] != b {
		t.Errorf("executions %+v", got)
	}
	if got := m.Status("review/check"); got != Asking {
		t.Errorf("review/check is %s", got)
	}
	one, zero := 1, 0
	if !m.Asks("review", &one) || m.Asks("review", &zero) || !m.Asks("review", nil) {
		t.Errorf("which items ask: 1 %v, 0 %v, any %v", m.Asks("review", &one), m.Asks("review", &zero), m.Asks("review", nil))
	}
	if r := m.Request("q1"); r == nil || r.Path != "review/check" {
		t.Errorf("q1 %+v", r)
	}
	m.Apply(&events.Closed{Event: "closed", ID: "q1"})
	if got := m.Status("review/check"); got != Failed {
		t.Errorf("review/check is %s once answered", got)
	}
}

// The operator revises a question by sending it again under its id: the
// request keeps its place and id and holds the latest revision.
func TestARevisedQuestionKeepsItsID(t *testing.T) {
	m, c := replay(t, design,
		`{"event":"run","state":"running","operator":true}`,
		`{"event":"step","step":"code","status":"failed","loops":1,"error":"exit 1","started_at":`+at(0)+`,"finished_at":`+at(1)+`}`,
		`{"event":"question","id":"q1","step":"code","ask":"Step code failed.","choices":["retry","skip","stop"],"failure":{"error":"exit 1"}}`,
		`{"event":"question","id":"q2","step":"check","ask":"Ship it?","choices":["yes","no"]}`,
		`{"event":"operator","kind":"investigation","step":"code","text":"a fixture is missing","verdict":"answer"}`,
		`{"event":"question","id":"q1","step":"code","ask":"Step code failed.","choices":["retry","skip","stop","fix"],"failure":{"error":"exit 1","operator":{"verdict":"answer","what_happened":"a fixture is missing","fix":{"number":1,"kind":"shell","description":"copy it","commands":["cp a b"]}}}}`,
	)
	if !c.Requests || c.Operator || len(c.Steps) != 0 {
		t.Errorf("the revision changed %+v", c)
	}
	if got := ids(m.Requests); !slices.Equal(got, []string{"q1", "q2"}) {
		t.Fatalf("open %v", got)
	}
	r := m.Requests[0]
	if r.Revision != 1 || !slices.Contains(r.Choices, "fix") || r.Failure.Operator == nil || r.Failure.Operator.Fix.Commands[0] != "cp a b" {
		t.Errorf("q1 is %+v", r)
	}
	if op := m.Operator; op == nil || !m.Ask || len(op.Events) != 1 || op.Events[0].Verdict != "answer" {
		t.Errorf("the operator %+v", op)
	}
}

// A question answered where the run was started closes with a closed
// event; one answered by a reply with no id closes once its step leaves
// the status it was asked in, or the step asks again.
func TestAQuestionClosedElsewhere(t *testing.T) {
	m, c := replay(t, design,
		`{"event":"step","step":"code","status":"failed","loops":1,"error":"exit 1","started_at":`+at(0)+`,"finished_at":`+at(1)+`}`,
		`{"event":"question","id":"q1","step":"code","ask":"Step code failed.","choices":["retry","skip","stop"]}`,
		`{"event":"step","step":"check","status":"running","loops":1,"started_at":`+at(0)+`}`,
		`{"event":"question","id":"q2","step":"check","ask":"Ship it?"}`,
		`{"event":"question","id":"q3","step":"test","ask":"Which?"}`,
		`{"event":"closed","id":"q1","reply":"r4"}`,
	)
	if !c.Requests || !slices.Equal(ids(m.Requests), []string{"q2", "q3"}) {
		t.Fatalf("open %v after %+v", ids(m.Requests), c)
	}
	if c := m.Apply(&events.Closed{Event: "closed", ID: "q9"}); c.Requests {
		t.Errorf("closing no open question changed %+v", c)
	}
	m.Apply(&events.Step{Event: "step", Step: "check", Status: Running, Loops: 1, Tokens: &events.Tokens{In: 5}})
	if !slices.Equal(ids(m.Requests), []string{"q2", "q3"}) {
		t.Errorf("a step event that left the status alone closed %v", ids(m.Requests))
	}
	m.Apply(&events.Step{Event: "step", Step: "check", Status: Passed, Loops: 1})
	m.Apply(&events.Question{Event: "question", ID: "q4", Step: "test", Ask: "Which, again?"})
	if !slices.Equal(ids(m.Requests), []string{"q4"}) {
		t.Errorf("open %v", ids(m.Requests))
	}
}

// A wait step waiting on its condition is a wait, never a request: the
// run that waits only on it is idle, and the wait closes on its closed
// event or once the step leaves the status it began to wait in.
func TestAWaitIsNoRequest(t *testing.T) {
	m, c := replay(t, `{"event":"design","looprail":"w","steps":[{"step":"code","kind":"agent"},{"step":"ready","kind":"wait"}]}`,
		`{"event":"run","state":"running"}`,
		`{"event":"step","step":"ready","status":"running","loops":1,"started_at":`+at(0)+`}`,
		`{"event":"question","id":"q1","step":"ready","ask":"","waiting_on":"wait","description":"the build is out","until":"file","since":`+at(0)+`}`,
	)
	if len(m.Requests) != 0 || m.Asks("ready", nil) || !c.Waits || !slices.Equal(c.Steps, []string{"ready"}) {
		t.Fatalf("requests %v, change %+v", ids(m.Requests), c)
	}
	if w := m.WaitOf("ready", nil); w == nil || w.Description != "the build is out" || w.Until != "file" || w.Since == nil {
		t.Fatalf("wait %+v", w)
	}
	if !m.Idle() || m.Status("ready") != Waiting {
		t.Errorf("idle %v, status %q", m.Idle(), m.Status("ready"))
	}
	m.Apply(&events.Step{Event: "step", Step: "code", Status: Running, Loops: 1})
	if m.Idle() {
		t.Error("idle while code is at work")
	}
	m.Apply(&events.Closed{Event: "closed", ID: "q1"})
	if len(m.Waits) != 0 || m.Status("ready") != Running {
		t.Errorf("waits %d, status %q after closed", len(m.Waits), m.Status("ready"))
	}
	m.Apply(&events.Question{Event: "question", ID: "q2", Step: "ready", WaitingOn: events.WaitingOnWait})
	m.Apply(&events.Step{Event: "step", Step: "ready", Status: Passed, Loops: 1})
	if len(m.Waits) != 0 {
		t.Errorf("the passed step still waits")
	}
}

// A continued run sends a second run event in state starting: it begins a
// session, and every step keeps what it did in the first. A step the
// checkpoint marks finished keeps its run; one that failed keeps it as an
// attempt of the first session.
func TestAContinuedRunStartsASession(t *testing.T) {
	m, c := replay(t, design,
		`{"event":"run","state":"starting"}`,
		`{"event":"run","state":"running","dir":"/w/runs/x"}`,
		`{"event":"step","step":"code","status":"running","loops":1,"started_at":`+at(0)+`,"log":"logs/0001/code~1"}`,
		`{"event":"step","step":"code","status":"passed","loops":1,"started_at":`+at(0)+`,"finished_at":`+at(1)+`,"output":"made it","log":"logs/0001/code~1","run_changes":{"added":5,"removed":1,"files_read":2}}`,
		`{"event":"step","step":"check","status":"running","loops":1,"started_at":`+at(1)+`}`,
		`{"event":"step","step":"check","status":"failed","loops":1,"error":"boom","started_at":`+at(1)+`,"finished_at":`+at(2)+`}`,
		`{"event":"step","step":"test","status":"running","loops":1,"started_at":`+at(1)+`}`,
		`{"event":"run","state":"done","dir":"/w/runs/x","resume":"looprail run --continue"}`,
		`{"event":"done","exit":1,"end":"interrupted","changes":{"added":5,"removed":1,"files_read":2}}`,
		design,
		`{"event":"run","state":"starting"}`,
	)
	if !c.Session || !c.Run || m.Session != 2 || len(m.Sessions) != 1 || *m.Sessions[0].Exit != 1 || m.Sessions[0].End != "interrupted" {
		t.Fatalf("sessions %d %+v after %+v", m.Session, m.Sessions, c)
	}
	if m.Exit != nil || m.State != events.RunStarting || m.Changes != nil {
		t.Errorf("the new session kept the last one's end: %v %s %v", m.Exit, m.State, m.Changes)
	}
	for _, l := range []string{
		`{"event":"run","state":"running","dir":"/w/runs/x"}`,
		`{"event":"step","step":"code","status":"passed","loops":1}`,
		`{"event":"step","step":"check","status":"pending","loops":1}`,
		`{"event":"step","step":"test","status":"pending","loops":1}`,
		`{"event":"step","step":"check","status":"running","loops":2,"started_at":` + at(9) + `}`,
		`{"event":"step","step":"check","status":"passed","loops":2,"started_at":` + at(9) + `,"finished_at":` + at(10) + `,"run_changes":{"added":1,"removed":0,"files_read":1}}`,
		`{"event":"run","state":"done","dir":"/w/runs/x"}`,
		`{"event":"done","exit":0,"end":"passed"}`,
	} {
		line, err := events.Decode([]byte(l))
		if err != nil {
			t.Fatal(err)
		}
		m.Apply(line)
	}
	code, check, test := m.Step("code"), m.Step("check"), m.Step("test")
	if got := summary(code); got != "1:passed" || code.Output != "made it" || code.Log != "logs/0001/code~1" || code.Started == nil || code.Session != 2 {
		t.Errorf("code, which the checkpoint marks finished, is %s: %+v", got, code)
	}
	if got := summary(check); got != "retry:1:failed 2:passed" || check.Attempts[0].Session != 1 || check.Session != 2 {
		t.Errorf("check's runs %s, %+v", got, check.Attempts)
	}
	if got := summary(test); got != "interrupted:1:running 1:pending" || test.Cut != nil || test.Attempts[0].Session != 1 {
		t.Errorf("test's runs %s, cut %v", got, test.Cut)
	}
	if *m.Exit != 0 || m.End != "passed" || m.Changes.Added != 1 || len(m.Sessions) != 1 {
		t.Errorf("the second session ended %v %s with %+v", *m.Exit, m.End, m.Changes)
	}
	if got := []string{m.Steps[0].Name, m.Steps[1].Name, m.Steps[2].Name}; !slices.Equal(got, []string{"code", "check", "test"}) {
		t.Errorf("steps %v", got)
	}
}

// A run of an earlier session that never settled is kept as interrupted
// once the step runs again.
func TestARunInterruptedInAnEarlierSessionIsKept(t *testing.T) {
	m, _ := replay(t,
		`{"event":"run","state":"starting"}`,
		`{"event":"step","step":"code","status":"running","loops":1,"started_at":`+at(0)+`}`,
		`{"event":"done","exit":1,"end":"interrupted"}`,
		`{"event":"run","state":"starting"}`,
		`{"event":"step","step":"code","status":"running","loops":1,"started_at":`+at(5)+`}`,
	)
	if got := summary(m.Step("code")); got != "interrupted:1:running 1:running" {
		t.Errorf("code's runs %s", got)
	}
}

// The inputs form holds what was wrong with the latest inputs it got, each
// request before the steps closes the one before it, and the checkpoint and
// proceed questions close once the run's steps start.
func TestTheRunsOwnRequests(t *testing.T) {
	m, _ := replay(t,
		`{"event":"run","state":"starting"}`,
		`{"event":"confirm","file":"example.toml"}`,
		`{"event":"inputs","fields":[{"name":"slug","type":"string"},{"name":"count","type":"int","default":2}]}`,
		`{"event":"error","error":"bad input","field":"slug","message":"missing"}`,
		`{"event":"error","error":"bad input","field":"count","message":"not a number","reply":"r1"}`,
		`{"event":"error","error":"bad input","field":"control","message":"control is pause, resume or kill","reply":"r2"}`,
	)
	if got := ids(m.Requests); !slices.Equal(got, []string{KindInputs}) {
		t.Fatalf("open at inputs: %v", got)
	}
	r := m.Request(KindInputs)
	if r == nil || len(r.Fields) != 2 || len(r.Errors) != 1 || r.Errors[0].Field != "count" {
		t.Fatalf("the inputs form %+v", r)
	}
	if len(m.Errors) != 1 || m.Errors[0].Field != "control" {
		t.Errorf("errors %+v", m.Errors)
	}
	for _, l := range []string{
		`{"event":"checkpoint","dir":"/w/runs/x","saved":` + at(0) + `,"finished":["code"]}`,
		`{"event":"proceed","dir":"/w/runs/x","why":"the looprail file changed"}`,
	} {
		line, _ := events.Decode([]byte(l))
		m.Apply(line)
	}
	if got := ids(m.Requests); !slices.Equal(got, []string{KindProceed}) || m.Request(KindProceed).Why == "" {
		t.Errorf("open %v", got)
	}
	m.Apply(&events.Run{Event: "run", State: events.RunRunning})
	if len(m.Requests) != 0 {
		t.Errorf("open once running %v", ids(m.Requests))
	}
	m, _ = replay(t,
		`{"event":"run","state":"starting"}`,
		`{"event":"confirm","inputs":[{"name":"slug","type":"string","source":"required"}]}`,
		`{"event":"question","id":"q1","ask":"Why?","about":"operator_queue"}`,
		`{"event":"checkpoint","dir":"/w/runs/x","saved":`+at(0)+`,"finished":["code"]}`,
	)
	if got := ids(m.Requests); !slices.Equal(got, []string{"q1", KindCheckpoint}) {
		t.Errorf("open once the checkpoint question follows the confirmation %v", got)
	}
	m, _ = replay(t,
		`{"event":"run","state":"starting"}`,
		`{"event":"inputs","fields":[{"name":"slug","type":"string"}]}`,
		`{"event":"proceed","dir":"/w/runs/x","why":"the looprail file changed"}`,
	)
	if got := ids(m.Requests); !slices.Equal(got, []string{KindProceed}) {
		t.Errorf("open once the proceed question follows the inputs form %v", got)
	}
	m, _ = replay(t,
		`{"event":"run","state":"starting"}`,
		`{"event":"confirm","file":"example.toml"}`,
		`{"event":"inputs","fields":[{"name":"slug","type":"string"}]}`,
		`{"event":"question","id":"q1","ask":"Why?","about":"operator_queue"}`,
		`{"event":"authorize","id":"authorize-1","file":"example.toml","servers":[{"name":"tracker","url":"https://mcp.example.com/mcp","state":"pending"}]}`,
	)
	if got := ids(m.Requests); !slices.Equal(got, []string{"q1", "authorize-1"}) {
		t.Errorf("open once the sign-in follows the inputs form %v", got)
	}
}

// A form of harnesses is one request, shown anew under its id as each
// harness changes, with its entries as the latest event has them, until
// the closed event of its id.
func TestAFormOfHarnessesIsOneRequestUntilItCloses(t *testing.T) {
	form := func(state, extra string) string {
		return `{"event":"authorize","id":"authorize-harness-1","servers":[],"redirect":"","intake":"http://127.0.0.1:9/intake","harnesses":[{"name":"pi","command":["pi","--acp"],"state":"` + state + `"` + extra + `}]}`
	}
	m, _ := replay(t, `{"event":"run","state":"starting"}`, form("pending", ""),
		form("open", `,"method":"login","methods":[{"id":"login","name":"Log in","type":"terminal","args":["login"]}],"terminal":["Code: ***"]`))
	if len(m.Requests) != 1 || m.Requests[0].Kind != KindAuthorize {
		t.Fatalf("requests %v, want the one form", ids(m.Requests))
	}
	h := m.Requests[0].Authorize.Harnesses
	if len(h) != 1 || h[0].State != "open" || h[0].Terminal[0] != "Code: ***" || m.Requests[0].Authorize.Intake == "" {
		t.Errorf("the form holds %+v, want its latest revision", m.Requests[0].Authorize)
	}
	m, _ = replay(t, `{"event":"run","state":"starting"}`, form("signed-in", ""), `{"event":"closed","id":"authorize-harness-1"}`)
	if len(m.Requests) != 0 {
		t.Errorf("the closed form stays: %v", ids(m.Requests))
	}
}

func TestCheckpointClosesConfirmation(t *testing.T) {
	m, _ := replay(t,
		`{"event":"run","state":"starting"}`,
		`{"event":"confirm","file":"example.toml"}`,
		`{"event":"checkpoint","dir":"/w/runs/x","saved":`+at(0)+`,"finished":["code"]}`,
	)
	if got := ids(m.Requests); !slices.Equal(got, []string{KindCheckpoint}) {
		t.Fatalf("open at checkpoint: %v", got)
	}
}

// The operator's notes go on their step, or the run; its work and the
// turns that ended are kept, one per turn folder.
func TestTheOperator(t *testing.T) {
	m, _ := replay(t,
		`{"event":"operator","kind":"started"}`,
		`{"event":"operator","kind":"note","step":"code","text":"code passed"}`,
		`{"event":"operator","kind":"note","text":"the run goes well"}`,
		`{"event":"operator_work","current":{"id":"t1","kind":"note","queued":`+at(0)+`,"started":`+at(1)+`,"dir":"operator/turns/1"},"queue":[{"id":"t2","kind":"answer","ask":"why?","queued":`+at(1)+`,"reply":"r3"}]}`,
		`{"event":"operator_turn","turn":{"id":"t1","kind":"note","queued":`+at(0)+`,"started":`+at(1)+`,"ended":`+at(2)+`,"outcome":"done","dir":"operator/turns/1"}}`,
		`{"event":"operator_turn","turn":{"id":"t1","kind":"note","queued":`+at(0)+`,"ended":`+at(2)+`,"outcome":"done","dir":"operator/turns/1"}}`,
		`{"event":"operator","kind":"failed","text":"the harness died"}`,
	)
	op := m.Operator
	if op.State != OperatorFailed || op.Error != "the harness died" || op.Note != "the run goes well" || m.Step("code").Note != "code passed" {
		t.Errorf("the operator %+v", op)
	}
	// An older runner names its one turn as current only.
	if len(op.Running) != 1 || op.Running[0].Dir != "operator/turns/1" || len(op.Queue) != 1 || len(op.Turns) != 1 || len(op.Events) != 4 {
		t.Errorf("its work %+v %+v, turns %+v", op.Running, op.Queue, op.Turns)
	}
}

// An operator's title is the run's until a person's comes on a run event,
// after which an operator event's title changes nothing, and the run
// event that clears the person's brings the operator's back.
func TestAPersonsTitleStandsOverTheOperators(t *testing.T) {
	m, c := replay(t,
		`{"event":"run","state":"running"}`,
		`{"event":"operator","kind":"title","text":"Fix flaky trail test"}`,
	)
	if m.Title != "Fix flaky trail test" || m.TitleBy != events.TitleByOperator || !c.Run {
		t.Errorf("the operator's title %q by %q, changed %v", m.Title, m.TitleBy, c.Run)
	}
	m, c = replay(t,
		`{"event":"run","state":"running","title":"Ship the release","title_by":"person"}`,
		`{"event":"operator","kind":"title","text":"Another title"}`,
	)
	if m.Title != "Ship the release" || m.TitleBy != events.TitleByPerson || c.Run {
		t.Errorf("over a person's title %q by %q, changed %v", m.Title, m.TitleBy, c.Run)
	}
	m, _ = replay(t,
		`{"event":"run","state":"running","title":"Ship the release","title_by":"person"}`,
		`{"event":"run","state":"running","title":"Another title","title_by":"operator"}`,
		`{"event":"operator","kind":"title","text":"A third title"}`,
	)
	if m.Title != "A third title" || m.TitleBy != events.TitleByOperator {
		t.Errorf("once the person's title was cleared %q by %q", m.Title, m.TitleBy)
	}
}

// The title of a looprail step's item's run names the item in the step's
// shown name, from the item's step events or from the operator's title
// event, and a new title, as the next wave, names it anew. A title that
// comes before its step makes no step, and the title of one loop's item
// never names the next loop's.
func TestAnItemRunsTitleNamesItsItem(t *testing.T) {
	m, c := replay(t,
		`{"event":"operator","kind":"title","step":"run-waves","item":0,"text":"wave 1"}`,
	)
	if len(m.Steps) != 0 || len(c.Steps) != 0 {
		t.Fatalf("a title before its step made the steps %+v, changed %v", m.Steps, c.Steps)
	}
	apply := func(l string) Change {
		t.Helper()
		line, err := events.Decode([]byte(l))
		if err != nil {
			t.Fatalf("%s: %v", l, err)
		}
		return m.Apply(line)
	}
	shown := func(want, when string) {
		t.Helper()
		if got := m.ShownName("run-waves[0]/code"); got != want {
			t.Errorf("the shown name %s = %q, not %q", when, got, want)
		}
	}
	apply(`{"event":"step","step":"run-waves","status":"running","loops":1,"started_at":` + at(1) + `}`)
	apply(`{"event":"step","step":"run-waves","item":0,"status":"running","loops":1,"started_at":` + at(1) + `}`)
	apply(`{"event":"step","step":"run-waves[0]/code","status":"running","loops":1,"started_at":` + at(2) + `}`)
	shown("run-waves[0]/code", "before a title")
	c = apply(`{"event":"operator","kind":"title","step":"run-waves","item":0,"text":"wave 1"}`)
	shown("run-waves[wave 1]/code", "once the operator titled it")
	if !slices.Contains(c.Steps, "run-waves") || !slices.Contains(c.Steps, "run-waves[0]/code") {
		t.Errorf("a title changed %v, not its step and the steps it names", c.Steps)
	}
	apply(`{"event":"step","step":"run-waves","item":0,"status":"running","loops":1,"started_at":` + at(1) + `,"title":"wave 2"}`)
	shown("run-waves[wave 2]/code", "once its step event carried the next wave")
	apply(`{"event":"step","step":"run-waves","item":0,"status":"passed","loops":1,"started_at":` + at(1) + `,"finished_at":` + at(3) + `}`)
	shown("run-waves[wave 2]/code", "once it passed, with no title on the event")
	apply(`{"event":"step","step":"run-waves","status":"passed","loops":1,"started_at":` + at(1) + `,"finished_at":` + at(3) + `}`)
	apply(`{"event":"operator","kind":"title","step":"run-waves","item":0,"text":"wave 3"}`)
	apply(`{"event":"step","step":"run-waves","status":"running","loops":2,"started_at":` + at(4) + `}`)
	apply(`{"event":"step","step":"run-waves","item":0,"status":"running","loops":2,"started_at":` + at(4) + `}`)
	shown("run-waves[0]/code", "in the next loop, whose run has no title yet")
	apply(`{"event":"step","step":"run-waves","item":0,"status":"running","loops":2,"started_at":` + at(4) + `,"title":"wave 4"}`)
	shown("run-waves[wave 4]/code", "in the next loop, once titled")
}

// Every turn the operator runs at once is kept, a batched note's steps
// with it, and a run that starts again clears them.
func TestTheOperatorsRunningTurns(t *testing.T) {
	m, _ := replay(t,
		`{"event":"operator_work","current":{"id":"t1","kind":"investigation","step":"ci","queued":`+at(0)+`},"running":[{"id":"t1","kind":"investigation","step":"ci","queued":`+at(0)+`},{"id":"t2","kind":"note","step":"a","steps":["a","b"],"queued":`+at(1)+`}]}`,
	)
	op := m.Operator
	if len(op.Running) != 2 || op.Running[0].ID != "t1" || op.Running[1].ID != "t2" || len(op.Running[1].Steps) != 2 {
		t.Fatalf("running %+v", op.Running)
	}
	if cp := m.Clone(); len(cp.Operator.Running) != 2 {
		t.Errorf("the clone runs %+v", cp.Operator.Running)
	}
	m.Apply(&events.Run{Event: "run", State: events.RunRunning})
	m.Apply(&events.Run{Event: "run", State: events.RunStarting})
	if len(m.Operator.Running) != 0 {
		t.Errorf("a new session runs %+v", m.Operator.Running)
	}
}

// Attempts keep the first and the latest; what the model keeps of an
// event stream that loops for long is bounded.
func TestALongLoopIsBounded(t *testing.T) {
	m := New()
	for i := range 200 {
		start := fmt.Sprintf(`"2026-11-20T01:%02d:%02dZ"`, i/30, 2*(i%30))
		for _, l := range []string{
			`{"event":"step","step":"loop","status":"running","loops":` + fmt.Sprint(i+1) + `,"started_at":` + start + `}`,
			`{"event":"step","step":"loop","status":"passed","loops":` + fmt.Sprint(i+1) + `,"started_at":` + start + `,"output":"iteration ` + fmt.Sprint(i+1) + `"}`,
			`{"event":"step","step":"loop","status":"pending","loops":` + fmt.Sprint(i+1) + `}`,
			`{"event":"error","error":"not waiting","id":"q1"}`,
			`{"event":"operator","kind":"note","text":"again"}`,
		} {
			line, err := events.Decode([]byte(l))
			if err != nil {
				t.Fatal(err)
			}
			m.Apply(line)
		}
	}
	s := m.Step("loop")
	if len(s.Attempts) != KeptAttempts || s.Dropped != 200-KeptAttempts || s.Attempts[0].Output != "iteration 1" || s.Attempts[KeptAttempts-1].Output != "iteration 200" {
		t.Errorf("kept %d attempts, dropped %d", len(s.Attempts), s.Dropped)
	}
	if len(m.Errors) != KeptErrors || len(m.Operator.Events) != KeptOperatorEvents {
		t.Errorf("kept %d errors and %d operator events", len(m.Errors), len(m.Operator.Events))
	}
	if n, more := s.Backs(); n != 0 || !more {
		t.Errorf("backs %d %v", n, more)
	}
}

// A sender that sends an early signal again keeps one error in the run's
// list, the latest, and leaves the other errors in it.
func TestARetriedRefusalKeepsOneError(t *testing.T) {
	m := New()
	m.Apply(&events.Error{Event: "error", Error: events.Refused, Message: "the run is not paused", Reply: "c1"})
	for i := range 3 * KeptErrors {
		m.Apply(&events.Error{Event: "error", Error: events.NotWaiting, Message: "step ci has not started to wait", Reply: fmt.Sprint("s", i)})
	}
	if len(m.Errors) != 2 || m.Errors[0].Reply != "c1" || m.Errors[1].Reply != fmt.Sprint("s", 3*KeptErrors-1) {
		t.Errorf("errors %+v", m.Errors)
	}
}

// A clone stays as it was while the model goes on.
func TestACloneIsLeftAlone(t *testing.T) {
	m, _ := replay(t,
		`{"event":"step","step":"test","item":0,"status":"running","loops":1,"started_at":`+at(0)+`}`,
		`{"event":"question","id":"q1","step":"code","ask":"?"}`,
	)
	cp := m.Clone()
	m.Apply(&events.Step{Event: "step", Step: "test", Item: new(0), Status: Passed, Loops: 1})
	m.Apply(&events.Step{Event: "step", Step: "other", Status: Running})
	m.Apply(&events.Closed{Event: "closed", ID: "q1"})
	if cp.Step("test").Items[0].Status != Running || cp.Step("other") != nil || len(cp.Steps) != 1 || len(cp.Requests) != 1 {
		t.Errorf("the clone moved: %+v", cp.Steps)
	}
}

// A reply, or a value of no event, changes nothing; a value works as its
// pointer does.
func TestApplyTakesEventsAlone(t *testing.T) {
	m := New()
	if c := m.Apply(&events.AnswerReply{Answer: "q1"}); !c.Empty() {
		t.Errorf("a reply changed %+v", c)
	}
	if c := m.Apply(events.Limits{Event: "limits", Limits: map[string]events.Limit{"shell": {InUse: 1}}}); !c.Limits || m.Limits["shell"].InUse != 1 {
		t.Errorf("limits %+v after %+v", m.Limits, c)
	}
}

// The done event's outputs are the run's, and a run that goes on in a new
// session starts with none.
func TestDoneCarriesTheRunsOutputs(t *testing.T) {
	m, c := replay(t, design, `{"event":"run","state":"running"}`, `{"event":"done","exit":1,"end":"failed","outputs":{"artifact":"out/app"}}`)
	if m.Outputs["artifact"] != "out/app" || len(m.Outputs) != 1 || !c.Run {
		t.Errorf("outputs %v, change %+v, want the artifact", m.Outputs, c)
	}
	if cl := m.Clone(); cl.Outputs["artifact"] != "out/app" {
		t.Errorf("a clone has outputs %v", cl.Outputs)
	}
	m.Apply(&events.Run{Event: "run", State: events.RunStarting})
	if m.Outputs != nil {
		t.Errorf("a new session keeps the outputs %v", m.Outputs)
	}
}

// The confirmation holds what was wrong with the latest choice it got, by
// field, and closes once the run's steps start.
func TestTheConfirmationRequest(t *testing.T) {
	m, _ := replay(t,
		`{"event":"run","state":"starting"}`,
		`{"event":"confirm","inputs":[{"name":"slug","type":"string","source":"required"}],"agents":[{"name":"coder","models":["claude a","codex b"]}],"limits":[{"key":"shell","max":2,"source":"file"}]}`,
		`{"event":"error","error":"bad input","field":"slug","message":"is required","reply":"r1"}`,
		`{"event":"error","error":"bad input","field":"models.coder","message":"pick one","reply":"r1"}`,
		`{"event":"error","error":"bad input","field":"limits.agent.x","message":"not a limit","reply":"r1"}`,
	)
	r := m.Request(KindConfirm)
	if r == nil || r.Confirm == nil || len(r.Confirm.Inputs) != 1 || len(r.Errors) != 2 || r.Errors[1].Field != "models.coder" {
		t.Fatalf("the confirmation %+v", r)
	}
	if len(m.Errors) != 1 || m.Errors[0].Field != "limits.agent.x" {
		t.Errorf("errors %+v", m.Errors)
	}
	line, _ := events.Decode([]byte(`{"event":"run","state":"running"}`))
	m.Apply(line)
	if m.Request(KindConfirm) != nil {
		t.Error("the confirmation stays open once the run runs")
	}
}

// The offer to update the files opens on a run with no design, and closes
// once the confirmation opens or the run ends, which keeps the offer.
func TestTheMigrateRequest(t *testing.T) {
	offer := `{"event":"migrate","file":"wf.toml","from_version":"0.9.0","to_version":"1.0.0","files":[{"path":"wf.toml","version":"0.9.0","automatic":14,"by_hand":0,"tracked":true,"dirty":false,"writable":true}]}`
	m, c := replay(t, offer)
	if len(m.Requests) != 1 || m.Requests[0].Kind != KindMigrate || m.Requests[0].Migrate == nil || m.Requests[0].Migrate.Files[0].Automatic != 14 || !c.Requests {
		t.Fatalf("requests %+v, change %+v", m.Requests, c)
	}
	if c := m.Apply(&events.Done{Event: "done", Exit: 1, End: "cancelled"}); len(m.Requests) != 0 || !c.Requests {
		t.Errorf("the offer stays open once the run ends: %+v", m.Requests)
	}
	if m.Offered == nil || m.Offered.File != "wf.toml" {
		t.Errorf("the run's end forgets the offer: %+v", m.Offered)
	}
	m, _ = replay(t, offer, `{"event":"confirm","file":"wf.toml"}`)
	if m.Request(KindMigrate) != nil || m.Request(KindConfirm) == nil {
		t.Errorf("the confirmation leaves the offer open: %+v", m.Requests)
	}
	m, c = replay(t, offer, `{"event":"migrated","file":"wf.toml","to_version":"1.0.0","files":[{"path":"wf.toml","backup":"wf.toml.0.9.0.bak","by_hand":0}],"by_hand":0}`)
	if len(m.Requests) != 0 || !c.Requests || m.Migrated == nil || m.Migrated.Files[0].Backup != "wf.toml.0.9.0.bak" {
		t.Errorf("migrated leaves requests %+v, keeps %+v", m.Requests, m.Migrated)
	}
}

// An agent's question holds every field of its event, and its revision with
// the operator's proposal keeps its id. A bad input naming it goes on it,
// the errors of a later reply replacing those of the one before, and a
// Clone keeps all of it.
func TestAnAgentsQuestionHoldsItsShapeAndItsErrors(t *testing.T) {
	m, _ := replay(t, design,
		`{"event":"step","step":"code","status":"running","loops":1,"started_at":`+at(0)+`}`,
		`{"event":"question","id":"q1","step":"code","ask":"Which?","choices":["a"],"source":"agent","kind":"choice","options":[{"id":"a","label":"A"}],"schema":{"type":"object"},"default":"a","attachments":[{"path":"/w/p.md","size":3,"type":"text/markdown"}]}`,
		`{"event":"question","id":"q1","step":"code","ask":"Which?","choices":["a"],"source":"agent","kind":"choice","options":[{"id":"a","label":"A"}],"schema":{"type":"object"},"default":"a","attachments":[{"path":"/w/p.md","size":3,"type":"text/markdown"}],"proposal":{"value":"a","text":"take a","evidence":"the plan"}}`,
		`{"event":"error","error":"bad input","field":"values","id":"q1","message":"not an option","reply":"r1"}`,
		`{"event":"error","error":"bad input","field":"values","id":"q1","message":"still not one","reply":"r2"}`,
	)
	if len(m.Requests) != 1 {
		t.Fatalf("open %v", ids(m.Requests))
	}
	r := m.Requests[0]
	if r.ID != "q1" || r.Revision != 1 || r.Source != events.SourceAgent || r.QuestionKind != "choice" || len(r.Options) != 1 || r.Options[0].Label != "A" ||
		string(r.Schema) != `{"type":"object"}` || r.Default != "a" || len(r.Attachments) != 1 || r.Attachments[0].Size != 3 ||
		r.Proposal == nil || r.Proposal.Value != "a" || r.Proposal.Evidence != "the plan" {
		t.Errorf("q1 is %+v", r)
	}
	if len(r.Errors) != 1 || r.Errors[0].Message != "still not one" || len(m.Errors) != 0 {
		t.Errorf("errors on q1 %+v, on the run %+v", r.Errors, m.Errors)
	}
	cp := m.Clone().Requests[0]
	if cp == r || cp.QuestionKind != r.QuestionKind || cp.Proposal != r.Proposal || len(cp.Options) != 1 || len(cp.Attachments) != 1 || string(cp.Schema) != string(r.Schema) {
		t.Errorf("clone %+v", cp)
	}
	m.Apply(&events.Error{Event: "error", Error: events.BadInput, Field: "values", ID: "q9", Message: "gone"})
	if len(m.Errors) != 1 {
		t.Errorf("a bad input naming no open question %+v", m.Errors)
	}
}

// The operator's questions about no step stand side by side: a command it
// asks a person to run replaces none, and each closes by its own id.
func TestTheOperatorsCommandsStandSideBySide(t *testing.T) {
	m, _ := replay(t, design,
		`{"event":"question","id":"q1","step":"","about":"operator_command","ask":"Run make?","choices":["run","run_edited","decline"],"command":{"run":"make","cwd":"/w"}}`,
		`{"event":"question","id":"q2","step":"","about":"operator_command","ask":"Run ls?","choices":["run","run_edited","decline"],"command":{"run":"ls","cwd":"/w"}}`,
	)
	if got := ids(m.Requests); !slices.Equal(got, []string{"q1", "q2"}) {
		t.Fatalf("open %v", got)
	}
	if r := m.Request("q2"); r.Command == nil || r.Command.Run != "ls" || r.About != events.AboutOperatorCommand {
		t.Errorf("q2 %+v", r)
	}
	m.Apply(&events.Closed{Event: "closed", ID: "q1"})
	if got := ids(m.Requests); !slices.Equal(got, []string{"q2"}) {
		t.Errorf("open %v", got)
	}
}

// An item's label is short and never its JSON, by the rule the Expert
// page's loopback.named has: its id, else its title, else its short
// words; a value cut short, a list of lists or no value is item i, and a
// long word is cut to LabelMax.
func TestAnItemsLabelIsShort(t *testing.T) {
	hash := strings.Repeat("c76f7b70", 5)
	cases := []struct{ raw, label, name string }{
		{`"dns"`, "dns", "item 3 of 6 · dns"},
		{`{"region":"eu-west","zone":"b"}`, "eu-west/b", "item 3 of 6 · eu-west/b"},
		{`{"commit":"` + hash + `","diff":"` + strings.Repeat("x", 80) + `"}`, hash[:LabelMax-1] + "…", "item 3 of 6 · " + hash[:LabelMax-1] + "…"},
		{`{"commit":"` + hash + `","task":"main-checks.yml failed on main's last commit"}`, "main-checks.yml failed…", "item 3 of 6 · main-checks.yml failed…"},
		{`{"id":412,"title":"Fix login"}`, "412", "item 3 of 6 · 412"},
		{`{"title":"Fix #871: tests time out","zone":"b"}`, "#871 fix", "item 3 of 6 · #871 fix"},
		{`{"task":"# Follow-ups for #863 ..."}`, "#863 follow-ups", "item 3 of 6 · #863 follow-ups"},
		{`{"zone":"b","region":"eu"}`, "eu/b", "item 3 of 6 · eu/b"},
		{`{"region":"eu","zone":"b`, "item 3", "item 3 of 6"},
		{`[auth] fix login`, "item 3", "item 3 of 6"},
		{`null`, "item 3", "item 3 of 6"},
		{`{"commit":"c76f7b70","task":"main-checks.yml failed on main's last commit, o…`, "item 3", "item 3 of 6"},
		{`["eu","b"]`, "eu/b", "item 3 of 6 · eu/b"},
		{`[[1],[2]]`, "item 3", "item 3 of 6"},
		{`7`, "7", "item 3 of 6 · 7"},
		{``, "item 3", "item 3 of 6"},
		// These three the Expert page's loopback.named gives the same.
		{`{"title":"Fix #871 and #872: x"}`, "#871 fix and", "item 3 of 6 · #871 fix and"},
		{`"` + strings.Repeat("😀", 30) + `"`, strings.Repeat("😀", LabelMax-1) + "…", "item 3 of 6 · " + strings.Repeat("😀", LabelMax-1) + "…"},
		{`"  "`, "item 3", "item 3 of 6"},
	}
	for _, c := range cases {
		if got := Label(c.raw, 3); got != c.label {
			t.Errorf("Label(%s) = %q, want %q", c.raw, got, c.label)
		}
		if got := Name(c.raw, 3, 6); got != c.name {
			t.Errorf("Name(%s) = %q, want %q", c.raw, got, c.name)
		}
	}
	if got := Name(`"dns"`, 3, 0); got != "item 3 · dns" {
		t.Errorf("an item of a list not known is %q", got)
	}
}

// A front end with no tree names an item as the Simple page does: from its
// list when it is known, else item i, never by the value its event holds
// cut short.
func TestAnItemIsNamedFromItsList(t *testing.T) {
	hash := strings.Repeat("c76f7b70", 5)
	cut := `{"commit":"` + hash + `","task":"main-checks.yml failed on main's last commit, o…`
	item := 0
	for _, known := range []bool{true, false} {
		m := New()
		m.Apply(&events.Design{Event: "design", Looprail: "demo", Steps: []events.DesignStep{
			{Step: "fixes", Kind: "agent", ForEach: "{{ inputs.items }}"},
		}})
		r := &events.Run{Event: "run", State: events.RunRunning}
		if known {
			r.Inputs = map[string]map[string]any{"": {"items": []any{map[string]any{"commit": hash, "task": "main-checks.yml failed on main's last commit"}, "dns"}}}
		}
		m.Apply(r)
		m.Apply(&events.Step{Event: "step", Step: "fixes", Status: Running, Loops: 1})
		m.Apply(&events.Step{Event: "step", Step: "fixes", Item: &item, Status: Running, Loops: 1, Label: cut})
		want, label := "item 1", "item 1"
		if known {
			label = "main-checks.yml failed…"
			want = "item 1 of 2 · " + label
		}
		if got := m.ItemName(m.Step("fixes"), 0); got != want {
			t.Errorf("known %v: %q, want %q", known, got, want)
		}
		if got := m.ItemLabel(m.Step("fixes"), 0); got != label {
			t.Errorf("known %v: its label is %q, want %q", known, got, label)
		}
		// The Expert page gets the whole value too, so it names the item
		// as the row does.
		raws := m.ItemLabels(m.Step("fixes"), []string{cut})
		if len(raws) != 1 || Label(raws[0], 1) != label {
			t.Errorf("known %v: the Expert page's labels %q, named %q, want %q", known, raws, Label(raws[0], 1), label)
		}
	}
}
