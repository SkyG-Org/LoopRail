package cli

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/SkyG-Org/LoopRail/looprail/internal/run/engine"
	"github.com/SkyG-Org/LoopRail/looprail/internal/run/flow"
	"github.com/SkyG-Org/LoopRail/looprail/internal/run/supervisor"
	"github.com/SkyG-Org/LoopRail/looprail/internal/spec"
	"github.com/SkyG-Org/LoopRail/looprail/internal/telemetry"
	"github.com/SkyG-Org/LoopRail/looprail/internal/telemetry/telemetrytest"
)

// runEnd is the one run_end event the test's runs queued.
func runEnd(t *testing.T) map[string]any {
	t.Helper()
	evs := eventsNamed(queued(t), "run_end")
	if len(evs) != 1 {
		t.Fatalf("%d run_end events, want 1: %v", len(evs), evs)
	}
	return evs[0]
}

func stdRun(t *testing.T, args ...string) (int, string) {
	t.Helper()
	code, stdout, stderr := runCLI(t, append([]string{"run", "--std"}, args...)...)
	return code, stderr + stdout
}

func wantFields(t *testing.T, ev map[string]any, want map[string]any) {
	t.Helper()
	for k, v := range want {
		if got := ev[k]; !reflect.DeepEqual(got, v) {
			t.Errorf("%s = %#v, want %#v (event %v)", k, got, v, ev)
		}
	}
}

const tinyLooprail = `
[metadata]
spec_version = "0.1.0"
name = "zebraloop"
description = "A small looprail."

[inputs.static]
word = { type = "string", description = "A word." }

[[step.zebrawrite]]
kind = "shell"
description = "Writes the word."
run = ["echo {{ inputs.word }}"]

[[step.zebracheck]]
kind = "shell-gate"
description = "Checks."
needs = ["zebrawrite"]
run = ["true"]
accept_exit = [0]
`

func TestRunEndOfAStdRun(t *testing.T) {
	telemetryOn(t)
	wf := writeLooprail(t, tinyLooprail)
	if code, stderr := stdRun(t, "--dir", filepath.Join(t.TempDir(), "run"), wf, `{"word":"inputvalue42"}`); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	ev := runEnd(t)
	wantFields(t, ev, map[string]any{
		"via": "std", "mode": "fresh", "outcome": "passed", "exit": 0.0,
		"steps":        map[string]any{"shell": 1.0, "shell-gate": 1.0},
		"gate_rejects": 0.0, "loops_used": 0.0, "loops_exhausted": false, "nested": 0.0,
	})
	if _, ok := ev["ms"].(float64); !ok {
		t.Errorf("ms is %#v", ev["ms"])
	}
	if errs := eventsNamed(queued(t), "error"); len(errs) != 0 {
		t.Errorf("a passed run queued errors: %v", errs)
	}
	noContent(t, wf, "zebraloop", "zebrawrite", "zebracheck", "inputvalue42")
}

// noContent fails when any queued event holds one of the words.
func noContent(t *testing.T, words ...string) {
	t.Helper()
	telemetry.WaitForTest()
	b, err := json.Marshal(telemetrytest.Queued(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range words {
		if strings.Contains(string(b), w) {
			t.Errorf("an event holds %q: %s", w, b)
		}
	}
}

func TestRunEndViaMCPKeepsTheVariableFromTheSteps(t *testing.T) {
	telemetryOn(t)
	t.Setenv(telemetry.EnvVia, string(telemetry.ViaMCP))
	dir := t.TempDir()
	shellEnv, agentEnv := filepath.Join(dir, "shell.env"), filepath.Join(dir, "agent.env")
	writeFile(t, filepath.Join(dir, "brief.md"), "Do it.\n")
	wf := filepath.Join(dir, "wf.toml")
	writeFile(t, wf, fmt.Sprintf(`
[metadata]
spec_version = "0.1.0"
name = "zebraloop"
description = "Prints the env."

[[step.zebraenv]]
kind = "shell"
description = "Prints the env."
run = ["env > %s"]

[[step.zebraagent]]
kind = "agent"
description = "Runs an agent."
agent = { command = %s }
brief = "brief.md"
`, shellEnv, agentVector(t, "-env-file", agentEnv, "-reply", `{}`)))
	if code, stderr := stdRun(t, "--dir", filepath.Join(t.TempDir(), "run"), wf, "{}"); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	ev := runEnd(t)
	wantFields(t, ev, map[string]any{
		"via": "mcp", "outcome": "passed",
		"steps":     map[string]any{"shell": 1.0, "agent": 1.0},
		"harnesses": []any{"custom"},
	})
	for _, file := range []string{shellEnv, agentEnv} {
		env, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("the step wrote no env: %v", err)
		}
		if bytes.Contains(env, []byte(telemetry.EnvVia+"=")) {
			t.Errorf("%s holds %s:\n%s", filepath.Base(file), telemetry.EnvVia, env)
		}
		if !bytes.Contains(env, []byte("HOME=")) {
			t.Errorf("%s is not an env:\n%s", filepath.Base(file), env)
		}
	}
	noContent(t, "zebraloop", "zebraenv", "zebraagent", dir, "TestFakeAgent")
}

func TestRunEndCountsLooprailSteps(t *testing.T) {
	telemetryOn(t)
	child := writeChild(t, t.TempDir(), `
[metadata]
spec_version = "0.1.0"
name = "zebrachild"

[[step.inner]]
kind = "shell"
description = "Runs inner."
run = ["true"]
`)
	wf := writeLooprail(t, fmt.Sprintf(`
[metadata]
spec_version = "0.1.0"
name = "zebraparent"

[[step.zebrarun]]
kind = "looprail"
description = "Runs the child."
looprail = %q
`, child))
	if code, stderr := stdRun(t, "--dir", filepath.Join(t.TempDir(), "run"), wf, "{}"); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	wantFields(t, runEnd(t), map[string]any{
		"outcome": "passed", "nested": 1.0, "steps": map[string]any{"looprail": 1.0},
	})
	noContent(t, "zebrachild", "zebraparent", "zebrarun", "child.toml")
}

func gateLooprail(t *testing.T, gate string, maxLoops int) string {
	t.Helper()
	work := t.TempDir()
	return writeLooprail(t, fmt.Sprintf(`
[metadata]
spec_version = "0.1.0"
name = "gated"

[[step.work]]
kind = "shell"
description = "Adds a line."
run = ["echo x >> %[1]s/count"]

[[step.check]]
kind = "shell-gate"
description = "Checks the lines."
needs = ["work"]
run = [%[2]q]
accept_exit = [0]
on_fail = "work"
max_loops = %[3]d
`, work, strings.ReplaceAll(gate, "COUNT", work+"/count"), maxLoops))
}

func TestRunEndCountsGateRejectsAndLoops(t *testing.T) {
	telemetryOn(t)
	wf := gateLooprail(t, "test $(wc -l < COUNT) -ge 2", 3)
	if code, stderr := stdRun(t, "--dir", filepath.Join(t.TempDir(), "run"), wf, "{}"); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	wantFields(t, runEnd(t), map[string]any{
		"outcome": "passed", "gate_rejects": 1.0, "loops_used": 1.0, "loops_exhausted": false,
	})
}

func TestRunEndOfLoopsUsedUp(t *testing.T) {
	telemetryOn(t)
	wf := gateLooprail(t, "false", 1)
	if code, _ := stdRun(t, "--dir", filepath.Join(t.TempDir(), "run"), wf, "{}"); code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	wantFields(t, runEnd(t), map[string]any{
		"outcome": "failed", "exit": 1.0, "failed_kind": "shell-gate",
		"gate_rejects": 2.0, "loops_used": 1.0, "loops_exhausted": true,
	})
	errs := eventsNamed(queued(t), "error")
	if len(errs) != 1 {
		t.Fatalf("errors %v, want one step_failed", errs)
	}
	wantFields(t, errs[0], map[string]any{"class": "step_failed", "where": "run", "kind": "shell-gate"})
}

func TestRunEndOfAContinuedRun(t *testing.T) {
	telemetryOn(t)
	work := t.TempDir()
	marker := filepath.Join(work, "ready")
	wf := writeLooprail(t, fmt.Sprintf(`
[metadata]
spec_version = "0.1.0"
name = "resumed"

[[step.first]]
kind = "shell"
description = "Passes."
run = ["true"]

[[step.second]]
kind = "shell"
description = "Waits for the marker."
needs = ["first"]
run = ["test -f %s"]
`, marker))
	dir := filepath.Join(t.TempDir(), "run")
	if code, _ := stdRun(t, "--dir", dir, wf, "{}"); code != 1 {
		t.Fatalf("first run exit %d, want 1", code)
	}
	wantFields(t, runEnd(t), map[string]any{"mode": "fresh", "outcome": "failed", "failed_kind": "shell"})
	writeFile(t, marker, "")
	if code, stderr := stdRun(t, "--continue", "--dir", dir, wf, "{}"); code != 0 {
		t.Fatalf("continued run exit %d: %s", code, stderr)
	}
	evs := eventsNamed(queued(t), "run_end")
	if len(evs) != 2 {
		t.Fatalf("%d run_end events, want 2", len(evs))
	}
	wantFields(t, evs[1], map[string]any{"mode": "continue", "outcome": "passed", "exit": 0.0})
}

// TestRunEndOfAContinuedGate checks a continued run counts only its own
// loops and rejects, while max_loops spans both.
func TestRunEndOfAContinuedGate(t *testing.T) {
	telemetryOn(t)
	marker := filepath.Join(t.TempDir(), "ready")
	wf := gateLooprail(t, "test -f "+marker, 1)
	dir := filepath.Join(t.TempDir(), "run")
	if code, _ := stdRun(t, "--dir", dir, wf, "{}"); code != 1 {
		t.Fatalf("first run exit %d, want 1", code)
	}
	wantFields(t, runEnd(t), map[string]any{
		"mode": "fresh", "outcome": "failed", "gate_rejects": 2.0, "loops_used": 1.0, "loops_exhausted": true,
	})
	writeFile(t, marker, "")
	if code, stderr := stdRun(t, "--continue", "--dir", dir, wf, "{}"); code != 0 {
		t.Fatalf("continued run exit %d: %s", code, stderr)
	}
	evs := eventsNamed(queued(t), "run_end")
	if len(evs) != 2 {
		t.Fatalf("%d run_end events, want 2", len(evs))
	}
	wantFields(t, evs[1], map[string]any{
		"mode": "continue", "outcome": "passed", "gate_rejects": 0.0, "loops_used": 0.0, "loops_exhausted": false,
	})
}

// TestRunEndOfAnAheadGateThatRanOut checks a gate whose rejection goes
// ahead, and runs out of loops, leaves a run that passes with no
// loops_exhausted.
func TestRunEndOfAnAheadGateThatRanOut(t *testing.T) {
	telemetryOn(t)
	wf := writeLooprail(t, `
[metadata]
spec_version = "0.1.0"
name = "ahead"

[[step.check]]
kind = "shell-gate"
description = "Always rejects."
run = ["false"]
accept_exit = [0]
on_fail = "fix"
max_loops = 1

[[step.fix]]
kind = "shell"
description = "Passes."
needs = ["check"]
run = ["true"]
`)
	if code, stderr := stdRun(t, "--dir", filepath.Join(t.TempDir(), "run"), wf, "{}"); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	wantFields(t, runEnd(t), map[string]any{
		"outcome": "passed", "gate_rejects": 2.0, "loops_used": 1.0, "loops_exhausted": false,
	})
}

// TestRunEndOfAPersonsStop checks a run a person stopped is cancelled, with
// no failed_kind and no step_failed.
func TestRunEndOfAPersonsStop(t *testing.T) {
	telemetryOn(t)
	wf := writeLooprail(t, e2eLooprail)
	inputs, _ := json.Marshal(map[string]any{"title": "x", "work": t.TempDir()})
	s := start(t, nil, "run", "--std", "--dir", filepath.Join(t.TempDir(), "run"), wf, string(inputs))
	s.want(s.until(), map[string]any{"event": "question", "step": "approve"})
	s.send(`{"answer":"approve","text":"stop"}`)
	if code := s.exit(); code != 1 {
		t.Fatalf("exit %d", code)
	}
	ev := runEnd(t)
	wantFields(t, ev, map[string]any{"outcome": "cancelled", "exit": 1.0, "loops_exhausted": false})
	if _, ok := ev["failed_kind"]; ok {
		t.Errorf("a stopped run has failed_kind: %v", ev)
	}
	if errs := eventsNamed(queued(t), "error"); len(errs) != 0 {
		t.Errorf("a stopped run queued errors: %v", errs)
	}
}

func TestRunEndOfAnInvalidFile(t *testing.T) {
	telemetryOn(t)
	wf := writeLooprail(t, `
[metadata]
spec_version = "0.1.0"
name = "zebrabad"

[limits.shell]
max_parallel = 0

[[step.zebrastep]]
kind = "shell"
description = "Runs."
run = ["true"]
`)
	if code, _ := stdRun(t, wf, "{}"); code != 2 {
		t.Fatalf("exit %d, want 2", code)
	}
	wantFields(t, runEnd(t), map[string]any{"outcome": "not_started", "exit": 2.0})
	errs := eventsNamed(queued(t), "error")
	if len(errs) != 1 {
		t.Fatalf("errors %v, want one invalid_file", errs)
	}
	wantFields(t, errs[0], map[string]any{"class": "invalid_file", "where": "run", "rule": "limit-low"})
	noContent(t, "zebrabad", "zebrastep", wf)
}

func TestRunErrorsOfBadArguments(t *testing.T) {
	telemetryOn(t)
	wf := writeLooprail(t, tinyLooprail)
	if code, _ := stdRun(t, wf, "not json"); code != 2 {
		t.Fatalf("exit %d, want 2", code)
	}
	wantFields(t, runEnd(t), map[string]any{"outcome": "not_started", "exit": 2.0})
	if code, _, _ := runCLI(t, "run", "--std", "--force", wf); code != 2 {
		t.Fatalf("exit %d, want 2", code)
	}
	if code, _, _ := runCLI(t, "status", "--json", "--watch", "x"); code != 2 {
		t.Fatalf("exit %d, want 2", code)
	}
	if code, _, _ := runCLI(t, "status", filepath.Join(t.TempDir(), "nothing")); code != 2 {
		t.Fatalf("exit %d, want 2", code)
	}
	var got []string
	for _, e := range eventsNamed(queued(t), "error") {
		got = append(got, fmt.Sprint(e["class"], " ", e["where"]))
	}
	want := []string{"invalid_invocation run", "invalid_invocation run", "invalid_invocation status", "run_dir_unreadable status"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("errors %q, want %q", got, want)
	}
}

func TestRunErrorsOfAMissingFile(t *testing.T) {
	telemetryOn(t)
	if code, _ := stdRun(t, filepath.Join(t.TempDir(), "zebra.toml"), "{}"); code != 2 {
		t.Fatalf("exit %d, want 2", code)
	}
	wantFields(t, runEnd(t), map[string]any{"outcome": "not_started", "exit": 2.0})
	errs := eventsNamed(queued(t), "error")
	if len(errs) != 1 {
		t.Fatalf("errors %v, want one invalid_invocation", errs)
	}
	wantFields(t, errs[0], map[string]any{"class": "invalid_invocation", "where": "run"})
	noContent(t, "zebra")
}

func TestRunErrorsOfInputsThatNeverCame(t *testing.T) {
	telemetryOn(t)
	wf := writeLooprail(t, tinyLooprail)
	if code, _ := stdRun(t, "--dir", filepath.Join(t.TempDir(), "run"), wf); code != 2 {
		t.Fatalf("exit %d, want 2", code)
	}
	wantFields(t, runEnd(t), map[string]any{"outcome": "not_started", "exit": 2.0})
	errs := eventsNamed(queued(t), "error")
	if len(errs) != 1 {
		t.Fatalf("errors %v, want one invalid_invocation", errs)
	}
	wantFields(t, errs[0], map[string]any{"class": "invalid_invocation", "where": "run"})
}

func TestRunCancelledAtTheInputsIsNoError(t *testing.T) {
	telemetryOn(t)
	wf := writeLooprail(t, tinyLooprail)
	ctx, cancel := context.WithCancel(context.Background())
	s := startCtx(t, ctx, nil, "run", "--std", "--dir", filepath.Join(t.TempDir(), "run"), wf)
	s.want(s.until(), map[string]any{"event": "inputs"})
	cancel()
	if code := s.exit(); code != 2 {
		t.Fatalf("exit %d, want 2", code)
	}
	wantFields(t, runEnd(t), map[string]any{"outcome": "not_started", "exit": 2.0})
	if errs := eventsNamed(queued(t), "error"); len(errs) != 0 {
		t.Errorf("a cancelled run queued errors: %v", errs)
	}
}

// TestRunEndOfASIGTERMedSupervisedRun sends SIGTERM to a run an MCP server
// would have started, as its own process, and checks it is interrupted, not
// cancelled. It runs a few times, since the flag once raced the cancel.
func TestRunEndOfASIGTERMedSupervisedRun(t *testing.T) {
	wf := writeLooprail(t, `
[metadata]
spec_version = "0.1.0"
name = "waits"

[[step.ask]]
kind = "human"
description = "Waits for a person."
ask = "Go on?"
`)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			telemetryOn(t)
			cmd := exec.Command(self, "run", "--std", "--dir", filepath.Join(t.TempDir(), "run"), wf, "{}")
			cmd.Env = append(os.Environ(), asCLIEnv+"=1", supervisor.EnvKillAfter+"=1h")
			stdin, err := cmd.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			defer stdin.Close()
			stdout, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			var stderr lockedBuffer
			cmd.Stderr = &stderr
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			asked := make(chan bool, 1)
			go func() {
				sc := bufio.NewScanner(stdout)
				for sc.Scan() {
					if strings.Contains(sc.Text(), `"event":"question"`) {
						asked <- true
						io.Copy(io.Discard, stdout)
						return
					}
				}
				asked <- false
			}()
			ended := make(chan struct{})
			go func() {
				select {
				case <-ended:
				case <-time.After(30 * time.Second):
					cmd.Process.Kill()
				}
			}()
			defer close(ended)
			if !<-asked {
				cmd.Wait()
				t.Fatalf("the run asked nothing: %s", stderr.String())
			}
			if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
				t.Fatal(err)
			}
			if err := cmd.Wait(); err == nil {
				t.Fatalf("the run exited 0 after SIGTERM: %s", stderr.String())
			}
			wantFields(t, runEnd(t), map[string]any{"outcome": "interrupted"})
		})
	}
}

// TestStdRunPrintsNoNotice checks run --std never prints the notice, even
// when its stderr is a terminal.
func TestStdRunPrintsNoNotice(t *testing.T) {
	telemetryOn(t)
	telemetry.SetTerminalForTest(func(io.Writer) bool { return true })
	wf := writeLooprail(t, tinyLooprail)
	code, _, stderr := runCLI(t, "run", "--std", "--dir", filepath.Join(t.TempDir(), "run"), wf, `{"word":"w"}`)
	if code != 0 || strings.Contains(stderr, telemetry.NoticeText()) {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
}

var stamp = regexp.MustCompile(`"\d{4}-\d\d-\d\dT[0-9:.]+Z"`)

// TestTelemetryLeavesTheStdRunAlone runs the same looprail with telemetry
// off and on. Steps that run at once may report in either order, so the
// event lines are compared as a set, each line byte for byte.
func TestTelemetryLeavesTheStdRunAlone(t *testing.T) {
	wf := writeLooprail(t, tinyLooprail)
	dir := filepath.Join(t.TempDir(), "run")
	run := func() (int, []string, string) {
		var out, errOut bytes.Buffer
		code := Run(context.Background(), []string{"run", "--std", "--dir", dir, wf, `{"word":"w"}`}, strings.NewReader(""), &out, &errOut)
		lines := strings.Split(stamp.ReplaceAllString(out.String(), `"T"`), "\n")
		slices.Sort(lines)
		return code, lines, errOut.String()
	}
	offCode, off, offErr := run()
	telemetryOn(t)
	onCode, on, onErr := run()
	if len(eventsNamed(queued(t), "run_end")) != 1 {
		t.Fatal("the run with telemetry on queued no run_end")
	}
	if offCode != onCode || !slices.Equal(off, on) || offErr != onErr {
		t.Errorf("telemetry changed the run:\noff %d\n%s\n%s\non %d\n%s\n%s", offCode, strings.Join(off, "\n"), offErr, onCode, strings.Join(on, "\n"), onErr)
	}
}

func TestVia(t *testing.T) {
	for _, c := range []struct {
		opts runOptions
		want telemetry.Via
	}{
		{runOptions{}, telemetry.ViaTUI},
		{runOptions{viaMCP: true}, telemetry.ViaTUI},
		{runOptions{std: true}, telemetry.ViaStd},
		{runOptions{std: true, viaMCP: true}, telemetry.ViaMCP},
		{runOptions{web: true, viaMCP: true}, telemetry.ViaWeb},
		{runOptions{web2: true}, telemetry.ViaWeb2},
	} {
		if got := c.opts.via(); got != c.want {
			t.Errorf("%+v: %s, want %s", c.opts, got, c.want)
		}
	}
}

func TestHarnessName(t *testing.T) {
	for _, c := range []struct {
		provider string
		command  []string
		want     string
	}{
		{"", []string{"claude-agent-acp"}, "claude"},
		{"", []string{"/nix/store/abc/bin/codex-acp", "--flag"}, "codex"},
		{"", []string{"grok", "agent", "stdio"}, "grok"},
		{"", []string{"grok", "chat"}, "custom"},
		{"goose", nil, "goose"},
		{"claude", []string{"./my-wrapper"}, "custom"},
		{"mine", nil, "custom"},
	} {
		if got := harnessName(c.provider, c.command); got != c.want {
			t.Errorf("%q %q: %s, want %s", c.provider, c.command, got, c.want)
		}
	}
}

func TestRunOutcome(t *testing.T) {
	ran := []engine.StepState{{Name: "a", Kind: "shell", Status: engine.Failed}}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	t.Setenv(supervisor.EnvKillAfter, "1h")
	r, w := io.Pipe()
	gone, answers, stop := supervised(context.Background(), r, io.Discard, func() {})
	defer stop()
	w.Close()
	io.Copy(io.Discard, answers)
	for _, c := range []struct {
		name   string
		ctx    context.Context
		report flow.Report
		code   int
		want   telemetry.Outcome
	}{
		{"setup failed", context.Background(), flow.Report{}, 2, telemetry.OutcomeNotStarted},
		{"nothing ran", cancelled, flow.Report{Ran: true, Steps: []engine.StepState{{Status: engine.Pending}}}, 1, telemetry.OutcomeNotStarted},
		{"passed", context.Background(), flow.Report{Ran: true, Steps: ran}, 0, telemetry.OutcomePassed},
		{"failed", context.Background(), flow.Report{Ran: true, Steps: ran}, 1, telemetry.OutcomeFailed},
		{"signal", cancelled, flow.Report{Ran: true, Steps: ran}, 1, telemetry.OutcomeCancelled},
		{"a person's stop", context.Background(), flow.Report{Ran: true, Steps: ran, Stopped: true}, 1, telemetry.OutcomeCancelled},
		{"server gone", gone, flow.Report{Ran: true, Steps: ran}, 1, telemetry.OutcomeInterrupted},
	} {
		tel := &runTelemetry{report: c.report}
		if got := tel.outcome(c.ctx, c.code); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

func TestRunEndClassification(t *testing.T) {
	one := spec.Int(1)
	file := &spec.File{Steps: []*spec.Step{
		{Name: "gate", Kind: spec.KindShellGate, OnFail: "work", MaxLoops: &one},
		{Name: "work", Kind: spec.KindShell},
		{Name: "ask", Kind: spec.KindHuman},
	}}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	now := time.Now()
	work := engine.StepState{Name: "work", Kind: spec.KindShell, Status: engine.Passed, Finished: &now}
	for _, c := range []struct {
		name   string
		ctx    context.Context
		report flow.Report
		code   int
		want   telemetry.RunEndEvent
	}{
		{"a person's stop", context.Background(), flow.Report{Ran: true, Stopped: true, Steps: []engine.StepState{
			work, {Name: "ask", Kind: spec.KindHuman, Status: engine.Failed, Finished: &now},
		}}, 1, telemetry.RunEndEvent{Outcome: telemetry.OutcomeCancelled}},
		{"a signal mid-gate", cancelled, flow.Report{Ran: true, Steps: []engine.StepState{
			work, {Name: "gate", Kind: spec.KindShellGate, Status: engine.Failed, Returns: 1, Rejections: 1},
		}}, 1, telemetry.RunEndEvent{Outcome: telemetry.OutcomeCancelled, GateRejects: 1, LoopsUsed: 1}},
		{"a gate rejected at its cap", context.Background(), flow.Report{Ran: true, Steps: []engine.StepState{
			work, {Name: "gate", Kind: spec.KindShellGate, Status: engine.Failed, Outcome: engine.Rejected, Returns: 1, Rejections: 2},
		}}, 1, telemetry.RunEndEvent{Outcome: telemetry.OutcomeFailed, FailedKind: spec.KindShellGate, GateRejects: 2, LoopsUsed: 1, LoopsExhausted: true}},
		{"an ahead gate at its cap", context.Background(), flow.Report{Ran: true, Steps: []engine.StepState{
			work, {Name: "gate", Kind: spec.KindShellGate, Status: engine.Passed, Outcome: engine.Rejected, Returns: 1, Rejections: 2},
		}}, 0, telemetry.RunEndEvent{Outcome: telemetry.OutcomePassed, GateRejects: 2, LoopsUsed: 1}},
		{"a gate that crashed at its cap", context.Background(), flow.Report{Ran: true, Steps: []engine.StepState{
			work, {Name: "gate", Kind: spec.KindShellGate, Status: engine.Failed, Returns: 1},
		}}, 1, telemetry.RunEndEvent{Outcome: telemetry.OutcomeFailed, FailedKind: spec.KindShellGate, LoopsUsed: 1}},
		{"a continued run", context.Background(), flow.Report{Ran: true, Continued: true, Before: map[string]int{"gate": 1}, Steps: []engine.StepState{
			work, {Name: "gate", Kind: spec.KindShellGate, Status: engine.Passed, Accepted: true, Returns: 1},
		}}, 0, telemetry.RunEndEvent{Outcome: telemetry.OutcomePassed, Mode: telemetry.ModeContinue}},
	} {
		tel := &runTelemetry{file: file, report: c.report}
		got := tel.runEnd(c.ctx, c.code)
		want := c.want
		want.Mode = cmp.Or(want.Mode, telemetry.ModeFresh)
		want.Exit, want.Ms, want.Steps = c.code, got.Ms, got.Steps
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, want)
		}
	}
}

func TestRunEndOfAMissingHarness(t *testing.T) {
	telemetryOn(t)
	wf := writeLooprail(t, `
[metadata]
spec_version = "0.1.0"
name = "zebraloop"

[[step.zebraagent]]
kind = "agent"
description = "Runs an agent."
agent = { command = ["looprail-no-such-harness"] }
brief = "brief.md"
`)
	writeBrief(t, filepath.Join(filepath.Dir(wf), "brief.md"), "Do it.\n")
	if code, stderr := stdRun(t, "--dir", filepath.Join(t.TempDir(), "run"), wf, "{}"); code != 2 {
		t.Fatalf("exit %d, want 2: %s", code, stderr)
	}
	wantFields(t, runEnd(t), map[string]any{"outcome": "not_started", "exit": 2.0})
	errs := eventsNamed(queued(t), "error")
	if len(errs) != 1 {
		t.Fatalf("errors %v, want one harness_missing", errs)
	}
	wantFields(t, errs[0], map[string]any{"class": "harness_missing", "where": "run"})
	noContent(t, "looprail-no-such-harness", "zebraloop", "zebraagent", wf)
}

func TestRunEndOfARefusedModel(t *testing.T) {
	telemetryOn(t)
	wf := writeLooprail(t, fmt.Sprintf(`
[metadata]
spec_version = "0.1.0"
name = "pick"

[[step.code]]
kind = "agent"
description = "Runs code."
agent = { command = %s, model = "huge" }
brief = "brief.md"
`, agentVector(t, "-models", "small,big")))
	writeBrief(t, filepath.Join(filepath.Dir(wf), "brief.md"), "x\n")
	s := start(t, strings.NewReader(""), "run", "--std", "--dir", filepath.Join(t.TempDir(), "run"), wf, "{}")
	if code := s.exit(); code != 2 {
		t.Fatalf("exit %d, want 2\nstderr: %s", code, s.stderr)
	}
	wantFields(t, runEnd(t), map[string]any{"outcome": "not_started", "exit": 2.0})
	errs := eventsNamed(queued(t), "error")
	if len(errs) != 1 {
		t.Fatalf("errors %v, want one model_refused", errs)
	}
	wantFields(t, errs[0], map[string]any{"class": "model_refused", "where": "run"})
	noContent(t, "huge", "small", "big")
}

// TestRunEndOfAChildThatDoesNotLoad checks a run whose looprail step names
// a looprail that is not valid records invalid_file under the rule the
// parent breaks, and nothing of either file.
func TestRunEndOfAChildThatDoesNotLoad(t *testing.T) {
	telemetryOn(t)
	dir := t.TempDir()
	child := filepath.Join(dir, "secret-child.toml")
	writeFile(t, child, "[metadata]\nspec_version = \"0.1.0\"\ndescription = \"private words\"\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"true\"]\n")
	wf := filepath.Join(dir, "secret-parent.toml")
	writeFile(t, wf, fmt.Sprintf("[metadata]\nspec_version = \"0.1.0\"\nname = \"parent\"\n\n[[step.run]]\nkind = \"looprail\"\ndescription = \"Runs run.\"\nlooprail = %q\n", relative(t, child)))
	if code, stderr := stdRun(t, "--dir", filepath.Join(t.TempDir(), "run"), wf, "{}"); code != 2 {
		t.Fatalf("exit %d, want 2: %s", code, stderr)
	}
	wantFields(t, runEnd(t), map[string]any{"outcome": "not_started", "exit": 2.0})
	errs := eventsNamed(queued(t), "error")
	if len(errs) != 1 {
		t.Fatalf("errors %v, want one invalid_file", errs)
	}
	wantFields(t, errs[0], map[string]any{"class": "invalid_file", "where": "run", "rule": "looprail-invalid"})
	noContent(t, dir, "secret", "private words", "parent")
}

func TestRunTelemetryCapsInvalidFileRules(t *testing.T) {
	var errs spec.Errors
	for i := range 12 {
		rule := fmt.Sprintf("rule-%d", i)
		errs = append(errs, spec.FieldError{Rule: rule}, spec.FieldError{Rule: rule}, spec.FieldError{Rule: "rule-0"})
	}
	tel := &runTelemetry{}
	tel.invalidFile(errs)
	var rules []string
	for _, e := range tel.errors {
		if e.Class != telemetry.ClassInvalidFile || e.Where != whereRun {
			t.Errorf("error %+v", e)
		}
		rules = append(rules, e.Rule)
	}
	want := []string{"rule-0", "rule-1", "rule-2", "rule-3", "rule-4", "rule-5", "rule-6", "rule-7", "rule-8", "rule-9"}
	if !slices.Equal(rules, want) {
		t.Errorf("rules %v, want %v", rules, want)
	}
}

// sleepLooprail runs one step that touches work/waiting and then sleeps.
const sleepLooprail = `
[metadata]
spec_version = "0.1.0"
name = "sleeps"

[inputs.static]
work = { type = "string", description = "The work." }

[[step.wait]]
kind = "shell"
description = "Sleeps."
cwd = "{{ inputs.work }}"
run = ["touch waiting; sleep 30"]
`

// TestRunEndOfACancelledRun checks a run whose context is cancelled while a
// step runs is cancelled, with no failed_kind and no step_failed.
func TestRunEndOfACancelledRun(t *testing.T) {
	telemetryOn(t)
	wf := writeLooprail(t, sleepLooprail)
	work := t.TempDir()
	inputs, _ := json.Marshal(map[string]any{"work": work})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := startCtx(t, ctx, nil, "run", "--std", "--dir", filepath.Join(t.TempDir(), "run"), wf, string(inputs))
	waitFile(t, filepath.Join(work, "waiting"))
	cancel()
	if code := s.exit(); code != 1 {
		t.Fatalf("exit %d, want 1\nstderr: %s", code, s.stderr)
	}
	ev := runEnd(t)
	wantFields(t, ev, map[string]any{"outcome": "cancelled", "exit": 1.0})
	if _, ok := ev["failed_kind"]; ok {
		t.Errorf("a cancelled run has failed_kind: %v", ev)
	}
	if errs := eventsNamed(queued(t), "error"); len(errs) != 0 {
		t.Errorf("a cancelled run queued errors: %v", errs)
	}
}

// TestRunEndOfAnInterruptedRun checks a run an MCP server started, whose
// stdin ends while a step runs, is interrupted and via mcp.
func TestRunEndOfAnInterruptedRun(t *testing.T) {
	telemetryOn(t)
	t.Setenv(telemetry.EnvVia, string(telemetry.ViaMCP))
	t.Setenv(supervisor.EnvKillAfter, "1h")
	wf := writeLooprail(t, sleepLooprail)
	work := t.TempDir()
	inputs, _ := json.Marshal(map[string]any{"work": work})
	s := start(t, nil, "run", "--std", "--dir", filepath.Join(t.TempDir(), "run"), wf, string(inputs))
	waitFile(t, filepath.Join(work, "waiting"))
	s.in.Close()
	if code := s.exit(); code == 0 {
		t.Fatalf("exit 0 after the end of stdin\nstderr: %s", s.stderr)
	}
	wantFields(t, runEnd(t), map[string]any{"outcome": "interrupted", "via": "mcp"})
}
