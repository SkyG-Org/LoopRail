package supervisor

import (
	"slices"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
)

func TestARevisedQuestionReplacesItsRequest(t *testing.T) {
	r := newRun("x-1", t.TempDir(), "/wf.toml")
	r.proc = &proc{pid: 1}
	feed(t, r,
		`{"event":"question","id":"q1","step":"test","ask":"Continue, or stop?","choices":["retry","skip","stop"],"failure":{"error":"exit 1"}}`,
		`{"event":"question","id":"q2","step":"other","ask":"?"}`,
		`{"event":"question","id":"q1","step":"test","ask":"Continue, or stop?","choices":["retry","skip","stop","fix"],"failure":{"error":"exit 1","operator":{"verdict":"answer","what_happened":"No fixture.","recommended":{"choice":"fix"},"fix":{"number":1,"kind":"shell","description":"Copy it.","commands":["cp a b"]}}}}`,
	)
	if len(r.pending) != 2 || r.pending[0].ID != "q1" || r.pending[1].ID != "q2" {
		t.Fatalf("pending %+v", r.pending)
	}
	q := r.pending[0]
	if !slices.Contains(q.Choices, "fix") || q.Failure.Operator == nil || q.Failure.Operator.Fix.Commands[0] != "cp a b" {
		t.Errorf("the revised request lacks the response: %+v", q)
	}
	r.pending = r.pending[1:]
	feed(t, r, `{"event":"question","id":"q1","step":"test","ask":"Continue, or stop?","choices":["retry","skip","stop","fix"]}`)
	if len(r.pending) != 1 || r.pending[0].ID != "q2" {
		t.Errorf("a question answered waits again: %+v", r.pending)
	}
}

func TestTheStatusHoldsTheOperator(t *testing.T) {
	r := newRun("x-1", t.TempDir(), "/wf.toml")
	feed(t, r,
		`{"event":"step","step":"test","status":"failed","loops":1}`,
		`{"event":"operator","kind":"started"}`,
		`{"event":"operator","kind":"title","text":"Fix flaky trail test"}`,
		`{"event":"operator","kind":"note","text":"The run started."}`,
		`{"event":"operator","kind":"note","step":"test","text":"The fixture is missing."}`,
		`{"event":"operator","kind":"investigation","step":"test","tokens":{"in":10,"out":2},"seconds":3.5,"verdict":"answer"}`,
	)
	st := r.status()
	if st.Steps[0].OperatorNote != "The fixture is missing." {
		t.Errorf("steps %+v", st.Steps)
	}
	if *st.Operator != (Operator{State: rundir.OperatorRunning, Title: "Fix flaky trail test", Note: "The run started."}) {
		t.Errorf("operator %+v", st.Operator)
	}
	feed(t, r, `{"event":"operator","kind":"status","text":"Tests pass","headline":"Tests pass","detail":"The reviewer runs.","worries":["slow CI"],"eta":{"from":"2026-01-02T10:12:00Z","to":"2026-01-02T10:20:00Z","basis":"2 steps left"},"confidence":"medium"}`)
	u := r.status().Operator.Status
	if u == nil || u.Headline != "Tests pass" || u.Detail != "The reviewer runs." || !slices.Equal(u.Worries, []string{"slow CI"}) || u.Confidence != "medium" ||
		u.ETA == nil || u.ETA.Basis != "2 steps left" || u.ETA.To.Sub(u.ETA.From) != 8*time.Minute || u.Posted.IsZero() {
		t.Errorf("status update %+v", u)
	}
	feed(t, r, `{"event":"operator","kind":"status","headline":"Unsure","confidence":"low"}`)
	if u := r.status().Operator.Status; u.Headline != "Unsure" || u.ETA != nil {
		t.Errorf("the latest status update %+v", u)
	}
	feed(t, r, `{"event":"operator","kind":"failed","text":"the harness exited"}`)
	if op := r.status().Operator; op.State != rundir.OperatorFailed || op.Error != "the harness exited" {
		t.Errorf("after failing: %+v", op)
	}
	if newRun("y-1", t.TempDir(), "").status().Operator != nil {
		t.Error("a run with no operator shows one")
	}
}

// The status holds the run's title as the run event last said it, a
// person's for a run with no operator too.
func TestTheStatusHoldsTheRunsTitle(t *testing.T) {
	r := newRun("x-1", t.TempDir(), "/wf.toml")
	feed(t, r, `{"event":"run","state":"running","title":"Ship the release","title_by":"person"}`)
	if st := r.status(); st.Title != "Ship the release" || st.TitleBy != "person" || st.Operator != nil {
		t.Errorf("status %q by %q, operator %+v", st.Title, st.TitleBy, st.Operator)
	}
}
