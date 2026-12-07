package oprun

import (
	"context"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/acptest"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// TestAStepSkippedByItsWhenGetsAPlainNote skips a step before it started,
// as a when that is false does, and finds one note on it in notes.md and
// as a note the operator wrote, and no turn for it.
func TestAStepSkippedByItsWhenGetsAPlainNote(t *testing.T) {
	r := newFakeRun(t)
	r.play()
	o := r.start(Config{})
	o.Changed(engine.Event{Step: "maybe", Status: engine.Skipped}, nil)
	o.Changed(engine.Event{Step: "maybe", Status: engine.Skipped}, nil)
	o.Changed(engine.Event{Step: "each", Item: new(int), Status: engine.Skipped}, nil)
	f, err := operator.Open(r.dir)
	if err != nil {
		t.Fatal(err)
	}
	waitfor.WaitFor(t, "the skipped step's note", func() bool {
		notes, _ := f.Notes()
		return len(notes) == 1
	})
	o.End(context.Background(), 0)
	want := "maybe was skipped: its when was false."
	if notes, err := f.Notes(); err != nil || len(notes) != 1 || notes[0].Step != "maybe" || notes[0].Text != want {
		t.Errorf("notes.md holds %+v, %v", notes, err)
	}
	var on []engine.OperatorEvent
	for _, ev := range r.kinds(engine.OperatorNote) {
		if ev.Step == "maybe" || ev.Step == "each" {
			on = append(on, ev)
		}
	}
	if len(on) != 1 || on[0].Step != "maybe" || on[0].Text != want {
		t.Errorf("the notes recorded on the skipped steps %+v", on)
	}
	for _, turn := range r.turns() {
		if turn.Step != "" || len(turn.Steps) > 0 {
			t.Errorf("turn %d, %s, on %q %q", turn.N, turn.Kind, turn.Step, turn.Steps)
		}
	}
}

func TestTheStartWaitGrowsWithTheFailuresInARow(t *testing.T) {
	o := blank(Config{})
	if first, second := o.startWait(1), o.startWait(2); first != startBackoff || second != 2*startBackoff {
		t.Errorf("waits %v and %v", first, second)
	}
	if got := blank(Config{StartBackoff: time.Millisecond}).startWait(2); got != 2*time.Millisecond {
		t.Errorf("a millisecond's backoff waits %v after the second failure", got)
	}
}

// TestASessionThatFailsToStartWaitsBeforeTheNext has a session fail to
// start, with a backoff of an hour, and finds no second start tried, and
// the operator ended while its worker waits, with no failure recorded.
func TestASessionThatFailsToStartWaitsBeforeTheNext(t *testing.T) {
	r := newFakeRun(t)
	r.agent = []string{filepath.Join(t.TempDir(), "no-such-harness")}
	o := r.start(Config{StartBackoff: time.Hour})
	fails := func() (int, int) {
		o.mu.Lock()
		defer o.mu.Unlock()
		return o.startFails, o.sessions
	}
	waitfor.WaitFor(t, "the first start to fail", func() bool {
		n, _ := fails()
		return n == 1
	})
	killed, cancel := context.WithCancel(context.Background())
	cancel()
	begun := time.Now()
	o.End(killed, 1)
	if took := time.Since(begun); took > time.Minute {
		t.Errorf("ending the operator took %v", took)
	}
	if n, sessions := fails(); n != 1 || sessions != 1 {
		t.Errorf("%d starts failed of %d tried", n, sessions)
	}
	if failed := r.kinds(engine.OperatorFailed); len(failed) != 0 {
		t.Errorf("the operator failed: %+v", failed)
	}
	if started := r.kinds(engine.OperatorStarted); len(started) != 0 {
		t.Errorf("the operator started: %+v", started)
	}
}

// TestThreeLanesThatFailToStartTogetherShareOneWait queues a job on each of
// the three lanes, the run's start, a question and an investigation, with a
// backoff of an hour, and finds all three sessions failed to start as one
// failure in a row, the operator waiting rather than failed.
func TestThreeLanesThatFailToStartTogetherShareOneWait(t *testing.T) {
	lanes := map[laneID]bool{laneOf(operator.TurnNote): true, laneOf(operator.TurnAnswer): true, laneOf(operator.TurnInvestigation): true}
	if len(lanes) != 3 {
		t.Fatalf("the jobs go to %d lanes", len(lanes))
	}
	r := newFakeRun(t)
	r.agent = []string{filepath.Join(t.TempDir(), "no-such-harness")}
	var waits atomic.Int32
	o := r.start(Config{StartBackoff: time.Hour, backoff: func(ctx context.Context, d time.Duration) bool {
		waits.Add(1)
		return wait(ctx, d)
	}})
	ctx := context.Background()
	done := make(chan struct{}, 2)
	go func() {
		o.Ask(ctx, "Does it answer?")
		done <- struct{}{}
	}()
	go func() {
		o.Investigate(ctx, engine.Question{Step: "ci", Ask: "ci failed", Choices: engine.FailureChoices, Failure: &engine.Failure{Error: "exit 1"}})
		done <- struct{}{}
	}()
	fails := func() (int, int) {
		o.mu.Lock()
		defer o.mu.Unlock()
		return o.startFails, o.sessions
	}
	// Each worker whose start failed either fails the operator or waits.
	waitfor.WaitFor(t, "every lane's start to fail", func() bool {
		o.mu.Lock()
		defer o.mu.Unlock()
		return o.state == failed || waits.Load() == 3
	})
	if n, sessions := fails(); n != 1 || sessions != 3 {
		t.Errorf("%d starts failed in a row of %d tried", n, sessions)
	}
	if failed := r.kinds(engine.OperatorFailed); len(failed) != 0 {
		t.Errorf("the operator failed: %+v", failed)
	}
	if started := r.kinds(engine.OperatorStarted); len(started) != 0 {
		t.Errorf("the operator started: %+v", started)
	}
	killed, cancel := context.WithCancel(context.Background())
	cancel()
	o.End(killed, 1)
	<-done
	<-done
}

// TestAnInvestigationThatFailsTwiceLeavesTheQuestion fails an
// investigation's turn in both its sessions, and finds both turns recorded
// as failed, each session replaced, no response for the run, and the
// operator answering a person after it.
func TestAnInvestigationThatFailsTwiceLeavesTheQuestion(t *testing.T) {
	r := newFakeRun(t)
	r.play(
		acptest.Play{When: "## Failure: ci", Fail: true},
		acptest.Play{When: "## Question", Calls: []acptest.PlayCall{r.respond("It answers.")}},
	)
	o := r.start(Config{})
	ctx := context.Background()
	resp, err := o.Investigate(ctx, engine.Question{Step: "ci", Ask: "ci failed", Choices: engine.FailureChoices, Failure: &engine.Failure{Error: "exit 1"}})
	if err != nil || resp != nil {
		t.Fatalf("the investigation answered %+v, %v", resp, err)
	}
	if answer, _, err := o.Ask(ctx, "Does it answer?"); err != nil || !strings.Contains(answer, "It answers.") {
		t.Errorf("the answer %q, %v", answer, err)
	}
	o.End(ctx, 1)
	var tries []operator.TurnRecord
	for _, turn := range r.turns() {
		if turn.Kind == operator.TurnInvestigation {
			tries = append(tries, turn)
		}
	}
	if len(tries) != jobTries {
		t.Fatalf("%d investigation turns, want %d", len(tries), jobTries)
	}
	for _, turn := range tries {
		if turn.Outcome != operator.OutcomeFailed || turn.Error == "" || turn.Step != "ci" {
			t.Errorf("turn %d ended %s: %q", turn.N, turn.Outcome, turn.Error)
		}
	}
	if tries[0].Session == tries[1].Session {
		t.Errorf("both tries in session %s", tries[0].Session)
	}
	replaced := r.kinds(engine.OperatorReplaced)
	if len(replaced) != jobTries {
		t.Errorf("replaced %+v", replaced)
	}
	for _, ev := range replaced {
		if !strings.Contains(ev.Text, "its turn failed") {
			t.Errorf("replaced %q", ev.Text)
		}
	}
	if inv := r.kinds(engine.OperatorInvestigation); len(inv) != 0 {
		t.Errorf("investigations recorded %+v", inv)
	}
	if failed := r.kinds(engine.OperatorFailed); len(failed) != 0 {
		t.Errorf("the operator failed: %+v", failed)
	}
}

// TestStoppingOneOfTwoRunningTurnsLeavesTheOther runs two investigations at
// once, stops one while its turn runs, and finds it ends stopped while the
// other goes on and answers.
func TestStoppingOneOfTwoRunningTurnsLeavesTheOther(t *testing.T) {
	r := newFakeRun(t)
	r.play(
		acptest.Play{When: "## Failure: ci", Hang: true},
		acptest.Play{When: "## Failure: lint", Wait: r.gate, Calls: []acptest.PlayCall{r.respond("lint found a typo.")}},
	)
	w := &watched{}
	o := r.start(Config{Watch: w})
	ctx := context.Background()
	type answered struct {
		resp *engine.OperatorResponse
		err  error
	}
	investigate := func(step string) chan answered {
		got := make(chan answered, 1)
		go func() {
			resp, err := o.Investigate(ctx, engine.Question{Step: step, Ask: step + " failed", Choices: engine.FailureChoices, Failure: &engine.Failure{Error: "exit 1"}})
			got <- answered{resp, err}
		}()
		return got
	}
	ci, lint := investigate("ci"), investigate("lint")
	running := func() map[string]operator.TurnRecord {
		w.mu.Lock()
		defer w.mu.Unlock()
		out := map[string]operator.TurnRecord{}
		if len(w.works) == 0 {
			return out
		}
		for _, turn := range w.works[len(w.works)-1].Running {
			if turn.Kind == operator.TurnInvestigation && turn.Started != nil {
				out[turn.Step] = turn
			}
		}
		return out
	}
	waitfor.WaitFor(t, "both investigations to run", func() bool { return len(running()) == 2 })
	if err := o.Stop(running()["ci"].ID); err != nil {
		t.Fatal(err)
	}
	stopped := <-ci
	if stopped.err != nil || stopped.resp == nil || stopped.resp.Verdict != engine.VerdictStopped {
		t.Fatalf("the stopped investigation answered %+v, %v", stopped.resp, stopped.err)
	}
	if _, ok := running()["lint"]; !ok {
		t.Fatal("lint's investigation ended with ci's")
	}
	r.open()
	other := <-lint
	if other.err != nil || other.resp == nil || other.resp.Verdict != engine.VerdictAnswer || other.resp.WhatHappened != "lint found a typo." {
		t.Fatalf("the other investigation answered %+v, %v", other.resp, other.err)
	}
	o.End(ctx, 1)
	ended := map[string]operator.TurnRecord{}
	for _, turn := range r.turns() {
		if turn.Kind == operator.TurnInvestigation {
			ended[turn.Step] = turn
		}
	}
	if c := ended["ci"]; len(ended) != 2 || c.Outcome != operator.OutcomeStopped || c.Verdict != engine.VerdictStopped {
		t.Errorf("ci's turn %+v, of %d", c, len(ended))
	}
	if l := ended["lint"]; l.Outcome != operator.OutcomeDone || l.Verdict != engine.VerdictAnswer {
		t.Errorf("lint's turn %+v", l)
	}
	verdicts := map[string]string{}
	for _, ev := range r.kinds(engine.OperatorInvestigation) {
		verdicts[ev.Step] = ev.Verdict
	}
	if verdicts["ci"] != engine.VerdictStopped || verdicts["lint"] != engine.VerdictAnswer || len(verdicts) != 2 {
		t.Errorf("investigations recorded %v", verdicts)
	}
	if failed := r.kinds(engine.OperatorFailed); len(failed) != 0 {
		t.Errorf("the operator failed: %+v", failed)
	}
	if replaced := r.kinds(engine.OperatorReplaced); len(replaced) != 0 {
		t.Errorf("replaced %+v", replaced)
	}
}
