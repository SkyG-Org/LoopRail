package oprun

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

func TestFixSteps(t *testing.T) {
	for step, want := range map[string]bool{"fix-1": true, "w/fix-12": true, "fix-": false, "fix-a": false, "fixer-1": false, "w/fix-1/code": false, "code": false} {
		if got := isFixStep(step); got != want {
			t.Errorf("isFixStep(%q) = %v", step, got)
		}
	}
}

func TestIsGitRepo(t *testing.T) {
	repo := t.TempDir()
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	deep := filepath.Join(repo, "a", "b")
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	if !isGitRepo(deep) {
		t.Error("a folder in a repo is no repo")
	}
	if dir := t.TempDir(); isGitRepo(dir) && !isGitRepo(filepath.Dir(dir)) {
		t.Errorf("%s is a repo", dir)
	}
}

// TestEachLaneTakesItsJobsInItsOrder queues jobs of every kind and finds
// a person's questions taken oldest first, the newest investigation first,
// and in the notes lane the run's start alone while it holds, then a stuck
// check, then the oldest, with the steps that ended taken together, at
// most batchSteps a turn.
func TestEachLaneTakesItsJobsInItsOrder(t *testing.T) {
	o := blank(Config{})
	o.lanes[laneNotes].hold = true
	at := time.Now()
	step := func(name string) *job {
		at = at.Add(time.Second)
		return &job{kind: operator.TurnNote, step: name, ended: &engine.Event{Step: name}, queued: at}
	}
	o.lanes[laneQuestions].queue = []*job{{kind: operator.TurnAnswer, ask: "a"}, {kind: operator.TurnAnswer, ask: "b"}}
	o.lanes[laneInvestigations].queue = []*job{{kind: operator.TurnInvestigation, step: "b"}, {kind: operator.TurnInvestigation, step: "d"}}
	notes := []*job{step("s1"), {kind: operator.TurnNote, first: true}}
	for i := 2; i <= 12; i++ {
		notes = append(notes, step("s"+strconv.Itoa(i)))
	}
	notes = append(notes, &job{kind: operator.TurnStuckCheck, step: "slow"})
	o.lanes[laneNotes].queue = notes
	var order []string
	take := func(id laneID) *job {
		o.mu.Lock()
		defer o.mu.Unlock()
		j := o.pop(id)
		if j != nil {
			order = append(order, j.ask+j.step+strings.Join(j.steps(), ","))
		}
		return j
	}
	for take(laneQuestions) != nil {
	}
	for take(laneInvestigations) != nil {
	}
	first := take(laneNotes)
	if first == nil || !first.first || take(laneNotes) != nil {
		t.Fatalf("the notes lane holds for its first job: %q", order)
	}
	o.mu.Lock()
	o.unrun(first)
	o.mu.Unlock()
	for take(laneNotes) != nil {
	}
	want := []string{"a", "b", "d", "b", "", "slow", "s1s1,s2,s3,s4,s5,s6,s7,s8,s9,s10", "s11s11,s12"}
	if !slices.Equal(order, want) {
		t.Errorf("taken in order %q, want %q", order, want)
	}
}

// TestACleanStepGetsAPlainNote ends a step that passed on its first loop
// with no retry and no error, and others, and finds only the others wait
// for a note turn.
func TestACleanStepGetsAPlainNote(t *testing.T) {
	o := blank(Config{})
	now := time.Now()
	later := now.Add(3 * time.Second)
	for _, ev := range []engine.Event{
		{Step: "clean", Status: engine.Passed, Loops: 1},
		{Step: "again", Status: engine.Passed, Loops: 2},
		{Step: "retried", Status: engine.Passed, Loops: 1, Retry: 1},
		{Step: "failed", Status: engine.Failed, Loops: 1, Error: "exit 1"},
		{Step: "limited", Status: engine.Failed, Loops: 1, Outcome: engine.Limited, Error: "rate limited"},
		{Step: "skipped", Status: engine.Skipped, Loops: 1},
	} {
		ev.Started, ev.Finished = &now, &later
		o.Changed(ev, nil)
	}
	if len(o.plain) != 1 || o.plain[0].Step != "clean" || o.plain[0].Text != "clean passed on its first loop in 3s, with no retry and no error." {
		t.Errorf("plain notes %+v", o.plain)
	}
	var queued []string
	for _, j := range o.lanes[laneNotes].queue {
		queued = append(queued, j.step+":"+strconv.FormatBool(j.ended != nil))
	}
	if want := []string{"again:true", "retried:true", "failed:true", "limited:false", "skipped:true"}; !slices.Equal(queued, want) {
		t.Errorf("queued %q, want %q", queued, want)
	}
}

func TestTheRunStartedPromptAsksForATitleFromTheInputs(t *testing.T) {
	p := runStartedPrompt(false)
	for _, want := range []string{"run.inputs", "notes.title", "title"} {
		if !strings.Contains(p, want) {
			t.Errorf("the prompt does not say %s:\n%s", want, p)
		}
	}
	if !strings.Contains(defaultBrief, "`notes.title`") {
		t.Error("the default brief does not name notes.title")
	}
}

// With a person's title standing, the run-started turn sets no title.
func TestTheRunStartedPromptLeavesAPersonsTitleAlone(t *testing.T) {
	p := runStartedPrompt(true)
	if strings.Contains(p, "notes.title") || !strings.Contains(p, "leave it alone") || !strings.Contains(p, "notes.write") {
		t.Errorf("the prompt with a person's title:\n%s", p)
	}
}

// TestATitleEventDropsControlCharacters reads a title entry that carries
// escape codes, as a journal written by other than the tool could, and
// emits only its printable text.
// TestATitleEventDropsControlCharacters adds to the operator package's
// TestTitleDropsControlCharacters: the event cleans a journal's title, which
// a hand-edited journal could fill with escape codes, and hides a secret in it.
func TestATitleEventDropsControlCharacters(t *testing.T) {
	ts := &turnState{hide: func(s string) string { return strings.ReplaceAll(s, "s3cret", "[env.TOKEN]") }}
	ev, ok := ts.event(operator.Entry{Kind: operator.EntryTitle, Title: &operator.Title{Text: "\x1b[2JFix\nit s3cret"}})
	if !ok || ev.Kind != engine.OperatorTitle || ev.Text != "[2JFix it [env.TOKEN]" {
		t.Errorf("event %+v, %v", ev, ok)
	}
}

func TestALimitedStepsPromptGivesTheResetTime(t *testing.T) {
	p := stepLimitedPrompt(engine.Event{Step: "code", Error: "the harness hit a usage limit: You've hit your limit · resets 5pm (UTC)"})
	if !strings.HasPrefix(p, headStepLimited+"code") || !strings.Contains(p, "When the limit resets: resets 5pm (UTC).") {
		t.Errorf("prompt:\n%s", p)
	}
	if p := stepLimitedPrompt(engine.Event{Step: "code", Error: "rate limited"}); !strings.Contains(p, "unknown") {
		t.Errorf("prompt with no reset time:\n%s", p)
	}
}

// TestARetrysFailureIsInvestigatedAgain asks about one failure twice, then
// about the failure of a person's retry of the same loop, then twice about
// it with the fix step that failed for it, and counts the investigations
// queued.
func TestARetrysFailureIsInvestigatedAgain(t *testing.T) {
	o := blank(Config{})
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	q := engine.Question{Step: "ci", Failure: &engine.Failure{Error: "exit 1"}}
	queued := func() int {
		n := 0
		for _, j := range o.lanes[laneInvestigations].queue {
			if j.kind == operator.TurnInvestigation {
				n++
			}
		}
		return n
	}
	o.Changed(engine.Event{Step: "ci", Status: engine.Failed, Loops: 1}, nil)
	o.Investigate(gone, q)
	o.Investigate(gone, q)
	if n := queued(); n != 1 {
		t.Fatalf("%d investigations of one failure", n)
	}
	o.Changed(engine.Event{Step: "ci", Status: engine.Failed, Loops: 1, Retry: 1}, nil)
	o.Investigate(gone, q)
	if n := queued(); n != 2 {
		t.Errorf("%d investigations after the retry failed, want 2", n)
	}
	fixed := engine.Question{Step: "ci", Failure: &engine.Failure{Error: "exit 1"}, FixFailed: &engine.FailedFix{Number: 1, Step: "fix-1", Error: "exit 2", Tried: 1}}
	o.Investigate(gone, fixed)
	o.Investigate(gone, fixed)
	if n := queued(); n != 3 {
		t.Errorf("%d investigations after a fix step failed, want 3", n)
	}
	if p := o.lanes[laneInvestigations].queue[2].prompt; !strings.Contains(p, "Fix step 1, which you proposed for this failure, ran as fix-1 and failed: exit 2") ||
		!strings.Contains(p, "the last fix step you may propose") {
		t.Errorf("the prompt after a fix step failed:\n%s", p)
	}
}

func TestTheInvestigationPromptSaysWhatAFailedFixStepLeaves(t *testing.T) {
	q := engine.Question{Step: "ci", Ask: "ci failed", Choices: engine.FailureChoices, Failure: &engine.Failure{Error: "exit 1"}}
	if p := investigationPrompt(q, 300, 1000); strings.Contains(p, "Fix step") || !strings.Contains(p, "a shell step\nwith exact commands, else an agent step") {
		t.Errorf("the first prompt:\n%s", p)
	}
	q.FixFailed = &engine.FailedFix{Number: 2, Step: "fix-2", Error: "exit 3", Log: "/runs/x/logs/0001/fix-2~1", Tried: 2}
	p := investigationPrompt(q, 300, 1000)
	if !strings.Contains(p, "Its log folder: /runs/x/logs/0001/fix-2~1") || !strings.Contains(p, "already ran its last fix step: propose none") {
		t.Errorf("the prompt after the last fix step:\n%s", p)
	}
	q.FixFailed = &engine.FailedFix{Number: 1, Error: "the run already has a step named fix-1", Tried: 1}
	if p := investigationPrompt(q, 300, 1000); !strings.Contains(p, "could not start: the run already has a step named fix-1") {
		t.Errorf("the prompt after a fix step that could not start:\n%s", p)
	}
}

func TestAProposalsScriptIsTheFixStepsOneCommand(t *testing.T) {
	got := fixProposal(4, operator.Proposal{Kind: operator.ProposalShell, Description: "d", Script: "set -e\ncp a b", Verify: []string{"test -f b"},
		Reverts: "rm b", Checked: []string{"a exists"}})
	want := &engine.FixProposal{Number: 4, Kind: "shell", Description: "d", Commands: []string{"set -e\ncp a b"}, Script: true, Verify: []string{"test -f b"},
		Reverts: "rm b", Checked: []string{"a exists"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("fix proposal %+v, want %+v", got, want)
	}
}

// watched keeps what an operator's watcher heard.
type watched struct {
	mu    sync.Mutex
	works []operator.Work
	turns []operator.TurnRecord
}

func (w *watched) OperatorWork(work operator.Work) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.works = append(w.works, work)
}

func (w *watched) OperatorLine(string, int, string, string) {}

func (w *watched) OperatorTurn(r operator.TurnRecord) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.turns = append(w.turns, r)
}

func (w *watched) queued() []operator.TurnRecord {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.works) == 0 {
		return nil
	}
	return w.works[len(w.works)-1].Queue
}

// TestAStoppedInvestigationLeavesTheFailureAlone queues an investigation
// and a note, stops both while they wait, and finds the investigation
// answers with a stopped response the run records, the note dropped, and
// both told to the watcher as stopped.
func TestAStoppedInvestigationLeavesTheFailureAlone(t *testing.T) {
	w := &watched{}
	var mu sync.Mutex
	var events []engine.OperatorEvent
	o := blank(Config{Watch: w, Emit: func(ev engine.OperatorEvent) { mu.Lock(); events = append(events, ev); mu.Unlock() }})
	o.Changed(engine.Event{Step: "ci", Status: engine.Failed, Loops: 1, Started: &time.Time{}}, nil)
	got := make(chan *engine.OperatorResponse, 1)
	go func() {
		resp, _ := o.Investigate(context.Background(), engine.Question{Step: "ci", Failure: &engine.Failure{Error: "exit 1"}})
		got <- resp
	}()
	waitfor.WaitFor(t, "the investigation queued behind the note", func() bool { return len(w.queued()) == 2 })
	queue := w.queued()
	if queue[0].Kind != operator.TurnNote || queue[1].Kind != operator.TurnInvestigation || queue[1].Step != "ci" || queue[0].ID == queue[1].ID {
		t.Fatalf("queued %+v", queue)
	}
	if err := o.Stop(queue[1].ID); err != nil {
		t.Fatal(err)
	}
	resp := <-got
	if resp == nil || resp.Verdict != engine.VerdictStopped {
		t.Fatalf("the stopped investigation answered %+v", resp)
	}
	if err := o.Stop(queue[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := o.Stop(queue[0].ID); !errors.Is(err, operator.ErrNoSuchTurn) {
		t.Errorf("stopping a turn twice: %v", err)
	}
	if left := w.queued(); len(left) != 0 {
		t.Errorf("the queue holds %+v", left)
	}
	w.mu.Lock()
	turns := slices.Clone(w.turns)
	w.mu.Unlock()
	if len(turns) != 2 || turns[0].Verdict != engine.VerdictStopped || turns[0].Outcome != operator.OutcomeStopped || turns[1].Outcome != operator.OutcomeStopped || turns[1].Kind != operator.TurnNote {
		t.Errorf("the watcher heard %+v", turns)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(events) != 1 || events[0].Kind != engine.OperatorInvestigation || events[0].Verdict != engine.VerdictStopped || events[0].Step != "ci" {
		t.Errorf("the run recorded %+v", events)
	}
}

func TestATranscriptHearsEachBlockWhole(t *testing.T) {
	var heard []string
	tr, err := newTranscript(filepath.Join(t.TempDir(), "transcript.md"), func(s string) string { return strings.ReplaceAll(s, "s3cret", "[env.T]") }, len("s3cret"))
	if err != nil {
		t.Fatal(err)
	}
	tr.live = func(n int, kind, text string) { heard = append(heard, strconv.Itoa(n)+" "+kind+" "+text) }
	tr.add("thought", "the s3", true)
	tr.add("thought", "cret is set", true)
	tr.add("tool", "call: log_read", false)
	tr.add("tool", "done: log_read", false)
	tr.add("message", "", true)
	tr.add("message", "Done.", true)
	tr.close()
	want := []string{"0 thought the s3", "0 thought the [env.T] is set", "1 tool call: log_read", "2 tool done: log_read", "3 message Done."}
	if !slices.Equal(heard, want) {
		t.Errorf("heard %q, want %q", heard, want)
	}
}

// A long block streamed a byte at a time is hidden from a bounded window of
// its end: what each chunk hides stays the same however long the block
// grows, and a secret the window starts inside never shows.
func TestATranscriptHidesALongBlockByItsEnd(t *testing.T) {
	hidden := 0
	hide := func(s string) string { hidden += len(s); return strings.ReplaceAll(s, "s3cret", "[env.T]") }
	tr, err := newTranscript(filepath.Join(t.TempDir(), "transcript.md"), hide, len("s3cret"))
	if err != nil {
		t.Fatal(err)
	}
	var heard []string
	tr.live = func(_ int, _, text string) { heard = append(heard, text) }
	text := strings.Repeat("x", 100) + "s3cret" + strings.Repeat("y", 20000)
	for i := range len(text) {
		tr.add("thought", text[i:i+1], true)
	}
	tr.close()
	for _, h := range heard {
		// The start of a secret shows while its end has not come, as it
		// does in a short block.
		// and the window may cut the mark that hides one.
		h = strings.TrimPrefix(h, "…")
		for i := len("s3cret") - 1; i > 0; i-- {
			h = strings.TrimSuffix(h, "s3cret"[:i])
		}
		for i := 1; i < len("[env.T]"); i++ {
			h = strings.TrimPrefix(h, "[env.T]"[i:])
		}
		if strings.ContainsAny(strings.ReplaceAll(h, "[env.T]", ""), "s3cret") || len(h) > liveText {
			t.Fatalf("heard %q", h)
		}
	}
	if last := heard[len(heard)-1]; last != "…"+strings.Repeat("y", liveText) {
		t.Errorf("the end heard is %q", last[:min(len(last), 40)])
	}
	if most := len(text) * (liveText + 2*len("s3cret")); hidden > most {
		t.Errorf("hiding %d bytes of block took %d bytes of hiding, more than %d", len(text), hidden, most)
	}
}

// The brief asks the operator to title each looprail step's item's run
// from its inputs, and again when what it is on changes, as the wave of a
// ticket-waves run. A note turn's prompt names the item runs that run with
// no title, with their inputs, and those that run titled, to title again;
// a title the journal records for one is an event on its step and item.
func TestTheOperatorTitlesALooprailStepsItemRunsAndTitlesThemAgain(t *testing.T) {
	for _, want := range []string{"`step`", "`#1563`", "`wave 3`", "title it again"} {
		if !strings.Contains(defaultBrief, want) {
			t.Errorf("the default brief does not say %s", want)
		}
	}
	dir := t.TempDir()
	waves := filepath.Join(dir, "steps", "run-waves", "1", "items", "0", "run")
	write := func(dir string, st rundir.State) {
		t.Helper()
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(st)
		if err := os.WriteFile(filepath.Join(dir, rundir.StateFile), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(dir, rundir.State{Looprail: "ticket-batch", Steps: []engine.StepState{{Name: "run-waves", Kind: spec.KindLooprail, Status: engine.Running, Loops: 1,
		Items: []engine.ItemState{{Index: 0, Status: engine.Running}}}}})
	write(waves, rundir.State{Looprail: "ticket-waves", Inputs: map[string]any{"waves": []any{[]any{1561}, []any{1563}}}})
	o := blank(Config{})
	o.dir = dir
	if p := o.runTitlesText(); !strings.Contains(p, `- run-waves[0], with the inputs {"waves":[[1561],[1563]]}`) || !strings.Contains(p, "notes.title") {
		t.Errorf("the prompt with an untitled item run:\n%s", p)
	}
	if err := os.MkdirAll(rundir.Operator(waves).Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rundir.Operator(waves).Title(), []byte("wave 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if p := o.runTitlesText(); !strings.Contains(p, `- run-waves[0]: "wave 1"`) || !strings.Contains(p, "title it again") || strings.Contains(p, "with the inputs") {
		t.Errorf("the prompt with a titled item run:\n%s", p)
	}
	ts := &turnState{hide: func(s string) string { return s }}
	ev, ok := ts.event(operator.Entry{Kind: operator.EntryTitle, Title: &operator.Title{Text: "wave 2", Run: "run-waves[0]"}})
	if !ok || ev.Kind != engine.OperatorTitle || ev.Step != "run-waves" || ev.Item == nil || *ev.Item != 0 || ev.Text != "wave 2" {
		t.Errorf("the event of an item run's title = %+v", ev)
	}
}
