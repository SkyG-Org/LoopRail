package oprun

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/acptest"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// The report turns keep their three limits whatever the run does: the
// first one minute into the run, never two less than three minutes apart,
// and at most ten, the end's left out; a quiet run has its first alone.
func TestReportTurnsKeepTheirLimits(t *testing.T) {
	p := reportPlan{first: reportFirst, gap: reportGap, most: mostReports}
	start := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	for _, busy := range []bool{true, false} {
		var taken []time.Time
		var last time.Time
		// Something other than a clean pass happens every ten seconds of a
		// busy run's two hours.
		for now := start; now.Before(start.Add(2 * time.Hour)); now = now.Add(10 * time.Second) {
			at, ok := p.next(start, last, len(taken), busy)
			if ok && !now.Before(at) {
				taken = append(taken, now)
				last = now
			}
		}
		switch {
		case len(taken) == 0 || !taken[0].Equal(start.Add(reportFirst)):
			t.Errorf("busy %v: the first report at %v", busy, taken)
		case busy && len(taken) != mostReports:
			t.Errorf("a busy run took %d report turns, want %d", len(taken), mostReports)
		case !busy && len(taken) != 1:
			t.Errorf("a quiet run took %d report turns", len(taken))
		}
		for i := 1; i < len(taken); i++ {
			if gap := taken[i].Sub(taken[i-1]); gap < reportGap {
				t.Errorf("busy %v: report turns %d and %d are %v apart", busy, i, i+1, gap)
			}
		}
	}
}

// What makes a report due is anything other than a clean pass.
func TestWhatMakesAReportDue(t *testing.T) {
	now := time.Now()
	for _, c := range []struct {
		ev  engine.Event
		due bool
	}{
		{engine.Event{Step: "a", Status: engine.Running, Loops: 1, Started: &now}, false},
		{engine.Event{Step: "a", Status: engine.Passed, Loops: 1, Started: &now, Finished: &now}, false},
		{engine.Event{Step: "a", Status: engine.Skipped}, false},
		{engine.Event{Step: "w/inner", Status: engine.Failed, Loops: 1, Started: &now, Finished: &now}, true},
		{engine.Event{Step: "a", Status: engine.Running, Loops: 1, Retry: 1, Started: &now}, true},
		{engine.Event{Step: "a", Status: engine.Running, Loops: 2, Started: &now}, true},
		{engine.Event{Step: "a", Status: engine.Passed, Loops: 2, Started: &now, Finished: &now}, true},
	} {
		if got := unclean(c.ev); got != c.due {
			t.Errorf("%+v: due %v, want %v", c.ev, got, c.due)
		}
	}
}

// report is the tool call of report.post with title: it journals the
// report and adds it to reports.jsonl, as the tool does.
func (r *fakeRun) report(title string) []acptest.PlayCall {
	line := `{"v":1,"title":"` + title + `","body":[]}`
	return []acptest.PlayCall{
		r.journal("report_post", operator.Entry{Kind: operator.EntryReport, Report: []byte(line)}),
		{Tool: "mcp__" + operator.ToolsServerName + "__report_post", Append: filepath.Join(r.dir, operator.Dir, "reports.jsonl"), Line: line},
	}
}

// reportPrompts are the prompts of the report turns, oldest first.
func (r *fakeRun) reportPrompts() []string {
	r.t.Helper()
	var out []string
	for _, turn := range r.turns() {
		if turn.Kind != operator.TurnReport {
			continue
		}
		b, err := os.ReadFile(filepath.Join(r.dir, operator.Dir, "turns", strconv.Itoa(turn.N), "prompt.md"))
		if err != nil {
			r.t.Fatal(err)
		}
		out = append(out, string(b))
	}
	return out
}

func notesIn(t *testing.T, dir string) int {
	t.Helper()
	f, err := operator.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	notes, err := f.Notes()
	if err != nil {
		t.Fatal(err)
	}
	return len(notes)
}

// A failure inside a nested looprail makes a report due, and a report
// turn's prompt holds the notes added since the last report and none from
// before it. Each report is an operator event of its own, and the run's
// end takes one more.
func TestAReportTurnRevisesFromTheNotesSinceTheLast(t *testing.T) {
	r := newFakeRun(t)
	r.reports = true
	r.play(
		acptest.Play{When: headRunStarted, Wait: r.gate, Calls: []acptest.PlayCall{r.note("", "The run started.")}},
		acptest.Play{When: headReport, Calls: r.report("Working")},
	)
	o := r.start(Config{ReportFirst: time.Millisecond, ReportGap: time.Millisecond})
	now := time.Now()
	o.Changed(engine.Event{Step: "a", Status: engine.Passed, Loops: 1, Started: &now, Finished: &now}, nil)
	waitfor.WaitFor(t, "a's plain note", func() bool { return notesIn(t, r.dir) == 1 })
	r.open()
	waitfor.WaitFor(t, "the first report", func() bool { return len(r.kinds(engine.OperatorReport)) == 1 })
	waitfor.WaitFor(t, "the first report turn to end", func() bool {
		o.mu.Lock()
		defer o.mu.Unlock()
		return !o.reporting()
	})
	o.Changed(engine.Event{Step: "b", Status: engine.Passed, Loops: 1, Started: &now, Finished: &now}, nil)
	waitfor.WaitFor(t, "b's plain note", func() bool { return notesIn(t, r.dir) == 2 })
	o.Changed(engine.Event{Step: "w/inner", Status: engine.Running, Loops: 1, Started: &now}, nil)
	o.Changed(engine.Event{Step: "w/inner", Status: engine.Failed, Loops: 1, Started: &now, Finished: &now, Error: "exit 1"}, nil)
	waitfor.WaitFor(t, "the second report", func() bool { return len(r.kinds(engine.OperatorReport)) == 2 })
	o.End(context.Background(), 0)

	prompts := r.reportPrompts()
	if len(prompts) != 3 {
		t.Fatalf("%d report turns, want the first, the one the failure made due and the end's", len(prompts))
	}
	if first := prompts[0]; !strings.Contains(first, "- a: a passed") || !strings.Contains(first, "no report on this run yet") {
		t.Errorf("the first report's prompt:\n%s", first)
	}
	second := prompts[1]
	if !strings.Contains(second, "- b: b passed") || strings.Contains(second, "- a: ") || !strings.Contains(second, "w/inner failed.") || !strings.Contains(second, `"title":"Working"`) {
		t.Errorf("the second report's prompt:\n%s", second)
	}
	if !strings.Contains(prompts[2], "The run ended.") {
		t.Errorf("the end's report prompt:\n%s", prompts[2])
	}
	for _, ev := range r.kinds(engine.OperatorReport) {
		if ev.Text != "Working" || len(ev.Report) == 0 {
			t.Errorf("report event %+v", ev)
		}
	}
}

// A request that opens inside a nested looprail makes a report due.
func TestARequestInANestedLooprailMakesAReportDue(t *testing.T) {
	r := newFakeRun(t)
	r.reports = true
	o := r.start(Config{ReportFirst: time.Hour})
	ctx, cancel := context.WithCancel(context.Background())
	o.Waits(ctx, engine.Question{Step: "w/inner", Ask: "Which way?"})
	o.mu.Lock()
	whys := strings.Join(o.reportWhys, " ")
	o.mu.Unlock()
	cancel()
	o.End(context.Background(), 0)
	if !strings.Contains(whys, "A request opened on w/inner.") {
		t.Errorf("a report is due for %q", whys)
	}
}

// A step of a nested looprail, named under its looprail step as flow's
// childOperator names it, gets its note: by rule for a clean pass, and in a
// note turn for any other end.
func TestAStepOfANestedLooprailGetsANote(t *testing.T) {
	r := newFakeRun(t)
	r.play(
		acptest.Play{When: headRunStarted, Calls: []acptest.PlayCall{r.note("", "The run started.")}},
		acptest.Play{When: headStepEnded + "w[0]/probe", Calls: []acptest.PlayCall{r.note("w[0]/probe", "It failed on its first try.")}},
	)
	o := r.start(Config{})
	now := time.Now()
	o.Changed(engine.Event{Step: "w/inner", Status: engine.Running, Loops: 1, Started: &now}, nil)
	o.Changed(engine.Event{Step: "w/inner", Status: engine.Passed, Loops: 1, Started: &now, Finished: &now}, nil)
	o.Changed(engine.Event{Step: "w[0]/probe", Status: engine.Running, Loops: 1, Started: &now}, nil)
	o.Changed(engine.Event{Step: "w[0]/probe", Status: engine.Failed, Loops: 1, Started: &now, Finished: &now, Error: "exit 1"}, nil)
	waitfor.WaitFor(t, "both notes", func() bool { return len(r.kinds(engine.OperatorNote)) >= 3 })
	o.End(context.Background(), 0)
	got := map[string]engine.OperatorEvent{}
	for _, ev := range r.kinds(engine.OperatorNote) {
		got[ev.Step] = ev
	}
	if n := got["w/inner"]; !strings.Contains(n.Text, "passed on its first loop") || !n.Plain {
		t.Errorf("the nested step's plain note: %+v", n)
	}
	if n := got["w[0]/probe"]; n.Text != "It failed on its first try." || n.Plain {
		t.Errorf("the nested item step's note: %+v", n)
	}
}

// A report turn that runs as the run ends is ended with it, and the end's
// own report runs after it.
func TestAReportTurnRunningAsTheRunEndsEndsWithIt(t *testing.T) {
	r := newFakeRun(t)
	r.reports = true
	// A new session's first prompt holds the brief, whose "Progress
	// reports" holds headReport: the plays of the other turns come first.
	r.play(
		acptest.Play{When: headRunStarted, Calls: []acptest.PlayCall{r.note("", "The run started.")}},
		acptest.Play{When: "The run ended. Write its last report", Calls: r.report("Done")},
		acptest.Play{When: headRunEnded, Calls: []acptest.PlayCall{r.note("", "The run ended.")}},
		acptest.Play{When: headReport, Hang: true},
	)
	o := r.start(Config{ReportFirst: time.Millisecond, ReportLimit: time.Hour})
	waitfor.WaitFor(t, "the report turn to run", func() bool {
		o.mu.Lock()
		defer o.mu.Unlock()
		return slices.ContainsFunc(o.running, func(j *job) bool { return j.kind == operator.TurnReport && j.turn != nil })
	})
	o.End(context.Background(), 0)
	var reports []operator.TurnRecord
	for _, turn := range r.turns() {
		if turn.Kind == operator.TurnReport {
			reports = append(reports, turn)
		}
	}
	if len(reports) != 2 || reports[0].Outcome != operator.OutcomeCancelled || reports[1].Outcome != operator.OutcomeDone {
		t.Errorf("report turns %+v, want the one running as the run ended, cancelled, and the end's, done", reports)
	}
	if got := r.kinds(engine.OperatorReport); len(got) != 1 || got[0].Text != "Done" {
		t.Errorf("report events %+v, want the end's alone", got)
	}
}

// The end's report waits in the notes lane behind the final note and a
// step's note kept as the run ended, which take both its workers for their
// whole turn once the notes running then ran out. It has a wait of its own
// after theirs, so it lands all the same, and the exit is at most one note
// turn and one report turn later.
func TestTheEndsReportLandsAfterNotesThatTakeTheirTurn(t *testing.T) {
	const noteLimit, reportLimit = time.Second, 10 * time.Second
	r := newFakeRun(t)
	r.reports = true
	r.play(
		acptest.Play{When: headRunStarted, Calls: []acptest.PlayCall{r.note("", "The run started.")}},
		acptest.Play{When: "The run ended. Write its last report", Calls: r.report("Done")},
		acptest.Play{When: headRunEnded, Hang: true},
		acptest.Play{When: headStepEnded, Hang: true},
	)
	o := r.start(Config{TurnLimit: noteLimit, ReportFirst: time.Hour, ReportLimit: reportLimit})
	waitfor.WaitFor(t, "the first note", func() bool { return len(r.kinds(engine.OperatorNote)) == 1 })
	now := time.Now()
	// a's and b's notes take both workers, each a turn of its own, and c's
	// waits for one.
	for i, step := range []string{"a", "b", "c"} {
		o.Changed(engine.Event{Step: step, Status: engine.Running, Loops: 1, Started: &now}, nil)
		o.Changed(engine.Event{Step: step, Status: engine.Failed, Loops: 1, Started: &now, Finished: &now, Error: "exit 1"}, nil)
		waitfor.WaitFor(t, step+"'s note turn to run or wait", func() bool {
			o.mu.Lock()
			defer o.mu.Unlock()
			running := len(o.running) == min(i+1, noteWorkers) && !slices.ContainsFunc(o.running, func(j *job) bool { return j.turn == nil })
			return running && len(o.lanes[laneNotes].queue) == max(0, i+1-noteWorkers)
		})
	}
	began := time.Now()
	o.End(context.Background(), 0)
	if took := time.Since(began); took > noteLimit+reportLimit {
		t.Errorf("the end took %v, over one note turn of %v and one report turn of %v", took, noteLimit, reportLimit)
	}
	var order []operator.TurnKind
	for _, turn := range r.turns() {
		order = append(order, turn.Kind)
	}
	if len(order) == 0 || order[len(order)-1] != operator.TurnReport {
		t.Errorf("turns %v, want the end's report last", order)
	}
	if got := r.kinds(engine.OperatorReport); len(got) != 1 || got[0].Text != "Done" {
		t.Errorf("report events %+v, want the end's", got)
	}
}
