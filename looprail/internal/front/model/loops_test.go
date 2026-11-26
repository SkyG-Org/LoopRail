package model

import (
	"fmt"
	"slices"
	"testing"
)

// reviewLoop is the events of loop n of the looprail step review, which a
// gate sends the run back to, as the runner sends them: its one item's
// check runs over items items, then review passes and waits again.
func reviewLoop(n, items int) []string {
	t := 10 * n
	out := []string{
		fmt.Sprintf(`{"event":"step","step":"review","status":"running","loops":%d,"started_at":%s}`, n, at(t)),
		fmt.Sprintf(`{"event":"step","step":"review[0]/check","loop_path":"review@%d[0]/check","status":"running","loops":1,"started_at":%s}`, n, at(t+1)),
	}
	for i := range items {
		out = append(out, fmt.Sprintf(`{"event":"step","step":"review[0]/check","loop_path":"review@%d[0]/check","item":%d,"status":"passed","loops":1}`, n, i))
	}
	return append(out,
		fmt.Sprintf(`{"event":"step","step":"review[0]/check","loop_path":"review@%d[0]/check","status":"passed","loops":1,"started_at":%s,"finished_at":%s}`, n, at(t+1), at(t+2)),
		fmt.Sprintf(`{"event":"step","step":"review","status":"passed","loops":%d,"started_at":%s,"finished_at":%s}`, n, at(t), at(t+3)),
		fmt.Sprintf(`{"event":"step","step":"review","status":"pending","loops":%d}`, n),
	)
}

func names(steps []*Step) []string {
	out := []string{}
	for _, s := range steps {
		out = append(out, s.Name)
	}
	return out
}

// A looprail step looped three times keeps its loops' steps apart: the
// latest loop's under their names, each earlier one's under its loop path,
// and a round per loop.
func TestALooprailStepsLoopsKeepTheirSteps(t *testing.T) {
	lines := []string{design, `{"event":"run","state":"running"}`}
	for n, items := range []int{3, 4, 2} {
		lines = append(lines, reviewLoop(n+1, items)...)
	}
	m, _ := replay(t, lines...)
	if got := names(m.Executions("review/check")); !slices.Equal(got, []string{"review[0]/check"}) {
		t.Errorf("review/check is drawn as %v", got)
	}
	if got := names(m.Earlier); !slices.Equal(got, []string{"review@1[0]/check", "review@2[0]/check"}) {
		t.Fatalf("the earlier loops' steps are %v", got)
	}
	for i, want := range []int{3, 4} {
		s := m.Earlier[i]
		if !s.Earlier || s.Path != "review/check" || s.Kind != "agent-gate" || len(s.Items) != want || s.Status != Passed {
			t.Errorf("loop %d's check is %+v", i+1, s)
		}
	}
	if s := m.Step("review[0]/check"); s == nil || len(s.Items) != 2 || s.Again() {
		t.Errorf("loop 3's check is %+v", s)
	}
	review := m.Step("review")
	var rounds []string
	for _, r := range review.Rounds {
		rounds = append(rounds, fmt.Sprintf("%d:%s", r.N, r.Status))
	}
	if !slices.Equal(rounds, []string{"1:passed", "2:passed", "3:passed"}) {
		t.Errorf("review's rounds are %v", rounds)
	}
}

// Once a looprail step starts its next loop, its run's steps of the loop
// before leave, so none shows that loop's state before it starts again.
func TestANewLoopsStepsWaitUntilTheyStart(t *testing.T) {
	lines := append([]string{design, `{"event":"run","state":"running"}`}, reviewLoop(1, 1)...)
	m, c := replay(t, append(lines, fmt.Sprintf(`{"event":"step","step":"review","status":"running","loops":2,"started_at":%s}`, at(20)))...)
	if s := m.Step("review[0]/check"); s != nil {
		t.Errorf("loop 2's check before it started is %s", s.Status)
	}
	if m.Status("review/check") != "" {
		t.Errorf("review/check says %s", m.Status("review/check"))
	}
	if !slices.Equal(c.Moved, []Move{{From: "review[0]/check", To: "review@1[0]/check"}}) || !slices.Contains(c.Earlier, "review@1[0]/check") {
		t.Errorf("the change says %+v", c)
	}
	m, _ = replay(t, append(lines, fmt.Sprintf(`{"event":"step","step":"review[0]/check","loop_path":"review@2[0]/check","status":"running","loops":1,"started_at":%s}`, at(21)))...)
	if s := m.Step("review[0]/check"); s == nil || s.Status != Running || s.Again() || len(s.Items) != 0 {
		t.Errorf("loop 2's check is %+v", s)
	}
}

// A record replayed with each loop's runs, after the looprail step's own
// latest state, puts the earlier loops' steps under their loop paths
// as they come, and the rounds the looprail step's own events never told
// come from them.
func TestALoopsStepsReplayedAfterTheLatestGoToTheirLoop(t *testing.T) {
	lines := []string{design, `{"event":"run","state":"running"}`,
		fmt.Sprintf(`{"event":"step","step":"review","status":"passed","loops":3,"started_at":%s,"finished_at":%s}`, at(30), at(33))}
	for n := 1; n <= 3; n++ {
		lines = append(lines, fmt.Sprintf(`{"event":"step","step":"review[0]/check","loop_path":"review@%d[0]/check","status":"passed","loops":1,"started_at":%s,"finished_at":%s}`,
			n, at(10*n+1), at(10*n+2)))
	}
	m, _ := replay(t, lines...)
	if got := names(m.Earlier); !slices.Equal(got, []string{"review@1[0]/check", "review@2[0]/check"}) {
		t.Errorf("the earlier loops' steps are %v", got)
	}
	if s := m.Step("review[0]/check"); s == nil || s.LoopPath != "review@3[0]/check" {
		t.Errorf("loop 3's check is %+v", s)
	}
	var rounds []string
	for _, r := range m.Step("review").Rounds {
		rounds = append(rounds, fmt.Sprintf("%d:%s:%d", r.N, r.Status, r.Items))
	}
	if !slices.Equal(rounds, []string{"1:passed:1", "2:passed:1", "3:passed:0"}) {
		t.Errorf("review's rounds are %v", rounds)
	}
}

// The events of an older runner carry no loop path: a looprail step's next
// loop still moves the loop before's steps, under loop paths made from its
// loops.
func TestALoopWithNoLoopPathsStillMoves(t *testing.T) {
	m, _ := replay(t, design, `{"event":"run","state":"running"}`,
		fmt.Sprintf(`{"event":"step","step":"review","status":"running","loops":1,"started_at":%s}`, at(0)),
		fmt.Sprintf(`{"event":"step","step":"review[0]/check","status":"passed","loops":1,"started_at":%s,"finished_at":%s}`, at(1), at(2)),
		fmt.Sprintf(`{"event":"step","step":"review","status":"running","loops":2,"started_at":%s}`, at(10)))
	if got := names(m.Earlier); !slices.Equal(got, []string{"review@1[0]/check"}) || m.Step("review[0]/check") != nil {
		t.Errorf("the steps are %v, earlier %v", names(m.Steps), got)
	}
}

func TestPathOfLeavesLoopsOut(t *testing.T) {
	for name, want := range map[string]string{
		"review[0]/check": "review/check", "review@2[0]/check": "review/check", "wave@1[0]/w@3[0]/ci": "wave/w/ci", "w@2/x": "w/x", "plain": "plain",
	} {
		if got := PathOf(name); got != want {
			t.Errorf("PathOf(%q) = %q, not %q", name, got, want)
		}
	}
}

// A record is behind when a looprail step above it, or the looprail step
// whose own run it is of, has gone on to a later loop.
func TestBehind(t *testing.T) {
	loops := map[string]int{"wave": 1, "wave[0]/w": 3, "solo": 2}
	for _, c := range []struct {
		step, loopPath string
		want           bool
	}{
		{"wave[0]/w[0]/ci", "wave@1[0]/w@3[0]/ci", false},
		{"wave[0]/w[0]/ci", "wave@1[0]/w@2[0]/ci", true},
		{"wave[0]/w[0]/ci", "wave@1[0]/w@4[0]/ci", false},
		{"wave[0]/next", "wave@1[0]/next", false},
		{"wave[0]", "wave@1[0]", false},
		{"wave[0]/w[0]", "wave@1[0]/w@2[0]", true},
		{"wave[0]/w[0]", "wave@1[0]/w@3[0]", false},
		{"solo", "solo@1", true},
		{"solo", "solo@2", false},
		{"solo[1]", "solo@1[1]", true},
		{"solo[1]", "solo@2[1]", false},
		{"top", "", false},
	} {
		if got := Behind(loops, c.step, c.loopPath); got != c.want {
			t.Errorf("Behind(%s) = %v", c.loopPath, got)
		}
	}
}
