package cli

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/acptest"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/kinds"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// A run killed with SIGKILL, as the OOM killer or a bridge kills it, takes
// its step processes with it: a shell step's background child, an agent's
// harness, which hangs in its turn until killed, and an mcp step's stdio
// server, which never answers. The three steps run side by side. The runner
// is killed as well as the process that started it, so the groups' guards
// kill the steps, not a runner that stops them.
func TestAKilledRunLeavesNoStepProcessBehind(t *testing.T) {
	work := t.TempDir()
	bg, harnessPID, serverPID := filepath.Join(work, "bg.pid"), filepath.Join(work, "harness.pid"), filepath.Join(work, "server.pid")
	runDir := filepath.Join(t.TempDir(), "run")
	// Only the step's own harness, the one started with the run's folder in its
	// env, writes its pid.
	harness := append([]string{"sh", "-c", `[ "$` + kinds.CurrentRunDirEnv + `" = "$1" ] && echo $$ > "$0"; shift; exec "$@"`, harnessPID, runDir}, acptest.Command(t, "TestFakeAgent", "-hang")...)
	vector, err := json.Marshal(harness)
	if err != nil {
		t.Fatal(err)
	}
	server, err := json.Marshal([]string{"sh", "-c", `echo $$ > "$0"; exec sleep 600`, serverPID})
	if err != nil {
		t.Fatal(err)
	}
	path := writeLooprail(t, fmt.Sprintf(`
[metadata]
spec_version = "1.0.0"
name = "killed"

[[step.sh]]
kind = "shell"
description = "Leaves a child running."
run = ["sleep 600 & echo $! > %s; wait"]

[[step.code]]
kind = "agent"
description = "Hangs in its turn."
brief = "brief.md"
agent = { name = "hanger" }

[[step.call]]
kind = "mcp"
description = "Starts a server that never answers."
command = %s
tool = "ping"
%s`, bg, server, namedAgent("hanger", string(vector), "")))
	writeFile(t, filepath.Join(filepath.Dir(path), "brief.md"), "Change it.\n")

	argv := append(selfCommand(t), "run", "--yes", "--dir", runDir, path)
	cmd := exec.Command(argv[0], argv[1:]...)
	var stderr lockedBuffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan struct{})
	go func() { cmd.Wait(); close(ended) }()
	t.Cleanup(func() {
		cmd.Process.Kill()
		<-ended
		// The run goes in a runner, a second process, which ends the run in
		// its folder once it sees this one gone, and gives the folder back
		// last. The folder is removed after this cleanup.
		waitfor.WaitFor(t, "the runner to give the run folder back", func() bool { return !rundir.Running(runDir) })
		if t.Failed() {
			t.Logf("stderr of the run: %s", stderr.String())
			events, err := os.ReadFile(filepath.Join(runDir, rundir.EventsFile))
			t.Logf("events of the run: %s %v", events, err)
		}
	})

	groups := map[string]int{}
	for what, file := range map[string]string{"the shell step's child": bg, "the harness": harnessPID, "the mcp server": serverPID} {
		pid := pidIn(t, file)
		t.Cleanup(func() { syscall.Kill(pid, syscall.SIGKILL) })
		pgid, err := syscall.Getpgid(pid)
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		groups[what] = pgid
	}
	if err := rundir.KillOwner(runDir); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Process.Signal(syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	<-ended
	waitfor.WaitFor(t, "the runner to die", func() bool { return !rundir.Running(runDir) })
	for what, pgid := range groups {
		waitfor.WaitFor(t, "the process group of "+what+" to go", func() bool { return waitfor.Gone(-pgid) })
	}
}

// pidIn waits for a pid to be written whole to path, and answers it.
func pidIn(t *testing.T, path string) int {
	t.Helper()
	var pid int
	waitfor.WaitFor(t, path+" to hold a pid", func() bool {
		b, err := os.ReadFile(path)
		if err != nil || !strings.HasSuffix(string(b), "\n") {
			return false
		}
		pid, err = strconv.Atoi(strings.TrimSpace(string(b)))
		return err == nil
	})
	return pid
}

// run --std --stop-with-parent whose parent is killed with SIGKILL stops
// the run, though its stdin stays open and its stdout is still read: a
// shell step's sleep, an agent's harness that ignores cancel and a
// decision-model step whose endpoint never answers, side by side, are gone
// within the grace period and 2 seconds, and the run's record and events
// end as interrupted.
func TestStopWithParentEndsTheRunWithItsParent(t *testing.T) {
	const grace = 2 * time.Second
	work := t.TempDir()
	sleepPID, harnessPID, stdPID := filepath.Join(work, "sleep.pid"), filepath.Join(work, "harness.pid"), filepath.Join(work, "std.pid")
	runDir := filepath.Join(t.TempDir(), "run")
	harness := append([]string{"sh", "-c", `[ "$` + kinds.CurrentRunDirEnv + `" = "$1" ] && echo $$ > "$0"; shift; exec "$@"`, harnessPID, runDir}, acptest.Command(t, "TestFakeAgent", "-hang")...)
	vector, err := json.Marshal(harness)
	if err != nil {
		t.Fatal(err)
	}
	// The endpoint takes each connection and never answers.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	asked := make(chan struct{})
	var conns []net.Conn
	var connsMu sync.Mutex
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			connsMu.Lock()
			if conns = append(conns, c); len(conns) == 1 {
				close(asked)
			}
			connsMu.Unlock()
		}
	}()
	t.Cleanup(func() {
		ln.Close()
		connsMu.Lock()
		defer connsMu.Unlock()
		for _, c := range conns {
			c.Close()
		}
	})
	path := writeLooprail(t, fmt.Sprintf(`
[metadata]
spec_version = "1.1.0"
name = "orphaned"

[[step.sh]]
kind = "shell"
description = "Sleeps."
run = ["echo $$ > %s; exec sleep 600"]

[[step.code]]
kind = "agent"
description = "Hangs in its turn."
brief = "brief.md"
agent = { name = "hanger" }

[[step.triage]]
kind = "decision-model"
description = "Asks an endpoint that never answers."
decision-model = { name = "triage" }
state = "I was charged twice this month."

[step.triage.questions.urgent]
type = "yes-no"
instructions = "Does it need an answer today?"

[[decision-models.triage.llm]]
provider = "local"
model = "jev-latest"

[decision-providers.local]
format = "system-one"
endpoint = "http://%s"
auth_env = "LOCAL_KEY"
%s`, sleepPID, ln.Addr(), namedAgent("hanger", string(vector), "")))
	writeFile(t, filepath.Join(filepath.Dir(path), "brief.md"), "Change it.\n")

	// The parent is a shell that waits for run --std, which it gives its own
	// stdin, and writes its pid.
	argv := append(selfCommand(t), "run", "--std", "--stop-with-parent="+grace.String(), "--dir", runDir, path, "{}")
	parent := exec.Command("sh", append([]string{"-c", `exec 3<&0; "$@" <&3 3<&- & echo $! > "$0"; wait`, stdPID}, argv...)...)
	parent.Env = append(os.Environ(), "LOCAL_KEY=local-secret")
	stdin, err := parent.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stdout, stderr lockedBuffer
	parent.Stdout, parent.Stderr = &stdout, &stderr
	if err := parent.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan struct{})
	go func() { parent.Wait(); close(ended) }()
	t.Cleanup(func() {
		stdin.Close()
		parent.Process.Kill()
		<-ended
		waitfor.WaitFor(t, "the runner to give the run folder back", func() bool { return !rundir.Running(runDir) })
		if t.Failed() {
			t.Logf("stdout of run --std: %s", stdout.String())
			t.Logf("stderr of run --std: %s", stderr.String())
		}
	})

	pids := map[string]int{"run --std": pidIn(t, stdPID), "the shell step's sleep": pidIn(t, sleepPID), "the harness": pidIn(t, harnessPID)}
	for _, pid := range pids {
		t.Cleanup(func() { syscall.Kill(pid, syscall.SIGKILL) })
	}
	waitfor.WaitFor(t, "the decision-model step to ask its endpoint", func() bool {
		select {
		case <-asked:
			return true
		default:
			return false
		}
	})
	waitfor.WaitFor(t, "the runner to hold the run folder", func() bool {
		pid, err := rundir.Owner(runDir)
		pids["the runner"] = pid
		return err == nil
	})
	if err := parent.Process.Signal(syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	killed := time.Now()
	for what, pid := range pids {
		waitfor.WaitFor(t, what+" to go", func() bool { return waitfor.Gone(pid) })
	}
	if took := time.Since(killed); took > grace+2*time.Second {
		t.Errorf("the run's processes went %s after its parent, want at most %s", took, grace+2*time.Second)
	}
	<-ended

	code, out, errOut := runCLI(t, "status", "--json", runDir)
	var report statusReport
	if err := json.Unmarshal([]byte(out), &report); code != 0 || err != nil {
		t.Fatalf("status --json: exit %d, %v: %s %s", code, err, out, errOut)
	}
	if report.State.End != rundir.EndInterrupted || report.State.Finished == nil {
		t.Errorf("status --json says end %q, finished %v; want interrupted", report.State.End, report.State.Finished)
	}
	events, err := os.ReadFile(filepath.Join(runDir, rundir.EventsFile))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(events)), "\n")
	var last struct{ Event, End string }
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &last); err != nil || last.Event != "done" || last.End != rundir.EndInterrupted {
		t.Errorf("events.jsonl ends with %s, want a done event that says interrupted", lines[len(lines)-1])
	}
}
