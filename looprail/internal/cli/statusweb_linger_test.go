package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/acptest"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/web"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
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

// A run folder with no events.jsonl, whose run had an operator, is only
// replayed: once it ended, the page takes no question or Self-reflect, and
// status --web ends with the run, though a page follows it.
func TestStatusWebReplaysAnEndedRunWithNoEvents(t *testing.T) {
	stubAfterEnd(t)
	parent, child, dir := openStatusRun(t)
	parent.rec.Operator(engine.OperatorEvent{Kind: engine.OperatorStarted})
	for _, rec := range []*statusRecord{child, parent} {
		if err := rec.rec.Finish(0, rundir.EndPassed); err != nil {
			t.Fatal(err)
		}
	}
	hold := make(chan struct{})
	r := startStatusWeb(t, hold, dir)
	page := follow(t, r.url)
	// The posts wait in their handlers for the page to end, which the hold
	// keeps from ending, so the server answers them before it stops.
	var posts []*heldPost
	for _, body := range []map[string]any{
		{"operator": "ask", "question": "why?"},
		{"operator": "reflect"},
	} {
		posts = append(posts, postHeld(r.url, "operator", body))
	}
	for _, p := range posts {
		select {
		case <-p.read:
		case res := <-p.res:
			t.Fatalf("a post on the held page was answered %d, %v", res.code, res.err)
		case <-time.After(30 * time.Second):
			t.Fatal("the page never read a post")
		}
	}
	close(hold)
	for i, p := range posts {
		res := <-p.res
		if res.err != nil || res.code != http.StatusConflict {
			t.Errorf("post %d after the end of a replayed run: %d, %v", i, res.code, res.err)
		}
	}
	if got := r.exit(t); got != 0 {
		t.Fatalf("exit %d, want 0; stderr:\n%s", got, r.stderr.String())
	}
	page.find(t, "the run's end", runIsDone)
	if strings.Contains(r.stderr.String(), staysUp) {
		t.Errorf("status --web stayed up for a replayed run: %s", r.stderr.String())
	}
}

// A run folder with no events.jsonl, whose run with an operator is live
// when status --web starts, is only replayed: once the run ended, status
// --web ends with it, though a page follows it, and its page offers no
// Self-reflect or question.
func TestStatusWebEndsWithALiveReplayedRun(t *testing.T) {
	stubAfterEnd(t)
	parent, child, dir := openStatusRun(t)
	parent.rec.Operator(engine.OperatorEvent{Kind: engine.OperatorStarted})
	r := startStatusWeb(t, nil, dir)
	page := follow(t, r.url)
	page.find(t, "the snapshot", func(m map[string]any) bool { return m["type"] == "snapshot" })
	for _, rec := range []*statusRecord{child, parent} {
		if err := rec.rec.Finish(0, rundir.EndPassed); err != nil {
			t.Fatal(err)
		}
	}
	page.find(t, "the run's end", runIsDone)
	exited := false
	waitfor.WaitFor(t, "status --web to exit or stay up", func() bool {
		select {
		case code := <-r.code:
			r.code <- code
			exited = true
			return true
		default:
		}
		return strings.Contains(r.stderr.String(), staysUp)
	})
	if !exited {
		t.Fatalf("status --web stayed up for a replayed run:\n%s", r.stderr.String())
	}
	if got := r.exit(t); got != 0 {
		t.Fatalf("exit %d, want 0; stderr:\n%s", got, r.stderr.String())
	}
}

// heldPost is a post whose body goes only once the page's handler reads
// it: read is closed then, and res gets the answer.
type heldPost struct {
	read chan struct{}
	res  chan heldResult
}

type heldResult struct {
	code int
	err  error
}

// postHeld posts body, with the reply named kind, to page's reply, as
// reply does, asking for a 100 Continue first: the server sends it only
// once the handler reads the body, so a read of the body says the handler
// runs.
func postHeld(page, kind string, body map[string]any) *heldPost {
	all := map[string]any{"reply": kind}
	for k, v := range body {
		all[k] = v
	}
	b, _ := json.Marshal(all)
	p := &heldPost{read: make(chan struct{}), res: make(chan heldResult, 1)}
	req, _ := http.NewRequest(http.MethodPost, page+"reply", &signalledBody{r: bytes.NewReader(b), read: p.read})
	req.ContentLength = int64(len(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "http://"+req.URL.Host)
	req.Header.Set("Expect", "100-continue")
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true, ExpectContinueTimeout: time.Minute}}
	go func() {
		resp, err := client.Do(req)
		if err != nil {
			p.res <- heldResult{err: err}
			return
		}
		resp.Body.Close()
		p.res <- heldResult{code: resp.StatusCode}
	}()
	return p
}

// signalledBody is a body that closes read once it is first read.
type signalledBody struct {
	r    io.Reader
	read chan struct{}
	once sync.Once
}

func (b *signalledBody) Read(p []byte) (int, error) {
	b.once.Do(func() { close(b.read) })
	return b.r.Read(p)
}
