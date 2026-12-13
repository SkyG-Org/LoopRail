package cli

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// received is what the front end of each command that follows a run got,
// by the command: every event line, as attach handed it on.
type received struct {
	mu  sync.Mutex
	got map[string]*bytes.Buffer
}

func (r *received) of(command string) []byte {
	r.mu.Lock()
	defer r.mu.Unlock()
	if b := r.got[command]; b != nil {
		return bytes.Clone(b.Bytes())
	}
	return nil
}

// recording is a command's front end, which keeps each line it gets.
type recording struct {
	attach.Front
	r       *received
	command string
}

func (x *recording) Event(raw []byte, line events.Line, err error) {
	x.r.mu.Lock()
	b := x.r.got[x.command]
	if b == nil {
		b = &bytes.Buffer{}
		x.r.got[x.command] = b
	}
	b.Write(raw)
	b.WriteByte('\n')
	x.r.mu.Unlock()
	x.Front.Event(raw, line, err)
}

// recorder is the frontWrap that keeps what each command's front end gets
// in r. A command in other gets its front end through that function
// instead of attachFront's own, and what it got is kept as that function
// hands it on.
func (r *received) recorder(other map[string]func(attach.Front) attach.Front) frontWrap {
	return func(command string, front attach.Front) attach.Front {
		var f attach.Front = &recording{Front: front, r: r, command: command}
		if o := other[command]; o != nil {
			f = o(f)
		}
		return f
	}
}

func newReceived() *received { return &received{got: map[string]*bytes.Buffer{}} }

// dropping is a front function that hands the front end every event but
// those named.
func dropping(names ...string) func(attach.Front) attach.Front {
	return func(f attach.Front) attach.Front { return &dropped{Front: f, names: names} }
}

type dropped struct {
	attach.Front
	names []string
}

func (d *dropped) Event(raw []byte, line events.Line, err error) {
	if err == nil && slices.Contains(d.names, line.Name) {
		return
	}
	d.Front.Event(raw, line, err)
}

// sameBytes says where b differs from a, line by line: "" when it does
// not.
func sameBytes(a, b []byte) string {
	if bytes.Equal(a, b) {
		return ""
	}
	al, bl := bytes.Split(a, []byte("\n")), bytes.Split(b, []byte("\n"))
	for i := range max(len(al), len(bl)) {
		var x, y []byte
		if i < len(al) {
			x = al[i]
		}
		if i < len(bl) {
			y = bl[i]
		}
		if !bytes.Equal(x, y) {
			return fmt.Sprintf("line %d: %.300q, then %.300q", i+1, x, y)
		}
	}
	return "the same lines, other bytes"
}

const sameCallLooprail = `
[metadata]
spec_version = "1.0.0"
name = "same"
description = "Builds, asks, ships."

[[step.build]]
kind = "shell"
description = "Builds."
run = ["echo built"]

[[step.approve]]
kind = "human"
description = "Asks."
needs = ["build"]
ask = "Ship it?"

[[step.ship]]
kind = "shell"
description = "Ships."
needs = ["approve"]
run = ["echo shipped"]
`

// run --web follows the runner it started, status --web and status
// --watch follow the run by its id, while it waits and to its end, and
// looprail mcp follows it once a status names it: each hands its front
// end to the one call, front/follow's, through attachFront or the
// server's tracker, and each front end gets the run's events from it byte
// for byte the same. A command that
// reaches its front end with another function gets none from it, and one
// given another front function gets other bytes: the comparison says
// where.
func TestRunAndStatusReachTheirFrontEndsThroughTheSameCall(t *testing.T) {
	rec := newReceived()
	wrap := rec.recorder(nil)
	project := t.TempDir()
	const id = "same-1"
	dir := filepath.Join(rundir.RunsDir(project), id)
	run := startWebWith(t, context.Background(), wrap, "--dir", dir, writeLooprail(t, sameCallLooprail))
	q := follow(t, run.url).findRequest(t, "question")

	status := startStatusWebWith(t, nil, wrap, "--project", project, id)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	watched := make(chan int, 1)
	var watchOut lockedBuffer
	go func() {
		watched <- statusWith(ctx, []string{"--watch", "--project", project, id}, nil, &watchOut, io.Discard, 5*time.Millisecond, webHooks{front: wrap})
	}()
	// Each waits on what it shows, so a command that reaches its front
	// end some other way fails at the comparison, not here.
	follow(t, status.url).findRequest(t, "question")
	waitfor.WaitFor(t, "status --watch to show the question", func() bool { return strings.Contains(watchOut.String(), "asks: Ship it?") })
	if code, body := run.post(map[string]any{"id": q["id"], "text": "yes"}); code != http.StatusOK {
		t.Fatalf("the answer: %d %v", code, body)
	}
	if res := run.exit(); res.code != 0 {
		t.Fatalf("run --web: exit %d, %s", res.code, res.stderr)
	}
	if code := status.exit(t); code != 0 {
		t.Fatalf("status --web: exit %d, %s", code, status.stderr.String())
	}
	select {
	case code := <-watched:
		if code != 0 {
			t.Fatalf("status --watch: exit %d, %s", code, watchOut.String())
		}
	case <-time.After(time.Minute):
		t.Fatal("status --watch did not end with the run")
	}

	ran := rec.of(followRunWeb)
	if !bytes.Contains(ran, []byte(`"event":"design"`)) || !bytes.Contains(ran, []byte(`"event":"done"`)) {
		t.Fatalf("run --web's front end got no whole run:\n%s", ran)
	}
	for _, command := range []string{followStatusWeb, followStatusWatch} {
		if d := sameBytes(ran, rec.of(command)); d != "" {
			t.Errorf("%s's front end got other events than run --web's: %s", command, d)
		}
	}

	// looprail mcp follows each run it reports through the same call: a
	// status of the run has it follow the run, whose events it gets as run
	// --web did.
	srv := startMCPWith(t, processEnviron(), wrap, project)
	if res := srv.call("get_looprail_status", map[string]any{"run_id": id, "wait_seconds": 0}); res.IsError {
		t.Fatalf("get_looprail_status: %s", resultText(res, 0))
	}
	waitfor.WaitFor(t, "looprail mcp to follow the run to its end", func() bool { return bytes.Contains(rec.of(followMCP), []byte(`"event":"done"`)) })
	if d := sameBytes(ran, rec.of(followMCP)); d != "" {
		t.Errorf("%s's front end got other events than run --web's: %s", followMCP, d)
	}

	other := newReceived()
	again := startStatusWebWith(t, nil, other.recorder(map[string]func(attach.Front) attach.Front{followStatusWeb: dropping("run", "operator_work", "operator_turn")}), "--project", project, id)
	if code := again.exit(t); code != 0 {
		t.Fatalf("status --web on the ended run: exit %d, %s", code, again.stderr.String())
	}
	if d := sameBytes(ran, other.of(followStatusWeb)); d == "" {
		t.Error("status --web given another front function got the same events as run --web")
	}
}
