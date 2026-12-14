package oprun

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/acptest"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

func TestFakeAgent(t *testing.T) { acptest.Serve() }

// fakeRun is a run folder whose operator the fake harness plays: each
// turn's tool calls write the journal as the operator's tools would, to
// the turn its session's marker names.
type fakeRun struct {
	t                         *testing.T
	dir, work                 string
	plays, log, prompts, gate string
	// steps is more of the file's text, after its step a.
	steps string
	// agent, when set, is the operator's command in place of the fake's
	// for start.
	agent []string
	// reports, when set, lets the operator take its report turns, which
	// the tests of its other turns leave out.
	reports bool

	mu     sync.Mutex
	events []engine.OperatorEvent
}

func newFakeRun(t *testing.T) *fakeRun {
	work := t.TempDir()
	dir := filepath.Join(t.TempDir(), "run")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return &fakeRun{t: t, dir: dir, work: work, plays: filepath.Join(work, "plays.json"),
		log: filepath.Join(work, "agent.log"), prompts: filepath.Join(work, "prompts.txt"), gate: filepath.Join(work, "gate")}
}

func (r *fakeRun) play(plays ...acptest.Play) {
	acptest.WritePlays(r.t, r.plays, acptest.Plays{TurnFile: filepath.Join(r.dir, operator.Dir, "turns", "current-{mcp:"+operator.SessionEnv+"}.json"), Plays: plays})
}

func (r *fakeRun) journal(tool string, e operator.Entry) acptest.PlayCall {
	b, err := json.Marshal(e)
	if err != nil {
		r.t.Fatal(err)
	}
	return acptest.PlayCall{Tool: "mcp__" + operator.ToolsServerName + "__" + tool, Append: filepath.Join(r.dir, operator.Dir, "turns", "{turn}", "journal.jsonl"), Line: string(b)}
}

func (r *fakeRun) note(step, text string) acptest.PlayCall {
	return r.journal("notes_write", operator.Entry{Kind: operator.EntryNote, Note: &operator.Note{Step: step, Text: text}})
}

func (r *fakeRun) respond(text string) acptest.PlayCall {
	return r.journal("respond", operator.Entry{Kind: operator.EntryResponse, Response: &operator.Response{WhatHappened: text, LikelyCause: "A cause.", HowSure: "high"}})
}

// start makes the run's operator, its agent the fake playing the plays.
func (r *fakeRun) start(cfg Config) *Operator {
	r.t.Helper()
	if r.agent != nil {
		return r.startArgv(cfg, r.agent)
	}
	return r.startFake(cfg, "-play", r.plays, "-log", r.log, "-prompts", r.prompts)
}

// startFake makes the run's operator, its agent the fake run with args.
func (r *fakeRun) startFake(cfg Config, args ...string) *Operator {
	r.t.Helper()
	return r.startArgv(cfg, acptest.Command(r.t, "TestFakeAgent", args...))
}

// startArgv makes the run's operator, its agent the command argv.
func (r *fakeRun) startArgv(cfg Config, argv []string) *Operator {
	r.t.Helper()
	quoted := make([]string, len(argv))
	for i, a := range argv {
		quoted[i] = strconv.Quote(a)
	}
	path := filepath.Join(r.work, "w.toml")
	text := "[metadata]\nspec_version = \"1.0.0\"\nname = \"w\"\n\n[operator]\nagent = { name = \"ops\" }\n\n[agents.ops]\nlifetime = \"run\"\n\n[[agents.ops.llm]]\ncommand = [" + strings.Join(quoted, ", ") + "]\n\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"true\"]\n" + r.steps
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		r.t.Fatal(err)
	}
	f, err := spec.Load(path)
	if err != nil {
		r.t.Fatal(err)
	}
	cfg.Dir, cfg.File, cfg.Self = r.dir, f, []string{"/bin/true"}
	cfg.NoReports = cfg.NoReports || !r.reports
	cfg.Emit = func(ev engine.OperatorEvent) {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.events = append(r.events, ev)
	}
	o, err := New(cfg)
	if err != nil {
		r.t.Fatal(err)
	}
	return o
}

func (r *fakeRun) open() {
	if err := os.WriteFile(r.gate, nil, 0o644); err != nil {
		r.t.Fatal(err)
	}
}

func (r *fakeRun) kinds(kind string) []engine.OperatorEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []engine.OperatorEvent
	for _, ev := range r.events {
		if ev.Kind == kind {
			out = append(out, ev)
		}
	}
	return out
}

func (r *fakeRun) turns() []operator.TurnRecord {
	r.t.Helper()
	f, err := operator.Open(r.dir)
	if err != nil {
		r.t.Fatal(err)
	}
	turns, err := f.Turns()
	if err != nil {
		r.t.Fatal(err)
	}
	return turns
}

func (r *fakeRun) journalOf(n int) []operator.Entry {
	r.t.Helper()
	f, err := operator.Open(r.dir)
	if err != nil {
		r.t.Fatal(err)
	}
	j, err := f.Journal(n)
	if err != nil {
		r.t.Fatal(err)
	}
	entries, _, err := j.Since(0)
	if err != nil {
		r.t.Fatal(err)
	}
	return entries
}

// TestTwentyStepsTakeTwoNoteTurnsAndEachSessionOneBrief ends twenty steps
// at once while the run's start holds the notes lane, and three that
// passed cleanly. The notes lane takes the twenty in two turns of ten, the
// clean ones get their notes with no turn, the first to pass wants the one
// status turn, and the brief is in the first prompt of each session and in
// no other.
func TestTwentyStepsTakeTwoNoteTurnsAndEachSessionOneBrief(t *testing.T) {
	r := newFakeRun(t)
	var first, second []acptest.PlayCall
	for i := 1; i <= 20; i++ {
		call := r.note("s"+strconv.Itoa(i), fmt.Sprintf("s%d passed on its second loop.", i))
		if i <= batchSteps {
			first = append(first, call)
		} else {
			second = append(second, call)
		}
	}
	r.play(
		acptest.Play{When: "## Run started", Wait: r.gate, Calls: []acptest.PlayCall{r.note("", "The run started.")}},
		acptest.Play{When: "## Steps ended: s1,", Calls: first},
		acptest.Play{When: "## Steps ended: s11,", Calls: second},
		acptest.Play{When: "## Run ended", Calls: []acptest.PlayCall{r.note("", "The run passed.")}},
	)
	o := r.start(Config{})
	now := time.Now()
	for i := 1; i <= 20; i++ {
		o.Changed(engine.Event{Step: "s" + strconv.Itoa(i), Status: engine.Running, Loops: 2, Started: &now}, nil)
		o.Changed(engine.Event{Step: "s" + strconv.Itoa(i), Status: engine.Passed, Loops: 2, Started: &now, Finished: &now}, nil)
	}
	for i := 1; i <= 3; i++ {
		o.Changed(engine.Event{Step: "c" + strconv.Itoa(i), Status: engine.Passed, Loops: 1, Started: &now, Finished: &now}, nil)
	}
	r.open()
	// The status turn the first step to pass wants comes on its own, and
	// may not have come yet as the batches end, so wait for it too.
	waitfor.WaitFor(t, "both batches and the status turn to end", func() bool {
		n, status := 0, false
		for _, turn := range r.turns() {
			if len(turn.Steps) > 0 && turn.Ended != nil {
				n++
			}
			if turn.Kind == operator.TurnStatus && turn.Ended != nil {
				status = true
			}
		}
		return n == 2 && status
	})
	o.End(context.Background(), 0)

	var batches [][]string
	notes, status := 0, 0
	for _, turn := range r.turns() {
		if turn.Kind == operator.TurnStatus {
			status++
			continue
		}
		if turn.Kind != operator.TurnNote {
			t.Errorf("a turn of kind %s", turn.Kind)
			continue
		}
		notes++
		if turn.Outcome != operator.OutcomeDone {
			t.Errorf("turn %d ended %s: %s", turn.N, turn.Outcome, turn.Error)
		}
		if len(turn.Steps) > 0 {
			batches = append(batches, turn.Steps)
		}
	}
	if status != 1 {
		t.Errorf("%d status turns, want the one the first step to pass wants", status)
	}
	if notes != 4 || len(batches) != 2 || len(batches[0]) != batchSteps || len(batches[1]) != batchSteps {
		t.Errorf("%d note turns, the steps of each batch %q", notes, batches)
	}
	var plain []string
	for _, ev := range r.kinds(engine.OperatorNote) {
		if strings.HasPrefix(ev.Step, "c") {
			plain = append(plain, ev.Step)
		}
	}
	if want := []string{"c1", "c2", "c3"}; !slices.Equal(plain, want) || len(r.kinds(engine.OperatorNote)) != 25 {
		t.Errorf("plain notes on %q, of %d notes", plain, len(r.kinds(engine.OperatorNote)))
	}
	f, _ := operator.Open(r.dir)
	if written, err := f.Notes(); err != nil || len(written) != 3 {
		// The fake journals the turns' notes, which the tool writes to
		// notes.md, so only the plain ones are there.
		t.Errorf("notes.md holds %d notes, %v", len(written), err)
	}
	prompts, err := os.ReadFile(r.prompts)
	if err != nil {
		t.Fatal(err)
	}
	sent := strings.Split(strings.TrimSuffix(string(prompts), acptest.PromptSeparator), acptest.PromptSeparator)
	briefs := 0
	for _, p := range sent {
		if strings.Contains(p, "# You are the operator") {
			briefs++
			if !strings.Contains(p, headDigest) {
				t.Errorf("a first prompt with no digest:\n%s", p)
			}
		}
	}
	sessions := 0
	for _, c := range acptest.Calls(t, r.log) {
		if c == "session/new" {
			sessions++
		}
	}
	if len(sent) != 5 || briefs != sessions || sessions >= len(sent) {
		t.Errorf("%d prompts, %d of them with the brief, in %d sessions", len(sent), briefs, sessions)
	}
}

// TestTwoTurnsAtOnceJournalToTheirOwnFolders holds the run's start, a note
// turn, while a failure is investigated and a person asks a question, and
// finds each answered while the note waits and each turn's journal holds
// only what its own session journalled.
func TestTwoTurnsAtOnceJournalToTheirOwnFolders(t *testing.T) {
	r := newFakeRun(t)
	r.play(
		acptest.Play{When: "## Run started", Wait: r.gate, Calls: []acptest.PlayCall{r.note("", "The run started.")}},
		acptest.Play{When: "## Failure: ci", Calls: []acptest.PlayCall{r.respond("ci could not find its fixture.")}},
		acptest.Play{When: "## Question", Calls: []acptest.PlayCall{r.respond("ci failed.")}},
	)
	o := r.start(Config{})
	ctx := context.Background()
	o.Changed(engine.Event{Step: "ci", Status: engine.Failed, Loops: 1}, nil)
	resp, err := o.Investigate(ctx, engine.Question{Step: "ci", Ask: "ci failed", Choices: engine.FailureChoices, Failure: &engine.Failure{Error: "exit 1"}})
	if err != nil || resp == nil || resp.WhatHappened != "ci could not find its fixture." {
		t.Fatalf("the investigation answered %+v, %v", resp, err)
	}
	answer, _, err := o.Ask(ctx, "What failed?")
	if err != nil || !strings.Contains(answer, "ci failed.") {
		t.Fatalf("the answer %q, %v", answer, err)
	}
	r.open()
	o.End(ctx, 1)
	want := map[operator.TurnKind]string{operator.TurnNote: "", operator.TurnInvestigation: "ci could not find its fixture.", operator.TurnAnswer: "ci failed."}
	seen := map[operator.TurnKind]bool{}
	for _, turn := range r.turns() {
		entries := r.journalOf(turn.N)
		if turn.Kind == operator.TurnNote && turn.Step == "" && len(entries) == 1 && entries[0].Kind == operator.EntryNote && entries[0].Note.Text == "The run started." {
			seen[turn.Kind] = true
			continue
		}
		if text, ok := want[turn.Kind]; ok && text != "" {
			if len(entries) != 1 || entries[0].Kind != operator.EntryResponse || entries[0].Response.WhatHappened != text {
				t.Errorf("turn %d, %s, journalled %+v", turn.N, turn.Kind, entries)
			}
			seen[turn.Kind] = true
		}
	}
	if len(seen) != 3 {
		t.Errorf("the turns seen: %v", seen)
	}
}

// TestATurnThatFailsIsTakenAgainInANewSession fails a person's question on
// a harness error once, and finds a new session takes it, the replaced
// session recorded, and the operator answering after it.
func TestATurnThatFailsIsTakenAgainInANewSession(t *testing.T) {
	r := newFakeRun(t)
	r.play(acptest.Play{When: "## Question", FailOnce: filepath.Join(r.work, "failed"), Calls: []acptest.PlayCall{r.respond("It answers.")}})
	o := r.start(Config{})
	ctx := context.Background()
	answer, _, err := o.Ask(ctx, "Does it answer?")
	if err != nil || !strings.Contains(answer, "It answers.") {
		t.Fatalf("the answer %q, %v", answer, err)
	}
	if answer, _, err := o.Ask(ctx, "And again?"); err != nil || !strings.Contains(answer, "It answers.") {
		t.Errorf("the next answer %q, %v", answer, err)
	}
	o.End(ctx, 0)
	replaced := r.kinds(engine.OperatorReplaced)
	if len(replaced) != 1 || !strings.Contains(replaced[0].Text, "its turn failed") {
		t.Errorf("replaced %+v", replaced)
	}
	if failed := r.kinds(engine.OperatorFailed); len(failed) != 0 {
		t.Errorf("the operator failed: %+v", failed)
	}
	var outcomes []string
	for _, turn := range r.turns() {
		if turn.Kind == operator.TurnAnswer {
			outcomes = append(outcomes, turn.Ask+" "+turn.Outcome)
		}
	}
	if want := []string{"Does it answer? failed", "Does it answer? done", "And again? done"}; !slices.Equal(outcomes, want) {
		t.Errorf("the answers' turns %q, want %q", outcomes, want)
	}
}

// TestASessionPastHalfItsWindowIsReplaced has the run's start report a
// context past half its window, and finds the next note turn in a new
// session, the replacement recorded, and an investigation, in a session of
// its own, not cut by a token cap below that context.
func TestASessionPastHalfItsWindowIsReplaced(t *testing.T) {
	r := newFakeRun(t)
	r.play(
		acptest.Play{When: "## Run started", Context: 6000, Window: 10000, Calls: []acptest.PlayCall{r.note("", "The run started.")}},
		acptest.Play{When: "## Failure: ci", Context: 900, Calls: []acptest.PlayCall{r.respond("ci failed.")}},
		acptest.Play{When: "## Run ended", Calls: []acptest.PlayCall{r.note("", "The run ended.")}},
	)
	o := r.start(Config{TokenCap: 1000})
	ctx := context.Background()
	resp, err := o.Investigate(ctx, engine.Question{Step: "ci", Ask: "ci failed", Choices: engine.FailureChoices, Failure: &engine.Failure{Error: "exit 1"}})
	if err != nil || resp == nil || resp.Verdict != engine.VerdictAnswer {
		t.Errorf("the investigation answered %+v, %v", resp, err)
	}
	o.End(ctx, 0)
	replaced := r.kinds(engine.OperatorReplaced)
	if len(replaced) != 1 || !strings.Contains(replaced[0].Text, "6000 tokens") {
		t.Errorf("replaced %+v", replaced)
	}
	f, _ := operator.Open(r.dir)
	for _, turn := range r.turns() {
		b, err := os.ReadFile(filepath.Join(f.TurnDir(turn.N), "prompt.md"))
		if err != nil || !strings.Contains(string(b), "# You are the operator") {
			t.Errorf("turn %d, %s, is no session's first: %v", turn.N, turn.Kind, err)
		}
	}
}

func TestASessionIsSpentByItsTurnsOrItsContext(t *testing.T) {
	for _, tc := range []struct {
		turns, used, size int
		want              string
	}{
		{turns: 7, used: 100, size: 1000},
		{turns: sessionTurns, want: "it took 8 turns"},
		{turns: 1, used: 600, size: 1000, want: "its context of 600 tokens"},
		{turns: 1, used: 600},
	} {
		s := &session{turns: tc.turns, used: tc.used, size: tc.size}
		if got := s.spent(); tc.want == "" && got != "" || !strings.HasPrefix(got, tc.want) {
			t.Errorf("%+v: spent %q, want %q", tc, got, tc.want)
		}
	}
}

// TestTheRunsEndDropsTheNotesItHasNoTimeFor ends a run while fifteen
// steps wait for their notes behind its start, and finds one turn takes
// ten of them beside the final note, whose prompt names the five dropped.
func TestTheRunsEndDropsTheNotesItHasNoTimeFor(t *testing.T) {
	r := newFakeRun(t)
	r.play(acptest.Play{When: "## Run started", Wait: r.gate})
	o := r.start(Config{})
	now := time.Now()
	for i := 1; i <= 15; i++ {
		o.Changed(engine.Event{Step: "s" + strconv.Itoa(i), Status: engine.Failed, Loops: 1, Error: "exit 1", Started: &now, Finished: &now}, nil)
	}
	ended := make(chan struct{})
	go func() {
		o.End(context.Background(), 1)
		close(ended)
	}()
	waitfor.WaitFor(t, "the final note queued", func() bool {
		o.mu.Lock()
		defer o.mu.Unlock()
		q := o.lanes[laneNotes].queue
		return len(q) > 0 && q[0].kind == operator.TurnNote && q[0].ended == nil
	})
	r.open()
	<-ended
	f, _ := operator.Open(r.dir)
	var final string
	var batches [][]string
	for _, turn := range r.turns() {
		if len(turn.Steps) > 0 {
			batches = append(batches, turn.Steps)
		}
		if b, _ := os.ReadFile(filepath.Join(f.TurnDir(turn.N), "prompt.md")); strings.Contains(string(b), headRunEnded) {
			final = string(b)
		}
	}
	if len(batches) != 1 || len(batches[0]) != batchSteps || batches[0][0] != "s1" {
		t.Errorf("the batches %q", batches)
	}
	if !strings.Contains(final, "will not be written: s11, s12, s13, s14, s15.") {
		t.Errorf("the final note's prompt:\n%s", final)
	}
}

// asker is a person asked the question of the turns queued at a run's end,
// who answers with answer, or waits for the question to time out when
// answer is nil.
type asker struct {
	mu     sync.Mutex
	asked  []engine.Question
	answer func(engine.Question) (engine.Answer, error)
}

func (a *asker) Ask(ctx context.Context, q engine.Question) (engine.Answer, error) {
	a.mu.Lock()
	a.asked = append(a.asked, q)
	a.mu.Unlock()
	if a.answer == nil {
		<-ctx.Done()
		return engine.Answer{}, ctx.Err()
	}
	return a.answer(q)
}

func (a *asker) questions() []engine.Question {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.asked)
}

// endWithFifteenNotes starts a run whose start note waits for the gate,
// ends fifteen steps that each wait for a note turn behind it, and ends
// the run with exit code 1, asking a.
func endWithFifteenNotes(t *testing.T, a *asker, wait time.Duration) (*fakeRun, *Operator) {
	r := newFakeRun(t)
	r.play(acptest.Play{When: "## Run started", Wait: r.gate})
	o := r.start(Config{Ask: a, EndWait: wait})
	waitfor.WaitFor(t, "the run's start to run", func() bool { return len(r.turns()) == 1 })
	now := time.Now()
	for i := 1; i <= 15; i++ {
		o.Changed(engine.Event{Step: "s" + strconv.Itoa(i), Status: engine.Failed, Loops: 1, Error: "exit 1", Started: &now, Finished: &now}, nil)
	}
	return r, o
}

// finalAndBatches are the prompt of the run's final note, the steps of each
// note turn that wrote several, and the kind of the last turn to start.
func (r *fakeRun) finalAndBatches() (final string, batches [][]string, last string) {
	r.t.Helper()
	f, _ := operator.Open(r.dir)
	var started time.Time
	for _, turn := range r.turns() {
		if len(turn.Steps) > 0 {
			batches = append(batches, turn.Steps)
		}
		b, _ := os.ReadFile(filepath.Join(f.TurnDir(turn.N), "prompt.md"))
		if strings.Contains(string(b), headRunEnded) {
			final = string(b)
		}
		if turn.Started != nil && !turn.Started.Before(started) {
			started = *turn.Started
			last = "steps"
			if strings.Contains(string(b), headRunEnded) {
				last = "final"
			}
		}
	}
	return final, batches, last
}

// TestARunThatEndsWithTurnsQueuedAsksAndFinishesThem ends a run while
// fifteen notes wait, and finds a person asked once, with the count and the
// choices, while no queued turn starts and the running one ends; finish
// then writes every note and the final note last, naming no dropped step.
func TestARunThatEndsWithTurnsQueuedAsksAndFinishesThem(t *testing.T) {
	var r *fakeRun
	var o *Operator
	a := &asker{}
	a.answer = func(q engine.Question) (engine.Answer, error) {
		r.open()
		// The turn's record ends before the operator clears it from its
		// running turns, so both are waited for.
		waitfor.WaitFor(t, "the running turn to end", func() bool {
			turns := r.turns()
			o.mu.Lock()
			running := len(o.running)
			o.mu.Unlock()
			return len(turns) >= 1 && turns[0].Ended != nil && running == 0
		})
		o.mu.Lock()
		queued := len(o.queued())
		o.mu.Unlock()
		if turns := len(r.turns()); queued != 15 || turns != 1 {
			t.Errorf("while the question is open, %d turns queued and %d started", queued, turns)
		}
		return engine.Answer{Action: engine.OperatorFinish}, nil
	}
	r, o = endWithFifteenNotes(t, a, time.Minute)
	o.End(context.Background(), 1)
	asked := a.questions()
	if len(asked) != 1 || asked[0].About != engine.AboutOperatorQueue || !slices.Equal(asked[0].Choices, []string{engine.OperatorFinish, engine.OperatorClose}) ||
		!strings.Contains(asked[0].Ask, "15 turns queued: 15 notes") {
		t.Fatalf("asked %+v", asked)
	}
	final, batches, last := r.finalAndBatches()
	// The two notes workers take the batches at once, in either order.
	sizes := []int{}
	for _, b := range batches {
		sizes = append(sizes, len(b))
	}
	slices.Sort(sizes)
	if !slices.Equal(sizes, []int{5, batchSteps}) {
		t.Errorf("the batches %q", batches)
	}
	if final == "" || strings.Contains(final, "will not be written") || last != "final" {
		t.Errorf("the final note, last %v:\n%s", last == "final", final)
	}
	if q, ans := r.kinds(engine.OperatorQueued), r.kinds(engine.OperatorQueueAnswer); len(q) != 1 || q[0].Text != asked[0].Ask || len(ans) != 1 || ans[0].Text != "finish: a person answered" {
		t.Errorf("recorded the question %+v and the answer %+v", q, ans)
	}
}

// TestCloseDropsTheQueuedNotesAsARunDidBefore answers close, and finds one
// turn of notes beside the final note, whose prompt names the five dropped.
func TestCloseDropsTheQueuedNotesAsARunDidBefore(t *testing.T) {
	var r *fakeRun
	a := &asker{answer: func(engine.Question) (engine.Answer, error) {
		r.open()
		return engine.Answer{Action: engine.OperatorClose}, nil
	}}
	r, o := endWithFifteenNotes(t, a, time.Minute)
	o.End(context.Background(), 1)
	final, batches, _ := r.finalAndBatches()
	if len(batches) != 1 || len(batches[0]) != batchSteps || batches[0][0] != "s1" {
		t.Errorf("the batches %q", batches)
	}
	if !strings.Contains(final, "will not be written: s11, s12, s13, s14, s15.") {
		t.Errorf("the final note's prompt:\n%s", final)
	}
	if ans := r.kinds(engine.OperatorQueueAnswer); len(ans) != 1 || ans[0].Text != "close: a person answered" {
		t.Errorf("recorded the answer %+v", ans)
	}
}

// TestNoAnswerInTimeCloses leaves the question unanswered, and finds the
// operator closes once it times out.
func TestNoAnswerInTimeCloses(t *testing.T) {
	a := &asker{}
	r, o := endWithFifteenNotes(t, a, 50*time.Millisecond)
	r.open()
	o.End(context.Background(), 1)
	if len(a.questions()) != 1 {
		t.Errorf("asked %d times", len(a.questions()))
	}
	if ans := r.kinds(engine.OperatorQueueAnswer); len(ans) != 1 || ans[0].Text != "close: no answer in 50ms" {
		t.Errorf("recorded the answer %+v", ans)
	}
	if final, batches, _ := r.finalAndBatches(); len(batches) != 1 || !strings.Contains(final, "will not be written: s11") {
		t.Errorf("the batches %q, the final note:\n%s", batches, final)
	}
}

// TestAnEmptyQueueAsksNothing ends a run once its start note was written,
// and finds no one asked and the final note written.
func TestAnEmptyQueueAsksNothing(t *testing.T) {
	r := newFakeRun(t)
	r.play(acptest.Play{When: "## Run ended", Calls: []acptest.PlayCall{r.note("", "The run passed.")}})
	a := &asker{answer: func(engine.Question) (engine.Answer, error) { return engine.Answer{Action: engine.OperatorClose}, nil }}
	o := r.start(Config{Ask: a})
	waitfor.WaitFor(t, "the run's start written", func() bool {
		turns := r.turns()
		return len(turns) == 1 && turns[0].Ended != nil
	})
	o.End(context.Background(), 0)
	if n := len(a.questions()); n != 0 || len(r.kinds(engine.OperatorQueued)) != 0 {
		t.Errorf("asked %d times", n)
	}
	if final, _, _ := r.finalAndBatches(); final == "" {
		t.Error("no final note")
	}
}

// TestAKilledRunAsksNothing ends a run whose context is cancelled while
// notes wait, and finds no one asked and no final note.
func TestAKilledRunAsksNothing(t *testing.T) {
	a := &asker{answer: func(engine.Question) (engine.Answer, error) { return engine.Answer{Action: engine.OperatorFinish}, nil }}
	r, o := endWithFifteenNotes(t, a, time.Minute)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r.open()
	o.End(ctx, 1)
	if n := len(a.questions()); n != 0 || len(r.kinds(engine.OperatorQueued)) != 0 {
		t.Errorf("asked %d times", n)
	}
	if final, _, _ := r.finalAndBatches(); final != "" {
		t.Errorf("a final note:\n%s", final)
	}
}

// TestHarnessLogHidesTheRunsSecrets runs an operator whose file
// references a secret whose value is "started", which its harness writes
// to stderr as "fake agent: started", and finds it hidden in harness.log
// once the operator ended.
func TestHarnessLogHidesTheRunsSecrets(t *testing.T) {
	t.Setenv("LOOPRAIL_TEST_HARNESS_SECRET", "started")
	r := newFakeRun(t)
	r.steps = "\n[[step.call]]\nkind = \"api\"\ndescription = \"Calls.\"\nurl = \"https://example.com/{{ env.LOOPRAIL_TEST_HARNESS_SECRET }}\"\n"
	r.play(acptest.Play{When: "## Run started", Calls: []acptest.PlayCall{r.note("", "The run started.")}})
	o := r.start(Config{})
	o.End(context.Background(), 0)
	b, err := os.ReadFile(filepath.Join(r.dir, operator.Dir, "harness.log"))
	if err != nil || strings.Contains(string(b), "started") || !strings.Contains(string(b), "fake agent: [env.LOOPRAIL_TEST_HARNESS_SECRET]") {
		t.Errorf("harness.log = %q, %v", b, err)
	}
}
