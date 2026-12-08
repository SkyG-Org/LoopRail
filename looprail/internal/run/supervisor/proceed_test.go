package supervisor

import (
	"strings"
	"testing"
)

// A proceed event waits on a continue, as a checkpoint does, and a closed
// question no longer waits.
func TestRunFollowsProceedAndClosed(t *testing.T) {
	r := newRun("x-1", t.TempDir(), "/wf.toml")
	r.proc = &proc{pid: 1}
	feed(t, r,
		`{"event":"design","looprail":"x","path":"/wf.toml","steps":[]}`,
		`{"event":"proceed","dir":"/r","why":"the looprail file changed since the checkpoint"}`,
	)
	if r.state != NeedsInput || len(r.pending) != 1 || r.pending[0].Kind != KindCheckpoint ||
		!strings.Contains(r.pending[0].Ask, "the looprail file changed since the checkpoint") {
		t.Fatalf("after proceed: %s %+v", r.state, r.pending)
	}
	if r.pending[0].asks != "proceed" {
		t.Errorf("the proceed question's reply names %q", r.pending[0].asks)
	}
	r.pending = nil
	feed(t, r,
		`{"event":"inputs","fields":[{"name":"slug","type":"string"}]}`,
		`{"event":"checkpoint","dir":"/r","saved":"2026-11-09T10:00:00Z","finished":[]}`,
		`{"event":"proceed","dir":"/r","why":"the inputs changed"}`,
	)
	if len(r.pending) != 1 || r.pending[0].asks != "proceed" || !strings.Contains(r.pending[0].Ask, "the inputs changed") {
		t.Errorf("the proceed question leaves the requests before it open: %+v", r.pending)
	}
	r.pending = nil
	feed(t, r,
		`{"event":"question","id":"q1","step":"approve","ask":"ok?"}`,
		`{"event":"closed","id":"q1"}`,
	)
	if len(r.pending) != 0 {
		t.Errorf("a closed question still waits: %+v", r.pending)
	}
}
