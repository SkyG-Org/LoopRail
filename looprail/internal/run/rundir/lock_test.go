package rundir

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

func TestInterruptedNeedsADeadOwner(t *testing.T) {
	dir := t.TempDir()
	rec, err := Open(dir, State{Looprail: "wf", Started: time.Now().UTC()}, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, CheckpointFile), []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	st, _ := Read(dir)
	if !Owned(dir) || Interrupted(dir, st) {
		t.Fatal("a run whose record is open counts as interrupted")
	}
	if _, err := Open(dir, st, true); err == nil {
		t.Error("a second record opened the same folder")
	}
	if err := rec.Finish(1, EndFailed); err != nil {
		t.Fatal(err)
	}
	st, _ = Read(dir)
	if Owned(dir) || Interrupted(dir, st) {
		t.Error("a finished run counts as interrupted")
	}
	st.Finished, st.Exit = nil, nil
	if !Interrupted(dir, st) {
		t.Error("a run nobody holds, with a checkpoint and no exit, is not interrupted")
	}
	f, err := Hold(dir, ServerLock)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if Interrupted(dir, st) {
		t.Error("a run an MCP server holds counts as interrupted")
	}
}

// A probe of a folder's locks holds what it takes until it is done, so a
// second probe meanwhile must not take the first for an owner.
func TestAProbeIsNoOwner(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, RunLock), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	probe, err := os.Open(filepath.Join(dir, RunLock))
	if err != nil {
		t.Fatal(err)
	}
	defer probe.Close()
	if err := syscall.Flock(int(probe.Fd()), syscall.LOCK_SH|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	if Owned(dir) {
		t.Error("another probe of the folder counts as its owner")
	}
	probe.Close()
	f, err := Hold(dir, RunLock)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if !Owned(dir) {
		t.Error("the folder's owner is not seen")
	}
}

func TestFind(t *testing.T) {
	project := t.TempDir()
	dir := filepath.Join(RunsDir(project), "wf-abc")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, StateFile), []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, arg := range []string{"wf-abc", dir} {
		if got, err := Find(project, arg); err != nil || got != dir {
			t.Errorf("Find(%q) = %q, %v; want %q", arg, got, err, dir)
		}
	}
	if _, err := Find(project, "wf-nope"); err == nil {
		t.Error("an unknown run id was found")
	}
}

func TestStopInterruptsTheRunningProcess(t *testing.T) {
	dir := t.TempDir()
	if err := Stop(dir); err == nil {
		t.Error("stopped a run nobody runs")
	}
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), holdRunEnv+"="+dir)
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waitfor.WaitFor(t, "the run to hold its folder", func() bool {
		b, _ := os.ReadFile(filepath.Join(dir, RunLock))
		return Owned(dir) && strings.TrimSpace(string(b)) == strconv.Itoa(cmd.Process.Pid)
	})
	if err := Stop(dir); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("the run did not stop cleanly: %v", err)
	}
	st, err := Read(dir)
	if err != nil || st.Exit == nil || *st.Exit != 130 || Owned(dir) {
		t.Errorf("after stop: %+v %v, owned %v", st, err, Owned(dir))
	}
	if b, _ := os.ReadFile(filepath.Join(dir, RunLock)); len(b) != 0 {
		t.Errorf("a finished run left its PID behind: %q", b)
	}
}

func TestStopNeedsARecordedPID(t *testing.T) {
	dir := t.TempDir()
	f, err := Hold(dir, RunLock)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := Stop(dir); err == nil || !strings.Contains(err.Error(), "no PID") {
		t.Errorf("stop with no PID recorded: %v", err)
	}
}
