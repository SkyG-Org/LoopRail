package web

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/SkyG-Org/LoopRail/looprail/internal/front/render"
	"github.com/SkyG-Org/LoopRail/looprail/internal/run/engine"
)

func TestItemsAreNamedByTheirValues(t *testing.T) {
	w := New(render.Classic, "127.0.0.1:1", "test", nil)
	first, second := 0, 1
	w.ChildChanged(engine.Event{Step: "check", Item: &first, Status: engine.Failed}, nil)
	st := &engine.StepState{Name: "check", Status: engine.Running, Each: []any{map[string]any{"name": "format"}, "lint"}}
	w.ChildChanged(engine.Event{Step: "check", Status: engine.Running}, st)
	w.ChildChanged(engine.Event{Step: "check", Item: &second, Status: engine.Passed}, st)
	items := w.steps["check"].Items
	if len(items) != 2 || items[0].Label != `{"name":"format"}` || items[1].Label != `"lint"` {
		t.Fatalf("items %+v %+v", items[0], items[1])
	}
}

// A for_each step's view holds its list's labels as soon as its loop runs,
// each item's outputs and own lines, and keeps them with the attempt when
// the step runs again.
func TestItemsKeepTheirListOutputsAndLines(t *testing.T) {
	w := New(render.V2, "127.0.0.1:1", "test", nil)
	first, second := time.Now(), time.Now().Add(time.Second)
	zero, one := 0, 1
	st := &engine.StepState{Name: "check", Status: engine.Running, Each: []any{"dns", "tls"}}
	w.ChildChanged(engine.Event{Step: "check", Status: engine.Running, Started: &first}, st)
	s := w.steps["check"]
	if len(s.Labels) != 2 || s.Labels[1] != `"tls"` || len(s.Items) != 0 {
		t.Fatalf("labels %v, items %v", s.Labels, s.Items)
	}
	for i := range 50 {
		w.Live("check", &zero, engine.LiveLog, fmt.Sprint("dns ", i))
	}
	w.Live("check", &one, engine.LiveLog, "tls 0")
	if n := len(s.Lines[0]); n != itemEntries || s.Lines[0][n-1].Text != "dns 49" || len(s.Lines[1]) != 1 {
		t.Fatalf("lines %d %v", n, s.Lines[1])
	}
	st.Items = []engine.ItemState{{Index: 0, Status: engine.Passed, Outputs: map[string]any{"ok": true}}}
	w.ChildChanged(engine.Event{Step: "check", Item: &zero, Status: engine.Passed, Started: &first}, st)
	if it := s.Items[0]; it.Label != `"dns"` || it.Outputs["ok"] != true || it.Ended == nil || it.Ended.Before(s.Begun[0]) {
		t.Fatalf("item %+v", it)
	}
	silent := 1
	w.ChildChanged(engine.Event{Step: "check", Item: &silent, Status: engine.Passed, Started: &first}, st)
	if it := s.Items[1]; it.Ended == nil {
		t.Fatalf("an item heard live has no end: %+v", it)
	}
	w.ChildChanged(engine.Event{Step: "check", Status: engine.Failed, Started: &first, Finished: &second}, st)
	again := &engine.StepState{Name: "check", Status: engine.Running, Each: []any{"dns"}}
	w.ChildChanged(engine.Event{Step: "check", Status: engine.Running, Started: &second}, again)
	if len(s.Attempts) != 1 || len(s.Attempts[0].Labels) != 2 || len(s.Attempts[0].Lines[0]) != itemEntries || len(s.Attempts[0].Items) != 2 {
		t.Fatalf("attempt %+v", s.Attempts)
	}
	if len(s.Labels) != 1 || s.Lines != nil || s.Items != nil {
		t.Fatalf("the new loop kept the old one's list: %v %v %v", s.Labels, s.Lines, s.Items)
	}
}

// A reset that cuts a for_each step's loop short keeps no attempt, so the
// next loop starts with none of the cut loop's items, lines or times.
func TestACutLoopLeavesNoItemsBehind(t *testing.T) {
	w := New(render.V2, "127.0.0.1:1", "test", nil)
	first, second := time.Now(), time.Now().Add(time.Second)
	zero := 0
	w.ChildChanged(engine.Event{Step: "publish", Status: engine.Running, Started: &first, Loops: 1}, &engine.StepState{Each: []any{"api"}})
	w.Live("publish", &zero, engine.LiveLog, "pushing api")
	w.ChildChanged(engine.Event{Step: "publish", Status: engine.Pending, Loops: 1}, &engine.StepState{})
	w.ChildChanged(engine.Event{Step: "publish", Status: engine.Running, Started: &second, Loops: 2}, &engine.StepState{Each: []any{"api"}})
	s := w.steps["publish"]
	if len(s.Attempts) != 0 || s.Lines != nil || s.Begun != nil || len(s.Labels) != 1 {
		t.Fatalf("the cut loop left %+v", s)
	}
}

// An item's new try is timed from its own first line to its own end, not
// from the first try's.
func TestAnItemRetryIsTimedOnItsOwn(t *testing.T) {
	w := New(render.V2, "127.0.0.1:1", "test", nil)
	first, second := time.Now(), time.Now().Add(time.Second)
	zero := 0
	st := &engine.StepState{Each: []any{"dns"}}
	w.ChildChanged(engine.Event{Step: "check", Status: engine.Running, Started: &first}, st)
	w.Live("check", &zero, engine.LiveLog, "try 1")
	w.ChildChanged(engine.Event{Step: "check", Item: &zero, Status: engine.Failed, Started: &first}, st)
	s := w.steps["check"]
	it := s.Items[0]
	end1, begun1 := *it.Ended, s.Begun[0]
	time.Sleep(5 * time.Millisecond)
	w.Live("check", &zero, engine.LiveLog, "try 2")
	if s.Begun[0] != begun1 {
		t.Fatal("a line of the next try moved the first try's start before that try settled")
	}
	w.ChildChanged(engine.Event{Step: "check", Item: &zero, Status: engine.Passed, Started: &second}, st)
	if len(it.Attempts) != 1 || it.Ended == nil || !it.Ended.After(end1) || !s.Begun[0].After(end1) || it.Ended.Before(s.Begun[0]) {
		t.Fatalf("the retry is timed from %v to %v, the first try ended %v", s.Begun[0], it.Ended, end1)
	}
	w.ChildChanged(engine.Event{Step: "check", Item: &zero, Status: engine.Failed, Started: &first}, st)
	if _, ok := s.Begun[0]; ok || it.Ended != nil {
		t.Fatalf("a try with no line of its own keeps the last try's times: %v to %v", s.Begun[0], it.Ended)
	}
}

// Each kept run carries the engine's number for it, and a run a send-back
// cut short while it ran is named in Cut, so the page numbers every run
// as the engine does. A run the engine began that never started, waiting
// for a slot or skipped with nothing to do, is in neither.
func TestRunsKeepTheEnginesNumbers(t *testing.T) {
	w := New(render.V2, "127.0.0.1:1", "test", nil)
	at := func(s int) *time.Time { tm := time.Date(2026, 11, 20, 1, 0, s, 0, time.UTC); return &tm }
	ev := func(step, status string, loops int, started, finished *time.Time) {
		w.ChildChanged(engine.Event{Step: step, Status: status, Loops: loops, Started: started, Finished: finished}, nil)
	}
	// build runs in run 1 and is cut short, passes run 2, and is sent back.
	ev("build", engine.Running, 1, at(0), nil)
	ev("build", engine.Pending, 1, nil, nil)
	ev("build", engine.Running, 2, at(2), nil)
	ev("build", engine.Passed, 2, at(2), at(3))
	ev("build", engine.Pending, 2, nil, nil)
	ev("build", engine.Running, 3, at(4), nil)
	b := w.steps["build"]
	if !slices.Equal(b.Cut, []int{1}) || len(b.Attempts) != 1 || b.Attempts[0].Loop != 2 || b.Attempts[0].Status != engine.Passed {
		t.Fatalf("build keeps cut %v and attempts %+v", b.Cut, b.Attempts)
	}
	// The gate fails in run 1 and sends the run back.
	ev("check", engine.Running, 1, at(0), nil)
	ev("check", engine.Failed, 1, at(0), at(1))
	ev("check", engine.Pending, 1, nil, nil)
	ev("check", engine.Running, 2, at(2), nil)
	if c := w.steps["check"]; c.Cut != nil || len(c.Attempts) != 1 || c.Attempts[0].Loop != 1 || c.Attempts[0].Kind != "retry" {
		t.Fatalf("check keeps cut %v and attempts %+v", c.Cut, c.Attempts)
	}
	// publish waited for a slot in run 1, which the engine counted but the
	// page never heard start, and backport was skipped with an empty list.
	ev("publish", engine.Pending, 1, nil, nil)
	ev("publish", engine.Running, 2, at(2), nil)
	ev("backport", engine.Skipped, 1, nil, nil)
	ev("backport", engine.Pending, 1, nil, nil)
	ev("backport", engine.Skipped, 2, nil, nil)
	for _, name := range []string{"publish", "backport"} {
		if s := w.steps[name]; s.Cut != nil || s.Attempts != nil {
			t.Fatalf("%s, which never started before, keeps cut %v and attempts %+v", name, s.Cut, s.Attempts)
		}
	}
}
