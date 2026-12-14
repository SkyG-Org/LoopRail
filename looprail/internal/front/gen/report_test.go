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

func check(t *testing.T, body string) Result {
	t.Helper()
	res, err := Check([]byte(`{"v": 1, "title": "Working", "body": [`+body+`]}`), testRun())
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// Each of the seven components is kept with every field it takes.
func TestEachComponentIsKeptWithEveryField(t *testing.T) {
	cases := map[string]string{
		ElText:            `{"el": "text", "md": "Each part is done, then verified."}`,
		ElSection:         `{"el": "section", "label": "Getting ready", "icon": "shell", "ref": "prepare", "note": "Reads the inputs.", "fold": true, "body": [{"el": "text", "md": "More."}]}`,
		"section refs":    `{"el": "section", "label": "Both", "refs": ["prepare", "gate"]}`,
		ElSteps:           `{"el": "steps", "of": "", "phases": [{"label": "Start", "refs": ["prepare"], "icon": "shell"}, {"label": "Work", "refs": ["work", "gate"]}]}`,
		"steps of a step": `{"el": "steps", "of": "work[0]", "phases": [{"label": "Do", "refs": ["do"]}, {"label": "Check", "refs": ["verify"]}]}`,
		ElItems:           `{"el": "items", "ref": "work", "label": "part {n}: {label} {item.name}", "phases": [{"label": "Do", "refs": ["do"], "icon": "agent"}], "show": "bar"}`,
		ElRounds:          `{"el": "rounds", "ref": "gate", "label": "pass {n}"}`,
		ElCallout:         `{"el": "callout", "kind": "needs-you", "md": "It waits for an answer.", "ref": "request:q1"}`,
		"callout on step": `{"el": "callout", "kind": "risk", "md": "It may take long.", "ref": "work[0]/do"}`,
		ElFacts:           `{"el": "facts", "rows": [{"label": "Parts", "ref": "input:parts"}, {"label": "Seen", "ref": "state:seen"}, {"label": "Result", "ref": "output:result"}, {"label": "Start", "ref": "prepare"}]}`,
	}
	for name, body := range cases {
		res := check(t, body)
		if len(res.Drops) > 0 || len(res.Report.Body) != 1 || res.Report.Body[0].Missing {
			t.Errorf("%s: drops %q, kept %+v", name, res.Drops, res.Report.Body)
			continue
		}
		var want map[string]any
		json.Unmarshal([]byte(body), &want)
		got, _ := json.Marshal(res.Report.Body[0])
		var kept map[string]any
		json.Unmarshal(got, &kept)
		for k, v := range want {
			if _, ok := kept[k]; !ok && v != "" {
				t.Errorf("%s: %s was not kept: %s", name, k, got)
			}
		}
	}
}

// What breaks a rule is dropped, each with a line that says why.
func TestWhatBreaksARuleIsDropped(t *testing.T) {
	long := func(n int) string { return strings.Repeat("y", n) }
	deep := `{"el": "section", "label": "1", "body": [{"el": "section", "label": "2", "body": [{"el": "section", "label": "3", "body": [{"el": "section", "label": "4"}]}]}]}`
	nine := `{"el": "steps", "of": "", "phases": [` + strings.Repeat(`{"label": "p", "refs": ["prepare"]},`, 8) + `{"label": "p", "refs": ["gate"]}]}`
	cases := []struct{ name, body, drop string }{
		{"unknown component", `{"el": "chart"}`, `el "chart" is no component`},
		{"unknown field", `{"el": "text", "md": "x", "colour": "red"}`, `the field "colour"`},
		{"items with no for_each", `{"el": "items", "ref": "prepare"}`, "prepare is no step with for_each"},
		{"rounds with no send-back", `{"el": "rounds", "ref": "prepare"}`, "prepare is no gate that can send the run back"},
		{"a phase of no step", `{"el": "steps", "of": "", "phases": [{"label": "p", "refs": ["nowhere"]}]}`, `"nowhere" is no step of that looprail`},
		{"a bad icon", `{"el": "section", "label": "x", "icon": "rocket"}`, `"rocket" is none of the icons`},
		{"a long text", `{"el": "text", "md": "` + long(MaxText+1) + `"}`, "over its limit of 600"},
		{"a long note", `{"el": "section", "label": "x", "note": "` + long(MaxNote+1) + `"}`, "over its limit of 160"},
		{"a long callout", `{"el": "callout", "kind": "info", "md": "` + long(MaxCallout+1) + `"}`, "over its limit of 300"},
		{"a label with an address", `{"el": "section", "label": "see https://example.org", "ref": "prepare"}`, "holds a web address"},
		{"a fact's label with an address", `{"el": "facts", "rows": [{"label": "www.example.org", "ref": "input:parts"}]}`, "holds a web address"},
		{"a section too deep", deep, "nest at most 3 deep"},
		{"too many phases", nine, "beyond the first 8"},
		{"a bad callout kind", `{"el": "callout", "kind": "shout", "md": "x"}`, `"shout" is none of`},
		{"a section on an input", `{"el": "section", "label": "x", "ref": "input:parts"}`, "input:parts names no step, item or round"},
		{"a section on a state entry", `{"el": "section", "label": "x", "refs": ["prepare", "state:k"]}`, "state:k names no step, item or round"},
		{"a callout on an output", `{"el": "callout", "kind": "info", "md": "x", "ref": "output:o"}`, "output:o names no step, item, round or request"},
	}
	for _, c := range cases {
		res := check(t, c.body)
		if !strings.Contains(strings.Join(res.Drops, "\n"), c.drop) {
			t.Errorf("%s: drops %q, want %q", c.name, res.Drops, c.drop)
		}
	}
	if res := check(t, `{"el": "section", "label": "x", "ref": "input:parts"}`); len(res.Report.Body) != 1 || !res.Report.Body[0].Missing {
		t.Errorf("a section on an input is drawn as found: %+v", res.Report.Body)
	}
	res, err := Check([]byte(`{"v": 1, "title": "`+long(MaxTitle+1)+`", "body": []}`), testRun())
	if err != nil || res.Report.Title != "" || len(res.Drops) != 1 {
		t.Errorf("a long title: %q, drops %q, %v", res.Report.Title, res.Drops, err)
	}
	var body []string
	for range MaxComponents + 1 {
		body = append(body, `{"el": "text", "md": "x"}`)
	}
	if res := check(t, strings.Join(body, ",")); len(res.Report.Body) != MaxComponents || len(res.Drops) != 1 {
		t.Errorf("41 components: %d kept, drops %q", len(res.Report.Body), res.Drops)
	}
}

// A reference to a part not in the run keeps its component, as plain text
// marked so.
func TestAReferenceNotInTheRunIsMarked(t *testing.T) {
	for _, body := range []string{
		`{"el": "section", "label": "x", "ref": "nowhere"}`,
		`{"el": "section", "label": "x", "ref": "prepare[1]"}`,
		`{"el": "callout", "kind": "info", "md": "x", "ref": "request:q9"}`,
		`{"el": "steps", "of": "prepare", "phases": [{"label": "p", "refs": ["prepare"]}]}`,
	} {
		res := check(t, body)
		if len(res.Report.Body) != 1 || !res.Report.Body[0].Missing || !strings.Contains(strings.Join(res.Warnings, "\n"), NotInRun) {
			t.Errorf("%s: kept %+v, drops %q", body, res.Report.Body, res.Drops)
		}
	}
	if res := check(t, `{"el": "facts", "rows": [{"label": "x", "ref": "input:none"}]}`); len(res.Report.Body) != 0 {
		t.Errorf("a fact of no input is kept: %+v", res.Report.Body)
	}
}

// What goes out of date is warned of, and kept.
func TestWhatGoesOutOfDateIsWarnedOf(t *testing.T) {
	cases := []struct{ name, title, body, warn string }{
		{"a count in the title", "3 of 5 parts done", ``, `"3 of 5"`},
		{"a status in a text", "Working", `{"el": "text", "md": "The first part passed."}`, `"passed"`},
		{"steps with no phases", "Working", `{"el": "steps", "of": ""}`, "has no phases"},
		{"a step in two phases", "Working", `{"el": "steps", "of": "", "phases": [{"label": "a", "refs": ["prepare"]}, {"label": "b", "refs": ["prepare"]}]}`, "prepare is in two phases"},
	}
	for _, c := range cases {
		res, err := Check([]byte(`{"v": 1, "title": "`+c.title+`", "body": [`+c.body+`]}`), testRun())
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(strings.Join(res.Warnings, "\n"), c.warn) || len(res.Drops) > 0 || res.Report.Title != c.title {
			t.Errorf("%s: warnings %q, drops %q", c.name, res.Warnings, res.Drops)
		}
	}
}

// A report that lists the run rather than tells it is warned of, and kept:
// one of more than four components, and one that names nearly every step
// of a looprail. A title, a text and one section is not.
func TestAnInventoryIsWarnedOf(t *testing.T) {
	text := `{"el": "text", "md": "x"}`
	cases := []struct{ name, body, warn string }{
		{"five components", strings.Repeat(text+",", 4) + text, "the report has 5 components, over 4"},
		{"a section per step", `{"el": "section", "ref": "prepare"}, {"el": "callout", "kind": "risk", "md": "x", "ref": "work[0]/do"}, {"el": "rounds", "ref": "gate"}`, "names 3 of the 3 steps of the run"},
		{"phases over every step", `{"el": "steps", "of": "", "phases": [{"label": "a", "refs": ["prepare", "work"]}, {"label": "b", "refs": ["gate"]}]}`, "names 3 of the 3 steps of the run"},
	}
	for _, c := range cases {
		res := check(t, c.body)
		if !strings.Contains(strings.Join(res.Warnings, "\n"), c.warn) || len(res.Drops) > 0 {
			t.Errorf("%s: warnings %q, drops %q", c.name, res.Warnings, res.Drops)
		}
	}
	if res := check(t, text+`, {"el": "section", "ref": "work[0]/do", "note": "It waits on an answer."}`); len(res.Warnings) > 0 || len(res.Drops) > 0 {
		t.Errorf("a text and a section: warnings %q, drops %q", res.Warnings, res.Drops)
	}
}

// What leaves no report fails: no JSON object, more than 16 KB, another
// version.
func TestWhatLeavesNoReportFails(t *testing.T) {
	for _, raw := range []string{`[]`, `{"v": 2, "title": "x", "body": []}`, `{"v": 1, "title": "x", "body": [{"el": "text", "md": "` + strings.Repeat("y", MaxBytes) + `"}]}`, `not json`} {
		if _, err := Check([]byte(raw), testRun()); err == nil {
			t.Errorf("%.40s passes", raw)
		}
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
