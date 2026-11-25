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
	argv := acptest.Command(r.t, "TestFakeAgent", "-play", r.plays, "-log", r.log, "-prompts", r.prompts)
	quoted := make([]string, len(argv))
	for i, a := range argv {
		quoted[i] = strconv.Quote(a)
	}
	path := filepath.Join(r.work, "w.toml")
	text := "[metadata]\nspec_version = \"0.3.0\"\nname = \"w\"\n\n[operator]\nagent = { command = [" + strings.Join(quoted, ", ") + "] }\n\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"true\"]\n"
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		r.t.Fatal(err)
	}
	f, err := spec.Load(path)
	if err != nil {
		r.t.Fatal(err)
	}
	cfg.Dir, cfg.File, cfg.Self = r.dir, f, []string{"/bin/true"}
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
// clean ones get their notes with no turn, and the brief is in the first
// prompt of each session and in no other.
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
	waitfor.WaitFor(t, "both batches to end", func() bool {
		n := 0
		for _, turn := range r.turns() {
			if len(turn.Steps) > 0 && turn.Ended != nil {
				n++
			}
		}
		return n == 2
	})
	o.End(context.Background(), 0)

	var batches [][]string
	notes := 0
	for _, turn := range r.turns() {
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
	if len(sent) != 4 || briefs != sessions || sessions >= len(sent) {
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
