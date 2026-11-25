package cli

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/web"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// TestStatusWebAnswersARunStdRun starts a run with run --std, which a
// runner runs, attaches two status --web to it, and answers its failure
// question from one page: the question closes on the other, the answer
// went to the run's replies, and the run goes on to its end.
func TestStatusWebAnswersARunStdRun(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "run")
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// The step after the failure waits for gate, so the run, and both
	// status --web with it, stay up until the other page has been answered.
	gate := filepath.Join(t.TempDir(), "go")
	cmd := exec.Command(self, "run", "--std", "--dir", dir, writeLooprail(t, fmt.Sprintf(gatedFailingLooprail, gate)))
	cmd.Env = append(os.Environ(), asCLIEnv+"=1")
	stdout, wait := startAnother(t, cmd)
	waitfor.WaitFor(t, "the failure question", func() bool { return strings.Contains(stdout.String(), `"event":"question"`) })

	one, other := startStatusWeb(t, nil, dir), startStatusWeb(t, nil, dir)
	onePage, otherPage := follow(t, one.url), follow(t, other.url)
	q := onePage.findRequest(t, "question")
	if seen := otherPage.findRequest(t, "question"); seen["id"] != q["id"] {
		t.Fatalf("the pages show the questions %v and %v", q["id"], seen["id"])
	}
	if code, body := (&webRun{t: t, url: one.url}).post(map[string]any{"id": q["id"], "action": "skip"}); code != http.StatusOK {
		t.Fatalf("the skip from the page: %d %v", code, body)
	}
	otherPage.find(t, "the question to close on the other page", func(m map[string]any) bool { return m["type"] == "closed" && m["id"] == q["id"] })
	if code, _ := (&webRun{t: t, url: other.url}).post(map[string]any{"id": q["id"], "action": "retry"}); code != http.StatusConflict {
		t.Errorf("an answer to the question the other page answered: %d", code)
	}
	writeFile(t, gate, "")
	otherPage.find(t, "the step after the failure to pass", stepIs("after", "passed"))
	if err := wait(); err != nil {
		t.Fatalf("the run went on and failed: %v\nstdout %s", err, stdout.String())
	}
	for _, s := range []*statusWebRun{one, other} {
		if code := s.exit(t); code != 0 {
			t.Errorf("status --web exit %d; stderr:\n%s", code, s.stderr.String())
		}
	}
	replies := repliesOf(t, dir, web.Mode)
	if len(replies) != 1 || replies[0]["answer"] != q["id"] || replies[0]["action"] != "skip" {
		t.Errorf("the page's replies %v", replies)
	}
}

// gatedFailingLooprail is failingLooprail whose step after waits for the
// file %[1]s before it passes.
const gatedFailingLooprail = `
[metadata]
spec_version = "0.1.0"
name = "fails"

[[step.ci]]
kind = "shell"
description = "Runs ci."
run = ["echo FAIL TestLogin; exit 1"]

[[step.after]]
kind = "shell"
description = "Runs after."
needs = ["ci"]
run = ["while [ ! -f %[1]s ]; do sleep 0.02; done"]
`

// run --web serves the page from a process that holds no engine: the
// runner holds run.lock, and the page takes its answer through the run's
// replies.
func TestWebRunGoesInARunner(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "run")
	r, q := waitingRunIn(t, context.Background(), dir)
	pid, err := rundir.Owner(dir)
	if err != nil {
		t.Fatal(err)
	}
	if pid == os.Getpid() {
		t.Error("the process of run --web holds run.lock, not a runner")
	}
	if code, body := r.post(map[string]any{"id": q["id"], "text": "yes"}); code != http.StatusOK {
		t.Fatalf("the answer: %d %v", code, body)
	}
	if res := r.exit(); res.code != 0 {
		t.Fatalf("exit %d\nstderr: %s", res.code, res.stderr)
	}
	if replies := repliesOf(t, dir, web.Mode); len(replies) != 1 || replies[0]["answer"] != q["id"] {
		t.Errorf("the page's replies %v", replies)
	}
	if rundir.Running(dir) {
		t.Error("run.lock is still held after the run")
	}
}
