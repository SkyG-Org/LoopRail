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
		{"a retry", engine.Event{Step: "ci", Kind: "shell-gate", Status: engine.Running, Loops: 1, Tokens: &engine.Tokens{In: 10}, Retry: 1}, []string{"ci running 1 10/0 retry 1"}},
		{"a wait", engine.Event{Step: "ci", Kind: "shell-gate", Status: engine.Running, Loops: 1, Tokens: &engine.Tokens{In: 10}, Waiting: "limit"}, []string{"ci running 1 10/0 waiting limit"}},
		{"changed files", engine.Event{Step: "ci", Kind: "shell-gate", Status: engine.Running, Loops: 1, Tokens: &engine.Tokens{In: 10}, Files: &engine.Files{Edited: []string{"a.go"}}}, []string{"ci running 1 10/0 edited a.go"}},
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
					Step, Status, Waiting string
					Loops, Retry          int
					Tokens                *struct{ In, Out int }
					Files                 *struct{ Edited []string }
				}
				if err := json.Unmarshal([]byte(line), &ev); err != nil {
					t.Fatal(err)
				}
				tokens := "-"
				if ev.Tokens != nil {
					tokens = fmt.Sprintf("%d/%d", ev.Tokens.In, ev.Tokens.Out)
				}
				e := fmt.Sprintf("%s %s %d %s", ev.Step, ev.Status, ev.Loops, tokens)
				if ev.Retry != 0 {
					e += fmt.Sprintf(" retry %d", ev.Retry)
				}
				if ev.Waiting != "" {
					e += " waiting " + ev.Waiting
				}
				if ev.Files != nil {
					e += " edited " + strings.Join(ev.Files.Edited, ",")
				}
				got = append(got, e)
			}
			if want := append(slices.Clone(listing), c.want...); !slices.Equal(got, want) {
				t.Fatalf("events %q, want %q", got, want)
			}
		})
	}
}

// A run of a thousand tool calls, with thinking and output between them,
// sends no line but its step events, and they count the calls.
func TestToolCallsSendNoLineAndCountOnTheStepEvents(t *testing.T) {
	out := &lineLog{}
	s := New(strings.NewReader(""), out)
	item := 1
	s.Changed(engine.Event{Step: "code", Kind: "agent", Status: engine.Running, Loops: 1, Log: "logs/0001/code~1"}, nil)
	for i := range 1000 {
		s.Live("code", nil, engine.LiveThought, "thinking\n")
		s.Live("code", nil, engine.LiveTool, fmt.Sprintf("call: Read f%d.go", i))
		s.Live("code", nil, engine.LiveTool, fmt.Sprintf("done: Read f%d.go", i))
		s.Live("code", nil, engine.LiveLog, "a line of output")
	}
	s.Live("each", &item, engine.LiveTool, "call: Read a.go")
	s.Changed(engine.Event{Step: "code", Kind: "agent", Status: engine.Running, Loops: 1, Tokens: &engine.Tokens{In: 5}, Log: "logs/0001/code~1"}, nil)
	s.Changed(engine.Event{Step: "each", Kind: "agent", Status: engine.Passed, Item: &item, Loops: 1}, nil)
	s.Changed(engine.Event{Step: "each", Kind: "agent", Status: engine.Passed, Loops: 1}, nil)
	s.Done(0, "passed", nil)

	out.mu.Lock()
	defer out.mu.Unlock()
	var got []string
	for _, line := range out.lines {
		if strings.Contains(line, `"event":"live"`) {
			t.Fatalf("a live line: %s", line)
		}
		var ev struct {
			Event, Step, Log string
			Tools            int
		}
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatal(err)
		}
		got = append(got, fmt.Sprintf("%s %s %d %s", ev.Event, ev.Step, ev.Tools, ev.Log))
	}
	want := []string{"step code 0 logs/0001/code~1", "step code 1000 logs/0001/code~1", "step each 1 ", "step each 1 ", "done  0 "}
	if !slices.Equal(got, want) {
		t.Errorf("lines %q, want %q", got, want)
	}
}

// A step of a looprail step's run counts the tool calls of each loop of it
// apart: the next loop starts from none.
func TestANewLoopCountsItsToolCallsAfresh(t *testing.T) {
	out := &lineLog{}
	s := New(strings.NewReader(""), out)
	ev := func(loopPath string) engine.Event {
		return engine.Event{Step: "w/code", LoopPath: loopPath, Kind: "agent", Status: engine.Running, Loops: 1}
	}
	s.ChildChanged(ev("w@1/code"), nil)
	s.Live("w/code", nil, engine.LiveTool, "call: Read a.go")
	s.ChildChanged(ev("w@1/code"), nil)
	s.ChildChanged(ev("w@2/code"), nil)
	s.Live("w/code", nil, engine.LiveTool, "call: Read b.go")
	s.ChildChanged(ev("w@2/code"), nil)

	out.mu.Lock()
	defer out.mu.Unlock()
	var got []string
	for _, line := range out.lines {
		var e struct {
			LoopPath string `json:"loop_path"`
			Tools    int
		}
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatal(err)
		}
		got = append(got, fmt.Sprintf("%s %d", e.LoopPath, e.Tools))
	}
	if want := []string{"w@1/code 0", "w@1/code 1", "w@2/code 0", "w@2/code 1"}; !slices.Equal(got, want) {
		t.Errorf("lines %q, want %q", got, want)
	}
}

// A step that ended carries its outputs, a for_each step its entries, and
// an item its own outputs and its label; one that runs carries none.
func TestAStepEventCarriesOutputsLabelsAndTheNote(t *testing.T) {
	out := &lineLog{}
	s := New(strings.NewReader(""), out)
	zero, one := 0, 1
	steps := []engine.StepState{
		{Name: "plan", Kind: "agent", Status: engine.Passed, Loops: 1, Outputs: map[string]any{"verdict": "pass"}},
		{Name: "each", Kind: "shell", Status: engine.Running, Loops: 1, Each: []any{map[string]any{"name": "a"}, strings.Repeat("x", 400)},
			Items: []engine.ItemState{{Index: 0, Status: engine.Passed, Outputs: map[string]any{"out": "done-a"}}}},
	}
	s.Changed(engine.Event{Step: "plan", Kind: "agent", Status: engine.Running, Loops: 1}, steps[:1])
	s.Operator(engine.OperatorEvent{Kind: engine.OperatorNote, Step: "plan", Text: " plan looks " + strings.Repeat("y", 400)})
	s.Changed(engine.Event{Step: "plan", Kind: "agent", Status: engine.Passed, Loops: 1}, steps)
	s.Changed(engine.Event{Step: "each", Kind: "shell", Status: engine.Passed, Loops: 1, Item: &zero}, steps)
	s.Changed(engine.Event{Step: "each", Kind: "shell", Status: engine.Failed, Loops: 1, Item: &one}, steps)
	ended := steps[1]
	ended.Status, ended.Entries = engine.Passed, []any{map[string]any{"name": "a", "out": "done-a"}}
	s.ChildChanged(engine.Event{Step: "each", Kind: "shell", Status: engine.Passed, Loops: 1}, &ended)

	out.mu.Lock()
	defer out.mu.Unlock()
	type step struct {
		Step, Status, Label, Note string
		Item                      *int
		Outputs                   map[string]any
	}
	var got []step
	for _, line := range out.lines {
		var ev step
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(line, `"event":"operator"`) {
			got = append(got, ev)
		}
	}
	if len(got) != 5 {
		t.Fatalf("lines %q", out.lines)
	}
	if got[0].Outputs != nil || got[0].Note != "" {
		t.Errorf("a running step carries %+v", got[0])
	}
	if got[1].Outputs["verdict"] != "pass" || len([]rune(got[1].Note)) != 301 || !strings.HasPrefix(got[1].Note, "plan looks y") {
		t.Errorf("the passed step carries %+v", got[1])
	}
	if got[2].Outputs["out"] != "done-a" || got[2].Label != `{"name":"a"}` || got[2].Note != "" {
		t.Errorf("item 0 carries %+v", got[2])
	}
	if got[3].Outputs != nil || len([]rune(got[3].Label)) != 301 || !strings.HasSuffix(got[3].Label, "…") {
		t.Errorf("item 1 carries %+v", got[3])
	}
	if entries, ok := got[4].Outputs["entries"].([]any); !ok || len(entries) != 1 || got[4].Label != "" {
		t.Errorf("the for_each step carries %+v", got[4])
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
				Waiting: "w", Retry: 1, Feedback: "f", Session: "s", Log: "logs/0001/c~2~3", OutputLog: "steps/c/2/items/3/output.log"},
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
