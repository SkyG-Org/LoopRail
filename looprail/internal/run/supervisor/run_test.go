package supervisor

import (
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
)

func feed(t *testing.T, r *run, lines ...string) {
	t.Helper()
	for _, line := range lines {
		ev, err := events.Decode([]byte(line))
		if err != nil {
			t.Fatal(err)
		}
		r.handle(ev.Value, []byte(line))
	}
}

func TestRunFollowsEvents(t *testing.T) {
	r := newRun("x-1", t.TempDir(), "/wf.toml")
	r.proc = &proc{pid: 1}
	feed(t, r,
		`{"event":"inputs","fields":[{"name":"who","schema":{"type":"string"}}]}`,
		`{"event":"error","error":"bad input","field":"who","message":"is required"}`,
	)
	if r.state != AwaitingInputs || len(r.pending) != 1 || len(r.pending[0].Errors) != 1 || string(r.pending[0].Schema) != `[{"name":"who","schema":{"type":"string"}}]` {
		t.Fatalf("after inputs: %s %+v", r.state, r.pending)
	}
	feed(t, r,
		`{"event":"step","step":"list","status":"passed","loops":1}`,
		`{"event":"question","id":"q1","step":"review","item":0,"ask":"a?"}`,
		`{"event":"question","id":"q2","step":"review","item":1,"ask":"b?"}`,
		`{"event":"step","step":"review","item":1,"status":"running","loops":1}`,
		`{"event":"limits","limits":{"shell":{"max":1,"in_use":1,"waiting":0}}}`,
		`{"event":"step","step":"code","status":"failed","loops":1,"outcome":"limited"}`,
		`{"event":"error","error":"not waiting","id":"q7"}`,
	)
	if r.state != NeedsInput || len(r.pending) != 2 {
		t.Fatalf("after the questions: %s %+v", r.state, r.pending)
	}
	if _, err := r.request(KindQuestion, ""); err == nil || !strings.Contains(err.Error(), "name one with id") {
		t.Errorf("two open questions and no id: %v", err)
	}
	if i, err := r.request(KindQuestion, "q2"); err != nil || r.pending[i].ID != "q2" {
		t.Errorf("q2: %d %v", i, err)
	}
	if _, err := r.request(KindCheckpoint, ""); err == nil {
		t.Error("a checkpoint answer found a request")
	}
	st := r.status()
	if st.Limits["shell"].InUse != 1 || len(st.Limited) != 1 || st.Limited[0] != "code" || st.Errors[0] != "not waiting: q7" {
		t.Errorf("status %+v", st)
	}
	if st.Steps[1].Name != "review" || st.Steps[1].Items["running"] != 1 {
		t.Errorf("steps %+v", st.Steps)
	}
	r.pending = nil
	r.settleState()
	if r.state != Running {
		t.Errorf("with nothing pending: %s", r.state)
	}
}
