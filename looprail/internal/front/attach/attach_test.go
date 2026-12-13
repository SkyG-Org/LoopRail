package attach

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// lockedBuffer is a bytes.Buffer safe to write from Attach's goroutine and
// read from the test's.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// names records the name of each line it is handed.
type names struct {
	PassThrough
	mu  sync.Mutex
	got []string
}

func (n *names) Event(raw []byte, line events.Line, err error) {
	n.PassThrough.Event(raw, line, err)
	n.mu.Lock()
	defer n.mu.Unlock()
	if err != nil {
		n.got = append(n.got, "error: "+err.Error())
		return
	}
	n.got = append(n.got, line.Name)
}

// TestAttachFollowsTheRunnerIntoTheRunFolder writes a runner's events as
// the runner does, in a starting folder and then in a run folder that holds
// an earlier session's, and checks the front sees this session's, in
// order, and replies into the folder it reads.
func TestAttachFollowsTheRunnerIntoTheRunFolder(t *testing.T) {
	start, run := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(run, rundir.EventsFile), []byte(`{"event":"done","exit":1}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	startClaim, err := rundir.ClaimRun(start)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { startClaim.Release() })
	w, err := rundir.OpenEvents(start)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.Close() })
	if err := w.Write([]byte(`{"event":"inputs","fields":[]}`)); err != nil {
		t.Fatal(err)
	}
	var out lockedBuffer
	front := &names{PassThrough: *NewPassThrough(&out, "test")}
	done := make(chan error, 1)
	go func() { done <- Attach(context.Background(), start, front) }()
	if err := front.Reply([]byte(`{"inputs":{}}`)); err != nil {
		t.Fatalf("reply before the move: %v", err)
	}
	runClaim, err := rundir.ClaimRun(run)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Move(run); err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{`{"event":"step","step":"a","status":"running"}`, `{"event":"done","exit":0}`} {
		if err := w.Write([]byte(line)); err != nil {
			t.Fatal(err)
		}
	}
	waitfor.WaitFor(t, "the done event", func() bool { return strings.Contains(out.String(), `"exit":0`) })
	if err := front.Reply([]byte(`{"answer":"a","text":"ok"}`)); err != nil {
		t.Fatalf("reply after the move: %v", err)
	}
	w.Close()
	runClaim.Release()
	startClaim.Release()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Attach did not end with the runner")
	}
	want := `{"event":"inputs","fields":[]}` + "\n" + `{"event":"step","step":"a","status":"running"}` + "\n" + `{"event":"done","exit":0}` + "\n"
	if got := out.String(); got != want {
		t.Errorf("printed %q, want %q", got, want)
	}
	if got := strings.Join(front.got, ","); got != "inputs,step,done" {
		t.Errorf("events %s", got)
	}
	for dir, want := range map[string]string{start: "inputs", run: "answer"} {
		b, err := os.ReadFile(filepath.Join(dir, rundir.RepliesFile))
		if err != nil {
			t.Fatal(err)
		}
		var reply map[string]any
		if err := json.Unmarshal(b, &reply); err != nil || reply[want] == nil || reply["from"].(map[string]any)["mode"] != "test" {
			t.Errorf("replies of %s: %s, %v", dir, b, err)
		}
	}
}

// TestAttachRefusesARunFolderWithNoEvents attaches to a run folder an
// older looprail wrote, a state.json and no events.jsonl, that no runner
// holds, and checks it fails at once, before the wait a runner gets.
func TestAttachRefusesARunFolderWithNoEvents(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, rundir.StateFile), []byte(`{"looprail":"demo"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	front := &names{PassThrough: *NewPassThrough(&lockedBuffer{}, "test")}
	start := time.Now()
	err := Attach(t.Context(), dir, front)
	if !errors.Is(err, errNoEvents) || err.Error() != "an older looprail wrote this run folder; it has no events.jsonl" {
		t.Errorf("attach to a folder with no events.jsonl: %v", err)
	}
	if took := time.Since(start); took >= moveWait {
		t.Errorf("attach waited %v for a folder no runner holds", took)
	}
	if len(front.got) != 0 {
		t.Errorf("events of a folder with no events.jsonl: %v", front.got)
	}
}
