package kinds

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// A command wait blocks while its command does, shows as waiting for its
// description on until = "command", holds no shell slot, so the one slot
// goes to the step that ends the wait, and passes with the outputs its
// command wrote. Its commands get the outputs and state files, and no
// state updates file.
func TestACommandWaitPassesWithItsOutputsAndHoldsNoSlot(t *testing.T) {
	work := t.TempDir()
	f, err := spec.Parse([]byte(`[metadata]
spec_version = "`+spec.Version+`"
name = "t"

[limits.shell]
max_parallel = 1

[[step.ci]]
kind = "wait"
description = "CI on the pull request"
cwd = "`+work+`"
timeout = "30s"
until = { command = [
  "while [ ! -f done ]; do sleep 0.02; done",
  "test -n \"$LOOPRAIL_STATE\" && test -d \"$LOOPRAIL_CURRENT_RUN_DIR\" && test -z \"$LOOPRAIL_STATE_UPDATES\" && echo pr=7 >> \"$LOOPRAIL_OUTPUTS\"",
] }

[step.ci.outputs]
pr = { description = "The pull request.", schema = { type = "integer" } }

[[step.push]]
kind = "shell"
description = "Ends CI once the wait began."
cwd = "`+work+`"
run = ["sleep 0.2", "touch done"]
`), spec.Source{Dir: work})
	if err != nil {
		t.Fatal(err)
	}
	st := &states{}
	att := &shower{}
	limits := map[string]int{}
	for _, k := range spec.KindLimitKeys {
		limits[k] = 1
	}
	e := &engine.Engine{File: f, Runners: Runners(), Observer: st, Attention: att, RunDir: t.TempDir(), Output: io.Discard,
		Limits: map[string]int{"shell": 1}, KindSlots: &engine.KindSlots{Dir: t.TempDir(), Limits: limits}}
	if code := e.Run(context.Background()); code != 0 {
		t.Fatalf("exit %d: %+v %+v", code, st.get("ci"), st.get("push"))
	}
	if ci := st.get("ci"); ci.Status != engine.Passed || ci.Outputs["pr"] != int64(7) {
		t.Errorf("ci %+v, want passed with pr = 7", ci)
	}
	if shown, ended := att.count(); shown != 1 || ended != 1 {
		t.Fatalf("%d waits shown and %d ended, want one", shown, ended)
	}
	if w := att.waits[0]; w.Step != "ci" || w.Description != "CI on the pull request" || w.Until != spec.UntilCommand || w.Since.IsZero() {
		t.Errorf("wait shown %+v", w)
	}
}

// A command that exits 1 fails the attempt at once, naming it, and the
// commands after it do not run. Each attempt runs the list again from the
// first, and on_fail applies only after the last attempt.
func TestACommandWaitFailsAtOnceOnAnExitAndLoopsAfterTheLastAttempt(t *testing.T) {
	work := t.TempDir()
	start := time.Now()
	r := runLooprailAsking(t, `
[[step.prep]]
kind = "shell"
description = "Counts the loops."
cwd = "{{ inputs.work }}"
run = ["echo loop >> loops"]

[[step.ci]]
kind = "wait"
description = "CI on the pull request"
needs = ["prep"]
cwd = "{{ inputs.work }}"
timeout = "1m"
retries = 1
on_fail = "prep"
max_loops = 1
until = { command = ["echo ran >> ran", "exit 1", "touch never"] }
`, map[string]any{"work": work}, &shower{})
	ci := r.st.get("ci")
	if r.code == 0 || ci.Status != engine.Failed || !strings.Contains(ci.Error, "until.command[1] (exit 1) exited 1") {
		t.Fatalf("exit %d: %+v\n%s", r.code, ci, r.output)
	}
	if b, _ := os.ReadFile(filepath.Join(work, "loops")); string(b) != "loop\nloop\n" {
		t.Errorf("prep ran %q, want once and once more for the loop", b)
	}
	if b, _ := os.ReadFile(filepath.Join(work, "ran")); strings.Count(string(b), "ran") != 4 {
		t.Errorf("the first command ran %q, want 2 attempts in each of 2 loops", b)
	}
	if exists(filepath.Join(work, "never")) {
		t.Error("a command after the one that failed ran")
	}
	if took := time.Since(start); took > 30*time.Second {
		t.Errorf("the run took %s: the attempts waited for their timeout", took)
	}
}

// A command still running at the timeout is stopped as a timed-out shell
// command is, and the attempt fails as timed out, naming it.
func TestACommandWaitStopsItsCommandAtTheTimeout(t *testing.T) {
	work := t.TempDir()
	runners := Runners()
	runners[spec.KindWait] = Wait{grace: 10 * time.Millisecond, within: func(ctx context.Context, _ time.Duration) (context.Context, context.CancelFunc) {
		return context.WithTimeoutCause(ctx, 100*time.Millisecond, errTimedOut)
	}}
	start := time.Now()
	r := runLooprailWith(t, `
[[step.ci]]
kind = "wait"
description = "CI on the pull request"
cwd = "{{ inputs.work }}"
timeout = "90m"
until = { command = ["sleep 30", "touch never"] }
`, map[string]any{"work": work}, &shower{}, runners)
	ci := r.st.get("ci")
	if r.code == 0 || ci.Status != engine.Failed || !strings.Contains(ci.Error, "until.command[0] (sleep 30) timed out after 90m") {
		t.Fatalf("exit %d: %+v", r.code, ci)
	}
	if exists(filepath.Join(work, "never")) {
		t.Error("a command after the timed-out one ran")
	}
	if took := time.Since(start); took > 20*time.Second {
		t.Errorf("the run took %s: the command was not stopped", took)
	}
}

// A declared output the commands do not write fails the step as on a shell
// step, with no retry, as none would write it either.
func TestACommandWaitMissingAnOutputFails(t *testing.T) {
	work := t.TempDir()
	r := runLooprailAsking(t, `
[[step.ci]]
kind = "wait"
description = "CI on the pull request"
cwd = "{{ inputs.work }}"
retries = 2
until = { command = ["echo ran >> ran"] }

[step.ci.outputs]
pr = { description = "The pull request.", schema = { type = "integer" } }
`, map[string]any{"work": work}, &shower{})
	ci := r.st.get("ci")
	if r.code == 0 || ci.Status != engine.Failed || !strings.Contains(ci.Error, "pr") {
		t.Fatalf("exit %d: %+v", r.code, ci)
	}
	if b, _ := os.ReadFile(filepath.Join(work, "ran")); string(b) != "ran\n" {
		t.Errorf("the command ran %q, want once", b)
	}
}

// A run stopped while the second of two commands runs, then resumed, runs
// only the second again, and keeps the outputs the first wrote.
func TestAResumedCommandWaitRunsOnlyTheCommandUnderWayAgain(t *testing.T) {
	work := t.TempDir()
	f, err := spec.Parse([]byte(`[metadata]
spec_version = "`+spec.Version+`"
name = "t"

[[step.ci]]
kind = "wait"
description = "CI on the pull request"
cwd = "`+work+`"
until = { command = [
  "echo first >> ran; echo pr=7 >> \"$LOOPRAIL_OUTPUTS\"",
  "echo second >> ran; while [ ! -f pass ]; do sleep 0.02; done",
] }

[step.ci.outputs]
pr = { description = "The pull request.", schema = { type = "integer" } }
`), spec.Source{Dir: work})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	sv := &allSaves{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		for ctx.Err() == nil {
			if b, _ := os.ReadFile(filepath.Join(work, "ran")); strings.Contains(string(b), "second") {
				cancel()
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
	e := &engine.Engine{File: f, Inputs: map[string]any{}, Runners: Runners(), Observer: &states{}, Attention: &shower{}, RunDir: dir, Output: io.Discard, Checkpoints: sv}
	if code := e.Run(ctx); code == 0 {
		t.Fatal("the stopped run passed")
	}
	sv.mu.Lock()
	last := sv.all[len(sv.all)-1]
	sv.mu.Unlock()
	if c := last.Steps["ci"]; c == nil || !c.Active || c.Units["step"] == nil || len(c.Units["step"].Commands) != 1 {
		t.Fatalf("the checkpoint holds %+v, want ci active with until.command[0] done", c)
	}

	if err := os.WriteFile(filepath.Join(work, "pass"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	st := &states{}
	e = &engine.Engine{File: f, Inputs: map[string]any{}, Runners: Runners(), Observer: st, Attention: &shower{}, RunDir: dir, Output: io.Discard, Resume: &last, Checkpoints: &allSaves{}}
	if code := e.Run(context.Background()); code != 0 {
		t.Fatalf("resume: exit %d: %+v", code, st.get("ci"))
	}
	if b, _ := os.ReadFile(filepath.Join(work, "ran")); string(b) != "first\nsecond\nsecond\n" {
		t.Errorf("the commands ran %q, want the second alone again", b)
	}
	if ci := st.get("ci"); ci.Outputs["pr"] != int64(7) {
		t.Errorf("ci %+v, want the output the first command wrote before the stop", ci)
	}
}

// A command wait's checkpoint keeps and forgets the commands that exited 0
// as a shell step's does: a retry forgets them, and the last attempt's
// failure keeps them. The saves before the first command exits are left out.
func TestACommandWaitCheckpointsItsCommandsAsAShellStepDoes(t *testing.T) {
	units := func(step string) []string {
		work := t.TempDir()
		f, err := spec.Parse([]byte(`[metadata]
spec_version = "`+spec.Version+`"
name = "t"

[[step.a]]
description = "CI on the pull request"
cwd = "`+work+`"
retries = 1
`+step+`
`), spec.Source{Dir: work})
		if err != nil {
			t.Fatal(err)
		}
		saves := &unitSaves{}
		e := &engine.Engine{File: f, Inputs: map[string]any{}, Runners: Runners(), Observer: &states{}, Attention: &shower{}, RunDir: t.TempDir(), Output: io.Discard, Checkpoints: saves}
		if code := e.Run(context.Background()); code == 0 {
			t.Fatal("the run passed; the second command fails")
		}
		saves.mu.Lock()
		defer saves.mu.Unlock()
		var seen []string
		for _, s := range saves.seen {
			if (len(seen) == 0 && s != "none") || (len(seen) > 0 && seen[len(seen)-1] != s) {
				seen = append(seen, s)
			}
		}
		return seen
	}
	shell := units(`kind = "shell"
run = ["true", "false"]`)
	wait := units(`kind = "wait"
until = { command = ["true", "false"] }`)
	if want := []string{"[0] ", "none", "[0] "}; !slices.Equal(shell, want) {
		t.Fatalf("the shell step's checkpoint went %q, want %q", shell, want)
	}
	if !slices.Equal(wait, shell) {
		t.Errorf("the wait step's checkpoint went %q, want %q as the shell step's", wait, shell)
	}
}
