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

func TestAWaitIsKeptApartFromTheQuestions(t *testing.T) {
	r := newRun("x-1", t.TempDir(), "/wf.toml")
	r.proc = &proc{pid: 1}
	feed(t, r,
		`{"event":"step","step":"build","status":"passed","loops":1}`,
		`{"event":"step","step":"devqueue","kind":"wait","status":"running","loops":1}`,
		`{"event":"step","step":"lint","status":"running","loops":1}`,
		`{"event":"question","id":"q1","step":"devqueue","waiting_on":"wait","description":"the device test","until":"file","since":"2026-12-09T10:00:00Z","ask":""}`,
	)
	if r.state != Running || len(r.pending) != 0 || len(r.waits) != 1 || r.waits[0].Description != "the device test" || r.waits[0].Until != "file" || r.waits[0].Since == nil {
		t.Fatalf("a wait beside a step at work: %s %+v %+v", r.state, r.pending, r.waits)
	}
	if _, err := r.request(KindQuestion, "q1"); err == nil || !strings.Contains(err.Error(), "waiting for: the device test") {
		t.Errorf("an answer to the wait: %v", err)
	}
	feed(t, r, `{"event":"step","step":"lint","status":"passed","loops":1}`)
	if r.state != Waiting || len(r.status().Waiting) != 1 {
		t.Fatalf("only the wait at work: %s %+v", r.state, r.status().Waiting)
	}
	feed(t, r, `{"event":"question","id":"q2","step":"devqueue","ask":"go on?"}`)
	if r.state != NeedsInput || len(r.pending) != 1 {
		t.Fatalf("a question beside the wait: %s %+v", r.state, r.pending)
	}
	feed(t, r, `{"event":"closed","id":"q2"}`, `{"event":"closed","id":"q1"}`)
	if r.state != Running || len(r.waits) != 0 {
		t.Errorf("once the wait closed: %s %+v", r.state, r.waits)
	}
}

func TestAWaitCoversItsPlace(t *testing.T) {
	one, two := 1, 2
	for _, c := range []struct {
		name string
		at   place
		w    Wait
		want bool
	}{
		{"the step", place{step: "poll"}, Wait{Step: "poll"}, true},
		{"another step", place{step: "poll"}, Wait{Step: "pollx"}, false},
		{"its item", place{step: "poll", item: &one}, Wait{Step: "poll", Item: &one}, true},
		{"another item", place{step: "poll", item: &one}, Wait{Step: "poll", Item: &two}, false},
		{"a child's step", place{step: "run"}, Wait{Step: "run/poll"}, true},
		{"a child's step of an item", place{step: "run", item: &one}, Wait{Step: "run[1]/poll"}, true},
		{"a child's step of another item", place{step: "run", item: &one}, Wait{Step: "run[2]/poll"}, false},
	} {
		if got := covers(c.at, c.w); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}
