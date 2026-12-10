package kinds

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// shower is an Attention that hears each wait shown and ended, and asks
// nobody. Each wait shown runs shown, as the world outside the run would.
type shower struct {
	mu    sync.Mutex
	waits []engine.Wait
	// updates are the waits shown anew, in order.
	updates []engine.Wait
	ended   int
	shown   func(engine.Wait)
}

func (s *shower) Ask(context.Context, engine.Question) (engine.Answer, error) {
	return engine.Answer{}, &engine.NobodyError{}
}

func (s *shower) ShowWait(w engine.Wait) engine.WaitShown {
	s.mu.Lock()
	s.waits = append(s.waits, w)
	s.mu.Unlock()
	if s.shown != nil {
		s.shown(w)
	}
	return engine.WaitShown{
		Update: func(w engine.Wait) {
			s.mu.Lock()
			s.updates = append(s.updates, w)
			s.mu.Unlock()
		},
		End: func() {
			s.mu.Lock()
			s.ended++
			s.mu.Unlock()
		},
	}
}

func (s *shower) count() (shown, ended int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.waits), s.ended
}

// A file wait shows as waiting for its description, passes once the file is
// written, and removes it on_success, so the loop back into it waits for a
// file written afresh.
func TestAFileWaitEndsWhenItsFileIsWrittenAndUsesItUp(t *testing.T) {
	work := t.TempDir()
	result := filepath.Join(work, ".looprail", "result.json")
	start := time.Now()
	att := &shower{}
	att.shown = func(engine.Wait) {
		if exists(result) {
			t.Errorf("the file of the last pass is still there as the wait begins")
		}
		go func() {
			time.Sleep(50 * time.Millisecond)
			os.MkdirAll(filepath.Dir(result), 0o755)
			os.WriteFile(result, []byte("{}"), 0o644)
		}()
	}
	r := runLooprailAsking(t, `
[[step.w]]
kind = "wait"
description = "Waiting for the device test"
cwd = "{{ inputs.work }}"
timeout = "1m"
until = { file = { path = ".looprail/result.json", delete_file = ["on_success"] } }

[[step.check]]
kind = "shell"
description = "Checks the result."
needs = ["w"]
cwd = "{{ inputs.work }}"
run = ["test ! -e .looprail/result.json", "`+countTo(2)+`"]
on_fail = "w"
max_loops = 1
`, map[string]any{"work": work}, att)
	if w := r.st.get("w"); r.code != 0 || w.Status != engine.Passed || w.Loops != 2 {
		t.Fatalf("exit %d: %+v\n%s", r.code, w, r.output)
	}
	shown, ended := att.count()
	if shown != 2 || ended != 2 {
		t.Fatalf("%d waits shown and %d ended, want one per loop", shown, ended)
	}
	w := att.waits[0]
	if w.Step != "w" || w.Item != nil || w.Description != "Waiting for the device test" || w.Until != spec.UntilFile || w.Since.IsZero() {
		t.Errorf("wait shown %+v", w)
	}
	if exists(result) {
		t.Errorf("the file is still there once the step passed")
	}
	if took := time.Since(start); took > backstop {
		t.Errorf("the run took %s: the waits looked only every %s, not on the change", took, backstop)
	}
}

// A file wait with no file fails as timed out on each attempt, makes
// retries + 1 of them, and then fails the step.
func TestAFileWaitWithNoFileTimesOutOnEachAttempt(t *testing.T) {
	work := t.TempDir()
	var mu sync.Mutex
	var limits []time.Duration
	runners := Runners()
	runners[spec.KindWait] = Wait{within: func(ctx context.Context, limit time.Duration) (context.Context, context.CancelFunc) {
		mu.Lock()
		limits = append(limits, limit)
		mu.Unlock()
		return context.WithTimeoutCause(ctx, 10*time.Millisecond, errTimedOut)
	}}
	att := &shower{}
	r := runLooprailWith(t, `
[[step.w]]
kind = "wait"
description = "Waiting for CI"
cwd = "{{ inputs.work }}"
timeout = "90m"
retries = 2
until = { file = "ci-done" }
`, map[string]any{"work": work}, att, runners)
	w := r.st.get("w")
	if r.code == 0 || w.Status != engine.Failed || !strings.Contains(w.Error, "timed out after 90m") || !strings.Contains(w.Error, "ci-done") {
		t.Fatalf("exit %d: %+v", r.code, w)
	}
	if shown, _ := att.count(); shown != 3 || len(limits) != 3 || limits[0] != 90*time.Minute {
		t.Errorf("%d waits shown, limits %v; want 3 attempts of 90m each", shown, limits)
	}
	if !strings.Contains(r.output, "w attempt 2 of 3 failed; trying again") {
		t.Errorf("output %q", r.output)
	}
	if w.Outcome != engine.TimedOut {
		t.Errorf("outcome %q, want timed_out", w.Outcome)
	}
	for i, s := range att.waits {
		if s.Attempt != i+1 || s.Attempts != 3 || s.Timeout != "90m" || s.TimeoutAt == nil || s.RetryAt != nil {
			t.Errorf("wait %d shown %+v", i, s)
		}
	}
}

// A resumed wait carries on the attempt under way with what is left of its
// timeout, keeps the attempts made, removes nothing, and ends at once on a
// file written while the run was stopped.
func TestAResumedFileWaitKeepsItsTimeAndAttempts(t *testing.T) {
	work, unit := t.TempDir(), t.TempDir()
	f, err := spec.Parse([]byte(`[metadata]
spec_version = "`+spec.Version+`"
name = "t"

[[step.w]]
kind = "wait"
description = "Waiting for the device"
timeout = "12h"
retries = 2
until = { file = { path = "done", delete_file = ["on_wait_start", "on_retry"] } }
`), spec.Source{Dir: work})
	if err != nil {
		t.Fatal(err)
	}
	writeProgress(filepath.Join(unit, progressFile), progress{Attempt: 2, Waited: 5 * time.Hour})
	var limit time.Duration
	wait := Wait{within: func(ctx context.Context, l time.Duration) (context.Context, context.CancelFunc) {
		limit = l
		return context.WithCancel(ctx)
	}}
	task := func() *engine.Task {
		return &engine.Task{Step: f.Steps[0], File: f, Dir: unit, Cwd: work, Output: io.Discard, Resume: true, Loop: 1}
	}

	ctx, cancel := context.WithCancel(context.Background())
	att := &shower{shown: func(engine.Wait) { cancel() }}
	tk := task()
	tk.Attention = att
	if res := wait.Run(ctx, tk); res.Err == nil {
		t.Fatal("a stopped wait passed")
	}
	if limit != 7*time.Hour || att.waits[0].Since.After(time.Now().Add(-5*time.Hour)) {
		t.Errorf("limit %s, since %s; want 7h left of a wait that began 5h ago", limit, att.waits[0].Since)
	}
	if p := readProgress(filepath.Join(unit, progressFile)); p.Attempt != 2 || p.Waited < 5*time.Hour {
		t.Errorf("progress %+v once stopped again", p)
	}

	// Written while the run was stopped: the resume looks at once, and
	// removes nothing.
	os.WriteFile(filepath.Join(work, "done"), nil, 0o644)
	tk = task()
	tk.Attention = &shower{}
	if res := wait.Run(context.Background(), tk); res.Err != nil {
		t.Fatalf("the resumed wait failed: %v", res.Err)
	}
	if !exists(filepath.Join(work, "done")) {
		t.Error("the resume removed the file")
	}
	if exists(filepath.Join(unit, progressFile)) {
		t.Error("the progress outlived the step")
	}
}

// A fresh pass after an earlier one removes the file on_retry, so only a
// file written after the wait began ends it; a folder at the path fails the
// step and is left.
func TestOnRetryRemovesTheFileOfAnEarlierPassAndLeavesAFolder(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "done")
	os.WriteFile(path, nil, 0o644)
	fw := &fileWait{file: &spec.WaitFile{Path: "done", DeleteFile: []string{spec.DeleteOnRetry}}, path: path}
	if err := fw.begin(nil, false, false); err != nil || !exists(path) {
		t.Fatalf("the first pass removed the file, or failed: %v", err)
	}
	if err := fw.begin(nil, true, false); err != nil || exists(path) {
		t.Fatalf("a later pass left the file, or failed: %v", err)
	}
	if err := fw.begin(nil, true, false); err != nil {
		t.Errorf("a file already gone is an error: %v", err)
	}
	os.Mkdir(path, 0o755)
	if err := fw.begin(nil, true, false); err == nil || !strings.Contains(err.Error(), "is a folder") || !exists(path) {
		t.Errorf("err %v, want the folder left and the step failed", err)
	}
}

// A waiting step holds no slot of [limits] or of the kind limits: the one
// shell slot of each goes to the step that writes the file it waits for.
func TestAWaitingStepHoldsNoSlot(t *testing.T) {
	work := t.TempDir()
	f, err := spec.Parse([]byte(`[metadata]
spec_version = "`+spec.Version+`"
name = "t"

[limits.shell]
max_parallel = 1

[[step.w]]
kind = "wait"
description = "Waiting for the writer"
cwd = "`+work+`"
timeout = "30s"
until = { file = "done" }

[[step.write]]
kind = "shell"
description = "Writes the file once the wait began."
cwd = "`+work+`"
run = ["sleep 0.2", "touch done"]
`), spec.Source{Dir: work})
	if err != nil {
		t.Fatal(err)
	}
	st := &states{}
	limits := map[string]int{}
	for _, k := range spec.KindLimitKeys {
		limits[k] = 1
	}
	e := &engine.Engine{File: f, Runners: Runners(), Observer: st, Attention: &shower{}, RunDir: t.TempDir(), Output: io.Discard,
		Limits: map[string]int{"shell": 1}, KindSlots: &engine.KindSlots{Dir: t.TempDir(), Limits: limits}}
	if code := e.Run(context.Background()); code != 0 || st.get("w").Status != engine.Passed {
		t.Fatalf("exit %d: %+v %+v", code, st.get("w"), st.get("write"))
	}
}
