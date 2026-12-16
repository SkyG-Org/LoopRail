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

// testRun is a run with a shell step, a looprail step per item with two
// steps of its own, a gate that sends the run back, state, inputs and an
// open request.
func testRun() *model.Run {
	run := model.New()
	at := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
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
		&events.Question{Event: "question", ID: "q1", Step: "work[0]/do", Ask: "Which way?"},
	} {
		run.Apply(ev)
	}
	return run
}

// partsScene is a scene of testRun: each part a piece, through one place
// that leaves the check out.
const partsScene = `{"frame": "work", "pieces": {"of": "work", "noun": "part"}, "places": [{"label": "Making the change", "icon": "agent", "refs": ["work/do"], "show": {"last": true}}]}`

// What leaves no report fails: no JSON object, more than 16 KB, another
// version.
func TestWhatLeavesNoReportFails(t *testing.T) {
	for _, raw := range []string{`[]`, `{"v": 1, "title": "x"}`, `{"v": 2, "title": "` + strings.Repeat("y", MaxBytes) + `"}`, `not json`} {
		if _, err := Check([]byte(raw), testRun(), Options{}); err == nil {
			t.Errorf("%.40s passes", raw)
		}
	}
}

// A report of the first version, of a recorded run, still parses: its
// title, why and marks, and no scene.
func TestAFirstVersionReportStillParses(t *testing.T) {
	r, err := Parse([]byte(`{"v":1,"title":"Working","why":"Because.","lens":"flow","marks":[{"ref":"prepare","tag":"watch"}],"body":[{"el":"text","md":"x"}]}`))
	if err != nil || r.Title != "Working" || r.Why != "Because." || len(r.Marks) != 1 || r.Scene != nil {
		t.Errorf("a v1 report: %+v, %v", r, err)
	}
}

// The outline gives the descriptions of the looprail, of each step and of
// each nested looprail, the refs a report copies, the names of the inputs,
// outputs and state keys, and the open requests.
func TestTheOutlineGivesTheRunsWords(t *testing.T) {
	run := testRun()
	o := OutlineOf(progress.New(run, nil, time.Date(2026, 12, 6, 10, 1, 0, 0, time.UTC), progress.Options{}), nil, false)
	b, _ := json.Marshal(o)
	for _, want := range []string{`"description":"Does the work."`, `"description":"Gets ready."`, `"looprail_description":"Works on a part."`, `"looprail":"one-part"`,
		`"ref":"work[0]"`, `"ref":"work[0]/do"`, `"description":"Does it."`, `"sends_back_to":"prepare"`, `"inputs":["parts"]`, `"state_keys":["seen"]`, `"ref":"request:q1"`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("the outline has no %s: %s", want, b)
		}
	}
}
