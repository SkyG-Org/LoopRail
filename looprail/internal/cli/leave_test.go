package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/runner"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// askingRunner starts a runner on askingLooprail and waits until it asks,
// so the run is still going. It kills the runner when the test ends.
func askingRunner(t *testing.T) (*runner.Process, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "run")
	var stderr lockedBuffer
	p, err := startRunner(runOptions{path: writeLooprail(t, askingLooprail), inputs: "{}", dir: dir}, nil, &stderr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		p.Signal(syscall.SIGKILL)
		p.Wait()
		p.Remove()
		if t.Failed() {
			t.Logf("stderr of the runner: %s", stderr.String())
		}
	})
	waitfor.WaitFor(t, "the run's question", func() bool {
		b, _ := os.ReadFile(filepath.Join(dir, rundir.EventsFile))
		return questionID(string(b)) != ""
	})
	return p, dir
}

// fakeTerminal is what a person at a terminal types and sees.
func fakeTerminal(lines ...string) (chan string, *lockedBuffer) {
	answers := make(chan string, len(lines))
	for _, l := range lines {
		answers <- l
	}
	return answers, &lockedBuffer{}
}

func leavingOf(p *runner.Process, answers chan string, out *lockedBuffer) leaving {
	return leaving{
		dir:     p.Dir,
		runDir:  func() string { return movedTo(p.Dir) },
		flag:    "--web",
		reply:   func(b []byte) error { return rundir.AppendReply(movedTo(p.Dir), "test", b) },
		ended:   p.Done(),
		answers: answers,
		out:     out,
		wait:    200 * time.Millisecond,
	}
}

// TestLeavingKeepsTheRunOnlyOnYes answers the question of leaving a front
// end with y and yes, and checks the run keeps going with its keep marker,
// and the command that attaches again is printed.
func TestLeavingKeepsTheRunOnlyOnYes(t *testing.T) {
	for _, answer := range []string{"y", "yes", " Yes "} {
		t.Run(answer, func(t *testing.T) {
			p, dir := askingRunner(t)
			answers, out := fakeTerminal(answer)
			if !leavingOf(p, answers, out).leave() {
				t.Fatalf("%q did not keep the run:\n%s", answer, out.String())
			}
			if !rundir.Kept(p.Dir) {
				t.Error("no keep marker")
			}
			if !rundir.Running(dir) {
				t.Error("the kept run is not running")
			}
			want := "looprail runs status " + runRef(dir) + " --web"
			if !strings.Contains(out.String(), keepQuestion) || !strings.Contains(out.String(), want) {
				t.Errorf("the terminal shows %q, want the question and %q", out.String(), want)
			}
		})
	}
}

// TestLeavingKillsTheRunOnAnythingButYes answers no, a bare Enter, other
// text, and nothing at all, and checks each kills the run and frees its
// run.lock.
func TestLeavingKillsTheRunOnAnythingButYes(t *testing.T) {
	cases := map[string][]string{"n": {"n"}, "enter": {""}, "other text": {"keep it"}, "no answer": nil}
	for name, lines := range cases {
		t.Run(name, func(t *testing.T) {
			p, dir := askingRunner(t)
			answers, out := fakeTerminal(lines...)
			if leavingOf(p, answers, out).leave() {
				t.Fatalf("the run was kept:\n%s", out.String())
			}
			select {
			case <-p.Done():
			default:
				t.Fatal("leave returned before the runner ended")
			}
			if rundir.Running(dir) || rundir.Running(p.Dir) {
				t.Error("run.lock is still held")
			}
			if rundir.Kept(p.Dir) {
				t.Error("a killed run has a keep marker")
			}
			if name == "no answer" && !strings.Contains(out.String(), "No answer in") {
				t.Errorf("the terminal shows %q, want that no answer came", out.String())
			}
		})
	}
}

// TestLeavingSignalsARunnerThatIgnoresTheKill leaves a run whose runner
// takes no reply and no SIGINT, and checks it is killed once the wait
// after the control kill is over.
func TestLeavingSignalsARunnerThatIgnoresTheKill(t *testing.T) {
	dir := t.TempDir()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(self)
	cmd.Env = append(os.Environ(), deafRunnerEnv+"="+dir)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan struct{})
	go func() { cmd.Wait(); close(ended) }()
	t.Cleanup(func() {
		cmd.Process.Kill()
		<-ended
	})
	if line, err := bufio.NewReader(stdout).ReadString('\n'); err != nil || line != "ready\n" {
		t.Fatalf("the deaf runner said %q, %v", line, err)
	}
	answers, out := fakeTerminal("n")
	l := leaving{dir: dir, reply: func(b []byte) error { return rundir.AppendReply(dir, "test", b) },
		ended: ended, answers: answers, out: out, killAfter: 100 * time.Millisecond}
	if l.leave() {
		t.Fatal("the run was kept")
	}
	if !strings.Contains(out.String(), "killing its runner") {
		t.Errorf("the terminal shows %q, want that the runner is killed", out.String())
	}
	replies, err := os.ReadFile(filepath.Join(dir, rundir.RepliesFile))
	if err != nil || !strings.Contains(string(replies), `"control":"kill"`) {
		t.Errorf("replies.jsonl %s, %v: want the control kill first", replies, err)
	}
	if rundir.Running(dir) {
		t.Error("run.lock is still held")
	}
}

// TestDetachLeavesTheRunGoing runs run --detach as its own process, and
// checks it prints only the run id and returns, while the run, kept, goes
// on in the background, listed by runs, until a reply ends it.
func TestDetachLeavesTheRunGoing(t *testing.T) {
	wf := writeLooprail(t, askingLooprail)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(self, "run", "--detach", wf, "{}")
	cmd.Env = append(os.Environ(), asCLIEnv+"=1")
	var stderr lockedBuffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("run --detach: %v\n%s", err, stderr.String())
	}
	id := strings.TrimSpace(string(out))
	if id == "" || strings.ContainsAny(id, "\n/") {
		t.Fatalf("run --detach printed %q, want a run id", out)
	}
	if stderr.String() != "" {
		t.Errorf("run --detach wrote %q on stderr", stderr.String())
	}
	dir, err := rundir.Find(".", id)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		rundir.KillOwner(dir)
		waitfor.WaitFor(t, "the run to end", func() bool { return !rundir.Running(dir) })
		os.RemoveAll(dir)
	})
	if !rundir.Running(dir) {
		t.Fatal("no runner holds the run after run --detach returned")
	}
	pid, err := rundir.Owner(dir)
	if err != nil {
		t.Fatal(err)
	}
	if pgid, err := syscall.Getpgid(pid); err != nil || pgid != pid {
		t.Errorf("the runner %d is in group %d, %v: want a session of its own", pid, pgid, err)
	}
	code, runs, _ := runCLI(t, "runs", "--json")
	var listed []runInfo
	if err := json.Unmarshal([]byte(runs), &listed); code != 0 || err != nil {
		t.Fatalf("runs --json: exit %d, %v\n%s", code, err, runs)
	}
	found := false
	for _, r := range listed {
		found = found || r.Run == id && r.State == "unfinished"
	}
	if !found {
		t.Errorf("runs lists no unfinished run %s:\n%s", id, runs)
	}
	var question string
	waitfor.WaitFor(t, "the run's question", func() bool {
		b, _ := os.ReadFile(filepath.Join(dir, rundir.EventsFile))
		question = questionID(string(b))
		return question != ""
	})
	if err := rundir.AppendReply(dir, "test", fmt.Appendf(nil, `{"answer":%q,"text":"yes"}`, question)); err != nil {
		t.Fatal(err)
	}
	waitfor.WaitFor(t, "the run to pass", func() bool {
		st, err := rundir.Read(dir)
		return err == nil && st.Exit != nil && *st.Exit == 0
	})
}

// TestDetachFailsOnMissingInputs checks run --detach of a run that needs
// inputs nobody gave ends it, and is exit 2.
func TestDetachFailsOnMissingInputs(t *testing.T) {
	wf := writeLooprail(t, `
[metadata]
spec_version = "1.0.0"
name = "needs"

[inputs.static.slug]
description = "A slug."
schema = { type = "string" }

[[step.write]]
kind = "shell"
description = "Writes."
run = ["echo {{ inputs.slug }}"]
`)
	var stdout, stderr lockedBuffer
	code := Run(context.Background(), []string{"run", "--detach", "--dir", filepath.Join(t.TempDir(), "run"), wf, "{}"}, strings.NewReader(""), &stdout, &stderr)
	if code != 2 || stdout.String() != "" || !strings.Contains(stderr.String(), "needs inputs") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
}

// TestDetachRefusesASignInBeforeAskingTheServer checks run --detach of a
// run whose server needs a sign-in is exit 2 before the server, or its
// authorization server, is asked anything (LRP-0046).
func TestDetachRefusesASignInBeforeAskingTheServer(t *testing.T) {
	var asked atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked.Add(1)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	wf := writeLooprail(t, `
[metadata]
spec_version = "1.2.6"
name = "finds"

[mcp-servers.tracker]
url = "`+srv.URL+`/mcp"
auth = { type = "oauth" }

[[step.find]]
kind = "mcp"
description = "Finds."
server = "tracker"
tool = "search"
`)
	var stdout, stderr lockedBuffer
	code := Run(context.Background(), []string{"run", "--detach", "--dir", filepath.Join(t.TempDir(), "run"), wf, "{}"}, strings.NewReader(""), &stdout, &stderr)
	if code != 2 || stdout.String() != "" || !strings.Contains(stderr.String(), "tracker") || asked.Load() != 0 {
		t.Errorf("exit %d, stdout %q, stderr %q, the server asked %d times", code, stdout.String(), stderr.String(), asked.Load())
	}
}

// TestHelpJSONListsDetach checks help --json lists run --detach.
func TestHelpJSONListsDetach(t *testing.T) {
	for _, c := range helpJSONDoc(t, "--json", "run").Commands {
		for _, f := range c.Flags {
			if f.Name == "--detach" {
				return
			}
		}
	}
	t.Error("help --json run lists no --detach")
}
