package web

import (
	"fmt"
	"testing"
	"time"

	"github.com/SkyG-Org/LoopRail/looprail/internal/front/render"
	"github.com/SkyG-Org/LoopRail/looprail/internal/run/engine"
)

func TestAttemptHistoryRetainsOutputAcrossRetry(t *testing.T) {
	w := New(render.Classic, "127.0.0.1:1", "test", nil)
	first, second := time.Now(), time.Now().Add(time.Second)
	w.Changed(engine.Event{Step: "w[0]/ticket[711]/ci", Status: engine.Running, Started: &first}, nil)
	w.Live("w[0]/ticket[711]/ci", nil, engine.LiveLog, "original output")
	w.Changed(engine.Event{Step: "w[0]/ticket[711]/ci", Status: engine.Failed, Started: &first, Finished: &second, Output: "failure summary", Error: "failed"}, nil)
	w.Changed(engine.Event{Step: "w[0]/ticket[711]/ci", Status: engine.Pending}, nil)
	w.Changed(engine.Event{Step: "w[0]/ticket[711]/ci", Status: engine.Running, Started: &second}, nil)
	s := w.steps["w[0]/ticket[711]/ci"]
	if len(s.Attempts) != 1 || s.Attempts[0].Output != "failure summary" || s.Attempts[0].Recent[0].Text != "original output" {
		t.Fatalf("lost failed attempt: %+v", s.Attempts)
	}
	if s.Output != "" || len(s.Recent) != 0 || s.Error != "" {
		t.Fatalf("retry inherited old output: %+v", s)
	}
	w.Changed(engine.Event{Step: s.Name, Status: engine.Passed, Started: &second, Output: "recovered"}, nil)
	if s.Status != engine.Passed || len(s.Attempts) != 1 {
		t.Fatalf("recovery: %+v", s)
	}
	item := 3
	w.Changed(engine.Event{Step: "parallel", Item: &item, Status: engine.Failed, Started: &first, Output: "item failed"}, nil)
	w.Changed(engine.Event{Step: "parallel", Item: &item, Status: engine.Running, Started: &second}, nil)
	it := w.steps["parallel"].Items[0]
	if len(it.Attempts) != 1 || it.Attempts[0].Output != "item failed" || it.Output != "" {
		t.Fatalf("item history: %+v", it)
	}
}

func TestAttemptHistoryKeepsLoopsAndResetsApart(t *testing.T) {
	w := New(render.Classic, "127.0.0.1:1", "test", nil)
	first, second, third := time.Now(), time.Now().Add(time.Second), time.Now().Add(2*time.Second)
	w.Changed(engine.Event{Step: "loop", Status: engine.Running, Started: &first, Loops: 1}, nil)
	w.Changed(engine.Event{Step: "loop", Status: engine.Passed, Started: &first, Finished: &second, Output: "iteration one", Loops: 1}, nil)
	w.Changed(engine.Event{Step: "loop", Status: engine.Pending, Loops: 1}, nil)
	w.Changed(engine.Event{Step: "loop", Status: engine.Running, Started: &second, Loops: 2}, nil)
	s := w.steps["loop"]
	if len(s.Attempts) != 1 || s.Attempts[0].Kind != "iteration" || s.Attempts[0].Status != engine.Passed || s.Attempts[0].Output != "iteration one" {
		t.Fatalf("loop iteration: %+v", s.Attempts)
	}
	w.Changed(engine.Event{Step: "reset", Status: engine.Running, Started: &first, Loops: 1}, nil)
	w.Changed(engine.Event{Step: "reset", Status: engine.Pending, Loops: 1}, nil)
	w.Changed(engine.Event{Step: "reset", Status: engine.Running, Started: &third, Loops: 2}, nil)
	if a := w.steps["reset"].Attempts; len(a) != 0 {
		t.Fatalf("a reset running step was archived as an attempt: %+v", a)
	}
	w.Changed(engine.Event{Step: "retry", Status: engine.Failed, Started: &first, Finished: &second, Error: "boom", Loops: 1}, nil)
	w.Changed(engine.Event{Step: "retry", Status: engine.Pending, Loops: 1}, nil)
	if a := w.steps["retry"].Attempts; len(a) != 1 || a[0].Kind != "retry" || a[0].Status != engine.Failed {
		t.Fatalf("retry: %+v", a)
	}
}

func TestAttemptHistoryKeepsFirstAndLatest(t *testing.T) {
	w := New(render.Classic, "127.0.0.1:1", "test", nil)
	start := time.Now()
	const runs = 200
	for i := range runs {
		started, finished := start.Add(time.Duration(2*i)*time.Second), start.Add(time.Duration(2*i+1)*time.Second)
		w.Changed(engine.Event{Step: "loop", Status: engine.Running, Started: &started, Loops: i + 1}, nil)
		w.Changed(engine.Event{Step: "loop", Status: engine.Passed, Started: &started, Finished: &finished, Output: fmt.Sprint("iteration ", i+1), Loops: i + 1}, nil)
		w.Changed(engine.Event{Step: "loop", Status: engine.Pending, Loops: i + 1}, nil)
		item := 0
		w.Changed(engine.Event{Step: "items", Item: &item, Status: engine.Failed, Started: &started, Output: fmt.Sprint("item ", i+1)}, nil)
	}
	s := w.steps["loop"]
	if len(s.Attempts) != keptAttempts || s.Dropped != runs-keptAttempts {
		t.Fatalf("kept %d attempts and dropped %d", len(s.Attempts), s.Dropped)
	}
	if s.Attempts[0].Output != "iteration 1" || s.Attempts[keptAttempts-1].Output != fmt.Sprint("iteration ", runs) {
		t.Fatalf("not the first and latest: %q, %q", s.Attempts[0].Output, s.Attempts[keptAttempts-1].Output)
	}
	it := w.steps["items"].Items[0]
	if len(it.Attempts) != keptAttempts || it.Dropped != runs-1-keptAttempts || it.Attempts[0].Output != "item 1" {
		t.Fatalf("item kept %d attempts and dropped %d: %+v", len(it.Attempts), it.Dropped, it.Attempts[0])
	}
}

func TestStepKeepsTheLastFilesAnEventCarried(t *testing.T) {
	w := New(render.Classic, "127.0.0.1:1", "test", nil)
	files := &engine.Files{Read: []string{"a.go"}, Edited: []string{"a.go"}, Commands: []string{"go test ./..."}}
	w.Changed(engine.Event{Step: "code", Status: engine.Running, Files: files}, nil)
	w.Changed(engine.Event{Step: "code", Status: engine.Running, Tokens: &engine.Tokens{In: 1}}, nil)
	if got := w.steps["code"].Files; got != files {
		t.Errorf("code's files %+v, want %+v", got, files)
	}
}
