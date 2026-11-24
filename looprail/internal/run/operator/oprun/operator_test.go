package oprun

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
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

func TestTheNewestFailureIsTakenFirst(t *testing.T) {
	o := &Operator{queue: []*job{
		{kind: operator.TurnNote, step: "a"},
		{kind: operator.TurnInvestigation, step: "b"},
		{kind: operator.TurnNote, step: "c"},
		{kind: operator.TurnInvestigation, step: "d"},
	}}
	var order []string
	for j := o.pop(); j != nil; j = o.pop() {
		order = append(order, j.step)
	}
	if got := strings.Join(order, ""); got != "dbac" {
		t.Errorf("taken in order %s", got)
	}
}

func TestTheRunStartedPromptAsksForATitleFromTheInputs(t *testing.T) {
	p := runStartedPrompt()
	for _, want := range []string{"run.inputs", "notes.title", "title"} {
		if !strings.Contains(p, want) {
			t.Errorf("the prompt does not say %s:\n%s", want, p)
		}
	}
	if !strings.Contains(defaultBrief, "`notes.title`") {
		t.Error("the default brief does not name notes.title")
	}
}

// TestATitleEventDropsControlCharacters reads a title entry that carries
// escape codes, as a journal written by other than the tool could, and
// emits only its printable text.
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
// about the failure of a person's retry of the same loop, and counts the
// investigations queued.
func TestARetrysFailureIsInvestigatedAgain(t *testing.T) {
	o := &Operator{loops: map[string]int{}, retries: map[string]int{}, status: map[string]string{}, investigated: map[string]bool{}, timers: map[string]*time.Timer{}}
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	q := engine.Question{Step: "ci", Failure: &engine.Failure{Error: "exit 1"}}
	queued := func() int {
		n := 0
		for _, j := range o.queue {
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
	o := &Operator{cfg: Config{Watch: w, Emit: func(ev engine.OperatorEvent) { mu.Lock(); events = append(events, ev); mu.Unlock() }},
		wake: make(chan struct{}, 1), loops: map[string]int{}, retries: map[string]int{}, status: map[string]string{}, investigated: map[string]bool{}, timers: map[string]*time.Timer{}}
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
