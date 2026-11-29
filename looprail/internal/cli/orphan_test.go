package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"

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
	// Before the run starts, it starts each harness once to check its model,
	// and that hanging harness lives until killed too. Only the step's own
	// harness, the one started with the run's folder in its env, writes its
	// pid, so the test never waits on the check's, which goes on its own.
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
spec_version = "0.1.0"
name = "killed"

[[step.sh]]
kind = "shell"
description = "Leaves a child running."
run = ["sleep 600 & echo $! > %s; wait"]

[[step.code]]
kind = "agent"
description = "Hangs in its turn."
brief = "brief.md"
agent = { command = %s }

[[step.call]]
kind = "mcp"
description = "Starts a server that never answers."
command = %s
tool = "ping"
`, bg, vector, server))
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
