package flow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/acptest"
	stdevents "github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator/oprun"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator/optools"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestFakeAgent(t *testing.T) { acptest.Serve() }

// opRun is a run whose operator the fake harness plays: each turn's tool
// calls write the journal as the operator's tools would.
type opRun struct {
	t     *testing.T
	dir   string
	work  string
	plays string
	log   string
}

func newOpRun(t *testing.T) *opRun {
	work := t.TempDir()
	return &opRun{t: t, dir: filepath.Join(t.TempDir(), "run"), work: work, plays: filepath.Join(work, "plays.json"), log: filepath.Join(work, "agent.log")}
}

// play writes what the fake does with each turn.
func (r *opRun) play(plays ...acptest.Play) {
	acptest.WritePlays(r.t, r.plays, acptest.Plays{TurnFile: filepath.Join(r.dir, operator.Dir, "turns", "current-{mcp:"+operator.SessionEnv+"}.json"), Plays: plays})
}

// journal is a tool call that journals e, as the operator's tools do.
func (r *opRun) journal(tool string, e operator.Entry) acptest.PlayCall {
	b, err := json.Marshal(e)
	if err != nil {
		r.t.Fatal(err)
	}
	return acptest.PlayCall{Tool: "mcp__" + operator.ToolsServerName + "__" + tool, Append: filepath.Join(r.dir, operator.Dir, "turns", "{turn}", "journal.jsonl"), Line: string(b)}
}

func (r *opRun) note(step, text string) acptest.PlayCall {
	return r.journal("notes_write", operator.Entry{Kind: operator.EntryNote, Note: &operator.Note{Step: step, Text: text}})
}

// agent is the TOML of the fake harness's argv with flags.
func (r *opRun) agent(flags ...string) string {
	argv := acptest.Command(r.t, "TestFakeAgent", flags...)
	quoted := make([]string, len(argv))
	for i, a := range argv {
		quoted[i] = strconv.Quote(a)
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}

// file loads a 0.3.0 looprail of text, whose %OPERATOR is the fake's argv
// playing the plays. A text that names the agent ops and has no [agents.ops] table
// of its own gets one: a run-long agent whose one llm row starts that fake.
func (r *opRun) file(text string) *spec.File {
	r.t.Helper()
	if strings.Contains(text, `agent = { name = "ops" }`) && !strings.Contains(text, "[agents.ops]") {
		text += "\n[agents.ops]\nlifetime = \"run\"\n\n[[agents.ops.llm]]\ncommand = %OPERATOR\n"
	}
	text = strings.ReplaceAll(text, "%OPERATOR", r.agent("-play", r.plays, "-log", r.log))
	path := filepath.Join(r.work, "w.toml")
	if err := os.WriteFile(filepath.Join(r.work, "brief.md"), []byte("Answer with {}.\n"), 0o644); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("[metadata]\nspec_version = \"1.0.0\"\nname = \"w\"\n"+text), 0o644); err != nil {
		r.t.Fatal(err)
	}
	f, err := spec.Load(path)
	if err != nil {
		r.t.Fatal(err)
	}
	return f
}

// operatorRecords are the operator's records in the run's own log, oldest
// first.
func operatorRecords(t *testing.T, dir string) []logs.Record {
	t.Helper()
	return runRecords(t, dir, logs.KindOperator)
}

func recordEvent(r logs.Record) logs.OperatorData {
	var d logs.OperatorData
	json.Unmarshal(r.Data, &d)
	return d
}

// events are the operator records of kind ev, oldest first.
func events(recs []logs.Record, ev string) []logs.Record {
	var out []logs.Record
	for _, r := range recs {
		if recordEvent(r).Event == ev {
			out = append(out, r)
		}
	}
	return out
}

// seatOperator is a test's own operator for a run, which it hands to got.
func seatOperator(cfg oprun.Config, got chan<- *oprun.Operator) func(OperatorSeat) Operator {
	return func(s OperatorSeat) Operator {
		cfg.Dir, cfg.File, cfg.Emit, cfg.Slots = s.Dir, s.File, s.Emit, s.Slots
		op, err := oprun.New(cfg)
		if err != nil {
			s.Emit(engine.OperatorEvent{Kind: engine.OperatorFailed, Text: err.Error()})
			return nil
		}
		got <- op
		return op
	}
}

func TestTheOperatorNotesTheRunAndEachStep(t *testing.T) {
	r := newOpRun(t)
	r.play(
		acptest.Play{When: "## Run started", Calls: []acptest.PlayCall{r.note("", "The run started.")}},
		acptest.Play{When: "## Run ended", Calls: []acptest.PlayCall{r.note("", "The run passed.")}},
	)
	f := r.file(`
[operator]
agent = { name = "ops" }

[[step.a]]
kind = "shell"
description = "Runs a."
run = ["true"]

[[step.b]]
kind = "shell"
description = "Runs b."
needs = ["a"]
run = ["true"]
`)
	front := newOperatorFront()
	code, err := Run(context.Background(), Config{File: f, Static: map[string]any{}, Dir: r.dir, Mode: Fresh, Front: front, Output: io.Discard})
	if err != nil || code != 0 {
		t.Fatalf("exit %d, %v", code, err)
	}
	recs := operatorRecords(t, r.dir)
	if started := events(recs, engine.OperatorStarted); len(started) != 1 {
		t.Errorf("started %+v", started)
	}
	// A step's time in its note is rounded to the second, and a slow machine
	// can round a short step up.
	took := regexp.MustCompile(` in [0-9]+s,`)
	var notes []string
	for _, n := range events(recs, engine.OperatorNote) {
		notes = append(notes, n.Step+": "+took.ReplaceAllString(n.Text, " in Ns,"))
	}
	slices.Sort(notes)
	if want := []string{": The run passed.", ": The run started.", "a: a passed on its first loop in Ns, with no retry and no error.", "b: b passed on its first loop in Ns, with no retry and no error."}; !slices.Equal(notes, want) {
		t.Errorf("notes %q, want %q", notes, want)
	}
	st, err := rundir.Read(r.dir)
	if err != nil || st.Operator == nil || st.Operator.State != rundir.OperatorStopped || st.Operator.Note != "The run passed." || !strings.HasPrefix(st.Operator.Notes["a"], "a passed on its first loop") {
		t.Errorf("state %+v %v", st.Operator, err)
	}
	// Steps that passed cleanly get their notes with no turn.
	prompts, _ := filepath.Glob(filepath.Join(r.dir, operator.Dir, "turns", "*", "prompt.md"))
	for _, p := range prompts {
		if b, _ := os.ReadFile(p); strings.Contains(string(b), "## Step ended") {
			t.Errorf("%s is a note turn on a clean step", p)
		}
	}
	for _, name := range []string{"prompt.md", "transcript.md", "journal.jsonl"} {
		if _, err := os.Stat(filepath.Join(r.dir, operator.Dir, "turns", "1", name)); err != nil {
			t.Errorf("the first turn's %s: %v", name, err)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(r.dir, operator.Dir, "turns", "1", "prompt.md")); !strings.Contains(string(b), "You are the operator") ||
		!strings.Contains(string(b), "## Run started") || !strings.Contains(string(b), "The run folder is "+r.dir) {
		t.Errorf("the first prompt:\n%s", b)
	}
	front.mu.Lock()
	defer front.mu.Unlock()
	if front.handle == nil {
		t.Error("the front was given no operator")
	}
}

// The operator a run makes takes report turns only with Config.Reports,
// the flag features.gen: off, it writes no report, and on, its run's end
// takes the last one.
func TestTheOperatorReportsOnlyWithTheGenFlag(t *testing.T) {
	for _, on := range []bool{false, true} {
		t.Run(fmt.Sprintf("gen=%v", on), func(t *testing.T) {
			r := newOpRun(t)
			line := `{"v":1,"title":"Done","body":[]}`
			report, err := json.Marshal(operator.Entry{Kind: operator.EntryReport, Report: []byte(line)})
			if err != nil {
				t.Fatal(err)
			}
			// A new session's first prompt holds the brief, whose "Progress
			// reports" holds "## Progress report": the report play matches
			// what only a report turn's prompt says.
			r.play(
				acptest.Play{When: "## Run started", Calls: []acptest.PlayCall{r.note("", "The run started.")}},
				acptest.Play{When: "Revise your report from these and run.outline", Calls: []acptest.PlayCall{
					{Tool: "mcp__" + operator.ToolsServerName + "__report_post", Append: filepath.Join(r.dir, operator.Dir, "turns", "{turn}", "journal.jsonl"), Line: string(report)},
					{Tool: "mcp__" + operator.ToolsServerName + "__report_post", Append: filepath.Join(r.dir, operator.Dir, "reports.jsonl"), Line: line},
				}},
			)
			f := r.file(`
[operator]
agent = { name = "ops" }

[[step.a]]
kind = "shell"
description = "Runs a."
run = ["true"]
`)
			code, err := Run(context.Background(), Config{File: f, Static: map[string]any{}, Dir: r.dir, Mode: Fresh, Front: newOperatorFront(), Output: io.Discard, Reports: on})
			if err != nil || code != 0 {
				t.Fatalf("exit %d, %v", code, err)
			}
			if got := len(events(operatorRecords(t, r.dir), engine.OperatorReport)); (got > 0) != on {
				t.Errorf("%d report events with gen %v", got, on)
			}
			folder, err := operator.Open(r.dir)
			if err != nil {
				t.Fatal(err)
			}
			turns, err := folder.Turns()
			if err != nil {
				t.Fatal(err)
			}
			reports := 0
			for _, turn := range turns {
				if turn.Kind == operator.TurnReport {
					reports++
				}
			}
			if (reports > 0) != on {
				t.Errorf("%d report turns with gen %v: %+v", reports, on, turns)
			}
		})
	}
}

// investigating is a step that asks a failure question, has the operator
// investigate it and puts the response on it, as the engine does, then
// tries the investigations the operator must refuse.
type investigating struct {
	op      chan *oprun.Operator
	results chan investigated
}

type investigated struct {
	first, again, fix *engine.OperatorResponse
	reflectLive       error
}

func (s investigating) Run(ctx context.Context, t *engine.Task) engine.Result {
	op := <-s.op
	q := engine.Question{Step: t.Step.Name, Ask: "Step ci failed: exit 1. Continue, or stop?", Choices: engine.FailureChoices, Failure: &engine.Failure{Error: "exit 1"}}
	answered := make(chan error, 1)
	go func() {
		_, err := t.Attention.Ask(ctx, q)
		answered <- err
	}()
	var res investigated
	res.first, _ = op.Investigate(ctx, q)
	if res.first != nil {
		revised := q
		revised.Failure = &engine.Failure{Error: "exit 1", Operator: res.first}
		if res.first.Fix != nil {
			revised.Choices = append(slices.Clone(q.Choices), engine.ActionFix)
		}
		t.Attention.(engine.Reviser).Revise(revised)
	}
	res.again, _ = op.Investigate(ctx, q)
	fix := q
	fix.Step = "fix-1"
	res.fix, _ = op.Investigate(ctx, fix)
	_, _, res.reflectLive = op.Reflect(ctx)
	s.results <- res
	if err := <-answered; err != nil {
		return engine.Result{Err: err}
	}
	return engine.Result{}
}

func TestTheOperatorInvestigatesAFailureOnce(t *testing.T) {
	r := newOpRun(t)
	proposal := filepath.Join(r.dir, operator.Dir, "proposals", "1.toml")
	r.play(
		acptest.Play{When: "## Failure: ci", Calls: []acptest.PlayCall{
			{Tool: "mcp__" + operator.ToolsServerName + "__propose_fix_step", Append: proposal,
				Line: "kind = \"shell\"\ndescription = \"Copies the fixture.\"\ncommands = [\"cp a b\"]"},
			r.journal("propose_fix_step", operator.Entry{Kind: operator.EntryFixProposal, Proposal: &operator.FixProposal{N: 1}}),
			r.journal("propose_answer", operator.Entry{Kind: operator.EntryAnswer, Answer: &operator.Recommendation{Choice: engine.ActionFix, Feedback: "Copy the fixture.", Evidence: "no such file"}}),
			r.journal("request_access", operator.Entry{Kind: operator.EntryAccessRequest, Access: &operator.AccessRequest{What: "the CI logs", Why: "to see the runner"}}),
			r.journal("respond", operator.Entry{Kind: operator.EntryResponse, Response: &operator.Response{
				WhatHappened: "ci could not find its fixture.", LikelyCause: "The fixture was never copied.", HowSure: "high"}}),
		}},
	)
	f := r.file(`
[operator]
agent = { name = "ops" }

[[step.ci]]
kind = "shell"
description = "Runs ci."
run = ["true"]
`)
	step := investigating{op: make(chan *oprun.Operator, 1), results: make(chan investigated, 1)}
	front := newOperatorFront()
	done := make(chan error, 1)
	go func() {
		_, err := Run(context.Background(), Config{File: f, Static: map[string]any{}, Dir: r.dir, Mode: Fresh, Front: front, Output: io.Discard,
			runners: map[string]engine.Runner{spec.KindShell: step}, operator: seatOperator(oprun.Config{}, step.op)})
		done <- err
	}()
	got := <-step.results
	act, err := rundir.ReadActivity(r.dir)
	if err != nil || len(act.Open) != 1 {
		t.Fatalf("activity %+v %v", act, err)
	}
	open := act.Open[0]
	want := got.first
	switch {
	case want == nil:
		t.Fatal("the failure was not investigated")
	case want.Verdict != engine.VerdictAnswer || want.WhatHappened != "ci could not find its fixture." || want.Confidence != "high":
		t.Errorf("response %+v", want)
	case want.Recommended == nil || want.Recommended.Choice != engine.ActionFix || want.Recommended.Text != "Copy the fixture.":
		t.Errorf("recommended %+v", want.Recommended)
	case want.Fix == nil || want.Fix.Number != 1 || !slices.Equal(want.Fix.Commands, []string{"cp a b"}):
		t.Errorf("fix %+v", want.Fix)
	case !slices.Equal(want.MissingAccess(), []string{"the CI logs: to see the runner"}):
		t.Errorf("access %v", want.MissingAccess())
	case open.Failure == nil || open.Failure.Operator == nil || open.Failure.Operator.WhatHappened != want.WhatHappened || !slices.Contains(open.Choices, engine.ActionFix):
		t.Errorf("the open question %+v", open)
	}
	if got.again != nil || got.fix != nil {
		t.Errorf("investigated again %+v, a fix step %+v", got.again, got.fix)
	}
	if got.reflectLive == nil {
		t.Error("a live run was reflected on")
	}
	front.answers <- engine.Answer{Action: engine.ActionSkip}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	recs := operatorRecords(t, r.dir)
	inv := events(recs, engine.OperatorInvestigation)
	if len(inv) != 1 || inv[0].Step != "ci" || recordEvent(inv[0]).Verdict != engine.VerdictAnswer || recordEvent(inv[0]).Tokens == nil {
		t.Errorf("investigations %+v", inv)
	}
	if p := events(recs, engine.OperatorProposal); len(p) != 1 || p[0].Text != "proposed fix 1: Copies the fixture." {
		t.Errorf("proposals %+v", p)
	}
}

// slotFront is an operatorFront that keeps each limit key's usage now, and
// the most units it saw hold a slot of it.
type slotFront struct {
	*operatorFront
	now, most map[string]engine.Usage
}

func (f *slotFront) Limits(usage map[string]engine.Usage) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for k, u := range usage {
		f.now[k] = u
		if u.InUse >= f.most[k].InUse {
			f.most[k] = u
		}
	}
}

func (f *slotFront) inUse(key string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now[key].InUse
}

type runnerFunc func(context.Context, *engine.Task) engine.Result

func (f runnerFunc) Run(ctx context.Context, t *engine.Task) engine.Result { return f(ctx, t) }

func TestAnInvestigationThatRunsOutGivesUp(t *testing.T) {
	for name, tc := range map[string]struct {
		cfg  oprun.Config
		play acptest.Play
		// slow is a turn long enough to see its slot held.
		slow bool
	}{
		"over max_turn_seconds": {cfg: oprun.Config{TurnLimit: 2 * time.Second}, play: acptest.Play{When: "## Failure: ci", Hang: true}, slow: true},
		"over the token cap":    {cfg: oprun.Config{TokenCap: 1000}, play: acptest.Play{When: "## Failure: ci", Context: 5000, Hang: true}},
	} {
		t.Run(name, func(t *testing.T) {
			r := newOpRun(t)
			r.play(acptest.Play{When: tc.play.When, Context: tc.play.Context, Hang: true, Calls: []acptest.PlayCall{
				r.journal("script_write", operator.Entry{Kind: operator.EntryScriptWritten, Script: &operator.ScriptEffect{Name: "count"}}),
			}})
			f := r.file(`
[operator]
agent = { name = "ops" }

[[step.ci]]
kind = "shell"
description = "Runs ci."
run = ["true"]
`)
			got := make(chan *oprun.Operator, 1)
			kindSlots := &engine.KindSlots{Dir: t.TempDir(), Limits: map[string]int{spec.KindAgent: 30}}
			front := &slotFront{operatorFront: newOperatorFront(), now: map[string]engine.Usage{}, most: map[string]engine.Usage{}}
			responses := make(chan *engine.OperatorResponse, 1)
			runner := runnerFunc(func(ctx context.Context, _ *engine.Task) engine.Result {
				resp, _ := (<-got).Investigate(ctx, engine.Question{Step: "ci", Ask: "ci failed", Choices: engine.FailureChoices, Failure: &engine.Failure{Error: "exit 1"}})
				responses <- resp
				return engine.Result{}
			})
			type exit struct {
				code int
				err  error
			}
			done := make(chan exit, 1)
			go func() {
				code, err := Run(context.Background(), Config{File: f, Static: map[string]any{}, Dir: r.dir, Mode: Fresh, Front: front, Output: io.Discard, KindSlots: kindSlots,
					runners: map[string]engine.Runner{spec.KindShell: runner}, operator: seatOperator(tc.cfg, got)})
				done <- exit{code, err}
			}()
			if tc.slow {
				waitfor.WaitFor(t, "the investigation to hold the operator's slot", func() bool { return front.inUse(oprun.LimitKey) == 1 })
				if n := kindSlots.Running(spec.KindAgent, 30); n != 0 {
					t.Errorf("the operator holds %d agent kind slots", n)
				}
			}
			resp := <-responses
			if got := <-done; got.err != nil || got.code != 0 {
				t.Fatalf("exit %d, %v", got.code, got.err)
			}
			if resp == nil || resp.Verdict != engine.VerdictGiveUp || resp.Recommended != nil {
				t.Errorf("response %+v", resp)
			}
			recs := operatorRecords(t, r.dir)
			gave := events(recs, engine.OperatorGaveUp)
			if len(gave) != 1 || gave[0].Step != "ci" || recordEvent(gave[0]).Verdict != engine.VerdictGiveUp ||
				!strings.HasPrefix(gave[0].Text, "no answer: ") || !strings.Contains(gave[0].Text, "script_written") {
				t.Errorf("gave up %+v", gave)
			}
			if inv := events(recs, engine.OperatorInvestigation); len(inv) != 1 || recordEvent(inv[0]).Verdict != engine.VerdictGiveUp {
				t.Errorf("investigations %+v", inv)
			}
			if s := events(recs, engine.OperatorScript); len(s) != 1 || s[0].Text != "wrote script count" {
				t.Errorf("scripts %+v", s)
			}
			front.mu.Lock()
			defer front.mu.Unlock()
			if u := front.most[oprun.LimitKey]; u.InUse < 1 || u.Max != oprun.Workers {
				t.Errorf("the operator's slots %+v", u)
			}
		})
	}
}

func TestAnOperatorThatFailsToStartLeavesTheRunAlone(t *testing.T) {
	const steps = `
[[step.ci]]
kind = "shell"
description = "Fails."
run = ["exit 3"]
`
	codes := map[bool]int{}
	for _, on := range []bool{false, true} {
		r := newOpRun(t)
		table := "[operator]\nenabled = false\nagent = { name = \"ops\" }\n"
		var seat func(OperatorSeat) Operator
		if on {
			table = fmt.Sprintf("[operator]\nagent = { name = \"ops\" }\n\n[agents.ops]\nlifetime = \"run\"\n\n[[agents.ops.llm]]\ncommand = [%q]\n", filepath.Join(t.TempDir(), "no-such-harness"))
			seat = seatOperator(oprun.Config{StartBackoff: time.Millisecond}, make(chan *oprun.Operator, 1))
		}
		f := r.file(table + steps)
		front := &childFront{outputs: map[string]map[string]any{}, inputs: map[string]map[string]any{}}
		code, err := Run(context.Background(), Config{File: f, Static: map[string]any{}, Dir: r.dir, Mode: Fresh, Front: front, Output: io.Discard, operator: seat})
		if err != nil {
			t.Fatal(err)
		}
		codes[on] = code
		if !on {
			continue
		}
		recs := operatorRecords(t, r.dir)
		if failed := events(recs, engine.OperatorFailed); len(failed) != 1 || !strings.Contains(failed[0].Text, "no-such-harness") {
			t.Errorf("failed %+v", failed)
		}
		if started := events(recs, engine.OperatorStarted); len(started) != 0 {
			t.Errorf("started %+v", started)
		}
		if st, err := rundir.Read(r.dir); err != nil || st.Operator == nil || st.Operator.State != rundir.OperatorFailed {
			t.Errorf("state %+v %v", st.Operator, err)
		}
	}
	if codes[true] != codes[false] || codes[true] == 0 {
		t.Errorf("exit %d with the operator, %d without", codes[true], codes[false])
	}
}

func TestTheRunsTokensAreTheSameWithTheOperatorOnAndOff(t *testing.T) {
	tokens := map[bool]*engine.Tokens{}
	for _, on := range []bool{false, true} {
		r := newOpRun(t)
		r.play(acptest.Play{When: "## ", Calls: []acptest.PlayCall{r.note("", "A note.")}})
		enabled := ""
		if !on {
			enabled = "enabled = false\n"
		}
		f := r.file(fmt.Sprintf(`
[operator]
%sagent = { name = "ops" }

[[step.code]]
kind = "agent"
description = "Codes."
agent = { name = "coder" }
brief = "brief.md"

[agents.coder]
lifetime = "step"

[[agents.coder.llm]]
command = %s
`, enabled, r.agent("-reply", "{}")))
		front := newOperatorFront()
		if _, err := Run(context.Background(), Config{File: f, Static: map[string]any{}, Dir: r.dir, Mode: Fresh, Front: front, Output: io.Discard}); err != nil {
			t.Fatal(err)
		}
		st, err := rundir.Read(r.dir)
		if err != nil || len(st.Steps) != 1 {
			t.Fatalf("state %+v %v", st, err)
		}
		tokens[on] = st.Steps[0].Tokens
		if on && (st.Operator == nil || st.Operator.Note != "A note.") {
			t.Errorf("the operator did not run: %+v", st.Operator)
		}
	}
	if tokens[false] == nil || tokens[true] == nil || *tokens[false] != *tokens[true] {
		t.Errorf("tokens %+v with the operator, %+v without", tokens[true], tokens[false])
	}
}

func TestAQuietStepGetsAStuckCheck(t *testing.T) {
	r := newOpRun(t)
	r.play(acptest.Play{When: "## Stuck check: slow", Calls: []acptest.PlayCall{r.note("slow", "slow has said nothing.")}})
	f := r.file(`
[operator]
agent = { name = "ops" }

[[step.slow]]
kind = "shell"
description = "Waits."
run = ["true"]
`)
	front := newOperatorFront()
	release := make(chan struct{})
	cancelled := make(chan bool, 1)
	runner := runnerFunc(func(ctx context.Context, _ *engine.Task) engine.Result {
		select {
		case <-release:
			cancelled <- false
		case <-ctx.Done():
			cancelled <- true
		}
		return engine.Result{}
	})
	done := make(chan error, 1)
	go func() {
		_, err := Run(context.Background(), Config{File: f, Static: map[string]any{}, Dir: r.dir, Mode: Fresh, Front: front, Output: io.Discard,
			runners: map[string]engine.Runner{spec.KindShell: runner}, operator: seatOperator(oprun.Config{StuckAfter: 100 * time.Millisecond}, make(chan *oprun.Operator, 1))})
		done <- err
	}()
	waitfor.WaitFor(t, "a stuck check's note", func() bool {
		front.mu.Lock()
		defer front.mu.Unlock()
		return slices.ContainsFunc(front.ops, func(ev engine.OperatorEvent) bool { return ev.Step == "slow" && ev.Text == "slow has said nothing." })
	})
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if <-cancelled {
		t.Error("the stuck step was cancelled")
	}
	turns, _ := filepath.Glob(filepath.Join(r.dir, operator.Dir, "turns", "*", "prompt.md"))
	stuck := 0
	for _, p := range turns {
		if b, _ := os.ReadFile(p); strings.Contains(string(b), "## Stuck check: slow") {
			stuck++
		}
	}
	if stuck == 0 {
		t.Error("no stuck check")
	}
}

// statuses are the status updates the front heard.
func (f *operatorFront) statuses() []engine.OperatorEvent {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []engine.OperatorEvent
	for _, ev := range f.ops {
		if ev.Kind == engine.OperatorStatus {
			out = append(out, ev)
		}
	}
	return out
}

// TestARunPostsAStatusUpdateWhileAStepRuns runs two steps, one after the
// other, under a short status_every, and finds an update posted while each
// runs: recorded in the run's log and its state, and heard by the front.
func TestARunPostsAStatusUpdateWhileAStepRuns(t *testing.T) {
	r := newOpRun(t)
	s := operator.Status{Time: time.Now().UTC(), Headline: "Coding.", Confidence: operator.ConfidenceMedium}
	line, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	r.play(acptest.Play{When: "## Status update", Calls: []acptest.PlayCall{
		r.journal("status_post", operator.Entry{Kind: operator.EntryStatus, Status: &s}),
		{Tool: "mcp__" + operator.ToolsServerName + "__status_post", Append: filepath.Join(r.dir, operator.Dir, "status.jsonl"), Line: string(line)},
	}})
	f := r.file(`
[operator]
agent = { name = "ops" }

[[step.a]]
kind = "shell"
description = "Runs a."
run = ["true"]

[[step.b]]
kind = "shell"
description = "Runs b."
needs = ["a"]
run = ["true"]
`)
	front := newOperatorFront()
	release := map[string]chan struct{}{"a": make(chan struct{}), "b": make(chan struct{})}
	runner := runnerFunc(func(ctx context.Context, task *engine.Task) engine.Result {
		select {
		case <-release[task.Step.Name]:
		case <-ctx.Done():
		}
		return engine.Result{}
	})
	done := make(chan error, 1)
	go func() {
		_, err := Run(context.Background(), Config{File: f, Static: map[string]any{}, Dir: r.dir, Mode: Fresh, Front: front, Output: io.Discard,
			runners: map[string]engine.Runner{spec.KindShell: runner}, operator: seatOperator(oprun.Config{StatusEvery: 20 * time.Millisecond}, make(chan *oprun.Operator, 1))})
		done <- err
	}()
	waitfor.WaitFor(t, "a status update while a runs", func() bool { return len(front.statuses()) > 0 })
	posted := len(front.statuses())
	close(release["a"])
	waitfor.WaitFor(t, "a status update while b runs", func() bool { return len(front.statuses()) > posted })
	close(release["b"])
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	for _, ev := range front.statuses() {
		if ev.Status == nil || ev.Status.Headline != "Coding." || ev.Status.Confidence != operator.ConfidenceMedium {
			t.Errorf("status event %+v", ev)
		}
	}
	if recs := events(operatorRecords(t, r.dir), engine.OperatorStatus); len(recs) < 2 || recs[0].Text != "Coding." {
		t.Errorf("status records %+v", recs)
	}
	st, err := rundir.Read(r.dir)
	if err != nil || st.Operator == nil || st.Operator.Status == nil || st.Operator.Status.Headline != "Coding." || st.Operator.State == rundir.OperatorFailed {
		t.Errorf("state %+v %v", st.Operator, err)
	}
}

func TestAskAndReflect(t *testing.T) {
	r := newOpRun(t)
	r.play(
		acptest.Play{When: "## Question", Calls: []acptest.PlayCall{r.journal("respond", operator.Entry{Kind: operator.EntryResponse,
			Response: &operator.Response{WhatHappened: "Both steps passed."}})}},
		acptest.Play{When: "## Reflection", Reply: "# Reflection\n\n| step | time |\n| --- | --- |\n| a | 1s |\n", Calls: []acptest.PlayCall{
			r.journal("propose_loop_change", operator.Entry{Kind: operator.EntryLoopChange, LoopChange: &operator.LoopChange{Diff: "-run = [\"true\"]\n+run = [\":\"]", Reason: "Shorter."}}),
		}},
	)
	f := r.file(`
[operator]
agent = { name = "ops" }

[[step.a]]
kind = "shell"
description = "Runs a."
run = ["true"]
`)
	got := make(chan *oprun.Operator, 1)
	if _, err := Run(context.Background(), Config{File: f, Static: map[string]any{}, Dir: r.dir, Mode: Fresh, Front: newOperatorFront(), Output: io.Discard,
		operator: seatOperator(oprun.Config{}, got)}); err != nil {
		t.Fatal(err)
	}
	op := <-got
	ctx := context.Background()
	answer, path, err := op.Ask(ctx, "How did it go?")
	if err != nil || path != filepath.Join(r.dir, operator.Dir, "answers", "1.md") || !strings.Contains(answer, "Both steps passed.") {
		t.Fatalf("answer %q at %s, %v", answer, path, err)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != answer {
		t.Errorf("answers/1.md %q %v", b, err)
	}
	reflection, path, err := op.Reflect(ctx)
	if err != nil || path != filepath.Join(r.dir, operator.Dir, "reflection.md") || !strings.HasPrefix(reflection, "# Reflection") || !strings.Contains(reflection, "+run = [\":\"]") {
		t.Fatalf("reflection %q at %s, %v", reflection, path, err)
	}
	st, err := rundir.Read(r.dir)
	if err != nil || st.Operator == nil || st.Operator.State != rundir.OperatorReflected {
		t.Errorf("state %+v %v", st.Operator, err)
	}
	page, err := logs.Search(r.dir, logs.Query{}, logs.OnlyProducer(logs.OperatorProducer))
	if err != nil || len(page.Records) != 1 || recordEvent(page.Records[0]).Event != engine.OperatorReflect {
		t.Errorf("the operator producer's records %+v %v", page.Records, err)
	}

	opened, err := oprun.Open(oprun.Config{Dir: r.dir, File: f})
	if err != nil {
		t.Fatal(err)
	}
	if _, path, err := opened.Ask(ctx, "And now?"); err != nil || path != filepath.Join(r.dir, operator.Dir, "answers", "2.md") {
		t.Errorf("the opened operator's answer at %s, %v", path, err)
	}
}

// TestTheOperatorHidesTheRunsSecrets has the operator quote a secret the
// file's steps take from the environment in its answer and its reflection,
// and finds it hidden in what the run writes.
func TestTheOperatorHidesTheRunsSecrets(t *testing.T) {
	t.Setenv("OPRUN_TOKEN", "s3cret-value")
	r := newOpRun(t)
	r.play(
		acptest.Play{When: "## Question", Calls: []acptest.PlayCall{r.journal("respond", operator.Entry{Kind: operator.EntryResponse,
			Response: &operator.Response{WhatHappened: "post sent s3cret-value.", LikelyCause: "The token s3cret-value."}})}},
		acptest.Play{When: "## Reflection", Reply: "# Reflection\n\nThe token was s3cret-value.\n", Calls: []acptest.PlayCall{
			r.journal("propose_loop_change", operator.Entry{Kind: operator.EntryLoopChange, LoopChange: &operator.LoopChange{Diff: "-s3cret-value", Reason: "Leaks s3cret-value."}}),
		}},
	)
	f := r.file(`
[operator]
agent = { name = "ops" }

[[step.post]]
kind = "api"
description = "Posts."
method = "POST"
url = "https://example.com/notes"
headers = { Authorization = "Bearer {{ env.OPRUN_TOKEN }}" }
`)
	got := make(chan *oprun.Operator, 1)
	ok := runnerFunc(func(context.Context, *engine.Task) engine.Result { return engine.Result{} })
	if _, err := Run(context.Background(), Config{File: f, Static: map[string]any{}, Dir: r.dir, Mode: Fresh, Front: newOperatorFront(), Output: io.Discard,
		runners: map[string]engine.Runner{spec.KindAPI: ok}, operator: seatOperator(oprun.Config{}, got)}); err != nil {
		t.Fatal(err)
	}
	op := <-got
	ctx := context.Background()
	answer, answerPath, err := op.Ask(ctx, "What was sent?")
	if err != nil || strings.Contains(answer, "s3cret-value") || !strings.Contains(answer, "[env.OPRUN_TOKEN]") {
		t.Errorf("answer %q, %v", answer, err)
	}
	reflection, reflectionPath, err := op.Reflect(ctx)
	if err != nil || strings.Contains(reflection, "s3cret-value") || !strings.Contains(reflection, "Leaks [env.OPRUN_TOKEN].") {
		t.Errorf("reflection %q, %v", reflection, err)
	}
	for _, path := range []string{answerPath, reflectionPath} {
		if b, err := os.ReadFile(path); err != nil || strings.Contains(string(b), "s3cret-value") {
			t.Errorf("%s: %q %v", path, b, err)
		}
	}
}

func TestNoOperatorStartsWithoutAnEnabledTable(t *testing.T) {
	for name, table := range map[string]string{
		"no table":        "",
		"enabled = false": "[operator]\nenabled = false\nagent = { name = \"ops\" }\n",
	} {
		t.Run(name, func(t *testing.T) {
			r := newOpRun(t)
			r.play()
			f := r.file(table + `
[[step.a]]
kind = "shell"
description = "Runs a."
run = ["true"]
`)
			code, err := Run(context.Background(), Config{File: f, Static: map[string]any{}, Dir: r.dir, Mode: Fresh, Front: newOperatorFront(), Output: io.Discard})
			if err != nil || code != 0 {
				t.Fatalf("exit %d, %v", code, err)
			}
			if _, err := os.Stat(r.log); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("a harness started: %v", err)
			}
			if _, err := os.Stat(filepath.Join(r.dir, operator.Dir)); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("an operator folder was made: %v", err)
			}
			if st, err := rundir.Read(r.dir); err != nil || st.Operator != nil || st.Limits[oprun.LimitKey] != (engine.Usage{}) {
				t.Errorf("state %+v, limits %+v, %v", st.Operator, st.Limits, err)
			}
		})
	}
}

// titleFront answers every question with stop and keeps what the operator
// did.
type titleFront struct {
	childFront
	ops []engine.OperatorEvent
}

func (f *titleFront) Operator(ev engine.OperatorEvent) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ops = append(f.ops, ev)
}

func (f *titleFront) titles() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, ev := range f.ops {
		if ev.Kind == engine.OperatorTitle {
			out = append(out, ev.Text)
		}
	}
	return out
}

// runStartedTurn is the prompt of the one turn in folder whose own prompt
// is the run's start. A turn takes its number as it starts, and the lanes
// start theirs side by side, so an investigation can be turns/1.
func runStartedTurn(t *testing.T, folder *operator.Folder) string {
	t.Helper()
	turns, err := folder.Turns()
	if err != nil {
		t.Fatal(err)
	}
	var found []string
	for _, rec := range turns {
		b, err := os.ReadFile(filepath.Join(folder.TurnDir(rec.N), "prompt.md"))
		if err != nil {
			t.Fatal(err)
		}
		if p := string(b); strings.HasPrefix(p, "## Run started\n") || strings.Contains(p, "\n## Run started\n") {
			found = append(found, p)
		}
	}
	if len(found) != 1 {
		t.Fatalf("%d run-started turns in %d turns", len(found), len(turns))
	}
	return found[0]
}

// TestTheOperatorTitlesTheRunAndAResumeKeepsIt has the operator set the
// run's title in its first turn, which reads the run's inputs, then
// continues the stopped run, whose title comes from the run folder before
// the operator sets one again.
func TestTheOperatorTitlesTheRunAndAResumeKeepsIt(t *testing.T) {
	r := newOpRun(t)
	const title = "Fix flaky trail test"
	r.play(acptest.Play{When: "## Run started", Calls: []acptest.PlayCall{
		r.journal("notes_title", operator.Entry{Kind: operator.EntryTitle, Title: &operator.Title{Text: title}}),
		r.note("", "The run started."),
	}})
	flag := filepath.Join(r.work, "failed-once")
	f := r.file(fmt.Sprintf(`
[operator]
agent = { name = "ops" }

[[step.ci]]
kind = "shell"
description = "Fails once."
run = ["test -f %[1]s || { touch %[1]s; exit 3; }"]
`, flag))
	first := &titleFront{childFront: childFront{outputs: map[string]map[string]any{}, inputs: map[string]map[string]any{}}}
	if code, err := Run(context.Background(), Config{File: f, Static: map[string]any{}, Dir: r.dir, Mode: Fresh, Front: first, Output: io.Discard}); err != nil || code == 0 {
		t.Fatalf("the first run: exit %d, %v", code, err)
	}
	if got := first.titles(); !slices.Equal(got, []string{title}) {
		t.Errorf("the first run's titles %q", got)
	}
	st, err := rundir.Read(r.dir)
	if err != nil || st.Operator == nil || st.Operator.Title != title {
		t.Errorf("state %+v %v", st.Operator, err)
	}
	folder, err := operator.Open(r.dir)
	if err != nil {
		t.Fatal(err)
	}
	prompt := runStartedTurn(t, folder)
	for _, want := range []string{"run.inputs", "notes.title"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("the run-started prompt does not name %s:\n%s", want, prompt)
		}
	}

	// The fake harness journals only; the tool would also have written
	// title.txt.
	if _, err := folder.WriteTitle(title); err != nil {
		t.Fatal(err)
	}
	r.play(acptest.Play{When: "## Run started", Calls: []acptest.PlayCall{r.note("", "The run continued.")}})
	again := &titleFront{childFront: childFront{outputs: map[string]map[string]any{}, inputs: map[string]map[string]any{}}}
	if code, err := Run(context.Background(), Config{File: f, Static: map[string]any{}, Dir: r.dir, Mode: Continue, Front: again, Output: io.Discard}); err != nil || code != 0 {
		t.Fatalf("the continued run: exit %d, %v", code, err)
	}
	if got := again.titles(); !slices.Equal(got, []string{title}) {
		t.Errorf("the continued run's titles %q", got)
	}
	if st, err := rundir.Read(r.dir); err != nil || st.Operator == nil || st.Operator.Title != title {
		t.Errorf("the continued run's state %+v %v", st.Operator, err)
	}
}

// watcher keeps what the operator's watcher heard: each work, each line
// of each turn by its id, and each turn that ended.
type watcher struct {
	mu    sync.Mutex
	works []operator.Work
	lines map[string]map[int]string
	turns []operator.TurnRecord
}

func (w *watcher) OperatorWork(work operator.Work) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.works = append(w.works, work)
}

func (w *watcher) OperatorLine(id string, n int, kind, text string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.lines == nil {
		w.lines = map[string]map[int]string{}
	}
	if w.lines[id] == nil {
		w.lines[id] = map[int]string{}
	}
	w.lines[id][n] = kind + ": " + text
}

func (w *watcher) OperatorTurn(r operator.TurnRecord) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.turns = append(w.turns, r)
}

// current is the oldest turn the operator takes now, as the watcher last
// heard.
func (w *watcher) current() *operator.TurnRecord {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.works) == 0 || len(w.works[len(w.works)-1].Running) == 0 {
		return nil
	}
	return &w.works[len(w.works)-1].Running[0]
}

func (w *watcher) turn(kind operator.TurnKind, ask string) *operator.TurnRecord {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, r := range slices.Backward(w.turns) {
		if r.Kind == kind && r.Ask == ask {
			return &r
		}
	}
	return nil
}

// watchingFront is a front end that follows the operator at work, as the
// live page does.
type watchingFront struct {
	*operatorFront
	*watcher
}

// Ask closes the run when its operator asks whether to finish the turns
// still queued as the run ended, as a person would: the run can end
// before a worker took its first note.
func (f watchingFront) Ask(ctx context.Context, q engine.Question) (engine.Answer, error) {
	if q.About == engine.AboutOperatorQueue {
		return engine.Answer{Action: engine.OperatorClose}, nil
	}
	return f.operatorFront.Ask(ctx, q)
}

// TestTheWatcherFollowsEachTurn asks the operator of a run that ended a
// question and finds the watcher heard the turn start, its lines live with
// the run's secret hidden, and its end, as turn.json records it beside the
// transcript. A second question it stops while it runs, and the stop ends
// its turn. The run makes its own operator, so the watcher is the front
// end the run hands it.
func TestTheWatcherFollowsEachTurn(t *testing.T) {
	t.Setenv("OPRUN_TOKEN", "s3cret-value")
	r := newOpRun(t)
	r.play(
		acptest.Play{When: "Hold on", Hang: true},
		acptest.Play{When: "## Question", Reply: "It sent s3cret-value as its token.", Calls: []acptest.PlayCall{r.journal("respond", operator.Entry{Kind: operator.EntryResponse,
			Response: &operator.Response{WhatHappened: "post passed."}})}},
	)
	f := r.file(`
[operator]
agent = { name = "ops" }

[[step.post]]
kind = "api"
description = "Posts."
method = "POST"
url = "https://example.com/notes"
headers = { Authorization = "Bearer {{ env.OPRUN_TOKEN }}" }
`)
	w := &watcher{}
	front := newOperatorFront()
	ok := runnerFunc(func(context.Context, *engine.Task) engine.Result { return engine.Result{} })
	if _, err := Run(context.Background(), Config{File: f, Static: map[string]any{}, Dir: r.dir, Mode: Fresh, Front: watchingFront{front, w}, Output: io.Discard,
		runners: map[string]engine.Runner{spec.KindAPI: ok}}); err != nil {
		t.Fatal(err)
	}
	op := front.handle.(*oprun.Operator)
	if w.turn(operator.TurnNote, "") == nil {
		t.Fatal("the front end heard none of the operator's turns while the run went")
	}
	if _, _, err := op.Ask(context.Background(), "What was sent?"); err != nil {
		t.Fatal(err)
	}
	asked := w.turn(operator.TurnAnswer, "What was sent?")
	if asked == nil || asked.N == 0 || asked.Outcome != operator.OutcomeDone || !strings.Contains(asked.Result, "post passed.") || asked.Started == nil || asked.Ended == nil {
		t.Fatalf("the answer's turn %+v", asked)
	}
	w.mu.Lock()
	var lines []string
	for id, byN := range w.lines {
		for _, l := range byN {
			lines = append(lines, id+" "+l)
		}
	}
	w.mu.Unlock()
	all := strings.Join(lines, "\n")
	if strings.Contains(all, "s3cret-value") || !strings.Contains(all, "message: It sent [env.OPRUN_TOKEN] as its token.") || !strings.Contains(all, "tool: call: mcp__"+operator.ToolsServerName+"__respond") {
		t.Errorf("the watcher heard the lines\n%s", all)
	}
	folder, err := operator.Open(r.dir)
	if err != nil {
		t.Fatal(err)
	}
	turns, err := folder.Turns()
	if err != nil || len(turns) == 0 || turns[len(turns)-1].N != asked.N || turns[len(turns)-1].Outcome != operator.OutcomeDone || turns[len(turns)-1].Ask != "What was sent?" {
		t.Fatalf("turns %+v %v", turns, err)
	}
	if text, err := folder.Transcript(asked.N); err != nil || !strings.Contains(text, "### message\n\nIt sent [env.OPRUN_TOKEN] as its token.") {
		t.Errorf("transcript %q %v", text, err)
	}

	stopped := make(chan error, 1)
	go func() {
		_, _, err := op.Ask(context.Background(), "Hold on, why?")
		stopped <- err
	}()
	waitfor.WaitFor(t, "the held question's turn", func() bool { c := w.current(); return c != nil && c.Ask == "Hold on, why?" && c.Started != nil })
	if err := op.Stop(w.current().ID); err != nil {
		t.Fatal(err)
	}
	if err := <-stopped; err == nil || !strings.Contains(err.Error(), "stopped by you") {
		t.Errorf("the stopped question answered %v", err)
	}
	if held := w.turn(operator.TurnAnswer, "Hold on, why?"); held == nil || held.Outcome != operator.OutcomeStopped || w.current() != nil {
		t.Errorf("the stopped turn %+v, then %+v", held, w.current())
	}
}

// TestATurnStartingIsCurrentAndStops holds the operator's slot, asks the
// operator of a run that ended a question, and finds the watcher hears the
// turn as current with no start while it waits for the slot, and a Stop by
// its id stops it there.
func TestATurnStartingIsCurrentAndStops(t *testing.T) {
	r := newOpRun(t)
	r.play()
	f := r.file(`
[operator]
agent = { name = "ops" }

[[step.post]]
kind = "shell"
description = "Posts."
run = ["true"]
`)
	w := &watcher{}
	front := newOperatorFront()
	slots := engine.NewSlots(map[string]int{oprun.LimitKey: 1})
	ok := runnerFunc(func(context.Context, *engine.Task) engine.Result { return engine.Result{} })
	if _, err := Run(context.Background(), Config{File: f, Static: map[string]any{}, Dir: r.dir, Mode: Fresh, Front: watchingFront{front, w}, Output: io.Discard,
		Slots: slots, runners: map[string]engine.Runner{spec.KindShell: ok}}); err != nil {
		t.Fatal(err)
	}
	op := front.handle.(*oprun.Operator)
	release, err := slots.Acquire(context.Background(), oprun.LimitKey)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	stopped := make(chan error, 1)
	go func() {
		_, _, err := op.Ask(context.Background(), "Wait for it")
		stopped <- err
	}()
	waitfor.WaitFor(t, "the question's turn starting", func() bool { c := w.current(); return c != nil && c.Ask == "Wait for it" })
	if c := w.current(); c.Started != nil || c.N != 0 {
		t.Fatalf("the starting turn %+v", c)
	}
	if err := op.Stop(w.current().ID); err != nil {
		t.Fatalf("stopping the starting turn: %v", err)
	}
	if err := <-stopped; err == nil || !strings.Contains(err.Error(), "stopped by you") {
		t.Errorf("the stopped question answered %v", err)
	}
	if held := w.turn(operator.TurnAnswer, "Wait for it"); held == nil || held.Outcome != operator.OutcomeStopped || w.current() != nil {
		t.Errorf("the stopped turn %+v, then %+v", held, w.current())
	}
}

// TestStatusPostCarriesTheOperatorsOwnEstimateToTheFront calls the real
// status.post, with eta_from, eta_to and eta_basis, in the status turn of a
// running step, and finds the update the front hears, and the run's state,
// holding that range as the operator's own.
func TestStatusPostCarriesTheOperatorsOwnEstimateToTheFront(t *testing.T) {
	r := newOpRun(t)
	gate := filepath.Join(r.work, "status-gate")
	r.play(acptest.Play{When: "## Status update", Wait: gate})
	f := r.file(`
[operator]
agent = { name = "ops" }

[[step.a]]
kind = "shell"
description = "Runs a."
run = ["true"]
`)
	front := newOperatorFront()
	release := make(chan struct{})
	runner := runnerFunc(func(ctx context.Context, task *engine.Task) engine.Result {
		select {
		case <-release:
		case <-ctx.Done():
		}
		return engine.Result{}
	})
	done := make(chan error, 1)
	go func() {
		_, err := Run(context.Background(), Config{File: f, Static: map[string]any{}, Dir: r.dir, Mode: Fresh, Front: front, Output: io.Discard,
			runners: map[string]engine.Runner{spec.KindShell: runner}, operator: seatOperator(oprun.Config{StatusEvery: 20 * time.Millisecond}, make(chan *oprun.Operator, 1))})
		done <- err
	}()
	var session string
	waitfor.WaitFor(t, "a status turn to be current", func() bool {
		folder, err := operator.Open(r.dir)
		if err != nil {
			return false
		}
		marks, _ := filepath.Glob(filepath.Join(r.dir, operator.Dir, "turns", "current-*.json"))
		for _, m := range marks {
			s := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(m), "current-"), ".json")
			if turn, err := folder.Current(s); err == nil && turn.Kind == operator.TurnStatus {
				session = s
				return true
			}
		}
		return false
	})
	// The runner's stdout, events.jsonl, is the command line's to keep, and
	// status.post reads run.eta from it: an empty one stands in.
	if err := os.WriteFile(filepath.Join(r.dir, rundir.EventsFile), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv(operator.SessionEnv, session)
	ctx := context.Background()
	tools, err := optools.New(ctx, r.dir)
	if err != nil {
		t.Fatal(err)
	}
	server := mcp.NewServer(&mcp.Implementation{Name: "optools-test", Version: "1"}, nil)
	tools.Register(server)
	st, ct := mcp.NewInMemoryTransports()
	ss, err := server.Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	client, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	posted := time.Now()
	res, err := client.CallTool(ctx, &mcp.CallToolParams{Name: optools.Name("status.post"), Arguments: map[string]any{
		"headline": "Coding.", "confidence": "medium", "eta_from": "20m", "eta_to": "40m", "eta_basis": "a took 10m; 2 steps left"}})
	client.Close()
	ss.Wait()
	if err != nil {
		t.Fatalf("status.post: %v", err)
	}
	if res.IsError {
		for _, c := range res.Content {
			if tc, ok := c.(*mcp.TextContent); ok {
				t.Fatalf("status.post: %s", tc.Text)
			}
		}
		t.Fatal("status.post failed")
	}
	if err := os.WriteFile(gate, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	waitfor.WaitFor(t, "the status update", func() bool { return len(front.statuses()) > 0 })
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	near := func(at time.Time, d time.Duration) bool { return at.Sub(posted.Add(d)).Abs() < time.Minute }
	ev := front.statuses()[0]
	if ev.Status == nil || ev.Status.ETA == nil {
		t.Fatalf("status event %+v", ev)
	}
	if eta := ev.Status.ETA; eta.Source != stdevents.ETAOperator || eta.Basis != "a took 10m; 2 steps left" || !near(eta.From, 20*time.Minute) || !near(eta.To, 40*time.Minute) {
		t.Errorf("the front heard the estimate %+v", eta)
	}
	state, err := rundir.Read(r.dir)
	if err != nil || state.Operator == nil || state.Operator.Status == nil || state.Operator.Status.ETA == nil || state.Operator.Status.ETA.Source != stdevents.ETAOperator {
		t.Errorf("state %+v %v", state.Operator, err)
	}
}
