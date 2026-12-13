package kinds

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// runSignalled runs the looprail with sig as the run's entry point for
// signals, open on its steps before the run starts, as flow opens it.
func runSignalled(t *testing.T, text string, sig *engine.Signals, att engine.Attention, runners map[string]engine.Runner) runResult {
	t.Helper()
	f, err := spec.Parse([]byte("[metadata]\nspec_version = \""+spec.Version+"\"\nname = \"t\"\n"+text), spec.Source{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	runDir := t.TempDir()
	sig.Open(f, func(s engine.Signal) engine.SignalAnswer { return rundir.KeepSignal(runDir, s) })
	st := &states{}
	var out bytes.Buffer
	e := &engine.Engine{File: f, Runners: runners, Observer: st, Attention: att, RunDir: runDir, Output: &out, Signals: sig}
	code := e.Run(context.Background())
	sig.End(false)
	return runResult{code: code, st: st, output: out.String(), runDir: runDir}
}

func send(t *testing.T, sig *engine.Signals, target string, fail bool, message string, want engine.SignalOutcome, reason string) {
	t.Helper()
	if a := sig.Send(target, fail, message); a.Outcome != want || !strings.Contains(a.Reason, reason) {
		t.Errorf("signal to %s: %+v, want %s with %q", target, a, want, reason)
	}
}

const signalStep = `
[[step.q]]
kind = "wait"
description = "Waiting for the next batch device test"
timeout = "24h"
until = {
  signal = true,
}
`

// A release passes the waiting step, which shows as waiting on until =
// "signal", and a second signal is refused, as the step has settled. A
// failure fails it at once, with its text as the reason.
func TestASignalReleasesOrFailsTheWaitingStep(t *testing.T) {
	for _, tt := range []struct {
		name    string
		fail    bool
		message string
	}{
		{name: "release", message: "batch 12 tested"},
		{name: "failure", fail: true, message: "the device test failed on batch 12"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			sig := engine.NewSignals()
			att := &shower{shown: func(w engine.Wait) {
				if w.Until != spec.UntilSignal || w.Step != "q" {
					t.Errorf("wait shown %+v", w)
				}
				send(t, sig, "q", tt.fail, tt.message, engine.SignalTaken, "")
				send(t, sig, "q", false, "", engine.SignalRefused, "it has settled")
			}}
			r := runSignalled(t, signalStep, sig, att, Runners())
			q := r.st.get("q")
			if shown, ended := att.count(); shown != 1 || ended != 1 {
				t.Errorf("%d waits shown and %d ended, want one", shown, ended)
			}
			if tt.fail {
				if r.code == 0 || q.Status != engine.Failed || !strings.HasSuffix(q.Error, ": "+tt.message) {
					t.Fatalf("exit %d: %+v, want failed with %q", r.code, q, tt.message)
				}
			} else if r.code != 0 || q.Status != engine.Passed {
				t.Fatalf("exit %d: %+v\n%s", r.code, q, r.output)
			}
			if !strings.Contains(r.output, tt.message) {
				t.Errorf("output %q names no signal", r.output)
			}
			send(t, sig, "q", false, "", engine.SignalRefused, "the run has ended")
			if entries, _ := os.ReadDir(filepath.Join(r.runDir, "signals")); len(entries) != 0 {
				t.Errorf("the run folder still marks the settled wait: %v", entries)
			}
		})
	}
}

// A run no signal can reach, as a looprail step's run is, still waits on a
// signal wait, until its timeout, as LRP-0044 has only a signal, the
// timeout or a stop end the wait, and its retries wait again.
func TestASignalWaitNoSignalCanReachWaitsUntilItsTimeout(t *testing.T) {
	runners := Runners()
	runners[spec.KindWait] = Wait{within: func(ctx context.Context, _ time.Duration) (context.Context, context.CancelFunc) {
		return context.WithTimeoutCause(ctx, 20*time.Millisecond, errTimedOut)
	}}
	att := &shower{}
	r := runSignalled(t, signalStep+"retries = 1\n", nil, att, runners)
	if q := r.st.get("q"); r.code == 0 || q.Status != engine.Failed || !strings.Contains(q.Error, "until.signal: no signal came; timed out after 24h") {
		t.Fatalf("exit %d: %+v\n%s", r.code, q, r.output)
	}
	if shown, _ := att.count(); shown != 2 {
		t.Errorf("%d waits shown, want an attempt and its retry", shown)
	}
	if !strings.Contains(r.output, "no signal can reach this step") {
		t.Errorf("output %q", r.output)
	}
	if entries, _ := os.ReadDir(filepath.Join(r.runDir, "signals")); len(entries) != 0 {
		t.Errorf("the run folder marks a wait no signal can reach: %v", entries)
	}
}

// A failure signal taken as the attempt's time runs out fails the step
// with its text, as its sender was told it was taken, and not as timed out.
func TestAFailureSignalTakenAtTheTimeoutFailsWithItsText(t *testing.T) {
	runners := Runners()
	runners[spec.KindWait] = Wait{within: func(ctx context.Context, _ time.Duration) (context.Context, context.CancelFunc) {
		return context.WithTimeoutCause(ctx, 0, errTimedOut)
	}}
	sig := engine.NewSignals()
	att := &shower{shown: func(engine.Wait) {
		send(t, sig, "q", true, "the device test failed", engine.SignalTaken, "")
	}}
	r := runSignalled(t, signalStep, sig, att, runners)
	if q := r.st.get("q"); r.code == 0 || q.Status != engine.Failed || !strings.HasSuffix(q.Error, "the device test failed") {
		t.Fatalf("exit %d: %+v\n%s", r.code, q, r.output)
	}
}

// A signal sent before the step starts is refused and not kept: the step
// then waits, takes nothing, and fails as timed out on each attempt. A
// failure signal fails an attempt at once, and the next waits for a new
// signal, which a release passes.
func TestASignalWaitTakesOnlySignalsSentWhileItWaits(t *testing.T) {
	runners := Runners()
	runners[spec.KindWait] = Wait{within: func(ctx context.Context, _ time.Duration) (context.Context, context.CancelFunc) {
		return context.WithTimeoutCause(ctx, 20*time.Millisecond, errTimedOut)
	}}
	const retried = `
[[step.q]]
kind = "wait"
description = "CI on the pull request"
timeout = "90m"
retries = 1
until = { signal = true }
`
	sig := engine.NewSignals()
	att := &shower{}
	f, err := spec.Parse([]byte("[metadata]\nspec_version = \""+spec.Version+"\"\nname = \"t\"\n"+retried), spec.Source{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	sig.Open(f, nil)
	send(t, sig, "q", false, "too soon", engine.SignalRefused, "has not started to wait")
	r := runSignalled(t, retried, sig, att, runners)
	if q := r.st.get("q"); r.code == 0 || q.Status != engine.Failed || !strings.Contains(q.Error, "until.signal: no signal came; timed out after 90m") {
		t.Fatalf("exit %d: %+v", r.code, q)
	}
	if shown, _ := att.count(); shown != 2 {
		t.Errorf("%d waits shown, want an attempt and its retry", shown)
	}

	sig = engine.NewSignals()
	n := 0
	att = &shower{shown: func(engine.Wait) {
		n++
		if n == 1 {
			send(t, sig, "q", true, "the first job failed", engine.SignalTaken, "")
			return
		}
		send(t, sig, "q", false, "", engine.SignalTaken, "")
	}}
	r = runSignalled(t, retried, sig, att, Runners())
	if q := r.st.get("q"); r.code != 0 || q.Status != engine.Passed || n != 2 {
		t.Fatalf("exit %d after %d waits: %+v\n%s", r.code, n, q, r.output)
	}
	if !strings.Contains(r.output, "q attempt 1 of 2 failed; trying again") {
		t.Errorf("output %q", r.output)
	}
}

// A signal sent once the run stopped, to the step that was waiting, is kept
// in the run folder, and a later one replaces it. The resume applies the
// last one before the step waits again; with none kept, the step goes back
// to waiting for a new signal.
func TestASignalKeptForAStoppedRunIsAppliedOnResume(t *testing.T) {
	work, unit, runDir := t.TempDir(), t.TempDir(), t.TempDir()
	f, err := spec.Parse([]byte("[metadata]\nspec_version = \""+spec.Version+"\"\nname = \"t\"\n"+signalStep), spec.Source{Dir: work})
	if err != nil {
		t.Fatal(err)
	}
	task := func(sig *engine.Signals, att engine.Attention, resume bool) *engine.Task {
		return &engine.Task{Step: f.Steps[0], File: f, Dir: unit, RunDir: runDir, Cwd: work, Output: io.Discard, Resume: resume, Loop: 1, Signals: sig, Attention: att}
	}
	keep := func(s engine.Signal) engine.SignalAnswer { return rundir.KeepSignal(runDir, s) }
	stop := func(resume bool) *engine.Signals {
		t.Helper()
		sig := engine.NewSignals()
		sig.Open(f, keep)
		ctx, cancel := context.WithCancel(context.Background())
		if res := (Wait{}).Run(ctx, task(sig, &shower{shown: func(engine.Wait) { cancel() }}, resume)); res.Err == nil {
			t.Fatal("a stopped wait passed")
		}
		sig.End(true)
		return sig
	}

	sig := stop(false)
	send(t, sig, "q", true, "the device test failed", engine.SignalKept, "")
	send(t, sig, "q", false, "batch 12 tested", engine.SignalReplaced, "")

	att := &shower{}
	sig = engine.NewSignals()
	sig.Open(f, keep)
	if res := (Wait{}).Run(context.Background(), task(sig, att, true)); res.Err != nil {
		t.Fatalf("the resume did not apply the last signal kept, a release: %v", res.Err)
	}
	send(t, sig, "q", false, "", engine.SignalRefused, "it has settled")
	if _, err := os.Stat(filepath.Join(runDir, "signals", "q.json")); err == nil {
		t.Error("the signal kept outlived its resume")
	}

	stop(false)
	sig = engine.NewSignals()
	sig.Open(f, keep)
	att = &shower{shown: func(engine.Wait) { send(t, sig, "q", true, "failed after the resume", engine.SignalTaken, "") }}
	if res := (Wait{}).Run(context.Background(), task(sig, att, true)); res.Err == nil || res.Err.Error() != "failed after the resume" {
		t.Fatalf("with none kept, the resumed step did not wait for a new signal: %v", res.Err)
	}
	if shown, _ := att.count(); shown != 1 {
		t.Errorf("%d waits shown on the resume, want one", shown)
	}
}

// A signal the step took as the run stopped, whose sender was told it was
// taken, is kept for the resume; when the run folder cannot keep it, the
// step's output says so, rather than the resume waiting with no trace.
func TestASignalThatCannotBeKeptAsTheRunStopsLeavesATrace(t *testing.T) {
	for _, tt := range []struct {
		name  string
		spoil func(signals string) error
	}{
		{"marking the wait", func(signals string) error { return os.WriteFile(signals, nil, 0o644) }},
		{"writing the signal", func(signals string) error { return os.MkdirAll(filepath.Join(signals, "q.json", "full"), 0o755) }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			runDir := t.TempDir()
			if err := tt.spoil(filepath.Join(runDir, "signals")); err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			task := &engine.Task{Step: &spec.Step{Name: "q", Kind: spec.KindWait}, RunDir: runDir, Output: &out, Signals: engine.NewSignals()}
			w := &signalWait{got: &engine.Signal{Step: "q", Message: "batch 12 tested"}}
			w.settle(task, engine.SignalStopped)
			if !strings.Contains(out.String(), "q: keeping the signal taken as the run stopped: ") {
				t.Errorf("output %q, want the signal that could not be kept", out.String())
			}
		})
	}
}
