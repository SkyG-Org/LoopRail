package gen

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/progress"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// testAt is when testRun's steps started.
var testAt = time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)

// testRun is an invented run with a shell step, a looprail step per item
// with an agent step and a shell step of its own, a gate that sends the
// run back, state, inputs and an open request with two choices.
func testRun() *model.Run {
	run := model.New()
	at := testAt
	for _, ev := range []any{
		&events.Design{Event: "design", Looprail: "demo", Description: "Does the work.", State: []events.DesignState{{Name: "seen", Description: "What it saw."}}, Steps: []events.DesignStep{
			{Step: "prepare", Kind: "shell", Description: "Gets ready."},
			{Step: "work", Kind: "looprail", ForEach: "{{ inputs.parts }}", Needs: []string{"prepare"}, Runs: &events.DesignRuns{Looprail: "one-part", Description: "Works on a part."}},
			{Step: "work/do", Kind: "agent", Description: "Does it."},
			{Step: "work/verify", Kind: "shell", Needs: []string{"work/do"}},
			{Step: "gate", Kind: "shell-gate", Needs: []string{"work"}, OnFail: "prepare"},
		}},
		&events.Run{Event: "run", State: events.RunRunning, Operator: true, Inputs: map[string]map[string]any{"": {"parts": "a,b"}}},
		&events.Step{Event: "step", Step: "prepare", Status: "passed", Loops: 1, Started: &at, Finished: &at},
		&events.Step{Event: "step", Step: "work", Status: "running", Loops: 1, Started: &at},
		&events.Step{Event: "step", Step: "work", Status: "running", Loops: 1, Item: new(int), Started: &at},
		&events.Step{Event: "step", Step: "work[0]/do", LoopPath: "work@1[0]/do", Status: "running", Loops: 1, Started: &at},
		&events.Question{Event: "question", ID: "q1", Step: "work[0]/do", Ask: "Which way? Left is short.", Choices: []string{"left", "right"}},
	} {
		run.Apply(ev)
	}
	return run
}

// snapAt is the run read a minute after its steps started.
func snapAt(run *model.Run) *progress.Snapshot {
	return progress.New(run, nil, testAt.Add(time.Minute), progress.Options{})
}

func checkWith(t *testing.T, raw string, opts Options) Result {
	t.Helper()
	res, err := Check([]byte(raw), snapAt(testRun()), opts)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// What leaves no report fails: no JSON object, more than 16 KB, another
// version.
func TestWhatLeavesNoReportFails(t *testing.T) {
	for _, raw := range []string{`[]`, `{"v": 2, "title": "x"}`, `{"v": 3, "now": "` + strings.Repeat("y", MaxBytes) + `"}`, `not json`} {
		if _, err := Check([]byte(raw), snapAt(testRun()), Options{}); err == nil {
			t.Errorf("%.40s passes", raw)
		}
	}
}

// A report of version 1 draws its title and why; one of version 2 its
// title as now, its why as because, its scene as a picture of the shape
// scene, and a do mark on a request as a note on it.
func TestOlderReportsStillParse(t *testing.T) {
	r, err := Parse([]byte(`{"v":1,"title":"Working","why":"Because.","lens":"flow","marks":[{"ref":"prepare","tag":"watch"}],"body":[{"el":"text","md":"x"}]}`))
	if err != nil || r.V != Version || r.Now != "Working" || r.Because != "Because." || r.Focus != nil || r.Attention != nil {
		t.Errorf("a v1 report: %+v, %v", r, err)
	}
	r, err = Parse([]byte(`{"v":2,"title":"Parts wait","why":"One answer sets the way.","scene":{"frame":"work","pieces":{"of":"work","noun":"part"},"places":[{"label":"Making","refs":["work/do"]}]},
		"marks":[{"ref":"request:q1","tag":"do","why":"pick a way"},{"ref":"gate","tag":"risk","why":"may send it back"}]}`))
	if err != nil || r.Now != "Parts wait" || r.Because != "One answer sets the way." || r.Focus == nil || r.Focus.Shape != ShapeScene ||
		r.Focus.Frame != "work" || r.Focus.Pieces == nil || len(r.Focus.Places) != 1 || len(r.Attention) != 1 || r.Attention[0].Ref != "request:q1" || r.Attention[0].Crux != "pick a way" {
		t.Errorf("a v2 report: %+v, %v", r, err)
	}
	if _, err := Parse([]byte(`{"v":9}`)); err == nil {
		t.Error("a report of an unknown version parses")
	}
}

// The outline gives the descriptions of the looprail, of each step and of
// each nested looprail, the refs a report copies, the names of the inputs,
// outputs and state keys, and the open requests with their options.
func TestTheOutlineGivesTheRunsWords(t *testing.T) {
	o := OutlineOf(snapAt(testRun()), nil, false)
	b, _ := json.Marshal(o)
	for _, want := range []string{`"description":"Does the work."`, `"description":"Gets ready."`, `"looprail_description":"Works on a part."`, `"looprail":"one-part"`,
		`"ref":"work[0]"`, `"ref":"work[0]/do"`, `"description":"Does it."`, `"sends_back_to":"prepare"`, `"inputs":["parts"]`, `"state_keys":["seen"]`, `"ref":"request:q1"`, `"options":["left","right"]`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("the outline has no %s: %s", want, b)
		}
	}
}

// snapAfter is run read d after its steps started.
func snapAfter(run *model.Run, d time.Duration) *progress.Snapshot {
	return progress.New(run, nil, testAt.Add(d), progress.Options{})
}
