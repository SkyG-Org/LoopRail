package std

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

func TestTheFirstStepEventListsEveryStepInOrder(t *testing.T) {
	out := &lineLog{}
	s := New(strings.NewReader(""), out)
	steps := []engine.StepState{
		{Name: "branch", Kind: "shell", Status: engine.Passed, Loops: 1},
		{Name: "code", Kind: "looprail", Status: engine.Passed, Loops: 1},
		{Name: "ci", Kind: "shell-gate", Status: engine.Pending},
		{Name: "merge", Kind: "shell", Status: engine.Pending},
	}
	// A continued run sends its restored steps first, one by one.
	s.Changed(engine.Event{Step: "code", Kind: "looprail", Status: engine.Passed, Loops: 1}, steps)
	s.Changed(engine.Event{Step: "branch", Kind: "shell", Status: engine.Passed, Loops: 1}, steps)
	s.Changed(engine.Event{Step: "ci", Kind: "shell-gate", Status: engine.Running, Loops: 1}, steps)
	s.Changed(engine.Event{Step: "code/review", Kind: "agent-gate", Status: engine.Running, Loops: 1}, nil)

	out.mu.Lock()
	defer out.mu.Unlock()
	var got []string
	for _, line := range out.lines {
		var ev struct{ Step, Status string }
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatal(err)
		}
		got = append(got, ev.Step+" "+ev.Status)
	}
	want := []string{"branch passed", "code passed", "ci pending", "merge pending", "ci running", "code/review running"}
	if !slices.Equal(got, want) {
		t.Fatalf("events %q, want %q", got, want)
	}
}

func TestAStepListedRunningStillSendsItsNextLoopAndTokens(t *testing.T) {
	steps := []engine.StepState{
		{Name: "code", Kind: "agent", Status: engine.Running, Loops: 1},
		{Name: "ci", Kind: "shell-gate", Status: engine.Running, Loops: 1, Tokens: &engine.Tokens{In: 10}},
		{Name: "merge", Kind: "shell", Status: engine.Pending},
	}
	listing := []string{"code running 1 -", "ci running 1 10/0", "merge pending 0 -"}
	cases := []struct {
		name string
		next engine.Event
		want []string
	}{
		{"a new loop", engine.Event{Step: "ci", Kind: "shell-gate", Status: engine.Running, Loops: 2}, []string{"ci running 2 -"}},
		{"new tokens", engine.Event{Step: "ci", Kind: "shell-gate", Status: engine.Running, Loops: 1, Tokens: &engine.Tokens{In: 10, Out: 5}}, []string{"ci running 1 10/5"}},
		{"the same state", engine.Event{Step: "ci", Kind: "shell-gate", Status: engine.Running, Loops: 1, Tokens: &engine.Tokens{In: 10}}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			out := &lineLog{}
			s := New(strings.NewReader(""), out)
			s.Changed(engine.Event{Step: "code", Kind: "agent", Status: engine.Running, Loops: 1}, steps)
			s.Changed(c.next, steps)

			out.mu.Lock()
			defer out.mu.Unlock()
			var got []string
			for _, line := range out.lines {
				var ev struct {
					Step, Status string
					Loops        int
					Tokens       *struct{ In, Out int }
				}
				if err := json.Unmarshal([]byte(line), &ev); err != nil {
					t.Fatal(err)
				}
				tokens := "-"
				if ev.Tokens != nil {
					tokens = fmt.Sprintf("%d/%d", ev.Tokens.In, ev.Tokens.Out)
				}
				got = append(got, fmt.Sprintf("%s %s %d %s", ev.Step, ev.Status, ev.Loops, tokens))
			}
			if want := append(slices.Clone(listing), c.want...); !slices.Equal(got, want) {
				t.Fatalf("events %q, want %q", got, want)
			}
		})
	}
}

func TestLiveEventsCarryCompleteThoughtLinesAndToolCalls(t *testing.T) {
	out := &lineLog{}
	s := New(strings.NewReader(""), out)
	s.Live("code", nil, engine.LiveThought, "Look at the\nfile, then ed")
	s.Live("code", nil, engine.LiveTool, "Read main.go")
	s.Live("code", nil, engine.LiveLog, "shell output is not sent")
	s.Live("code", nil, engine.LiveThought, "it it")
	s.Done(0, "passed")

	out.mu.Lock()
	defer out.mu.Unlock()
	want := []string{
		`{"event":"live","step":"code","kind":"thought","text":"Look at the"}`,
		`{"event":"live","step":"code","kind":"tool","text":"Read main.go"}`,
		`{"event":"live","step":"code","kind":"thought","text":"file, then edit it"}`,
		`{"event":"done","exit":0,"end":"passed"}`,
	}
	if !slices.Equal(out.lines, want) {
		t.Errorf("lines\n%s\nwant\n%s", strings.Join(out.lines, "\n"), strings.Join(want, "\n"))
	}
}

func TestLiveFlushesUnfinishedThoughtWhenStepEnds(t *testing.T) {
	out := &lineLog{}
	s := New(strings.NewReader(""), out)
	s.Live("code", nil, engine.LiveThought, "still thinking")
	s.Changed(engine.Event{Step: "code", Status: "passed"}, nil)

	out.mu.Lock()
	defer out.mu.Unlock()
	if len(out.lines) == 0 || out.lines[0] != `{"event":"live","step":"code","kind":"thought","text":"still thinking"}` {
		t.Errorf("lines %q", out.lines)
	}
}

// A step event is written as the engine's own JSON of the event writes it,
// for a gate and for any other step.
func TestAStepEventIsTheEnginesStepEvent(t *testing.T) {
	at := time.Date(2026, 11, 9, 10, 0, 0, 0, time.UTC)
	item := 3
	for _, kind := range []string{spec.KindAgentGate, spec.KindShellGate, spec.KindAgent, spec.KindShell} {
		for _, ev := range []engine.Event{
			{Step: "c", Kind: kind, Status: engine.Running},
			{Step: "c", Kind: kind, Status: engine.Failed, Loops: 2, Accepted: true, Error: "e", Outcome: "limited", Item: &item,
				Started: &at, Finished: &at, Model: "m", Brief: "b", Input: "i", Output: "o", Tokens: &engine.Tokens{In: 1, Out: 2, Context: 3},
				Changes: &engine.Changes{Added: 1, Removed: 2, FilesEdited: 3, FilesRead: 4}, Run: &engine.Changes{Added: 5, FilesRead: 6},
				Files:   &engine.Files{Read: []string{"a"}, ReadDropped: 1, Edited: []string{"b"}, EditedDropped: 2, Commands: []string{"c"}, CommandsDropped: 3},
				Waiting: "w", Retry: 1, Feedback: "f", Session: "s"},
		} {
			want, err := json.Marshal(ev)
			if err != nil {
				t.Fatal(err)
			}
			got, err := json.Marshal(stepEvent(ev))
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != string(want) {
				t.Errorf("%s:\ngot  %s\nwant %s", kind, got, want)
			}
		}
	}
}
