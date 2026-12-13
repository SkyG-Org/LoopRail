package cli

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/acptest"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/web"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// staysUp is what status --web prints once the run is over and the page
// stays up for the operator.
const staysUp = "the page stays up while it is open"

// stubAfterEnd puts a stub in place of afterEnd for the test, so no
// operator is opened, and sends the run folder of each reflection on the
// channel it returns. A test that calls it does not call t.Parallel, so
// no other test reads afterEnd meanwhile. Call it before the status
// --web it stubs, whose cleanup then runs first.
func stubAfterEnd(t *testing.T) <-chan string {
	t.Helper()
	reflected := make(chan string, 4)
	was := afterEnd
	afterEnd = web.AfterEnd{
		Ask: func(_ context.Context, dir, _ string) (string, string, error) {
			return "An answer.", filepath.Join(dir, "answer.md"), nil
		},
		Reflect: func(_ context.Context, dir string) (string, string, error) {
			reflected <- dir
			return "# Reflection", filepath.Join(dir, "reflection.md"), nil
		},
	}
	t.Cleanup(func() { afterEnd = was })
	return reflected
}

// endedOperatorRun runs, with run --std, a looprail with an operator
// whose one shell step passes, and gives its run folder.
func endedOperatorRun(t *testing.T) string {
	t.Helper()
	work := t.TempDir()
	plays, log := filepath.Join(work, "plays.json"), filepath.Join(work, "agent.log")
	acptest.WritePlays(t, plays, acptest.Plays{})
	wf := filepath.Join(work, "op.toml")
	writeFile(t, wf, fmt.Sprintf(`
[metadata]
spec_version = "1.0.0"
name = "op"

[operator]
agent = { name = "watcher" }

[[step.build]]
kind = "shell"
description = "Builds."
run = ["true"]
%s`, namedAgent("watcher", agentVector(t, "-play", plays, "-log", log), "")))
	dir := filepath.Join(t.TempDir(), "run")
	var stderr bytes.Buffer
	if code := Run(context.Background(), []string{"run", "--std", "--dir", dir, wf}, strings.NewReader(""), io.Discard, &stderr); code != 0 {
		t.Fatalf("run exit %d: %s", code, stderr.String())
	}
	return dir
}

// awaitStaysUp waits for status --web to say the page stays up.
func (r *statusWebRun) awaitStaysUp(t *testing.T) {
	t.Helper()
	waitfor.WaitFor(t, "status --web to say the page stays up", func() bool {
		return strings.Contains(r.stderr.String(), staysUp)
	})
}

// A run that ended with events.jsonl and an operator keeps its page up
// while a page follows it, takes a Self-reflect after the end, and ends
// with the run's exit once Ctrl-C ends it.
func TestStatusWebStaysUpOnAnEndedRunWithAnOperator(t *testing.T) {
	reflected := stubAfterEnd(t)
	dir := endedOperatorRun(t)
	hold := make(chan struct{})
	r := startStatusWeb(t, hold, dir)
	page := follow(t, r.url)
	close(hold)
	page.find(t, "the run's end", runIsDone)
	r.awaitStaysUp(t)
	if code, body := reply(t, r.url, "operator", map[string]any{"operator": "reflect"}); code != http.StatusOK {
		t.Fatalf("a Self-reflect after the end: %d %v", code, body)
	}
	select {
	case got := <-reflected:
		if got != dir {
			t.Errorf("the reflection ran on %s, want %s", got, dir)
		}
	default:
		t.Error("the Self-reflect never reached the operator")
	}
	select {
	case code := <-r.code:
		t.Fatalf("status --web exited %d while a page follows the ended run", code)
	default:
	}
	r.cancel()
	if got := r.exit(t); got != 0 {
		t.Fatalf("exit %d, want the run's 0; stderr:\n%s", got, r.stderr.String())
	}
}

// Ctrl-C while the page stays up for its grace period, with no page
// open, ends status --web at once, not once the grace period is over.
func TestStatusWebCtrlCEndsTheStayUp(t *testing.T) {
	stubAfterEnd(t)
	dir := endedOperatorRun(t)
	r := startStatusWeb(t, nil, dir)
	r.awaitStaysUp(t)
	r.cancel()
	started := time.Now()
	if got := r.exit(t); got != 0 {
		t.Fatalf("exit %d, want the run's 0; stderr:\n%s", got, r.stderr.String())
	}
	if took := time.Since(started); took > 30*time.Second {
		t.Errorf("status --web took %s to end after Ctrl-C", took)
	}
}

// A run that ended with events.jsonl and no operator offers nothing after
// its end, so status --web ends with the run, though a page follows it.
func TestStatusWebEndsWithARunWithNoOperator(t *testing.T) {
	stubAfterEnd(t)
	wf := writeStatusLooprail(t, 0)
	dir := filepath.Join(t.TempDir(), "run")
	var stderr bytes.Buffer
	if code := Run(context.Background(), []string{"run", "--std", "--dir", dir, wf}, strings.NewReader(""), io.Discard, &stderr); code != 0 {
		t.Fatalf("run exit %d: %s", code, stderr.String())
	}
	hold := make(chan struct{})
	r := startStatusWeb(t, hold, dir)
	page := follow(t, r.url)
	close(hold)
	if got := r.exit(t); got != 0 {
		t.Fatalf("exit %d, want 0; stderr:\n%s", got, r.stderr.String())
	}
	page.find(t, "the run's end", runIsDone)
	if strings.Contains(r.stderr.String(), staysUp) {
		t.Errorf("status --web stayed up for a run with no operator: %s", r.stderr.String())
	}
}
