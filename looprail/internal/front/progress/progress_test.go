package progress

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

var t0 = time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)

func at(min int) *time.Time {
	t := t0.Add(time.Duration(min) * time.Minute)
	return &t
}

// runOf is a run of the steps named, each an agent step, that went
// through evs.
func runOf(steps []string, evs ...*events.Step) *model.Run {
	run := model.New()
	d := &events.Design{Event: "design", Looprail: "demo"}
	for _, s := range steps {
		d.Steps = append(d.Steps, events.DesignStep{Step: s, Kind: "agent"})
	}
	run.Apply(d)
	run.Apply(&events.Run{Event: "run", State: events.RunRunning})
	for _, ev := range evs {
		ev.Event = "step"
		run.Apply(ev)
	}
	return run
}

// passes are plan, which passed in a minute, and three passes of code: the first 20 minutes long, with a
// question open for 5 of them, the second 10 minutes long, and the third
// running since minute 32.
func passes() []*events.Step {
	return []*events.Step{
		{Step: "plan", Status: model.Passed, Loops: 1, Started: at(0), Finished: at(1)},
		{Step: "code", Status: model.Running, Loops: 1, Started: at(0)},
		{Step: "code", Status: model.Failed, Loops: 1, Started: at(0), Finished: at(20)},
		{Step: "code", Status: model.Running, Loops: 2, Started: at(21)},
		{Step: "code", Status: model.Failed, Loops: 2, Started: at(21), Finished: at(31)},
		{Step: "code", Status: model.Running, Loops: 3, Started: at(32)},
	}
}

var asked = []Span{{ID: "q1", Step: "code", From: *at(5), To: *at(10)}}

// A question open across a pass is left out of its sample, and so out of
// the range.
func TestAWaitIsLeftOutOfThePass(t *testing.T) {
	s := New(runOf([]string{"plan", "code"}, passes()...), Recorded(asked, nil, time.Time{}), *at(35), Options{})
	tm := s.Timing()
	if len(tm.Steps) != 2 || len(tm.Steps[1].Passes) != 2 || !tm.Steps[0].Finished {
		t.Fatalf("timing %+v", tm)
	}
	if p := tm.Steps[1].Passes[0]; p.Took != 15*time.Minute || p.Waited != 5*time.Minute {
		t.Errorf("the first pass took %v, waited %v; want 15m, 5m", p.Took, p.Waited)
	}
	if tm.Elapsed != 35*time.Minute || tm.Waited != 5*time.Minute {
		t.Errorf("the run's clock %v, waited %v", tm.Elapsed, tm.Waited)
	}
	e := s.Estimate()
	want := Estimate{Kind: Range, Step: "code", Key: "code", Lo: 7 * time.Minute, Hi: 12 * time.Minute, Basis: Basis{
		From: Passes, Samples: []time.Duration{15 * time.Minute, 10 * time.Minute}, Fastest: 10 * time.Minute, Slowest: 15 * time.Minute, In: 3 * time.Minute}}
	if !same(e, want) {
		t.Errorf("estimate %+v, want %+v", e, want)
	}
	if run := s.RunEstimate(); !same(run, want) {
		t.Errorf("the run's estimate %+v, want the step's: nothing else is left", run)
	}
	p := s.Progress()
	if p.Step != "code" || p.State != Running || p.Done != 1 || p.Total != 2 || !slices.Equal(p.Rounds, []Round{{Step: "code", Key: "code", Round: 3}}) {
		t.Errorf("progress %+v", p)
	}
}

// The run's estimate is unknown while a step is left that no sample
// covers.
// A wait step's wait on its condition is held time: neither time waited
// for a person nor work, and no estimate is made while the step waits.
func TestAWaitStepsWaitIsHeldApart(t *testing.T) {
	held := append(slices.Clone(asked), Span{ID: "q2", Step: "code", From: *at(22), To: *at(26), Wait: true})
	s := New(runOf([]string{"plan", "code"}, passes()...), Recorded(held, nil, time.Time{}), *at(35), Options{})
	tm := s.Timing()
	if p := tm.Steps[1].Passes[1]; p.Took != 6*time.Minute || p.Waited != 0 || p.Held != 4*time.Minute {
		t.Errorf("the second pass took %v, waited %v, held %v; want 6m, 0, 4m", p.Took, p.Waited, p.Held)
	}
	if tm.Waited != 5*time.Minute || tm.Held != 4*time.Minute {
		t.Errorf("the run waited %v, held %v", tm.Waited, tm.Held)
	}

	run := runOf([]string{"plan", "code"}, passes()...)
	run.Apply(&events.Question{Event: "question", ID: "q3", Step: "code", WaitingOn: events.WaitingOnWait, Description: "the file", Since: at(33)})
	s = New(run, Recorded(nil, nil, time.Time{}), *at(35), Options{})
	if p := s.Progress(); p.State != Waiting {
		t.Errorf("progress %+v, want code waiting", p)
	}
	if e := s.Estimate(); e.Kind != Unknown || e.Why != Holding {
		t.Errorf("estimate %+v while code waits", e)
	}
}

func TestTheRunsEstimateLeavesNoStepOut(t *testing.T) {
	s := New(runOf([]string{"plan", "code", "review"}, passes()...), Recorded(asked, nil, time.Time{}), *at(35), Options{})
	if e := s.Estimate(); e.Kind != Range {
		t.Fatalf("estimate %+v", e)
	}
	if e := s.RunEstimate(); e.Kind != Unknown || e.Why != MoreLeft || e.Key != "code" {
		t.Errorf("the run's estimate %+v, want unknown: review is left", e)
	}
}

// A first pass of a step not seen to end gives no estimate, and nor does
// a run with too little work.
func TestAFirstPassIsUnknown(t *testing.T) {
	run := runOf([]string{"code"}, &events.Step{Step: "code", Status: model.Running, Loops: 1, Started: at(0)})
	for _, c := range []struct {
		now int
		why Why
	}{{10, NoSamples}, {3, LittleWork}} {
		e := New(run, nil, *at(c.now), Options{}).Estimate()
		if e.Kind != Unknown || e.Why != c.why || e.Lo != 0 || e.Hi != 0 {
			t.Errorf("at minute %d: %+v, want unknown, %s", c.now, e, c.why)
		}
	}
}

// Waits a reader saw live and waits of a record take the same time out,
// but only a live reader's may have missed what came before it.
func TestWaitsLiveAndRecorded(t *testing.T) {
	run := model.New()
	run.Apply(&events.Question{Event: "question", ID: "q1", Step: "code", Ask: "Which?"})
	live := NewWaits(*at(4))
	live.Observe(run, *at(5))
	if !live.AnyOpen() || live.OpenSince("q1", "code") != *at(5) {
		t.Fatalf("the open question was not seen")
	}
	run.Apply(&events.Closed{Event: "closed", ID: "q1"})
	live.Observe(run, *at(10))
	rec := Recorded(asked, nil, time.Time{})
	for _, w := range []*Waits{live, rec} {
		if got := w.Waited(*at(0), *at(30), *at(30), "code"); got != 5*time.Minute || w.AnyOpen() {
			t.Errorf("waited %v, open %v; want 5m, none", got, w.AnyOpen())
		}
	}
	if !live.Unseen(*at(0)) || rec.Unseen(*at(0)) {
		t.Error("only the live waits began after minute 0")
	}
}

// Work in further than the fastest sample took leaves a Lo of zero, never
// below it.
func TestLoIsNeverBelowZero(t *testing.T) {
	run := runOf([]string{"plan", "code"},
		&events.Step{Step: "plan", Status: model.Passed, Loops: 1, Started: at(0), Finished: at(1)},
		&events.Step{Step: "code", Status: model.Running, Loops: 1, Started: at(0)},
		&events.Step{Step: "code", Status: model.Failed, Loops: 1, Started: at(0), Finished: at(10)},
		&events.Step{Step: "code", Status: model.Running, Loops: 2, Started: at(11)},
		&events.Step{Step: "code", Status: model.Failed, Loops: 2, Started: at(11), Finished: at(31)},
		&events.Step{Step: "code", Status: model.Running, Loops: 3, Started: at(32)},
	)
	e := New(run, Recorded(nil, nil, time.Time{}), *at(44), Options{}).Estimate()
	if e.Kind != Range || e.Lo != 0 || e.Hi != 8*time.Minute || e.Basis.In != 12*time.Minute {
		t.Errorf("estimate %+v, want a range from 0 to 8m", e)
	}
}

// A for_each step in the second loop of the looprail step above it times
// its items from that loop's settles, not the first loop's, which share
// its name in the events: live and recorded waits alike.
func TestASecondLoopsItemsAreTimedFromTheirOwnSettles(t *testing.T) {
	run := model.New()
	run.Apply(&events.Design{Event: "design", Looprail: "demo", Steps: []events.DesignStep{
		{Step: "w", Kind: "looprail"},
		{Step: "w/fan", Kind: "agent", ForEach: "{{ inputs.items }}"},
	}})
	run.Apply(&events.Run{Event: "run", State: events.RunRunning})
	live := NewWaits(*at(0))
	var settles []Settle
	step := func(min int, ev *events.Step) {
		ev.Event = "step"
		run.Apply(ev)
		live.Observe(run, *at(min))
		if ev.Item != nil && ev.Status == model.Passed {
			settles = append(settles, Settle{Loop: ev.LoopPath, Item: *ev.Item, At: *at(min)})
		}
	}
	item := func(i int) *int { return &i }
	step(0, &events.Step{Step: "w", Status: model.Running, Loops: 1, Started: at(0)})
	step(1, &events.Step{Step: "w/fan", LoopPath: "w@1/fan", Status: model.Running, Loops: 1, Started: at(1)})
	for i := range 3 {
		step(3+i, &events.Step{Step: "w/fan", LoopPath: "w@1/fan", Item: item(i), Status: model.Passed, Loops: 1})
	}
	step(5, &events.Step{Step: "w/fan", LoopPath: "w@1/fan", Status: model.Passed, Loops: 1, Started: at(1), Finished: at(5)})
	step(6, &events.Step{Step: "w", Status: model.Passed, Loops: 1, Started: at(0), Finished: at(6)})
	step(6, &events.Step{Step: "w", Status: model.Pending, Loops: 1})
	step(10, &events.Step{Step: "w", Status: model.Running, Loops: 2, Started: at(10)})
	step(11, &events.Step{Step: "w/fan", LoopPath: "w@2/fan", Status: model.Running, Loops: 1, Started: at(11)})
	step(13, &events.Step{Step: "w/fan", LoopPath: "w@2/fan", Item: item(0), Status: model.Passed, Loops: 1})
	step(15, &events.Step{Step: "w/fan", LoopPath: "w@2/fan", Item: item(1), Status: model.Passed, Loops: 1})
	step(16, &events.Step{Step: "w/fan", LoopPath: "w@2/fan", Item: item(2), Status: model.Running, Loops: 1})
	want := Estimate{Kind: Unknown, Why: Overran, Step: "fan", Key: "w/fan", Basis: Basis{From: Items,
		Samples: []time.Duration{2 * time.Minute, 4 * time.Minute}, Fastest: 2 * time.Minute, Slowest: 4 * time.Minute, Of: 3, In: 6 * time.Minute}}
	for name, w := range map[string]*Waits{"live": live, "recorded": Recorded(nil, settles, time.Time{})} {
		s := New(run, w, *at(17), Options{})
		if e := s.Estimate(); !same(e, want) {
			t.Errorf("%s: estimate\n%+v\nwant\n%+v", name, e, want)
		}
		var took []time.Duration
		for _, st := range s.Timing().Steps {
			if st.Key == "w/fan" {
				for _, it := range st.Items {
					took = append(took, it.Took)
				}
			}
		}
		if !slices.Equal(took, want.Basis.Samples) {
			t.Errorf("%s: the items took %v, want %v", name, took, want.Basis.Samples)
		}
	}
}

func same(a, b Estimate) bool { return reflect.DeepEqual(a, b) }
