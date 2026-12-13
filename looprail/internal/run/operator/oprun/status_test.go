package oprun

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/acptest"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// status is the tool call of status.post with headline: it journals the
// entry and adds the update to status.jsonl, as the tool does.
func (r *fakeRun) status(headline string) []acptest.PlayCall {
	s := operator.Status{Time: time.Now().UTC(), Headline: headline, Confidence: operator.ConfidenceLow}
	line, err := json.Marshal(s)
	if err != nil {
		r.t.Fatal(err)
	}
	return []acptest.PlayCall{
		r.journal("status_post", operator.Entry{Kind: operator.EntryStatus, Status: &s}),
		{Tool: "mcp__" + operator.ToolsServerName + "__status_post", Append: filepath.Join(r.dir, operator.Dir, "status.jsonl"), Line: string(line)},
	}
}

// statusJobs are the status turns queued and running.
func (o *Operator) statusJobs() (queued, running int) {
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, j := range o.lanes[laneNotes].queue {
		if j.kind == operator.TurnStatus {
			queued++
		}
	}
	for _, j := range o.running {
		if j.kind == operator.TurnStatus {
			running++
		}
	}
	return queued, running
}

// dropStatus drops the status turn queued, and takes what changed as
// posted, as a status turn that posted would.
func (o *Operator) dropStatus(t *testing.T) {
	t.Helper()
	o.mu.Lock()
	var id string
	for _, j := range o.lanes[laneNotes].queue {
		if j.kind == operator.TurnStatus {
			id = j.id
		}
	}
	o.posted = o.changes
	o.mu.Unlock()
	if err := o.Stop(id); err != nil {
		t.Fatal(err)
	}
}

// TestAStatusTurnPostsEachIntervalWhileAStepRuns runs a step under a short
// status_every and finds an update posted, then another once the run
// moved, each an operator status event of its own turn, and never two
// status turns at once.
func TestAStatusTurnPostsEachIntervalWhileAStepRuns(t *testing.T) {
	r := newFakeRun(t)
	r.play(acptest.Play{When: headStatus, Calls: r.status("Coding.")})
	o := r.start(Config{StatusEvery: 20 * time.Millisecond})
	now := time.Now()
	o.Changed(engine.Event{Step: "a", Status: engine.Running, Loops: 1, Started: &now}, nil)
	waitfor.WaitFor(t, "a status update", func() bool { return len(r.kinds(engine.OperatorStatus)) >= 1 })
	o.Changed(engine.Event{Step: "a", Status: engine.Running, Loops: 2, Started: &now}, nil)
	waitfor.WaitFor(t, "a second status update", func() bool { return len(r.kinds(engine.OperatorStatus)) >= 2 })
	// A turn sends its update before it ends, and End cancels a status turn
	// still running, so wait for the two turns to end first.
	waitfor.WaitFor(t, "two status turns done", func() bool {
		done := 0
		for _, turn := range r.turns() {
			if turn.Kind == operator.TurnStatus && turn.Outcome == operator.OutcomeDone {
				done++
			}
		}
		return done >= 2
	})
	o.End(context.Background(), 0)
	for _, ev := range r.kinds(engine.OperatorStatus) {
		if ev.Status == nil || ev.Status.Headline != "Coding." || ev.Status.Confidence != operator.ConfidenceLow || ev.Text != "Coding." {
			t.Errorf("status event %+v", ev)
		}
	}
	var spans [][2]time.Time
	for _, turn := range r.turns() {
		if turn.Kind != operator.TurnStatus {
			continue
		}
		if turn.Outcome != operator.OutcomeDone || turn.Result != "Coding." || turn.Started == nil || turn.Ended == nil {
			t.Errorf("status turn %+v", turn)
			continue
		}
		spans = append(spans, [2]time.Time{*turn.Started, *turn.Ended})
	}
	if len(spans) < 2 {
		t.Fatalf("%d status turns", len(spans))
	}
	slices.SortFunc(spans, func(a, b [2]time.Time) int { return a[0].Compare(b[0]) })
	for i := 1; i < len(spans); i++ {
		if spans[i][0].Before(spans[i-1][1]) {
			t.Errorf("status turns %d and %d ran at once", i, i+1)
		}
	}
	if got := r.kinds(engine.OperatorFailed); len(got) != 0 {
		t.Errorf("failed %+v", got)
	}
}

// TestATickQueuesAStatusTurnOnlyWhenTheRunMoved holds the notes lane on the
// run's start and ticks by hand: the first tick queues a turn, a tick with
// one queued queues none, a tick with nothing changed none, a step that
// ran again or a known estimate where the last update had none one, and
// none while the run waits only for a person or once it ended.
func TestATickQueuesAStatusTurnOnlyWhenTheRunMoved(t *testing.T) {
	r := newFakeRun(t)
	r.play(acptest.Play{When: headRunStarted, Wait: r.gate})
	o := r.start(Config{StatusEvery: time.Hour})
	ended := false
	defer func() {
		if !ended {
			r.open()
			o.End(context.Background(), 0)
		}
	}()
	tick := func(want int, why string) {
		t.Helper()
		o.statusTick()
		if q, _ := o.statusJobs(); q != want {
			t.Fatalf("%s: %d status turns queued, want %d", why, q, want)
		}
	}
	tick(1, "the first tick")
	tick(1, "a tick with one queued")
	o.dropStatus(t)
	f, err := operator.Open(r.dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.AppendStatus(operator.Status{Headline: "Coding.", Confidence: operator.ConfidenceLow}); err != nil {
		t.Fatal(err)
	}
	tick(0, "nothing changed")
	now := time.Now()
	o.Changed(engine.Event{Step: "a", Status: engine.Running, Loops: 1, Started: &now}, nil)
	tick(1, "a step started")
	o.dropStatus(t)
	at := time.Now().UTC()
	if err := f.AppendStatus(operator.Status{Headline: "Coding.", Confidence: operator.ConfidenceLow, ETA: &operator.Estimate{From: at.Add(time.Hour), To: at.Add(2 * time.Hour)}}); err != nil {
		t.Fatal(err)
	}
	tick(1, "the estimate went unknown")
	o.dropStatus(t)
	if err := f.AppendStatus(operator.Status{Headline: "Coding.", Confidence: operator.ConfidenceLow}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	o.Waits(ctx, engine.Question{Step: "a", Ask: "Ship it?", Choices: []string{"yes", "no"}})
	tick(0, "the run waits only for a person")
	cancel()
	waitForUnmarked(t, o, "a")
	tick(1, "the question closed")
	done := make(chan struct{})
	go func() {
		o.End(context.Background(), 0)
		close(done)
	}()
	waitfor.WaitFor(t, "End to drop the status turn", func() bool {
		q, _ := o.statusJobs()
		o.mu.Lock()
		defer o.mu.Unlock()
		return q == 0 && o.statusTimer == nil
	})
	o.statusTick()
	if q, _ := o.statusJobs(); q != 0 {
		t.Errorf("%d status turns queued once the run ended", q)
	}
	r.open()
	<-done
	ended = true
	for _, turn := range r.turns() {
		if turn.Kind == operator.TurnStatus {
			t.Errorf("a status turn ran: %+v", turn)
		}
	}
}

// TestAUnitsEndWantsAStatusTurn holds the notes lane on the run's start and
// ends units: the run's first to pass queues a status turn, a short step,
// a failed one or a looprail step child's step after it wants none, and a
// step or an item of a for_each step that worked longStep or more is named
// to the status turn queued, without a second one, a slash in its name or
// not, all without waiting for status_every.
func TestAUnitsEndWantsAStatusTurn(t *testing.T) {
	r := newFakeRun(t)
	r.play(acptest.Play{When: headRunStarted, Wait: r.gate})
	o := r.start(Config{StatusEvery: time.Hour})
	defer func() {
		r.open()
		o.End(context.Background(), 0)
	}()
	now := time.Now()
	end := func(step string, item *int, status string, took time.Duration) {
		t.Helper()
		started := now.Add(-took)
		o.Changed(engine.Event{Step: step, Item: item, Status: engine.Running, Loops: 1, Started: &started}, nil)
		o.Changed(engine.Event{Step: step, Item: item, Status: status, Loops: 1, Started: &started, Finished: &now}, nil)
	}
	wanted := func(want ...string) {
		t.Helper()
		if q, _ := o.statusJobs(); q != 1 {
			t.Fatalf("%d status turns queued, want 1", q)
		}
		o.mu.Lock()
		got := slices.Clone(o.revise)
		o.mu.Unlock()
		if len(got) != len(want) {
			t.Fatalf("wanted for %q, want %d ends", got, len(want))
		}
		for i, w := range want {
			if !strings.HasPrefix(got[i], w+" just passed") {
				t.Errorf("wanted for %q, want %q", got[i], w)
			}
		}
	}
	end("short", nil, engine.Passed, time.Minute)
	wanted("Step short")
	o.mu.Lock()
	var prompt string
	for _, j := range o.lanes[laneNotes].queue {
		if j.kind == operator.TurnStatus {
			prompt = j.prompt
		}
	}
	o.mu.Unlock()
	if !strings.Contains(prompt, "Step short just passed, after working 1m0s.") {
		t.Errorf("status prompt %q", prompt)
	}
	zero, one := 0, 1
	end("again", nil, engine.Passed, time.Minute)
	end("broke", nil, engine.Failed, 2*longStep)
	end("each", &zero, engine.Passed, time.Minute)
	o.Changed(engine.Event{Step: "child", Status: engine.Running, Loops: 1, Started: &now}, nil)
	end("child/inner", nil, engine.Passed, 2*longStep)
	wanted("Step short")
	end("ci/build", nil, engine.Passed, longStep)
	end("each", &one, engine.Passed, 2*longStep)
	wanted("Step short", "Step ci/build", "Item each[1]")
}

// TestAUnitsWorkLeavesOutItsWaitsForAPerson finds how long a unit worked:
// from its start to its end, less the time any question under it was open,
// each span counted once however many were open, and from a start again.
func TestAUnitsWorkLeavesOutItsWaitsForAPerson(t *testing.T) {
	at := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	o := blank(Config{})
	ask := func(key string, from, to time.Duration) {
		units := waitUnits(key)
		o.waitOpens(units, at.Add(from))
		if to >= 0 {
			o.waitCloses(units, at.Add(to))
		}
	}
	ended := func(step string, item *int, started, finished time.Duration) engine.Event {
		s, f := at.Add(started), at.Add(finished)
		return engine.Event{Step: step, Item: item, Status: engine.Passed, Started: &s, Finished: &f}
	}
	if got := waitUnits("run[1]/code[2]"); !slices.Equal(got, []string{"run[1]/code[2]", "run", "run[1]", "run[1]/code"}) {
		t.Errorf("units %q", got)
	}
	// A human step that waited 3 of its 4 minutes worked 1.
	ask("human", 0, 3*time.Minute)
	if got := o.worked("human", ended("human", nil, -time.Minute, 3*time.Minute)); got != time.Minute {
		t.Errorf("the human step worked %s, want 1m", got)
	}
	if got := o.worked("human", ended("human", nil, 0, 5*time.Minute)); got != 5*time.Minute {
		t.Errorf("the human step's wait counted twice: it worked %s, want 5m", got)
	}
	// Two items asked over minutes 0 to 2 and 1 to 3: the for_each step
	// waited 3 minutes, and each item its own.
	zero, one := 0, 1
	first, second := waitUnits("each[0]"), waitUnits("each[1]")
	o.waitOpens(first, at)
	o.waitOpens(second, at.Add(time.Minute))
	o.waitCloses(first, at.Add(2*time.Minute))
	o.waitCloses(second, at.Add(3*time.Minute))
	if got := o.worked("each[1]", ended("each", &one, 0, 4*time.Minute)); got != 2*time.Minute {
		t.Errorf("item 1 worked %s, want 2m", got)
	}
	if got := o.worked("each", ended("each", nil, 0, 10*time.Minute)); got != 7*time.Minute {
		t.Errorf("the for_each step worked %s, want 7m", got)
	}
	// A question still open as the unit ends counts to its end.
	ask("each[0]", 3*time.Minute, -1)
	if got := o.worked("each[0]", ended("each", &zero, 0, 4*time.Minute)); got != time.Minute {
		t.Errorf("item 0 worked %s, want 1m", got)
	}
	// A step started again forgets its earlier waits.
	ask("loop", 0, 3*time.Minute)
	o.startedWork("loop")
	if got := o.worked("loop", ended("loop", nil, 3*time.Minute, 5*time.Minute)); got != 2*time.Minute {
		t.Errorf("the step started again worked %s, want 2m", got)
	}
}

// TestALongEndWaitsForTheRunningStatusTurnAndTheGap ends long steps while
// a status turn runs and finds neither dropped nor a turn of its own: once
// the running turn ends, the revision waits for statusGap from its start,
// and then one status turn names both.
func TestALongEndWaitsForTheRunningStatusTurnAndTheGap(t *testing.T) {
	r := newFakeRun(t)
	gate := filepath.Join(r.work, "status-gate")
	r.play(acptest.Play{When: headStatus, Wait: gate})
	o := r.start(Config{StatusEvery: time.Hour, StatusGap: time.Hour})
	defer o.End(context.Background(), 0)
	now := time.Now()
	end := func(step string, took time.Duration) {
		t.Helper()
		started := now.Add(-took)
		o.Changed(engine.Event{Step: step, Status: engine.Running, Loops: 1, Started: &started}, nil)
		o.Changed(engine.Event{Step: step, Status: engine.Passed, Loops: 1, Started: &started, Finished: &now}, nil)
	}
	end("first", time.Minute)
	waitfor.WaitFor(t, "the first status turn to run", func() bool {
		o.mu.Lock()
		defer o.mu.Unlock()
		return slices.ContainsFunc(o.running, func(j *job) bool { return j.kind == operator.TurnStatus && j.turn != nil })
	})
	end("build", 2*longStep)
	end("test", 2*longStep)
	if q, running := o.statusJobs(); q != 0 || running != 1 {
		t.Fatalf("%d status turns queued and %d running while one runs, want 0 and 1", q, running)
	}
	if err := os.WriteFile(gate, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	waitfor.WaitFor(t, "the revision to wait for the gap", func() bool {
		o.mu.Lock()
		defer o.mu.Unlock()
		return o.reviseTimer != nil && !slices.ContainsFunc(o.running, func(j *job) bool { return j.kind == operator.TurnStatus })
	})
	if q, _ := o.statusJobs(); q != 0 {
		t.Fatalf("%d status turns queued inside the gap", q)
	}
	o.mu.Lock()
	o.reviseTimer.Stop()
	o.lastStatus = o.lastStatus.Add(-o.statusGap)
	o.mu.Unlock()
	o.reviseDue()
	waitfor.WaitFor(t, "two status turns done", func() bool {
		done := 0
		for _, turn := range r.turns() {
			if turn.Kind == operator.TurnStatus && turn.Ended != nil {
				done++
			}
		}
		return done == 2
	})
	f, err := operator.Open(r.dir)
	if err != nil {
		t.Fatal(err)
	}
	var prompts []string
	for _, turn := range r.turns() {
		if turn.Kind == operator.TurnStatus {
			b, err := os.ReadFile(filepath.Join(f.TurnDir(turn.N), "prompt.md"))
			if err != nil {
				t.Fatal(err)
			}
			prompts = append(prompts, string(b))
		}
	}
	if len(prompts) != 2 || !strings.Contains(prompts[0], "Step first just passed") ||
		!strings.Contains(prompts[1], "Step build just passed, after working 4m0s.\nStep test just passed") {
		t.Errorf("status prompts %q", prompts)
	}
}

func TestTheEstimateMovesByATenth(t *testing.T) {
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	now := at.Add(10 * time.Minute)
	// The last update gave 100 minutes left: a tenth is 10 minutes.
	last := operator.Status{Time: at, ETA: &operator.Estimate{From: at.Add(50 * time.Minute), To: at.Add(100 * time.Minute)}}
	est := func(from, to time.Duration) *operator.Estimate {
		return &operator.Estimate{From: at.Add(from), To: at.Add(to)}
	}
	own := func(e *operator.Estimate) *operator.Estimate {
		e.Source = events.ETAOperator
		return e
	}
	for name, tc := range map[string]struct {
		last operator.Status
		cur  *operator.Estimate
		want bool
	}{
		"the same":             {last, est(50*time.Minute, 100*time.Minute), false},
		"within a tenth":       {last, est(55*time.Minute, 109*time.Minute), false},
		"the end by a tenth":   {last, est(50*time.Minute, 110*time.Minute), true},
		"the start by a tenth": {last, est(39*time.Minute, 100*time.Minute), true},
		"known to unknown":     {last, nil, true},
		"unknown to known":     {operator.Status{Time: at}, est(time.Minute, 2*time.Minute), true},
		"unknown both":         {operator.Status{Time: at}, nil, false},
		// 5 minutes left: a tenth is 30 seconds.
		"a short tenth": {operator.Status{Time: at, ETA: est(4*time.Minute, 5*time.Minute)}, est(4*time.Minute+30*time.Second, 5*time.Minute), true},
		// No time left, or past it: a move under a minute is none.
		"no time left":         {operator.Status{Time: at, ETA: est(0, 0)}, est(30*time.Second, 30*time.Second), false},
		"no time left, moved":  {operator.Status{Time: at, ETA: est(0, 0)}, est(time.Minute, time.Minute), true},
		"past its time":        {operator.Status{Time: at, ETA: est(-2*time.Minute, -time.Minute)}, est(-2*time.Minute, -time.Minute+30*time.Second), false},
		"past its time, moved": {operator.Status{Time: at, ETA: est(-2*time.Minute, -time.Minute)}, est(-2*time.Minute, time.Minute), true},
		// Without a time, the update counts as posted now, past its end.
		"no time":        {operator.Status{ETA: est(0, 0)}, est(30*time.Second, 30*time.Second), false},
		"no time, moved": {operator.Status{ETA: est(0, 0)}, est(2*time.Minute, 2*time.Minute), true},
		// The operator's own estimate moves only once its latest end passed.
		"own, looprail's far off": {operator.Status{Time: at, ETA: own(est(20*time.Minute, 30*time.Minute))}, est(50*time.Minute, 100*time.Minute), false},
		"own, looprail's unknown": {operator.Status{Time: at, ETA: own(est(20*time.Minute, 30*time.Minute))}, nil, false},
		"own, its end passed":     {operator.Status{Time: at, ETA: own(est(5*time.Minute, 10*time.Minute))}, nil, true},
	} {
		if got := moved(tc.last, tc.cur, now); got != tc.want {
			t.Errorf("%s: moved %v, want %v", name, got, tc.want)
		}
	}
}

// TestTheRunWaitsOnlyForAPersonWhenEachRunningUnitDoes asks under a running
// unit, an item of a for_each step or a step of a looprail step's child, as
// flow names them, and finds the run waits only for a person when each
// running unit is asked or has an asked unit under it.
func TestTheRunWaitsOnlyForAPersonWhenEachRunningUnitDoes(t *testing.T) {
	for name, tc := range map[string]struct {
		running, asking []string
		want            bool
	}{
		"nothing asked":          {running: []string{"a"}},
		"the unit asked":         {running: []string{"a"}, asking: []string{"a"}, want: true},
		"another unit runs":      {running: []string{"a", "b"}, asking: []string{"a"}},
		"an item asked":          {running: []string{"a", "a[0]"}, asking: []string{"a[0]"}, want: true},
		"a child step asked":     {running: []string{"run", "run/code"}, asking: []string{"run/code"}, want: true},
		"an item's child asked":  {running: []string{"run", "run[1]", "run[1]/code"}, asking: []string{"run[1]/code"}, want: true},
		"a name it starts":       {running: []string{"run", "runner"}, asking: []string{"runner"}},
		"another child runs":     {running: []string{"run", "run/code", "run/review"}, asking: []string{"run/code"}},
		"asked, nothing running": {asking: []string{"a"}, want: true},
	} {
		o := &Operator{status: map[string]string{}, asking: map[string]int{}}
		for _, k := range tc.running {
			o.status[k] = engine.Running
		}
		o.status["done"] = engine.Passed
		for _, k := range tc.asking {
			o.asking[k] = 1
		}
		if got := o.waitsOnlyForPerson(); got != tc.want {
			t.Errorf("%s: waits only for a person %v, want %v", name, got, tc.want)
		}
	}
}

// TestAStatusSavedAsTheRunEndsIsHeard reads a status turn's journal once the
// run ended it, holding the update the tool saved before, and finds the
// update sent as an event, as status.jsonl keeps it, and not taken as
// posting what changed.
func TestAStatusSavedAsTheRunEndsIsHeard(t *testing.T) {
	f, err := operator.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	turn, err := f.NewTurn(operator.TurnStatus)
	if err != nil {
		t.Fatal(err)
	}
	journal, err := f.Journal(turn.N)
	if err != nil {
		t.Fatal(err)
	}
	if err := journal.Append(operator.Entry{Kind: operator.EntryStatus, Status: &operator.Status{Time: time.Now().UTC(), Headline: "Coding.", Confidence: operator.ConfidenceLow}}); err != nil {
		t.Fatal(err)
	}
	tr, err := newTranscript(filepath.Join(t.TempDir(), "transcript.md"), func(s string) string { return s }, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer tr.close()
	var events []engine.OperatorEvent
	o := &Operator{folder: f, hide: func(s string) string { return s }, changes: 3}
	o.cfg.Emit = func(ev engine.OperatorEvent) { events = append(events, ev) }
	halted, halt := context.WithCancelCause(context.Background())
	halt(errRunEnded)
	st := &turnState{o: o, j: &job{kind: operator.TurnStatus, seen: 3, halted: halted, halt: halt}, journal: journal, tr: tr, hide: o.hide}
	st.read()
	if len(events) != 1 || events[0].Kind != engine.OperatorStatus || events[0].Status == nil || events[0].Status.Headline != "Coding." {
		t.Errorf("events %+v, want the status", events)
	}
	if o.posted != 0 {
		t.Errorf("posted %d once the run ended, want 0", o.posted)
	}
}

// TestStatusEverySetsTheTrigger finds a file that leaves status_every out
// ticks every 10 minutes, and "off" never, an override for tests or not.
func TestStatusEverySetsTheTrigger(t *testing.T) {
	for name, tc := range map[string]struct {
		field string
		cfg   Config
		want  time.Duration
	}{
		"left out":         {want: spec.DefaultStatusEvery},
		"5m":               {field: `status_every = "5m"`, want: 5 * time.Minute},
		"off":              {field: `status_every = "off"`},
		"off, overridden":  {field: `status_every = "off"`, cfg: Config{StatusEvery: time.Millisecond}},
		"left, overridden": {cfg: Config{StatusEvery: time.Second}, want: time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "w.toml")
			text := "[metadata]\nspec_version = \"1.1.2\"\nname = \"w\"\n\n[operator]\nagent = { name = \"ops\" }\n" + tc.field +
				"\n\n[agents.ops]\nlifetime = \"run\"\n\n[[agents.ops.llm]]\ncommand = [\"/bin/true\"]\n\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"true\"]\n"
			if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
			f, err := spec.Load(path)
			if err != nil {
				t.Fatal(err)
			}
			cfg := tc.cfg
			cfg.Dir, cfg.File, cfg.Self = dir, f, []string{"/bin/true"}
			o, err := newOperator(cfg)
			if err != nil {
				t.Fatal(err)
			}
			if o.statusEvery != tc.want {
				t.Errorf("every %v, want %v", o.statusEvery, tc.want)
			}
		})
	}
}

// TestEndCancelsARunningStatusTurn ends the run while a status turn runs,
// and finds the turn cancelled, no status event, the operator not failed
// and the final note written in the notes lane the status turn held.
func TestEndCancelsARunningStatusTurn(t *testing.T) {
	r := newFakeRun(t)
	r.play(acptest.Play{When: headStatus, Hang: true}, acptest.Play{When: headRunEnded, Calls: []acptest.PlayCall{r.note("", "The run ended.")}})
	o := r.start(Config{StatusEvery: time.Hour})
	o.statusTick()
	waitfor.WaitFor(t, "the status turn to run", func() bool {
		o.mu.Lock()
		defer o.mu.Unlock()
		return slices.ContainsFunc(o.running, func(j *job) bool { return j.kind == operator.TurnStatus && j.turn != nil })
	})
	o.End(context.Background(), 0)
	if q, running := o.statusJobs(); q != 0 || running != 0 {
		t.Errorf("%d status turns queued and %d running once the run ended", q, running)
	}
	var status []operator.TurnRecord
	for _, turn := range r.turns() {
		if turn.Kind == operator.TurnStatus {
			status = append(status, turn)
		}
	}
	if len(status) != 1 || status[0].Outcome != operator.OutcomeCancelled {
		t.Errorf("status turns %+v, want one cancelled", status)
	}
	if got := r.kinds(engine.OperatorNote); len(got) == 0 {
		t.Error("no final note")
	}
	for _, kind := range []string{engine.OperatorStatus, engine.OperatorGaveUp, engine.OperatorFailed} {
		if got := r.kinds(kind); len(got) != 0 {
			t.Errorf("%s events %+v", kind, got)
		}
	}
}

// TestAStatusTurnCountsOnlyWhatItSpends takes a status turn in the notes
// session whose context already passed 50,000 tokens, and finds it done:
// its cap is what its context grew by.
func TestAStatusTurnCountsOnlyWhatItSpends(t *testing.T) {
	const window = 1000000
	r := newFakeRun(t)
	r.play(acptest.Play{When: headRunStarted, Context: 2 * statusTokens, Window: window},
		acptest.Play{When: headStatus, Context: 2*statusTokens + 1000, Window: window})
	o := r.start(Config{StatusEvery: time.Hour})
	defer o.End(context.Background(), 0)
	waitfor.WaitFor(t, "the run started note", func() bool {
		return slices.ContainsFunc(r.turns(), func(turn operator.TurnRecord) bool { return turn.Kind == operator.TurnNote && turn.Ended != nil })
	})
	o.statusTick()
	waitfor.WaitFor(t, "the status turn to end", func() bool {
		return slices.ContainsFunc(r.turns(), func(turn operator.TurnRecord) bool { return turn.Kind == operator.TurnStatus && turn.Ended != nil })
	})
	var note, status operator.TurnRecord
	for _, turn := range r.turns() {
		switch turn.Kind {
		case operator.TurnNote:
			note = turn
		case operator.TurnStatus:
			status = turn
		}
	}
	if status.Outcome != operator.OutcomeDone || status.Session != note.Session {
		t.Errorf("status turn %+v, the run started note's session %q", status, note.Session)
	}
}

// TestAStatusTurnPastItsCapPostsNothing ends a status turn past 50,000
// tokens of its own, or past its time, and finds no status event, no give
// up, the operator not failed and the turn ran out.
func TestAStatusTurnPastItsCapPostsNothing(t *testing.T) {
	for name, tc := range map[string]struct {
		play acptest.Play
		cfg  Config
	}{
		"over 50,000 tokens": {play: acptest.Play{When: headStatus, Context: statusTokens + 1000, Hang: true}, cfg: Config{StatusEvery: time.Hour}},
		"over its time":      {play: acptest.Play{When: headStatus, Hang: true}, cfg: Config{StatusEvery: time.Hour, StatusLimit: 100 * time.Millisecond}},
	} {
		t.Run(name, func(t *testing.T) {
			r := newFakeRun(t)
			r.play(tc.play)
			o := r.start(tc.cfg)
			o.statusTick()
			waitfor.WaitFor(t, "the status turn to end", func() bool {
				return slices.ContainsFunc(r.turns(), func(turn operator.TurnRecord) bool { return turn.Kind == operator.TurnStatus && turn.Ended != nil })
			})
			o.End(context.Background(), 0)
			for _, turn := range r.turns() {
				if turn.Kind == operator.TurnStatus && turn.Outcome != operator.OutcomeRanOut {
					t.Errorf("status turn %+v", turn)
				}
			}
			for _, kind := range []string{engine.OperatorStatus, engine.OperatorGaveUp, engine.OperatorFailed} {
				if got := r.kinds(kind); len(got) != 0 {
					t.Errorf("%s events %+v", kind, got)
				}
			}
		})
	}
}

// TestTheOperatorPageSaysLongStep ties how long site/mds/operator.md says
// a step runs for its end to queue a status turn to longStep, and how long
// a status turn waits after the latest to statusGap.
func TestTheOperatorPageSaysLongStep(t *testing.T) {
	doc, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "..", "site", "mds", "operator.md"))
	if err != nil {
		t.Fatal(err)
	}
	said := regexp.MustCompile(`ran (\d+) minutes? or more`).FindAllStringSubmatch(string(doc), -1)
	if len(said) == 0 {
		t.Fatal("operator.md says nowhere how long a step runs to queue a status turn")
	}
	want := strconv.Itoa(int(longStep / time.Minute))
	for _, m := range said {
		if m[1] != want {
			t.Errorf("operator.md says %q, but longStep is %s", m[0], longStep)
		}
	}
	gap := regexp.MustCompile(`less than (\d+) minutes ago`).FindStringSubmatch(string(doc))
	if gap == nil || gap[1] != strconv.Itoa(int(statusGap/time.Minute)) {
		t.Errorf("operator.md says %q of the least time between status turns, but statusGap is %s", gap, statusGap)
	}
}
