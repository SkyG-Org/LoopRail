package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/mcpserver"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// signalled is a looprail whose wait steps on until.signal, ok and bad,
// wait once gate, which holds until the file go appears in the folder %[1]s,
// lets them.
const signalled = `
[metadata]
spec_version = "%[2]s"
name = "signalled"

[[step.gate]]
kind = "shell"
description = "Holds until the test lets it go."
run = ["touch %[1]s/started; while [ ! -f %[1]s/go ]; do sleep 0.05; done"]

[[step.ok]]
kind = "wait"
description = "The scheduler's test"
needs = ["gate"]
until = { signal = true }

[[step.bad]]
kind = "wait"
description = "The CI run"
needs = ["gate"]
until = { signal = true }
`

// signalUntilTaken sends the signal args name again while it exits 3, as
// the help says a sender that may be early does, and returns how the last
// one exited.
func signalUntilTaken(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	waitfor.WaitFor(t, "the signal to be taken", func() bool {
		code, stdout, stderr = cli(append([]string{"runs", "signal"}, args...)...)
		return code != earlyExit
	})
	return code, stdout, stderr
}

// mcpSignalUntilTaken calls signal_looprail with args again while it is
// refused as early, as signalUntilTaken does on the command line, and
// answers what the call that was taken says. The run waits once either of
// two wait steps does, so the other may not wait yet.
func mcpSignalUntilTaken(h *mcpHarness, args map[string]any) string {
	h.t.Helper()
	var res *mcp.CallToolResult
	waitfor.WaitFor(h.t, "the signal to be taken", func() bool {
		res = h.call("signal_looprail", args)
		var out struct {
			Early bool `json:"early"`
		}
		return !res.IsError || json.Unmarshal([]byte(resultText(res, 1)), &out) != nil || !out.Early
	})
	if res.IsError {
		h.t.Fatalf("signal_looprail %v: %s\nstderr: %s", args, resultText(res, 0), h.stderr)
	}
	if res.StructuredContent != nil {
		return statusData(res)
	}
	return resultText(res, 0)
}

// stepOf is the step name of the run in dir, as its record holds it.
func stepOf(t *testing.T, dir, name string) engine.StepState {
	t.Helper()
	st, err := rundir.Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	if i := slices.IndexFunc(st.Steps, func(s engine.StepState) bool { return s.Name == name }); i >= 0 {
		return st.Steps[i]
	}
	return engine.StepState{}
}

// looprail runs signal refuses a signal sent before its step waits with
// exit 3, releases a waiting step, fails one with its message as the
// reason, and refuses anything else with exit 1 and why.
func TestSignalReleasesAndFailsAWaitStepOfALiveRun(t *testing.T) {
	work := t.TempDir()
	dir, _, _ := runInAnother(t, fmt.Sprintf(signalled, work, spec.Version))
	waitFile(t, filepath.Join(work, "started"))

	code, _, errOut := cli("runs", "signal", dir, "ok")
	if code != earlyExit || !strings.Contains(errOut, "the run refused the release to step ok, which does not wait for it yet: step ok has not started to wait") {
		t.Errorf("an early signal: exit %d, %s", code, errOut)
	}
	code, out, _ := cli("runs", "signal", "--json", dir, "ok")
	var report signalReport
	if err := json.Unmarshal([]byte(out), &report); code != earlyExit || err != nil || report.Outcome != "refused" || !report.Early || report.Signal != "ok" || report.Dir != dir {
		t.Errorf("an early signal --json: exit %d, %v, %s", code, err, out)
	}
	for _, args := range [][]string{{dir}, {dir, "ok", "maybe"}, {dir, "ok", "fail", "why", "more"}} {
		if code, _, errOut := cli(append([]string{"runs", "signal"}, args...)...); code != 2 || !strings.Contains(errOut, "usage") {
			t.Errorf("runs signal %q: exit %d, %s", args, code, errOut)
		}
	}

	writeFile(t, filepath.Join(work, "go"), "")
	code, out, errOut = signalUntilTaken(t, dir, "ok")
	if code != 0 || strings.TrimSpace(out) != "step ok took the release" {
		t.Fatalf("a release: exit %d, %s %s", code, out, errOut)
	}
	if code, _, errOut := cli("runs", "signal", dir, "ok", "fail"); code != 1 || !strings.Contains(errOut, "step ok is not waiting: it has settled") {
		t.Errorf("a second signal: exit %d, %s", code, errOut)
	}
	if code, _, errOut := cli("runs", "signal", dir, "gate"); code != 1 || !strings.Contains(errOut, "step gate is a shell step") {
		t.Errorf("a signal to a shell step: exit %d, %s", code, errOut)
	}
	if code, _, errOut := cli("runs", "signal", dir, "ok", "release", "two\nlines"); code != 1 || !strings.Contains(errOut, "one line") {
		t.Errorf("a message of two lines: exit %d, %s", code, errOut)
	}

	code, out, errOut = signalUntilTaken(t, "--json", dir, "bad", "fail", "The tests failed.")
	if err := json.Unmarshal([]byte(out), &report); code != 0 || err != nil || report.Outcome != "taken" || !report.Fail || report.Text != "step bad took the failure" {
		t.Fatalf("a failure --json: exit %d, %v, %s %s", code, err, out, errOut)
	}
	waitfor.WaitFor(t, "bad to fail with the signal's message", func() bool {
		return stepOf(t, dir, "bad").Error == "The tests failed."
	})
	if s := stepOf(t, dir, "ok"); s.Status != engine.Passed {
		t.Errorf("ok after its release: %+v", s)
	}
}

// A signal to a stopped run is kept for the step that was waiting, a
// second replaces it, and the run applies the last one when it resumes.
func TestSignalToAStoppedRunIsKeptAndAppliedOnResume(t *testing.T) {
	work := t.TempDir()
	dir := filepath.Join(t.TempDir(), "run")
	wf := writeLooprail(t, fmt.Sprintf(signalled, work, spec.Version))
	cmd := exec.Command(os.Args[0], "run", "--std", "--dir", dir, wf)
	cmd.Env = append(os.Environ(), asCLIEnv+"=1")
	_, wait := startAnother(t, cmd)
	writeFile(t, filepath.Join(work, "go"), "")
	waitFile(t, filepath.Join(dir, "signals", "ok.waiting"))
	waitFile(t, filepath.Join(dir, "signals", "bad.waiting"))
	if err := rundir.Stop(dir); err != nil {
		t.Fatal(err)
	}
	wait()
	waitfor.WaitFor(t, "the run to let go of its folder", func() bool { return !rundir.Running(dir) })

	code, out, errOut := cli("runs", "signal", dir, "ok", "fail", "Too late.")
	if code != 0 || !strings.Contains(out, "the run is stopped: step ok keeps the failure, not yet applied") {
		t.Fatalf("a signal to the stopped run: exit %d, %s %s", code, out, errOut)
	}
	code, out, errOut = cli("runs", "signal", dir, "ok")
	if code != 0 || !strings.Contains(out, "step ok keeps the release in place of the signal it kept before") {
		t.Fatalf("a second signal: exit %d, %s %s", code, out, errOut)
	}
	code, out, errOut = cli("runs", "signal", dir, "bad")
	if code != 0 || !strings.Contains(out, "step bad keeps the release") {
		t.Fatalf("a signal to bad: exit %d, %s %s", code, out, errOut)
	}
	if code, _, errOut := cli("runs", "signal", dir, "gate"); code != 1 || !strings.Contains(errOut, "step gate is a shell step") {
		t.Errorf("a signal to a shell step of the stopped run: exit %d, %s", code, errOut)
	}

	var errb strings.Builder
	if code := Run(t.Context(), []string{"run", "--std", "--continue", "--dir", dir, wf}, strings.NewReader(""), io.Discard, &errb); code != 0 {
		t.Fatalf("the resume: exit %d: %s", code, errb.String())
	}
	if s := stepOf(t, dir, "ok"); s.Status != engine.Passed {
		t.Errorf("the resume did not apply the last signal kept, a release: %+v", s)
	}
	if code, _, errOut := cli("runs", "signal", dir, "ok"); code != 1 || !strings.Contains(errOut, "the run has ended") {
		t.Errorf("a signal to the ended run: exit %d, %s", code, errOut)
	}
}

// A signal reply on the stdin of looprail run --std releases a waiting
// step, and the signal event answers it.
func TestASignalReplyOnStdinReleasesAWaitStep(t *testing.T) {
	work := t.TempDir()
	dir := filepath.Join(t.TempDir(), "run")
	cmd := exec.Command(os.Args[0], "run", "--std", "--dir", dir, writeLooprail(t, fmt.Sprintf(signalled, work, spec.Version)))
	cmd.Env = append(os.Environ(), asCLIEnv+"=1")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, wait := startAnotherWith(t, cmd, stdin)
	writeFile(t, filepath.Join(work, "go"), "")
	waitFile(t, filepath.Join(dir, "signals", "ok.waiting"))
	waitFile(t, filepath.Join(dir, "signals", "bad.waiting"))
	for _, line := range []string{`{"signal":"ok","id":"s1"}`, `{"signal":"bad","fail":true,"message":"The deploy failed.","id":"s2"}`, `{"signal":"ok","id":"s3"}`} {
		if _, err := io.WriteString(stdin, line+"\n"); err != nil {
			t.Fatal(err)
		}
	}
	for _, want := range []string{`"event":"signal","signal":"ok","outcome":"taken","reply":"s1"`, `"event":"signal","signal":"bad","outcome":"taken","reply":"s2"`, `"error":"refused","message":"step ok is not waiting: it has settled","reply":"s3"`} {
		waitfor.WaitFor(t, want, func() bool { return strings.Contains(stdout.String(), want) })
	}
	waitfor.WaitFor(t, "bad to fail with the signal's message", func() bool {
		return stepOf(t, dir, "bad").Error == "The deploy failed."
	})
	stdin.Close()
	wait()
}

// signal_looprail refuses a signal sent before its step waits as early,
// releases a waiting step, fails one with its message as the reason, and
// refuses a second signal with why.
func TestMCPSignalsAWaitStep(t *testing.T) {
	t.Parallel()
	env := homeEnviron(t)
	project, work := t.TempDir(), t.TempDir()
	writeProjectLooprail(t, project, "signalled.toml", fmt.Sprintf(signalled, work, spec.Version))
	h := startMCPIn(t, env, project)
	st := h.start(map[string]any{"file": ".agents/looprails/signalled.toml"})
	waitFile(t, filepath.Join(work, "started"))

	var out struct {
		Outcome string `json:"outcome"`
		Reason  string `json:"reason"`
		Early   bool   `json:"early"`
	}
	res := h.call("signal_looprail", map[string]any{"run_id": st.ID, "step": "ok"})
	if err := json.Unmarshal([]byte(resultText(res, 1)), &out); !res.IsError || err != nil || out.Outcome != "refused" || !out.Early ||
		!strings.Contains(resultText(res, 0), "which does not wait for it yet") {
		t.Errorf("an early signal: %v %+v %s", err, out, resultText(res, 0))
	}

	writeFile(t, filepath.Join(work, "go"), "")
	h.waitState(st.ID, "waiting")
	if got := mcpSignalUntilTaken(h, map[string]any{"run_id": st.ID, "step": "ok"}); got != "step ok took the release" {
		t.Errorf("a release: %s", got)
	}
	if msg := h.fails("signal_looprail", map[string]any{"run_id": st.ID, "step": "ok", "fail": true}); !strings.Contains(msg, "step ok is not waiting: it has settled") {
		t.Errorf("a second signal: %s", msg)
	}
	if got := mcpSignalUntilTaken(h, map[string]any{"run_id": st.ID, "step": "bad", "fail": true, "message": "The tests failed."}); got != "step bad took the failure" {
		t.Errorf("a failure: %s", got)
	}
	st = h.waitState(st.ID, "needs_input")
	if i := slices.IndexFunc(st.Steps, func(s mcpserver.StepOutput) bool { return s.Name == "bad" }); i < 0 || st.Steps[i].Error != "The tests failed." {
		t.Errorf("bad after its failure: %+v", st.Steps)
	}
}
