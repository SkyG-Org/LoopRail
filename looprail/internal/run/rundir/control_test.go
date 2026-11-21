package rundir

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/SkyG-Org/LoopRail/looprail/internal/run/engine"
	"github.com/SkyG-Org/LoopRail/looprail/internal/waitfor"
)

func TestControlReachesTheRunningProcess(t *testing.T) {
	dir := t.TempDir()
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), holdRunEnv+"="+dir)
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	waitfor.WaitFor(t, "the run to hold its folder", func() bool {
		b, _ := os.ReadFile(filepath.Join(dir, RunLock))
		return Owned(dir) && strings.TrimSpace(string(b)) == strconv.Itoa(cmd.Process.Pid)
	})
	pause := func(want string) func() bool {
		return func() bool { st, err := Read(dir); return err == nil && st.Pause == want }
	}
	if err := Control(dir, ActionPause); err != nil {
		t.Fatal(err)
	}
	waitfor.WaitFor(t, "the run to pause", pause(engine.Paused))
	if err := Control(dir, ActionResume); err != nil {
		t.Fatal(err)
	}
	waitfor.WaitFor(t, "the run to resume", pause(""))
	if err := Control(dir, "nap"); err == nil {
		t.Error("an unknown action was sent")
	}
	if err := Control(dir, ActionKill); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("the run did not end cleanly: %v", err)
	}
	st, err := Read(dir)
	if err != nil || st.Exit == nil || *st.Exit != 137 || st.Pause != "" {
		t.Errorf("after kill: %+v %v", st, err)
	}
	if _, err := os.Stat(filepath.Join(dir, ControlFile)); !os.IsNotExist(err) {
		t.Errorf("the run left its control request behind: %v", err)
	}
	if err := Control(dir, ActionPause); err == nil {
		t.Error("a run that is over took a control request")
	}
}

// A PID left in run.lock by a process that no longer holds it is never
// signalled: the PID here is the test's own, which ControlSignal would end.
func TestControlNeedsTheLockHeld(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, RunLock), []byte(strconv.Itoa(os.Getpid())), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Control(dir, ActionPause); err == nil || !strings.Contains(err.Error(), "no looprail process") {
		t.Errorf("control of a run nobody holds: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ControlFile)); !os.IsNotExist(err) {
		t.Errorf("a control request was written for a run nobody holds: %v", err)
	}
	f, err := Hold(dir, RunLock)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	f.Truncate(0)
	if err := Control(dir, ActionPause); err == nil || !strings.Contains(err.Error(), "no PID") {
		t.Errorf("control with no PID recorded: %v", err)
	}
}

func TestTakeControl(t *testing.T) {
	dir := t.TempDir()
	if action, err := TakeControl(dir); action != "" || err != nil {
		t.Errorf("no request took %q, %v", action, err)
	}
	if err := os.WriteFile(filepath.Join(dir, ControlFile), []byte(`{"action":"kill"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if action, err := TakeControl(dir); action != ActionKill || err != nil {
		t.Errorf("took %q, %v", action, err)
	}
	if action, err := TakeControl(dir); action != "" || err != nil {
		t.Errorf("a request was taken twice: %q, %v", action, err)
	}
	if err := os.WriteFile(filepath.Join(dir, ControlFile), []byte(`{"action":"nap"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := TakeControl(dir); err == nil {
		t.Error("an unknown action was taken")
	}
}
