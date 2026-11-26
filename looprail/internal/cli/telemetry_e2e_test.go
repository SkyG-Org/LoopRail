package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	osuser "os/user"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/mcpserver"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/supervisor"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry/telemetrytest"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// The telemetry end-to-end tests run whole commands against every kind of
// collector, and check the hard rules of docs/telemetry.md: telemetry never
// blocks, never writes to stdout, never changes an exit code or a stderr,
// never queues content, and off means off.

type telemetryCase struct {
	name  string
	on    bool
	reply telemetrytest.Reply
}

// telemetryCases starts with off, the reference every other case is
// compared with.
var telemetryCases = []telemetryCase{
	{"off", false, telemetrytest.OK},
	{"ok", true, telemetrytest.OK},
	{"hang", true, telemetrytest.Hang},
	{"500", true, telemetrytest.Fail},
	{"garbage", true, telemetrytest.Garbage},
	{"reset", true, telemetrytest.Reset},
}

// eachTelemetryCase runs run once per case, with a collector when the case
// is on. The cases cannot run in parallel: telemetrytest.On sets the env and
// the package's one client.
func eachTelemetryCase(t *testing.T, run func(t *testing.T, tc telemetryCase, c *telemetrytest.Collector)) {
	t.Helper()
	for _, tc := range telemetryCases {
		t.Run(tc.name, func(t *testing.T) {
			var c *telemetrytest.Collector
			if tc.on {
				c = telemetrytest.On(t)
				c.Reply(tc.reply)
			} else {
				t.Setenv("HOME", t.TempDir())
				t.Setenv(telemetry.EnvURL, "http://127.0.0.1:1/t/v1")
			}
			run(t, tc, c)
		})
	}
}

// cliProbe is what one command did.
type cliProbe struct {
	code   int
	stdout string
	stderr string
	took   time.Duration
}

func probeCLI(t *testing.T, args ...string) cliProbe {
	t.Helper()
	began := time.Now()
	code, out, errOut := runCLI(t, args...)
	return cliProbe{code: code, stdout: out, stderr: errOut, took: time.Since(began)}
}

// probeMCP serves one MCP session that lists, validates and reports, and
// returns the bytes the client read.
func probeMCP(t *testing.T, project, wf string) cliProbe {
	t.Helper()
	began := time.Now()
	h := startMCP(t, project)
	h.ok("list_looprails", map[string]any{}, nil)
	h.ok("validate_looprail", map[string]any{"file": wf}, nil)
	h.ok("get_looprail_status", map[string]any{"wait_seconds": 0}, nil)
	code := h.close()
	return cliProbe{code: code, stdout: h.stdout.String(), stderr: h.stderr.String(), took: time.Since(began)}
}

const envLooprail = `
[metadata]
spec_version = "0.1.0"
name = "zebraloop"
description = "Writes its env."

[inputs.static]
word = { type = "string", description = "A word." }
out = { type = "string", description = "Where the env goes." }

[[step.zebrawrite]]
kind = "shell"
description = "Writes the env."
run = ["echo {{ inputs.word }}", "env > {{ inputs.out }}"]

[[step.zebracheck]]
kind = "shell-gate"
description = "Checks."
needs = ["zebrawrite"]
run = ["true"]
accept_exit = [0]
`

const zebraFailLooprail = `
[metadata]
spec_version = "0.1.0"
name = "zebrafail"
description = "Fails."

[[step.zebrafails]]
kind = "shell"
description = "Fails."
run = ["false"]
`

const invalidLooprail = `
[metadata]
spec_version = "0.1.0"
name = "zebrabad"

[limits.shell]
max_parallel = 0

[[step.zebrastep]]
kind = "shell"
description = "Runs."
run = ["true"]
`

// harnessEnv are the variables the cases set themselves, so they are the
// only names a step's env may differ in.
var harnessEnv = []string{
	"HOME", telemetry.EnvURL, telemetry.EnvTelemetry, telemetry.EnvDoNotTrack,
	telemetrytest.VersionEnv, telemetrytest.SendTimeoutEnv,
}

// caseRun is what one case's commands did.
type caseRun struct {
	dirs     []string
	probes   map[string]cliProbe
	envNames []string
	sendTook time.Duration
}

// The commands each case runs, with the exit each must have.
var probeExits = map[string]int{"validate": 0, "pass": 0, "fail": 1, "invalid": 2, "badflag": 2, "mcp": 0}

// hangSendTimeout is the send timeout against a collector that hangs, so
// a command that waits for its send takes at least this long. A command
// that does not wait has commandBound: half the timeout, room enough for
// a loaded machine and still well under a send.
const (
	hangSendTimeout = 10 * time.Second
	commandBound    = hangSendTimeout / 2
)

// TestTelemetryHardRulesAcrossCollectors runs the same commands with
// telemetry off and against each kind of collector, and checks the
// commands did the same.
func TestTelemetryHardRulesAcrossCollectors(t *testing.T) {
	fixtures := t.TempDir()
	pass := filepath.Join(fixtures, "pass.toml")
	writeFile(t, pass, envLooprail)
	fail := filepath.Join(fixtures, "fail.toml")
	writeFile(t, fail, zebraFailLooprail)
	invalid := filepath.Join(fixtures, "invalid.toml")
	writeFile(t, invalid, invalidLooprail)
	project := filepath.Join(fixtures, "project")
	writeProjectLooprail(t, project, "zebraloop.toml", envLooprail)

	runs := map[string]caseRun{}
	eachTelemetryCase(t, func(t *testing.T, tc telemetryCase, c *telemetrytest.Collector) {
		if tc.reply == telemetrytest.Hang {
			// A send that outlives every command proves none waited for it.
			telemetrytest.SetSendTimeout(t, hangSendTimeout)
		}
		if tc.on {
			telemetry.SetTerminalForTest(func(io.Writer) bool { return true })
			telemetry.Record(telemetry.CommandEvent{Command: "list"})
		}
		work := t.TempDir()
		envFile := filepath.Join(work, "env")
		inputs := fmt.Sprintf(`{"word":"w","out":%q}`, envFile)
		r := caseRun{dirs: []string{work, os.Getenv("HOME")}, probes: map[string]cliProbe{}}
		r.probes["validate"] = probeCLI(t, "validate", pass)
		r.probes["pass"] = probeCLI(t, "run", "--std", "--dir", filepath.Join(work, "pass"), pass, inputs)
		r.probes["fail"] = probeCLI(t, "run", "--std", "--dir", filepath.Join(work, "fail"), fail, "{}")
		r.probes["invalid"] = probeCLI(t, "run", "--std", invalid, "{}")
		r.probes["badflag"] = probeCLI(t, "run", "--std", "--nosuchflag")
		r.probes["mcp"] = probeMCP(t, project, ".agents/looprails/zebraloop.toml")
		r.envNames = envNames(t, envFile)

		began := time.Now()
		telemetry.Flush()
		telemetry.WaitForTest()
		r.sendTook = time.Since(began)
		runs[tc.name] = r
		if !tc.on {
			if _, err := os.Stat(filepath.Join(os.Getenv("HOME"), ".looprail", "telemetry")); !os.IsNotExist(err) {
				t.Errorf("telemetry off wrote its folder: %v", err)
			}
			return
		}
		if len(c.Batches()) == 0 {
			t.Error("the collector got nothing, so the case proves nothing")
		}
		queue := telemetrytest.Queued(t)
		switch {
		case tc.reply == telemetrytest.OK && len(queue) != 0:
			t.Errorf("the collector took the events, but %d stay queued", len(queue))
		case tc.reply != telemetrytest.OK && len(eventsNamed(queue, "run_end")) != 3:
			t.Errorf("the failed sends kept %d run_end events, want 3: %v", len(eventsNamed(queue, "run_end")), queue)
		}
	})
	if t.Failed() {
		return
	}

	off := runs["off"]
	for _, tc := range telemetryCases[1:] {
		on := runs[tc.name]
		t.Run("off against "+tc.name, func(t *testing.T) {
			for name, want := range probeExits {
				if got := on.probes[name].code; got != want || off.probes[name].code != want {
					t.Errorf("%s: exit %d with telemetry on and %d off, want %d", name, got, off.probes[name].code, want)
				}
				offOut, offLimits := splitLimits(off.probes[name].stdout)
				onOut, onLimits := splitLimits(on.probes[name].stdout)
				if a, b := normalise(offOut, off.dirs...), normalise(onOut, on.dirs...); a != b {
					t.Errorf("%s: telemetry changed stdout:\noff:\n%s\non:\n%s", name, a, b)
				}
				limitsWithin(t, name+" with telemetry off", offOut, offLimits)
				limitsWithin(t, name+" with telemetry on", onOut, onLimits)
				if a, b := lastLine(offLimits), lastLine(onLimits); a != b {
					t.Errorf("%s: telemetry changed the last limits event:\noff %s\non  %s", name, a, b)
				}
				if a, b := normalise(off.probes[name].stderr, off.dirs...), normalise(on.probes[name].stderr, on.dirs...); a != b {
					t.Errorf("%s: telemetry changed stderr:\noff:\n%s\non:\n%s", name, a, b)
				}
				if strings.Contains(on.probes[name].stderr, telemetry.NoticeText()) {
					t.Errorf("%s printed the notice on a terminal", name)
				}
				if took := on.probes[name].took; took >= commandBound {
					t.Errorf("%s took %v, near the %v a send may take", name, took, hangSendTimeout)
				}
			}
			if !slices.Equal(on.envNames, off.envNames) {
				t.Errorf("telemetry changed the step's env:\noff %v\non  %v", off.envNames, on.envNames)
			}
			// The send still out from the last command and the closing flush
			// may each take the whole timeout; a sender that retried or never
			// gave up would take longer.
			if tc.reply == telemetrytest.Hang && on.sendTook > 2*hangSendTimeout+commandBound {
				t.Errorf("the sends against a hanging collector ran %v past the last command", on.sendTook)
			}
		})
	}
}

// envNames is the names a step's env file holds, less the ones the cases
// set themselves. It fails when the run's own telemetry variable is there.
func envNames(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("the step wrote no env: %v", err)
	}
	var names []string
	for line := range strings.Lines(string(data)) {
		name, _, ok := strings.Cut(line, "=")
		if !ok || strings.ContainsAny(name, " \t") {
			continue
		}
		if name == telemetry.EnvVia {
			t.Errorf("the step's env holds %s", telemetry.EnvVia)
		}
		if !slices.Contains(harnessEnv, name) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

var (
	runID  = regexp.MustCompile(`\d{8}-\d{6}-[0-9a-f]+`)
	millis = regexp.MustCompile(`"(ms|elapsed|duration_ms)":\d+`)
)

// normalise makes the output of two runs of the same commands comparable:
// their folders, times, run IDs and durations differ, and steps that run at
// once may report in either order, so the lines are sorted.
func normalise(s string, dirs ...string) string {
	for i, dir := range dirs {
		s = strings.ReplaceAll(s, dir, fmt.Sprintf("<dir-%d>", i))
	}
	s = stamp.ReplaceAllString(s, `"T"`)
	s = runID.ReplaceAllString(s, "<run>")
	s = millis.ReplaceAllString(s, `"$1":0`)
	lines := strings.Split(s, "\n")
	slices.Sort(lines)
	return strings.Join(lines, "\n")
}

const (
	limitsPrefix = `{"event":"limits",`
	stepPrefix   = `{"event":"step",`
)

// splitLimits takes the limits events out of a --std stdout, in order. The
// limits event goes out at most once per a span of time, with the usage of
// then, so how many a run sends hangs on how fast it went, and two runs of
// the same commands are compared on the rest; limitsWithin bounds the count.
func splitLimits(s string) (rest string, limits []string) {
	var kept []string
	for line := range strings.SplitSeq(s, "\n") {
		if strings.HasPrefix(line, limitsPrefix) {
			limits = append(limits, line)
			continue
		}
		kept = append(kept, line)
	}
	return strings.Join(kept, "\n"), limits
}

// limitsWithin checks a run sent as many limits events as its steps allow.
// The usage changes only when a step takes or frees its slot, and each
// such change has a step event of its own, and a limits event goes out
// only when the usage changed: a run sends at least one limits event when
// a step ran, and no more than its step events.
func limitsWithin(t *testing.T, name, rest string, limits []string) {
	t.Helper()
	steps := 0
	for line := range strings.SplitSeq(rest, "\n") {
		if strings.HasPrefix(line, stepPrefix) {
			steps++
		}
	}
	if steps > 0 && len(limits) == 0 || len(limits) > steps {
		t.Errorf("%s: %d limits events for %d step events, want 1 to %d:\n%s", name, len(limits), steps, steps, strings.Join(limits, "\n"))
	}
}

// lastLine is the last of lines, or "" when there is none.
func lastLine(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	return lines[len(lines)-1]
}

// cliProcess runs the test binary as looprail itself, with the test's env
// and env on top, and times it from its start to its exit.
func cliProcess(t *testing.T, env map[string]string, args ...string) cliProbe {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(self, args...)
	// The race detector sleeps a second at exit unless told not to.
	cmd.Env = append(os.Environ(), asCLIEnv+"=1", "GORACE="+strings.TrimSpace(os.Getenv("GORACE")+" atexit_sleep_ms=0"))
	for k, v := range env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	began := time.Now()
	err = cmd.Run()
	took := time.Since(began)
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		t.Fatal(err)
	}
	return cliProbe{code: cmd.ProcessState.ExitCode(), stdout: out.String(), stderr: errOut.String(), took: took}
}

// TestValidateExitsWithoutWaitingForTheSender runs validate as its own
// process, with a queued event so its sender really sends, and checks it
// exits at once against a collector that hangs. A process that waits for
// its sender on the way out takes the whole send timeout, which the last
// run shows the test would catch.
func TestValidateExitsWithoutWaitingForTheSender(t *testing.T) {
	c := telemetrytest.On(t)
	wf := writeLooprail(t, goodLooprail)
	dir := filepath.Join(os.Getenv("HOME"), ".looprail", "telemetry")
	queueOne := func() { telemetry.Record(telemetry.CommandEvent{Command: "list"}) }

	off := cliProcess(t, map[string]string{telemetry.EnvTelemetry: "off"}, "validate", wf)
	if _, err := os.Stat(dir); !os.IsNotExist(err) || c.Conns() != 0 {
		t.Errorf("telemetry off made %s (%v) or opened %d connections", dir, err, c.Conns())
	}
	if off.code != 0 || off.stdout != wf+" is valid\n" || off.stderr != "" {
		t.Fatalf("telemetry off: exit %d, stdout %q, stderr %q", off.code, off.stdout, off.stderr)
	}
	queueOne()
	ok := cliProcess(t, nil, "validate", wf)
	c.Reply(telemetrytest.Hang)
	queueOne()
	hang := cliProcess(t, map[string]string{telemetrytest.SendTimeoutEnv: hangSendTimeout.String()}, "validate", wf)
	for name, p := range map[string]cliProbe{"ok": ok, "hang": hang} {
		if p.code != off.code || p.stdout != off.stdout || p.stderr != off.stderr {
			t.Errorf("%s: exit %d, stdout %q, stderr %q, unlike telemetry off", name, p.code, p.stdout, p.stderr)
		}
	}
	if hang.took >= commandBound {
		t.Errorf("validate took %v against a collector that hangs for %v", hang.took, hangSendTimeout)
	}

	const timeout = time.Second
	queueOne()
	before := len(c.Batches())
	waited := cliProcess(t, map[string]string{telemetrytest.SendTimeoutEnv: timeout.String(), waitExitEnv: "1"}, "validate", wf)
	if waited.code != 0 || waited.took < timeout {
		t.Errorf("an exit that waits for its sender: exit %d after %v, want at least %v", waited.code, waited.took, timeout)
	}
	if len(c.Batches()) == before {
		t.Error("the process that waited for its sender sent nothing")
	}
}

// allQueued is every event in the queue and in the claims a process that
// exited mid-send left, each line once.
func allQueued(t *testing.T) []map[string]any {
	t.Helper()
	telemetry.WaitForTest()
	dir, err := telemetry.Dir()
	if err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(dir, "queue.*"))
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, f := range files {
		if f != filepath.Join(dir, "queue.jsonl") && !strings.HasSuffix(f, ".sending") {
			continue
		}
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		lines = append(lines, strings.Split(strings.TrimSpace(string(data)), "\n")...)
	}
	slices.Sort(lines)
	var events []map[string]any
	for _, line := range slices.Compact(lines) {
		var ev map[string]any
		if json.Unmarshal([]byte(line), &ev) == nil {
			events = append(events, ev)
		}
	}
	return events
}

// commandExits is each command event's command and exit.
func commandExits(events []map[string]any) []string {
	var out []string
	for _, ev := range eventsNamed(events, "command") {
		out = append(out, fmt.Sprint(ev["command"], " ", ev["exit"]))
	}
	slices.Sort(out)
	return out
}

// TestMCPRunQueuesOneRunEndViaMCP starts a run through the MCP server, and
// checks the run's own process queued the one run_end, via mcp. The server
// runs in the test process and records no command.
func TestMCPRunQueuesOneRunEndViaMCP(t *testing.T) {
	telemetryOn(t)
	project := t.TempDir()
	writeProjectLooprail(t, project, "zebra.toml", tinyLooprail)
	h := startMCP(t, project)
	st := h.start(map[string]any{"file": ".agents/looprails/zebra.toml", "inputs": map[string]any{"word": "inputvalue42"}})
	h.waitState(st.ID, supervisor.Passed)
	h.close()

	events := allQueued(t)
	ends := eventsNamed(events, "run_end")
	if len(ends) != 1 {
		t.Fatalf("%d run_end events, want 1: %v", len(ends), events)
	}
	wantFields(t, ends[0], map[string]any{
		"via": "mcp", "mode": "fresh", "outcome": "passed", "exit": 0.0,
		"steps": map[string]any{"shell": 1.0, "shell-gate": 1.0},
	})
	if got := commandExits(events); !slices.Equal(got, []string{"run 0"}) {
		t.Errorf("commands %v, want only the run's", got)
	}
	if len(eventsNamed(events, "mcp")) == 0 {
		t.Errorf("the server queued no mcp event: %v", events)
	}
	noContent(t, project, "zebra", "inputvalue42", st.ID)
}

// TestMCPCancelledRunQueuesOneRunEndViaMCP cancels a run through the MCP
// server while its step runs: its run_end is cancelled, with no failed_kind.
func TestMCPCancelledRunQueuesOneRunEndViaMCP(t *testing.T) {
	telemetryOn(t)
	project, work := t.TempDir(), t.TempDir()
	writeProjectLooprail(t, project, "ck.toml", cancelLooprail)
	h := startMCP(t, project)
	st := h.start(map[string]any{"file": ".agents/looprails/ck.toml", "inputs": map[string]any{"work": work}})
	waitFile(t, filepath.Join(work, "waiting"))
	h.ok("cancel_looprail", map[string]any{"run_id": st.ID}, &st)
	if st.State != supervisor.Cancelled || st.PID != 0 {
		t.Fatalf("after the cancel: %+v", st)
	}
	h.close()

	events := allQueued(t)
	ends := eventsNamed(events, "run_end")
	if len(ends) != 1 {
		t.Fatalf("%d run_end events, want 1: %v", len(ends), events)
	}
	wantFields(t, ends[0], map[string]any{"via": "mcp", "outcome": "cancelled", "loops_exhausted": false})
	if _, ok := ends[0]["failed_kind"]; ok {
		t.Errorf("a cancelled run has failed_kind: %v", ends[0])
	}
	if errs := eventsNamed(events, "error"); len(errs) != 0 {
		t.Errorf("a cancelled run queued errors: %v", errs)
	}
}

// TestMCPServerProcessQueuesOneRunEndViaMCP runs looprail mcp as its own
// process, as a harness does, and a run through it: the queue holds the
// run's one run_end, via mcp, and the commands of the server and the run,
// which both exited 0. The server queues no run_end of its own.
func TestMCPServerProcessQueuesOneRunEndViaMCP(t *testing.T) {
	telemetryOn(t)
	project := t.TempDir()
	writeProjectLooprail(t, project, "zebra.toml", tinyLooprail)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(self, "mcp", "--dir", project)
	cmd.Env = append(os.Environ(), asCLIEnv+"=1")
	stderr := &lockedBuffer{}
	cmd.Stderr = stderr
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	sess, err := client.Connect(context.Background(), &mcp.CommandTransport{Command: cmd, TerminateDuration: 20 * time.Second}, nil)
	if err != nil {
		t.Fatal(err)
	}
	// A failure below returns before the close the exit check needs; this
	// one stops the server, and the run with it, on every path.
	t.Cleanup(func() { _ = sess.Close() })
	call := func(name string, args map[string]any) supervisor.Status {
		t.Helper()
		res, err := sess.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil || res.IsError {
			t.Fatalf("%s: %v %s\nstderr: %s", name, err, resultText(res, 0), stderr)
		}
		var st supervisor.Status
		if err := json.Unmarshal([]byte(resultText(res, 1)), &st); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return st
	}
	st := call("start_looprail", map[string]any{"file": ".agents/looprails/zebra.toml", "inputs": map[string]any{"word": "inputvalue42"}, "wait_seconds": 0})
	waitfor.WaitFor(t, "the run to pass", func() bool {
		return call("get_looprail_status", map[string]any{"run_id": st.ID, "wait_seconds": 1}).State == supervisor.Passed
	})
	if err := sess.Close(); err != nil {
		t.Logf("close: %v", err)
	}
	if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 0 {
		t.Fatalf("the server did not exit 0: %v\nstderr: %s", cmd.ProcessState, stderr)
	}

	events := allQueued(t)
	ends := eventsNamed(events, "run_end")
	if len(ends) != 1 {
		t.Fatalf("%d run_end events, want 1: %v", len(ends), events)
	}
	wantFields(t, ends[0], map[string]any{"via": "mcp", "outcome": "passed", "exit": 0.0})
	if got := commandExits(events); !slices.Equal(got, []string{"mcp 0", "run 0"}) {
		t.Errorf("commands %v, want the server's and the run's", got)
	}
	noContent(t, project, "zebra", "inputvalue42", st.ID)
}

// TestMCPSessionEventLeavesWithTheServersFlush checks the server records a
// session's last mcp event before its closing flush, so it leaves with that
// send rather than with the next process.
func TestMCPSessionEventLeavesWithTheServersFlush(t *testing.T) {
	c := telemetrytest.On(t)
	project := t.TempDir()
	writeProjectLooprail(t, project, "zebra.toml", tinyLooprail)
	h := startMCP(t, project)
	h.ok("validate_looprail", map[string]any{"file": ".agents/looprails/zebra.toml"}, nil)
	h.close()
	telemetry.WaitForTest()
	var sent []string
	for _, it := range c.Items() {
		sent = append(sent, it.Payload.Name)
	}
	if !slices.Contains(sent, "mcp") {
		t.Errorf("the closing flush sent %v, with no mcp event", sent)
	}
	if q := telemetrytest.Queued(t); len(q) != 0 {
		t.Errorf("%d events stay queued: %v", len(q), q)
	}
}

// telemetrySession runs, in this process, the commands of a working
// session on a project named so that any of it in an event shows. With
// home false it runs only those that need no home.
func telemetrySession(t *testing.T, project string, home bool) {
	t.Helper()
	wf := writeProjectLooprail(t, project, "zebraloop.toml", tinyLooprail)
	runCLI(t, "validate", wf)
	runCLI(t, "spec", "kinds/api")
	runCLI(t, "spec", "zebrapagename42")
	runCLI(t, "nosuchcommand")
	runCLI(t, "validate", "--nosuchflag")
	if !home {
		return
	}
	if code, _, stderr := runCLI(t, "run", "--std", "--dir", filepath.Join(project, "zebrarundir"), wf, `{"word":"inputvalue42"}`); code != 0 {
		t.Fatalf("run: exit %d: %s", code, stderr)
	}
	hermeticHarnesses(t)
	if code, _, stderr := runCLI(t, "install", "--dir", project); code != 0 {
		t.Fatalf("install: exit %d: %s", code, stderr)
	}
	h := startMCP(t, project)
	h.ok("validate_looprail", map[string]any{"file": ".agents/looprails/zebraloop.toml"}, nil)
	if _, err := h.sess.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: mcpserver.SpecURI + "/kinds/api"}); err != nil {
		t.Fatal(err)
	}
	h.close()
}

// hermeticHarnesses leaves install only the harnesses a test fakes, as
// newInstallFixture does, but keeps the home.
func hermeticHarnesses(t *testing.T) {
	t.Helper()
	bin := t.TempDir()
	for _, name := range []string{"grok", "pi"} {
		writeFile(t, filepath.Join(bin, name), "#!/bin/sh\n")
		if err := os.Chmod(filepath.Join(bin, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	for _, name := range []string{"CODEX_HOME", "GROK_HOME", "PI_CODING_AGENT_DIR"} {
		t.Setenv(name, "")
	}
}

// TestASessionQueuesNoContent runs a whole session and scans every queued
// and sent byte for the project's names, inputs, paths and the machine's.
func TestASessionQueuesNoContent(t *testing.T) {
	c := telemetryOn(t)
	home := os.Getenv("HOME")
	project := filepath.Join(home, "zebraproject")
	telemetrySession(t, project, true)

	raw := rawQueue(t)
	for _, b := range c.Batches() {
		raw += string(b.Body)
	}
	leaks := []string{
		project, home, "zebraproject", "zebraloop", "zebrawrite", "zebracheck", "zebrarundir",
		"inputvalue42", "zebrapagename42", "nosuchcommand", "nosuchflag", "Claude Code", "Codex", "Grok",
	}
	if u, err := osuser.Current(); err == nil {
		leaks = append(leaks, u.Username)
	} else {
		leaks = append(leaks, os.Getenv("USER"))
	}
	if host, err := os.Hostname(); err == nil {
		leaks = append(leaks, host)
	}
	for _, leak := range leaks {
		if len(leak) >= 4 && strings.Contains(raw, leak) {
			t.Errorf("telemetry holds %q", leak)
		}
	}

	events := queued(t)
	want := map[string]int{"command": 7, "run_end": 1, "install": 1}
	for name, n := range want {
		if got := len(eventsNamed(events, name)); got != n {
			t.Errorf("%d %s events, want %d: %v", got, name, n, events)
		}
	}
	for _, name := range []string{"error", "mcp"} {
		if len(eventsNamed(events, name)) == 0 {
			t.Errorf("no %s event, so the scan proves less: %v", name, events)
		}
	}
}

// TestEveryOffSwitchLeavesNoTrace runs the session under each switch that
// turns telemetry off, and checks it left every folder it could write
// telemetry to as it was and opened no connection. The first case, on,
// shows the session would.
func TestEveryOffSwitchLeavesNoTrace(t *testing.T) {
	setenv := func(k, v string) func(t *testing.T) {
		return func(t *testing.T) { t.Setenv(k, v) }
	}
	writeConfig := func(body string) func(t *testing.T) {
		return func(t *testing.T) {
			dir, err := telemetry.Dir()
			if err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(dir, "config.json"), body)
		}
	}
	cases := []struct {
		name  string
		setup func(t *testing.T)
		home  bool
	}{
		{"on", func(*testing.T) {}, true},
		{"env off", setenv(telemetry.EnvTelemetry, "off"), true},
		{"env 0", setenv(telemetry.EnvTelemetry, "0"), true},
		{"env false", setenv(telemetry.EnvTelemetry, "false"), true},
		{"do not track", setenv(telemetry.EnvDoNotTrack, "1"), true},
		{"config off", writeConfig(`{"off":true}`), true},
		{"disabled version", writeConfig(`{"disabled_version":"` + telemetrytest.Version + `"}`), true},
		{"dev version", func(*testing.T) { telemetry.SetVersion("dev") }, true},
		{"no home", setenv("HOME", ""), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := telemetrytest.On(t)
			home := os.Getenv("HOME")
			dir := filepath.Join(home, ".looprail", "telemetry")
			project := filepath.Join(home, "zebraproject")
			// The places a session could write telemetry to: the home's
			// folder, and, for a process with no home to resolve, the
			// .looprail of the project and of the working folder, where a
			// home of "" or a fallback would put it.
			places := []string{dir}
			if !tc.home {
				cwd, err := os.Getwd()
				if err != nil {
					t.Fatal(err)
				}
				places = append(places, filepath.Join(project, ".looprail"), filepath.Join(cwd, ".looprail"))
			}
			tc.setup(t)
			before := map[string][]string{}
			for _, p := range places {
				before[p] = telemetryFiles(t, p)
			}
			telemetrySession(t, project, tc.home)
			telemetry.WaitForTest()
			if tc.name == "on" {
				if after := telemetryFiles(t, dir); slices.Equal(before[dir], after) || c.Conns() == 0 {
					t.Fatalf("telemetry on left files %v and opened %d connections, so the off cases prove nothing", after, c.Conns())
				}
				return
			}
			for _, p := range places {
				if after := telemetryFiles(t, p); !slices.Equal(before[p], after) {
					t.Errorf("telemetry off changed %s: %v, then %v", p, before[p], after)
				}
			}
			if c.Conns() != 0 {
				t.Errorf("telemetry off opened %d connections", c.Conns())
			}
		})
	}
}

// telemetryFiles is the paths under dir, relative to it, with the sizes
// of the files.
func telemetryFiles(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(dir, func(path string, e os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == dir {
			return nil
		}
		info, err := e.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		if e.IsDir() {
			out = append(out, rel+"/")
			return nil
		}
		out = append(out, fmt.Sprint(rel, " ", info.Size()))
		return nil
	})
	if errors.Is(err, os.ErrNotExist) && out == nil {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return out
}
