package web

import "testing"

func TestDecision(t *testing.T) {
	for _, c := range []struct {
		s     stepView
		was   string
		loops int
		retry int
		want  string
		why   string
	}{
		{stepView{Kind: "shell-gate", Status: "passed", Accepted: true, Loops: 1}, "running", 1, 0, "accepted", "an accepted gate"},
		{stepView{Kind: "agent-gate", Status: "passed", Loops: 1}, "running", 1, 0, "rejected", "a rejected gate"},
		{stepView{Kind: "shell", Status: "skipped", Outcome: "when is false"}, "pending", 0, 0, "skipped: when is false", "a skip"},
		{stepView{Kind: "shell", Status: "skipped"}, "pending", 0, 0, "skipped", "a skip with no outcome"},
		{stepView{Kind: "shell", Status: "failed", Error: "exit 1\nmore"}, "running", 1, 0, "failed: exit 1", "a failure"},
		{stepView{Kind: "agent", Status: "running", Loops: 2}, "passed", 1, 0, "runs again: run 2", "a loop"},
		{stepView{Kind: "agent", Status: "running", Loops: 1}, "pending", 0, 0, "", "a first start"},
		{stepView{Kind: "decision-model", Status: "passed", Output: "ship"}, "running", 1, 0, "decided: ship", "a decision model"},
		{stepView{Kind: "shell", Status: "passed"}, "passed", 1, 0, "", "no change"},
		{stepView{Kind: "agent", Status: "pending", Loops: 1, Retry: 1, Feedback: "use the fixture"}, "failed", 1, 0, `retried by a person: retry 1, saying "use the fixture"`, "a retry with feedback"},
		{stepView{Kind: "shell", Status: "pending", Loops: 1, Retry: 2}, "failed", 1, 1, "retried by a person: retry 2", "a retry without feedback"},
		{stepView{Kind: "shell", Status: "running", Loops: 1, Retry: 2}, "pending", 1, 2, "", "a retry starting"},
	} {
		if got := decision(&c.s, c.was, c.loops, c.retry); got != c.want {
			t.Errorf("%s: decision is %q, want %q", c.why, got, c.want)
		}
	}
}
