package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/LoopRail/looprail/internal/run/engine"
	"github.com/SkyG-Org/LoopRail/looprail/internal/run/flow"
	"github.com/SkyG-Org/LoopRail/looprail/internal/run/supervisor"
	"github.com/SkyG-Org/LoopRail/looprail/internal/telemetry"
	"github.com/SkyG-Org/LoopRail/looprail/internal/telemetry/telemetrytest"
)

// telemetryOn turns telemetry on for the test. The collector refuses every
// batch, so whatever a background send claims goes back to the queue.
func telemetryOn(t *testing.T) {
	t.Helper()
	telemetrytest.On(t).Reply(telemetrytest.Fail)
}

// queued returns the queued events named event.
func queued(t *testing.T, event string) []map[string]any {
	t.Helper()
	telemetry.WaitForTest()
	var out []map[string]any
	for _, ev := range telemetrytest.Queued(t) {
		if ev["event"] == event {
			out = append(out, ev)
		}
	}
	return out
}

// runEnd is the one run_end event the test's runs queued.
func runEnd(t *testing.T) map[string]any {
	t.Helper()
	evs := queued(t, "run_end")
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
	if errs := queued(t, "error"); len(errs) != 0 {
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
	os.WriteFile(filepath.Join(dir, "brief.md"), []byte("Do it.\n"), 0o644)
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
	errs := queued(t, "error")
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
	os.WriteFile(marker, nil, 0o644)
	if code, stderr := stdRun(t, "--continue", "--dir", dir, wf, "{}"); code != 0 {
		t.Fatalf("continued run exit %d: %s", code, stderr)
	}
	evs := queued(t, "run_end")
	if len(evs) != 2 {
		t.Fatalf("%d run_end events, want 2", len(evs))
	}
	wantFields(t, evs[1], map[string]any{"mode": "continue", "outcome": "passed", "exit": 0.0})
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
	errs := queued(t, "error")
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
	for _, e := range queued(t, "error") {
		got = append(got, fmt.Sprint(e["class"], " ", e["where"]))
	}
	want := []string{"invalid_invocation run", "invalid_invocation run", "invalid_invocation status", "run_dir_unreadable status"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("errors %q, want %q", got, want)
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
	if len(queued(t, "run_end")) != 1 {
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
