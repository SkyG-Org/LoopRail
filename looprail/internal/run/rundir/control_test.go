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
	if reqs, err := TakeControl(dir); reqs != nil || err != nil {
		t.Errorf("no request took %+v, %v", reqs, err)
	}
	if err := os.WriteFile(filepath.Join(dir, ControlFile), []byte(`{"action":"kill"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if reqs, err := TakeControl(dir); len(reqs) != 1 || reqs[0].Action != ActionKill || err != nil {
		t.Errorf("took %+v, %v", reqs, err)
	}
	if reqs, err := TakeControl(dir); reqs != nil || err != nil {
		t.Errorf("a request was taken twice: %+v, %v", reqs, err)
	}
	if err := os.WriteFile(filepath.Join(dir, ControlFile), []byte(`{"action":"nap"}`+"\n"+`{"action":"pause"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if reqs, err := TakeControl(dir); err == nil || len(reqs) != 1 || reqs[0].Action != ActionPause {
		t.Errorf("an unknown action was taken, or lost the one beside it: %+v, %v", reqs, err)
	}
}

// Requests appended before the run takes them are all taken, in order: a
// second request never replaces the first.
func TestControlRequestsAreNotLost(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ControlFile)
	for _, line := range []string{`{"action":"pause"}`, `{"action":"answer","answer":{"id":"1-1","action":"retry","reply":".answer-1.json"}}`} {
		if err := appendControl(path, []byte(line+"\n")); err != nil {
			t.Fatal(err)
		}
	}
	reqs, err := TakeControl(dir)
	if err != nil || len(reqs) != 2 || reqs[0].Action != ActionPause || reqs[1].Answer == nil || reqs[1].Answer.Action != "retry" {
		t.Fatalf("took %+v, %v", reqs, err)
	}
	if err := appendControl(path, []byte(`{"action":"resume"}`+"\n")); err != nil {
		t.Fatal(err)
	}
	if reqs, err := TakeControl(dir); err != nil || len(reqs) != 1 || reqs[0].Action != ActionResume {
		t.Errorf("a request after a take: %+v, %v", reqs, err)
	}
}

func TestControlAnswerGetsItsReply(t *testing.T) {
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
	if _, err := ControlAnswer(dir, AnswerRequest{ID: "1-1"}); err == nil {
		t.Error("an answer with no action or text was sent")
	}
	reply, err := ControlAnswer(dir, AnswerRequest{ID: "1-1", Action: "retry"})
	if err != nil {
		t.Fatal(err)
	}
	var out AnswerOutcome
	waitfor.WaitFor(t, "the run to reply", func() bool {
		got, ok, err := AnswerReply(dir, reply)
		out = got
		return ok || err != nil
	})
	if !strings.Contains(out.Error, "not open") {
		t.Errorf("reply: %+v", out)
	}
	if _, err := os.Stat(filepath.Join(dir, reply)); !os.IsNotExist(err) {
		t.Errorf("the reply was not removed once read: %v", err)
	}
}

func TestControlAskGetsItsReply(t *testing.T) {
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
	if _, err := ControlAsk(dir, "  "); err == nil {
		t.Error("an empty question was sent")
	}
	reply, err := ControlAsk(dir, "What is going on?")
	if err != nil {
		t.Fatal(err)
	}
	var out AskOutcome
	waitfor.WaitFor(t, "the run to reply", func() bool {
		got, ok, err := AskReply(dir, reply)
		out = got
		return ok || err != nil
	})
	if out.Path != "operator/answers/1.md: What is going on?" || out.Error != "" || out.Ended {
		t.Errorf("reply: %+v", out)
	}
	if _, err := os.Stat(filepath.Join(dir, reply)); !os.IsNotExist(err) {
		t.Errorf("the reply was not removed once read: %v", err)
	}
}
