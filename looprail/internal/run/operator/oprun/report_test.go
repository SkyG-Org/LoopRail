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
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator/optools"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/userconfig"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// The report turns keep their limits whatever the run does: the first one
// minute into the run, then one after five updates or five minutes since
// the last started, whichever is first, never two less than a minute
// apart, and at most gen.max_reports, the end's left out. With both
// triggers off a run has its first alone.
func TestReportTurnsKeepTheirLimits(t *testing.T) {
	g := userconfig.DefaultGen()
	start := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name         string
		every        time.Duration
		after        int
		updateEvery  time.Duration
		want         int
		wantGap      time.Duration
		withinMinute bool
	}{
		{"busy", g.ReportEvery, g.ReportAfterUpdates, 10 * time.Second, g.MaxReports, reportGap, false},
		{"quiet", g.ReportEvery, g.ReportAfterUpdates, 0, g.MaxReports, g.ReportEvery, false},
		{"quiet, every 2 minutes", 2 * time.Minute, g.ReportAfterUpdates, 0, g.MaxReports, 2 * time.Minute, false},
		{"both off", 0, 0, 10 * time.Second, 1, 0, false},
	} {
		p := reportPlan{first: reportFirst, gap: reportGap, every: c.every, after: c.after, most: g.MaxReports}
		var taken []time.Time
		var last time.Time
		updates := 0
		for now := start; now.Before(start.Add(6 * time.Hour)); now = now.Add(10 * time.Second) {
			if c.updateEvery > 0 && now.Sub(start)%c.updateEvery == 0 {
				updates++
			}
			at, ok := p.next(start, last, len(taken), updates, time.Time{})
			if ok && !now.Before(at) {
				taken = append(taken, now)
				last, updates = now, 0
			}
		}
		if len(taken) == 0 || !taken[0].Equal(start.Add(reportFirst)) || len(taken) != c.want {
			t.Errorf("%s: %d report turns, the first at %v; want %d, the first a minute in", c.name, len(taken), taken, c.want)
			continue
		}
		for i := 1; i < len(taken); i++ {
			if gap := taken[i].Sub(taken[i-1]); gap != c.wantGap {
				t.Errorf("%s: report turns %d and %d are %v apart, want %v", c.name, i, i+1, gap, c.wantGap)
			}
		}
	}
}

// A report turn is due after the fifth update since the last started,
// even before five minutes passed.
func TestTheFifthUpdateMakesAReportDue(t *testing.T) {
	g := userconfig.DefaultGen()
	p := reportPlan{first: reportFirst, gap: reportGap, every: g.ReportEvery, after: g.ReportAfterUpdates, most: g.MaxReports}
	start := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	last := start.Add(reportFirst)
	if at, _ := p.next(start, last, 1, 4, time.Time{}); !at.Equal(last.Add(g.ReportEvery)) {
		t.Errorf("four updates: due at %v", at)
	}
	if at, _ := p.next(start, last, 1, 5, time.Time{}); !at.Equal(last.Add(reportGap)) {
		t.Errorf("five updates: due at %v, want a minute after the last", at)
	}
}

// What counts as an update is a step or an item, nested ones included,
// that passed, failed, was retried or was sent back.
func TestWhatCountsAsAnUpdate(t *testing.T) {
	now := time.Now()
	for _, c := range []struct {
		ev  engine.Event
		due bool
	}{
		{engine.Event{Step: "a", Status: engine.Running, Loops: 1, Started: &now}, false},
		{engine.Event{Step: "a", Status: engine.Passed, Loops: 1, Started: &now, Finished: &now}, true},
		{engine.Event{Step: "a", Status: engine.Skipped}, false},
		{engine.Event{Step: "w/inner", Status: engine.Failed, Loops: 1, Started: &now, Finished: &now}, true},
		{engine.Event{Step: "a", Status: engine.Running, Loops: 1, Retry: 1, Started: &now}, true},
		{engine.Event{Step: "a", Status: engine.Running, Loops: 2, Started: &now}, true},
		{engine.Event{Step: "a", Status: engine.Passed, Loops: 2, Started: &now, Finished: &now}, true},
	} {
		if got := update(c.ev); got != c.due {
			t.Errorf("%+v: an update %v, want %v", c.ev, got, c.due)
		}
	}
}

// report is the tool call of report.post with now: it journals the
// report and adds it to reports.jsonl, as the tool does.
func (r *fakeRun) report(now string) []acptest.PlayCall { return r.reportFocus(now, "") }

// reportFocus is report with the picture focus, none when it is empty.
func (r *fakeRun) reportFocus(now, focus string) []acptest.PlayCall {
	line := `{"v":3,"now":"` + now + `"`
	if focus != "" {
		line += `,"focus":` + focus
	}
	line += "}"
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

// Two updates, the second a failure inside a nested looprail, make a
// report due with gen.report_after_updates = 2, and a report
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
	gen := userconfig.Gen{ReportAfterUpdates: 2, MaxReports: 24}
	o := r.start(Config{ReportFirst: time.Millisecond, ReportGap: time.Millisecond, GenSettings: &gen})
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
	if !strings.Contains(second, "- b: b passed") || strings.Contains(second, "- a: ") || !strings.Contains(second, "w/inner failed.") || !strings.Contains(second, `"now":"Working"`) {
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

// writeDesign gives the run an events.jsonl with the design of an
// invented looprail: an outline, a writer, a critic that sends the draft
// back, and the parts of a for_each looprail step.
func (r *fakeRun) writeDesign() {
	r.t.Helper()
	lines := `{"event":"design","looprail":"essay","steps":[{"step":"outline","kind":"agent"},{"step":"write","kind":"agent","needs":["outline"]},` +
		`{"step":"critic","kind":"agent-gate","needs":["write"],"on_fail":"write"},{"step":"w","kind":"looprail","for_each":"{{ inputs.parts }}"},{"step":"w/inner","kind":"agent"}]}` + "\n" +
		`{"event":"run","state":"running","operator":true}` + "\n"
	if err := os.WriteFile(filepath.Join(r.dir, rundir.EventsFile), []byte(lines), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

// When more than half of the live steps are off the last scene's
// picture, a report turn is due at once, and the prompt names how many and
// under which part of the run; with none off it, the prompt asks for no
// redraw.
func TestStepsOffThePictureMakeAReportDue(t *testing.T) {
	r := newFakeRun(t)
	o := r.start(Config{ReportFirst: time.Hour})
	defer o.End(context.Background(), 0)
	o.mu.Lock()
	o.report = &optools.Report{V: 3, Now: "Drafting", Focus: &optools.Focus{Shape: "fact", Ref: "write"}}
	o.mu.Unlock()
	// write runs longest, so the agent card the page draws with no agent
	// step named is write, in the picture already.
	now, early := time.Now(), time.Now().Add(-time.Minute)
	o.Changed(engine.Event{Step: "write", Kind: "agent", Status: engine.Running, Loops: 1, Started: &early}, nil)
	if line := o.pictureLine(); !strings.Contains(line, "draws every live step") {
		t.Errorf("with every running step on the picture: %q", line)
	}
	for _, step := range []string{"w[0]/inner", "w[1]/inner"} {
		o.Changed(engine.Event{Step: step, Kind: "agent", Status: engine.Running, Loops: 1, Started: &now}, nil)
	}
	o.mu.Lock()
	due, whys := o.offDue, strings.Join(o.reportWhys, " ")
	o.mu.Unlock()
	if !due || !strings.Contains(whys, "2 of the 3 live steps are neither in your picture nor your agent step") {
		t.Errorf("off the picture: due %v, whys %q", due, whys)
	}
	if line := o.pictureLine(); !strings.Contains(line, "2 of the 3 live steps are neither in your picture nor your agent step: 2 under w.") {
		t.Errorf("the prompt's line: %q", line)
	}
}

// The operator counts the live steps as the Gen page does: a step that
// failed stays live, a gate whose rejection sends the run back does not,
// and a step that runs no looprail is live while one of its items is.
func TestTheOperatorCountsLiveStepsAsThePage(t *testing.T) {
	r := newFakeRun(t)
	o := r.start(Config{ReportFirst: time.Hour})
	defer o.End(context.Background(), 0)
	o.mu.Lock()
	o.report = &optools.Report{V: 3, Now: "Drafting", Focus: &optools.Focus{Shape: "fact", Ref: "write"}}
	o.mu.Unlock()
	now := time.Now()
	item := 2
	for _, ev := range []engine.Event{
		{Step: "write", Kind: "agent", Status: engine.Running, Loops: 1, Started: &now},
		{Step: "write", Kind: "agent", Status: engine.Failed, Loops: 1, Started: &now, Finished: &now},
		{Step: "check", Kind: "agent-gate", Status: engine.Failed, Outcome: engine.Rejected, Loops: 1, Started: &now, Finished: &now},
		{Step: "each", Kind: "shell", Status: engine.Running, Loops: 1, Item: &item, Started: &now},
	} {
		o.Changed(ev, nil)
	}
	o.mu.Lock()
	off, live := o.offPicture()
	o.mu.Unlock()
	if live != 2 || !slices.Equal(off, []string{"each"}) {
		t.Errorf("live %d, off the picture %q", live, off)
	}
	item2 := engine.Event{Step: "each", Kind: "shell", Status: engine.Passed, Loops: 1, Item: &item, Started: &now, Finished: &now}
	o.Changed(item2, nil)
	o.mu.Lock()
	off, live = o.offPicture()
	o.mu.Unlock()
	if live != 1 || len(off) != 0 {
		t.Errorf("once the item passed: live %d, off the picture %q", live, off)
	}
}

// The operator draws on the page what its agent card shows, as
// gen.AgentOf picks it: the agent step the report names, else the one
// running longest. A step that asks a person or failed is in what asks a
// person, so it is never off the picture.
func TestTheOperatorCountsThePagesAgentStep(t *testing.T) {
	r := newFakeRun(t)
	o := r.start(Config{ReportFirst: time.Hour})
	defer o.End(context.Background(), 0)
	early, late := time.Now().Add(-time.Minute), time.Now()
	for _, ev := range []engine.Event{
		{Step: "outline", Kind: "agent", Status: engine.Running, Loops: 1, Started: &early},
		{Step: "write", Kind: "agent", Status: engine.Running, Loops: 1, Started: &late},
		{Step: "fetch", Kind: "shell", Status: engine.Running, Loops: 1, Started: &late},
		{Step: "approve", Kind: "human", Status: engine.Running, Loops: 1, Started: &late},
		{Step: "build", Kind: "shell", Status: engine.Failed, Loops: 1, Started: &late, Finished: &late},
	} {
		o.Changed(ev, nil)
	}
	fact := &optools.Focus{Shape: "fact", Ref: "fetch"}
	for _, c := range []struct {
		ref  string
		want []string
	}{{"", []string{"write"}}, {"write", []string{"outline"}}} {
		o.mu.Lock()
		o.asking["approve"] = 1
		o.report = &optools.Report{V: 3, Now: "Writing", Focus: fact, Agent: &optools.Agent{Ref: c.ref}}
		off, live := o.offPicture()
		o.mu.Unlock()
		if live != 5 || !slices.Equal(off, c.want) {
			t.Errorf("agent %q: live %d, off the picture %q", c.ref, live, off)
		}
	}
}

// A report turn due as the run moves off the picture waits for the
// minute between report turns and for the redraw limit since the scene
// was drawn, and none is due once the run took its most.
func TestAReportDueOffThePictureKeepsTheLimits(t *testing.T) {
	p := reportPlan{first: reportFirst, gap: reportGap, most: 2}
	at := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	if soon, ok := p.soon(at, at, 3*time.Minute, 1); !ok || !soon.Equal(at.Add(3*time.Minute)) {
		t.Errorf("within the redraw limit: %v %v", soon, ok)
	}
	if soon, ok := p.soon(at, at.Add(-time.Hour), 3*time.Minute, 1); !ok || !soon.Equal(at.Add(reportGap)) {
		t.Errorf("past the redraw limit: %v %v", soon, ok)
	}
	if _, ok := p.soon(at, at, 0, 2); ok {
		t.Error("due past the most report turns")
	}
}

// The same looprail run twice: the second run's first report prompt holds
// its design and nothing of the first run's scene.
func TestASecondRunStartsFromABlankSlate(t *testing.T) {
	var firsts []string
	for i := range 2 {
		r := newFakeRun(t)
		r.reports = true
		r.writeDesign()
		calls := r.report("Writing")
		if i == 0 {
			calls = r.reportFocus("Writing", `{"shape":"scene","places":[{"label":"Shaping the argument","refs":["write"]}]}`)
		}
		r.play(
			acptest.Play{When: headRunStarted, Wait: r.gate, Calls: []acptest.PlayCall{r.note("", "The run started.")}},
			acptest.Play{When: headReport, Calls: calls},
		)
		o := r.start(Config{ReportFirst: time.Millisecond, ReportGap: time.Millisecond})
		r.open()
		waitfor.WaitFor(t, "the first report", func() bool { return len(r.kinds(engine.OperatorReport)) == 1 })
		o.End(context.Background(), 0)
		firsts = append(firsts, r.reportPrompts()[0])
	}
	second := firsts[1]
	if strings.Contains(second, "Shaping the argument") || !strings.Contains(second, "no report on this run yet") ||
		!strings.Contains(second, "The run's design") || !strings.Contains(second, "- critic (agent-gate, sends back to write)") {
		t.Errorf("the second run's first report prompt:\n%s", second)
	}
}

// While an agent step writes thoughts or messages, a report turn is due
// at most once gen.agent_report_minutes after the last, and none for that
// trigger while it wrote nothing new; with 0 the trigger is off.
func TestTheAgentsWordsMakeAReportDue(t *testing.T) {
	start := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	last := start.Add(reportFirst)
	p := reportPlan{first: reportFirst, gap: reportGap, every: 5 * time.Minute, agent: 2 * time.Minute, most: 60}
	if at, _ := p.next(start, last, 1, 0, last.Add(10*time.Second)); !at.Equal(last.Add(2 * time.Minute)) {
		t.Errorf("the agent said something: due at %v", at)
	}
	if at, _ := p.next(start, last, 1, 0, last.Add(-time.Second)); !at.Equal(last.Add(5 * time.Minute)) {
		t.Errorf("the agent said nothing new: due at %v", at)
	}
	p.agent = 0
	if at, _ := p.next(start, last, 1, 0, last.Add(10*time.Second)); !at.Equal(last.Add(5 * time.Minute)) {
		t.Errorf("the trigger off: due at %v", at)
	}
	// Over a 40-minute agent step that writes every few seconds, the
	// trigger takes a turn every two minutes, within gen.max_reports.
	p.agent = 2 * time.Minute
	taken, last := 0, time.Time{}
	for now := start; now.Before(start.Add(40 * time.Minute)); now = now.Add(5 * time.Second) {
		if at, ok := p.next(start, last, taken, 0, now); ok && !now.Before(at) {
			taken, last = taken+1, now
		}
	}
	if taken != 20 || taken > userconfig.DefaultGen().MaxReports {
		t.Errorf("a 40-minute agent step takes %d report turns", taken)
	}
}

// An agent step's thought makes a report due once the last report turn
// started, and leaves the step not quiet. A call with no result past its
// quiet_ok makes one due, and so does the call's end.
func TestAnAgentsSilenceMakesAReportDue(t *testing.T) {
	r := newFakeRun(t)
	r.reports = true
	o := r.start(Config{ReportFirst: time.Hour})
	defer o.End(context.Background(), 0)
	now := time.Now()
	o.mu.Lock()
	o.reportLast = now.Add(-time.Second)
	o.quietOK = 50 * time.Millisecond
	o.mu.Unlock()
	o.Changed(engine.Event{Step: "write", Kind: "agent", Status: engine.Running, Loops: 1, Started: &now}, nil)
	o.Live("write", nil, engine.LiveThought, "Reading the outline.")
	o.mu.Lock()
	said, mayStall := o.said.After(o.reportLast), o.mayStall["write"]
	o.mu.Unlock()
	if !said {
		t.Error("a thought is not heard")
	}
	if mayStall {
		t.Error("a step whose newest record is a thought may stall")
	}
	o.Live("write", nil, engine.LiveTool, "call: Bash")
	waitfor.WaitFor(t, "the stall", func() bool {
		o.mu.Lock()
		defer o.mu.Unlock()
		return o.stalled["write"]
	})
	o.mu.Lock()
	due, whys := o.quietDue, strings.Join(o.reportWhys, " ")
	o.quietDue, o.reportWhys = false, nil
	o.mu.Unlock()
	if !due || !strings.Contains(whys, "write has been inside one tool call") {
		t.Errorf("past its quiet_ok: due %v, whys %q", due, whys)
	}
	o.Live("write", nil, engine.LiveTool, "Bash done")
	o.mu.Lock()
	due, whys = o.quietDue, strings.Join(o.reportWhys, " ")
	stalled, mayStall := o.stalled["write"], o.mayStall["write"]
	o.mu.Unlock()
	if !due || stalled || mayStall || !strings.Contains(whys, "write wrote again after") {
		t.Errorf("its call ended: due %v, stalled %v, may stall %v, whys %q", due, stalled, mayStall, whys)
	}
	// Two calls side by side: the first one's result leaves the second
	// open, and the step stalls inside it.
	o.mu.Lock()
	o.quietDue, o.reportWhys = false, nil
	o.mu.Unlock()
	o.Live("write", nil, engine.LiveTool, "call: Read")
	o.Live("write", nil, engine.LiveTool, "call: Bash")
	o.Live("write", nil, engine.LiveTool, "Read done")
	waitfor.WaitFor(t, "the stall inside the second call", func() bool {
		o.mu.Lock()
		defer o.mu.Unlock()
		return o.stalled["write"] && o.quietDue
	})
	o.Live("write", nil, engine.LiveTool, "Bash done")
	o.mu.Lock()
	stalled, mayStall = o.stalled["write"], o.mayStall["write"]
	o.mu.Unlock()
	if stalled || mayStall {
		t.Errorf("both calls ended: stalled %v, may stall %v", stalled, mayStall)
	}
	o.Changed(engine.Event{Step: "write", Kind: "agent", Status: engine.Passed, Loops: 1, Started: &now, Finished: &now}, nil)
	o.mu.Lock()
	_, watched := o.agents["write"]
	o.mu.Unlock()
	if watched {
		t.Error("a passed agent step is still watched")
	}
}
