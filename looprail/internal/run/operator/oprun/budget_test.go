package oprun

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/acptest"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// investigateWith investigates ci's failure with an operator made with cfg,
// and returns the response and the investigation's turn.
func investigateWith(t *testing.T, r *fakeRun, cfg Config) (*engine.OperatorResponse, operator.TurnRecord) {
	t.Helper()
	o := r.start(cfg)
	ctx := context.Background()
	resp, err := o.Investigate(ctx, engine.Question{Step: "ci", Ask: "ci failed", Choices: engine.FailureChoices, Failure: &engine.Failure{Error: "exit 1"}})
	if err != nil {
		t.Fatal(err)
	}
	o.End(ctx, 1)
	for _, turn := range r.turns() {
		if turn.Kind == operator.TurnInvestigation {
			return resp, turn
		}
	}
	t.Fatal("no investigation turn")
	return nil, operator.TurnRecord{}
}

// transcript is turn n's transcript.md.
func (r *fakeRun) transcript(n int) string {
	r.t.Helper()
	f, err := operator.Open(r.dir)
	if err != nil {
		r.t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(f.TurnDir(n), "transcript.md"))
	if err != nil {
		r.t.Fatal(err)
	}
	return string(b)
}

const wrapUpLine = "the turn passed 3/4 of its token budget"

// TestAnInvestigationPastThreeQuartersOfItsBudgetIsAskedToRespond plays a
// context of 800 against a cap of 1000, and finds the turn's marker says
// wrap_up while it runs and its transcript says why; a context of 700 sets
// nothing.
func TestAnInvestigationPastThreeQuartersOfItsBudgetIsAskedToRespond(t *testing.T) {
	r := newFakeRun(t)
	r.play(acptest.Play{When: "## Failure: ci", Context: 800, Hang: true})
	o := r.start(Config{TokenCap: 1000, TurnLimit: 2 * time.Second})
	ctx := context.Background()
	done := make(chan struct{})
	go func() {
		defer close(done)
		o.Investigate(ctx, engine.Question{Step: "ci", Ask: "ci failed", Choices: engine.FailureChoices, Failure: &engine.Failure{Error: "exit 1"}})
	}()
	waitfor.WaitFor(t, "the turn's marker to say wrap_up", func() bool {
		markers, _ := filepath.Glob(filepath.Join(r.dir, operator.Dir, "turns", "current-*.json"))
		for _, m := range markers {
			if b, err := os.ReadFile(m); err == nil && strings.Contains(string(b), `"wrap_up":true`) {
				return true
			}
		}
		return false
	})
	<-done
	o.End(ctx, 1)
	var inv operator.TurnRecord
	for _, turn := range r.turns() {
		if turn.Kind == operator.TurnInvestigation {
			inv = turn
		}
	}
	if text := r.transcript(inv.N); !strings.Contains(text, wrapUpLine+" (800 of 1000): its tools now ask it to respond") {
		t.Errorf("the transcript:\n%s", text)
	}

	r = newFakeRun(t)
	r.play(acptest.Play{When: "## Failure: ci", Context: 700, Reply: "Looking."})
	_, inv = investigateWith(t, r, Config{TokenCap: 1000})
	if text := r.transcript(inv.N); strings.Contains(text, wrapUpLine) {
		t.Errorf("a context under 3/4 of the cap wrapped up:\n%s", text)
	}
}

// TestAConcludedInvestigationKeepsItsResponsePastTheBudget responds and
// then reports a context over the cap, and once more then hangs past
// max_turn_seconds: both keep their answer, as done turns.
func TestAConcludedInvestigationKeepsItsResponsePastTheBudget(t *testing.T) {
	for name, hang := range map[string]bool{"over the token cap": false, "over max_turn_seconds": true} {
		t.Run(name, func(t *testing.T) {
			r := newFakeRun(t)
			r.play(acptest.Play{When: "## Failure: ci", Calls: []acptest.PlayCall{r.respond("ci could not find its fixture.")}, Context: 5000, Window: 10000, Hang: hang})
			resp, inv := investigateWith(t, r, Config{TokenCap: 1000, TurnLimit: 2 * time.Second})
			if resp == nil || resp.Verdict != engine.VerdictAnswer || resp.WhatHappened != "ci could not find its fixture." {
				t.Errorf("the investigation answered %+v", resp)
			}
			if inv.Outcome != operator.OutcomeDone || inv.Verdict != engine.VerdictAnswer {
				t.Errorf("the turn %+v", inv)
			}
			if gave := r.kinds(engine.OperatorGaveUp); len(gave) != 0 {
				t.Errorf("gave up %+v", gave)
			}
		})
	}
}

// TestTheEndOfTurnCheckCountsContextNotInputPlusOutput has a turn spend 15
// tokens of input and output against a cap of 10, with no context reported
// and no response: it ended without a response, and did not run out.
func TestTheEndOfTurnCheckCountsContextNotInputPlusOutput(t *testing.T) {
	r := newFakeRun(t)
	r.play(acptest.Play{When: "## Failure: ci", Reply: "Looking."})
	resp, inv := investigateWith(t, r, Config{TokenCap: 10})
	if resp == nil || resp.Verdict != engine.VerdictGiveUp || resp.WhatHappened != "The investigation ended its turn without a response." {
		t.Errorf("the investigation answered %+v", resp)
	}
	if inv.Outcome != operator.OutcomeDone {
		t.Errorf("the turn %+v", inv)
	}
	if ev := r.kinds(engine.OperatorInvestigation); len(ev) != 1 || ev[0].Tokens == nil || ev[0].Tokens.In+ev[0].Tokens.Out <= 10 {
		t.Errorf("investigations %+v", ev)
	}
}

// TestTheBudgetIsCappedByTheWindow reports a context of 800 in a window of
// 1000 against a cap of 100000: 3/4 of the window is the limit, so the turn
// runs out.
func TestTheBudgetIsCappedByTheWindow(t *testing.T) {
	r := newFakeRun(t)
	r.play(acptest.Play{When: "## Failure: ci", Context: 800, Window: 1000, Hang: true})
	resp, inv := investigateWith(t, r, Config{TokenCap: 100000})
	if resp == nil || resp.Verdict != engine.VerdictGiveUp || !strings.Contains(resp.WhatHappened, "ran out of tokens") {
		t.Errorf("the investigation answered %+v", resp)
	}
	if inv.Outcome != operator.OutcomeRanOut {
		t.Errorf("the turn %+v", inv)
	}
}

// TestARanOutInvestigationKeepsItsLastWords says a long message and then
// passes the cap: the end of the message is in the response and in the
// give-up event.
func TestARanOutInvestigationKeepsItsLastWords(t *testing.T) {
	r := newFakeRun(t)
	said := strings.Repeat("x", 3000) + " The cause: check.nu differs from looprail-dev on PATH."
	r.play(acptest.Play{When: "## Failure: ci", Say: said, Context: 5000, Hang: true})
	resp, _ := investigateWith(t, r, Config{TokenCap: 1000})
	const end = "The cause: check.nu differs from looprail-dev on PATH."
	if resp == nil || resp.Verdict != engine.VerdictGiveUp ||
		!strings.HasPrefix(resp.WhatHappened, "The investigation was stopped before it ended: the investigation ran out of tokens. Its last thoughts and messages:\n\n") ||
		!strings.HasSuffix(resp.WhatHappened, end) {
		t.Fatalf("the investigation answered %+v", resp)
	}
	if words := resp.WhatHappened[strings.Index(resp.WhatHappened, "\n\n")+2:]; len(words) > lastWordsBytes+len("…") {
		t.Errorf("its last words are %d bytes", len(words))
	}
	gave := r.kinds(engine.OperatorGaveUp)
	if len(gave) != 1 || !strings.Contains(gave[0].Text, "; its last words: ") || !strings.HasSuffix(gave[0].Text, end) {
		t.Errorf("gave up %+v", gave)
	}
}

// TestARanOutTurnRecordsUnknownTokens hangs an investigation past
// max_turn_seconds: the harness reports nothing of a cancelled turn, so its
// give-up and investigation events say its tokens are unknown.
func TestARanOutTurnRecordsUnknownTokens(t *testing.T) {
	r := newFakeRun(t)
	r.play(acptest.Play{When: "## Failure: ci", Hang: true})
	resp, inv := investigateWith(t, r, Config{TurnLimit: 2 * time.Second})
	if resp == nil || resp.Verdict != engine.VerdictGiveUp || inv.Outcome != operator.OutcomeRanOut {
		t.Fatalf("the investigation answered %+v, its turn %+v", resp, inv)
	}
	for _, kind := range []string{engine.OperatorGaveUp, engine.OperatorInvestigation} {
		evs := r.kinds(kind)
		if len(evs) != 1 || evs[0].Tokens == nil || !evs[0].Tokens.Unknown {
			t.Errorf("%s events %+v", kind, evs)
			continue
		}
		if got := evs[0].Tokens.String(); got != "unknown (cut off)" {
			t.Errorf("%s tokens read %q", kind, got)
		}
	}
}

const timeWrapUpLine = "the turn passed 3/4 of its time limit"

// wrappedUp says a marker of the run's operator says wrap_up.
func (r *fakeRun) wrappedUp() bool {
	markers, _ := filepath.Glob(filepath.Join(r.dir, operator.Dir, "turns", "current-*.json"))
	for _, m := range markers {
		if b, err := os.ReadFile(m); err == nil && strings.Contains(string(b), `"wrap_up":true`) {
			return true
		}
	}
	return false
}

// investigation is the run's investigation turn.
func (r *fakeRun) investigation() operator.TurnRecord {
	r.t.Helper()
	for _, turn := range r.turns() {
		if turn.Kind == operator.TurnInvestigation {
			return turn
		}
	}
	r.t.Fatal("no investigation turn")
	return operator.TurnRecord{}
}

// TestATurnPastThreeQuartersOfItsTimeIsAskedToRespond hangs an
// investigation with a max_turn_seconds of 2: at 1.5s its marker says
// wrap_up and its transcript says why. One that responded at once gets
// neither.
func TestATurnPastThreeQuartersOfItsTimeIsAskedToRespond(t *testing.T) {
	r := newFakeRun(t)
	r.play(acptest.Play{When: "## Failure: ci", Hang: true})
	o := r.start(Config{TurnLimit: 2 * time.Second})
	ctx := context.Background()
	done := make(chan struct{})
	go func() {
		defer close(done)
		o.Investigate(ctx, engine.Question{Step: "ci", Ask: "ci failed", Choices: engine.FailureChoices, Failure: &engine.Failure{Error: "exit 1"}})
	}()
	waitfor.WaitFor(t, "the turn's marker to say wrap_up", r.wrappedUp)
	<-done
	o.End(ctx, 1)
	if text := r.transcript(r.investigation().N); !strings.Contains(text, timeWrapUpLine+" (1.5s of 2s): its tools now ask it to respond") {
		t.Errorf("the transcript:\n%s", text)
	}

	r = newFakeRun(t)
	r.play(acptest.Play{When: "## Failure: ci", Calls: []acptest.PlayCall{r.respond("ci could not find its fixture.")}, Hang: true})
	o = r.start(Config{TurnLimit: 2 * time.Second})
	o.Investigate(ctx, engine.Question{Step: "ci", Ask: "ci failed", Choices: engine.FailureChoices, Failure: &engine.Failure{Error: "exit 1"}})
	if r.wrappedUp() {
		t.Error("a concluded turn's marker says wrap_up")
	}
	o.End(ctx, 1)
	if text := r.transcript(r.investigation().N); strings.Contains(text, timeWrapUpLine) {
		t.Errorf("a concluded turn wrapped up:\n%s", text)
	}
}

// TestATurnThatRespondsAfterTheTimeWrapUpKeepsItsTokens waits for the time
// wrap-up and then responds: the turn ends done, with the tokens its
// harness reported.
func TestATurnThatRespondsAfterTheTimeWrapUpKeepsItsTokens(t *testing.T) {
	r := newFakeRun(t)
	r.play(acptest.Play{When: "## Failure: ci", Wait: r.gate, Calls: []acptest.PlayCall{r.respond("ci could not find its fixture.")}, Reply: "Found it."})
	o := r.start(Config{TurnLimit: 6 * time.Second})
	ctx := context.Background()
	responses := make(chan *engine.OperatorResponse, 1)
	go func() {
		resp, _ := o.Investigate(ctx, engine.Question{Step: "ci", Ask: "ci failed", Choices: engine.FailureChoices, Failure: &engine.Failure{Error: "exit 1"}})
		responses <- resp
	}()
	waitfor.WaitFor(t, "the turn's marker to say wrap_up", r.wrappedUp)
	r.open()
	resp := <-responses
	o.End(ctx, 1)
	if resp == nil || resp.Verdict != engine.VerdictAnswer {
		t.Errorf("the investigation answered %+v", resp)
	}
	if inv := r.investigation(); inv.Outcome != operator.OutcomeDone {
		t.Errorf("the turn %+v", inv)
	}
	evs := r.kinds(engine.OperatorInvestigation)
	if len(evs) != 1 || evs[0].Tokens == nil || evs[0].Tokens.Unknown || evs[0].Tokens.In != 10 || evs[0].Tokens.Out != 5 {
		t.Errorf("investigations %+v", evs)
	}
}

// TestAFailedWrapUpMarkerWriteIsRetried fails the time wrap-up's write of
// the marker three times, by moving the turn's folder away, in a turn
// with no token budget, whose harness reports no context: the transcript
// says the failure once, and the armed retry then marks the turn. Once the
// turn finished, a late retry marks nothing.
func TestAFailedWrapUpMarkerWriteIsRetried(t *testing.T) {
	dir := t.TempDir()
	f, err := operator.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	turn, err := f.NewTurn(operator.TurnInvestigation)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "transcript.md")
	tr, err := newTranscript(path, func(s string) string { return s }, 0)
	if err != nil {
		t.Fatal(err)
	}
	st := &turnState{o: &Operator{folder: f}, j: &job{limit: 4 * time.Second}, tr: tr, session: "s1", turn: turn}
	away := f.TurnDir(turn.N) + ".away"
	if err := os.Rename(f.TurnDir(turn.N), away); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		st.timeWindUp()
	}
	if cur, err := f.Current("s1"); err == nil && cur.WrapUp {
		t.Fatal("a failed write marked the turn")
	}
	if err := os.Rename(away, f.TurnDir(turn.N)); err != nil {
		t.Fatal(err)
	}
	st.mu.Lock()
	retry := st.retry
	st.mu.Unlock()
	if retry == nil {
		t.Fatal("no retry is armed after a failed write")
	}
	retry.Reset(0)
	waitfor.WaitFor(t, "the retry to mark the turn", func() bool {
		cur, err := f.Current("s1")
		return err == nil && cur.WrapUp
	})
	st.finish()
	tr.close()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(b), "marking the turn wrap_up:"); n != 1 {
		t.Errorf("the transcript says the failure %d times:\n%s", n, b)
	}
	if !strings.Contains(string(b), timeWrapUpLine) {
		t.Errorf("the transcript does not say the turn was marked:\n%s", b)
	}

	late := &turnState{o: &Operator{folder: f}, j: &job{limit: 4 * time.Second}, tr: tr, session: "s2", turn: turn}
	if err := os.Rename(f.TurnDir(turn.N), away); err != nil {
		t.Fatal(err)
	}
	late.timeWindUp()
	if err := os.Rename(away, f.TurnDir(turn.N)); err != nil {
		t.Fatal(err)
	}
	late.finish()
	late.mu.Lock()
	retry = late.retry
	late.mu.Unlock()
	if retry == nil || retry.Stop() {
		t.Errorf("finish left the retry %v armed", retry)
	}
	late.retryWindUp("time limit")
	if _, err := f.Current("s2"); !errors.Is(err, operator.ErrNoTurn) {
		t.Errorf("a retry after the turn finished: %v", err)
	}
}
