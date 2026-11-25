package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// askingLooprail runs a shell step, then waits for a person.
const askingLooprail = `
[metadata]
spec_version = "0.1.0"
name = "asks"

[[step.write]]
kind = "shell"
description = "Writes."
run = ["echo written"]

[[step.ask]]
kind = "human"
description = "Waits for a person."
needs = ["write"]
ask = "Go on?"
`

// questionID is the id of the question event in out, "" while there is
// none.
func questionID(out string) string {
	for line := range strings.Lines(out) {
		var ev map[string]any
		if json.Unmarshal([]byte(line), &ev) == nil && ev["event"] == "question" {
			id, _ := ev["id"].(string)
			return id
		}
	}
	return ""
}

// TestStdRunGoesInARunner checks run --std runs the looprail in a second
// process, which holds run.lock, and prints the lines that process appends
// to events.jsonl, every one, byte for byte.
func TestStdRunGoesInARunner(t *testing.T) {
	wf := writeLooprail(t, askingLooprail)
	dir := filepath.Join(t.TempDir(), "run")
	starts := func() []string {
		dirs, _ := filepath.Glob(filepath.Join(rundir.RunsDir("."), ".start-*"))
		return dirs
	}
	before := starts()
	inR, inW := io.Pipe()
	t.Cleanup(func() { inW.Close() })
	var stdout, stderr lockedBuffer
	code := make(chan int, 1)
	go func() {
		code <- Run(context.Background(), []string{"run", "--std", "--dir", dir, wf, "{}"}, inR, &stdout, &stderr)
	}()
	waitfor.WaitFor(t, "the question", func() bool { return questionID(stdout.String()) != "" })
	pid, err := rundir.Owner(dir)
	if err != nil {
		t.Fatal(err)
	}
	if pid == os.Getpid() {
		t.Error("the process of run --std holds run.lock, not a runner")
	}
	if _, err := io.WriteString(inW, fmt.Sprintf(`{"answer":%q,"text":"yes"}`+"\n", questionID(stdout.String()))); err != nil {
		t.Fatal(err)
	}
	inW.Close()
	if c := <-code; c != 0 {
		t.Fatalf("exit %d\nstdout %s\nstderr %s", c, stdout.String(), stderr.String())
	}
	events, err := os.ReadFile(filepath.Join(dir, rundir.EventsFile))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(events), `{"event":"run",`) {
		t.Errorf("events.jsonl holds no run event: %s", events)
	}
	if string(events) != stdout.String() {
		t.Errorf("stdout is not events.jsonl byte for byte:\nstdout %s\nevents %s", stdout.String(), events)
	}
	if rundir.Running(dir) {
		t.Error("run.lock is still held after the run")
	}
	replies, err := os.ReadFile(filepath.Join(dir, rundir.RepliesFile))
	if err != nil || !strings.Contains(string(replies), `"text":"yes"`) {
		t.Errorf("replies.jsonl %s, %v", replies, err)
	}
	if after := starts(); !slices.Equal(after, before) {
		t.Errorf("starting folders %v, then %v", before, after)
	}
}

// stdProcess is run --std started as its own process, the test binary as
// the CLI, with its stdin open.
type stdProcess struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	ended  chan error
	stderr *lockedBuffer
	// question is the id of the run's first question.
	question chan string
}

func startStdProcess(t *testing.T, args ...string) *stdProcess {
	t.Helper()
	return startStdProcessWith(t, func(*exec.Cmd) {}, args...)
}

// startStdProcessWith is startStdProcess, with setup applied to the command
// before it starts.
func startStdProcessWith(t *testing.T, setup func(*exec.Cmd), args ...string) *stdProcess {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	p := &stdProcess{ended: make(chan error, 1), stderr: &lockedBuffer{}, question: make(chan string, 1)}
	p.cmd = exec.Command(self, append([]string{"run", "--std"}, args...)...)
	p.cmd.Env = append(os.Environ(), asCLIEnv+"=1")
	p.cmd.Stderr = p.stderr
	setup(p.cmd)
	if p.stdin, err = p.cmd.StdinPipe(); err != nil {
		t.Fatal(err)
	}
	stdout, err := p.cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := p.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() {
		sc := bufio.NewScanner(stdout)
		for sc.Scan() {
			if id := questionID(sc.Text()); id != "" {
				p.question <- id
			}
		}
		p.ended <- p.cmd.Wait()
	}()
	t.Cleanup(func() {
		p.stdin.Close()
		p.cmd.Process.Kill()
	})
	return p
}

func (p *stdProcess) waitQuestion(t *testing.T) string {
	t.Helper()
	select {
	case id := <-p.question:
		return id
	case err := <-p.ended:
		t.Fatalf("the run ended before it asked: %v\n%s", err, p.stderr.String())
	case <-time.After(30 * time.Second):
		t.Fatalf("the run asked nothing\n%s", p.stderr.String())
	}
	return ""
}

func (p *stdProcess) wait(t *testing.T) error {
	t.Helper()
	select {
	case err := <-p.ended:
		return err
	case <-time.After(30 * time.Second):
		t.Fatalf("the run did not end\n%s", p.stderr.String())
	}
	return nil
}

// TestARunnerTakesTheReplyOfAThirdProcess answers a run --std's question by
// appending to its replies.jsonl from this process, neither the run --std
// process nor its runner.
func TestARunnerTakesTheReplyOfAThirdProcess(t *testing.T) {
	wf := writeLooprail(t, askingLooprail)
	dir := filepath.Join(t.TempDir(), "run")
	p := startStdProcess(t, "--dir", dir, wf, "{}")
	id := p.waitQuestion(t)
	if err := rundir.AppendReply(dir, "test", fmt.Appendf(nil, `{"answer":%q,"text":"yes"}`, id)); err != nil {
		t.Fatal(err)
	}
	if err := p.wait(t); err != nil {
		t.Fatalf("the run failed: %v\n%s", err, p.stderr.String())
	}
}

// TestKillingTheStdRunEndsItsRunner kills run --std with SIGKILL while its
// run waits on a person, and checks the runner stops the run, which keeps
// its checkpoint, and gives run.lock back.
func TestKillingTheStdRunEndsItsRunner(t *testing.T) {
	wf := writeLooprail(t, askingLooprail)
	dir := filepath.Join(t.TempDir(), "run")
	p := startStdProcess(t, "--dir", dir, wf, "{}")
	p.waitQuestion(t)
	runner, err := rundir.Owner(dir)
	if err != nil {
		t.Fatal(err)
	}
	if runner == p.cmd.Process.Pid {
		t.Fatal("run --std holds run.lock itself")
	}
	if err := p.cmd.Process.Signal(syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	p.wait(t)
	waitfor.WaitFor(t, "run.lock to be free", func() bool { return !rundir.Running(dir) })
	if !rundir.HasCheckpoint(dir) {
		t.Error("the stopped run left no checkpoint")
	}
	st, err := rundir.Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	if st.End != rundir.EndInterrupted {
		t.Errorf("the run ended %q, want %q", st.End, rundir.EndInterrupted)
	}
}

// TestAHangUpOfTheTerminalEndsTheRunner sends SIGHUP to the process group
// of run --std, as a terminal that closes does to its job, and checks the
// runner, in a session of its own, gets none, yet stops the run once the
// process that started it is gone.
func TestAHangUpOfTheTerminalEndsTheRunner(t *testing.T) {
	// A terminal's job takes SIGHUP as the default does, but this test may
	// run under a process that ignores it, which run --std would inherit
	// and so outlive the hang-up. A handler here is reset to the default
	// in the child when it execs.
	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP)
	t.Cleanup(func() { signal.Stop(hup) })
	wf := writeLooprail(t, askingLooprail)
	dir := filepath.Join(t.TempDir(), "run")
	p := startStdProcessWith(t, func(cmd *exec.Cmd) {
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	}, "--dir", dir, wf, "{}")
	p.waitQuestion(t)
	runner, err := rundir.Owner(dir)
	if err != nil {
		t.Fatal(err)
	}
	if pgid, err := syscall.Getpgid(runner); err != nil || pgid != runner {
		t.Fatalf("the runner %d is in group %d, %v: want a session of its own", runner, pgid, err)
	}
	if err := syscall.Kill(-p.cmd.Process.Pid, syscall.SIGHUP); err != nil {
		t.Fatal(err)
	}
	p.wait(t)
	waitfor.WaitFor(t, "run.lock to be free", func() bool { return !rundir.Running(dir) })
	st, err := rundir.Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	if st.End != rundir.EndInterrupted {
		t.Errorf("the run ended %q, want %q", st.End, rundir.EndInterrupted)
	}
}
