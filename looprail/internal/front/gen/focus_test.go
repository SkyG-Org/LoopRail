package gen

import (
	"strings"
	"testing"
	"time"
)

// Each of the six shapes is kept as written, at any depth of nested
// looprails.
func TestEachShapeIsKept(t *testing.T) {
	for shape, focus := range map[string]string{
		ShapeFact:  `{"shape": "fact", "why": "One clock says it.", "ref": "edition/langs/parts/write", "value": "{clock:edition/langs/parts/write}", "label": "writing the parts"}`,
		ShapeFlow:  `{"shape": "flow", "why": "Two stages.", "places": [{"label": "Planning", "refs": ["plan"]}, {"label": "The edition", "refs": ["edition"]}]}`,
		ShapeItems: `{"shape": "items", "why": "Many parts.", "of": "edition/langs/parts", "noun": "part", "each": [{"label": "Writing", "refs": ["edition/langs/parts/write"]}, {"label": "Set", "refs": ["edition/langs/parts/set"]}]}`,
		ShapeLoop:  `{"shape": "loop", "why": "Rounds.", "ref": "edition/langs/parts/check", "work": "edition/langs/parts/write", "judge": "edition/langs/parts/check", "noun": "draft"}`,
		ShapeFork:  `{"shape": "fork", "why": "Which way.", "ref": "edition/langs/parts/check", "pass": "The part is set.", "fail": "It is written again."}`,
	} {
		res, err := Check([]byte(`{"v": 3, "now": "Parts are written", "focus": `+focus+`}`), snapOf(nestedRun()), Options{Refuse: true})
		if err != nil {
			t.Fatal(err)
		}
		if f := res.Report.Focus; len(res.Refusals)+len(res.Drops) > 0 || f == nil || f.Shape != shape || f.Why == "" {
			t.Errorf("%s: %+v, refusals %q, drops %q", shape, f, res.Refusals, res.Drops)
		}
	}
}

// A focus of no known shape, with a field missing, or a field that breaks
// its shape's rule is refused; one with no why is warned of.
func TestAFocusThatBreaksItsShapeIsRefused(t *testing.T) {
	for focus, want := range map[string]string{
		`[{"shape": "fact"}]`: "one picture",
		`{"shape": "map"}`:    `"map" is none of fact, flow, items, loop, fork or scene`,
		`{"shape": "fact", "ref": "work", "label": "working"}`:                                                                              "a fact needs ref, value, label",
		`{"shape": "fact", "ref": "work", "value": "about {clock:work}", "label": "working"}`:                                               "is not one token",
		`{"shape": "flow", "places": [{"label": "Only", "refs": ["work"]}]}`:                                                                "give 2 to 5",
		`{"shape": "flow", "places": [{"label": "A", "refs": ["work"]}, {"label": "B", "refs": ["nowhere"]}]}`:                              "nowhere is no step",
		`{"shape": "items", "of": "prepare", "noun": "x", "each": []}`:                                                                      "prepare is no step with for_each",
		`{"shape": "items", "of": "work", "noun": "part", "each": [{"label": "A", "refs": ["work/do"]}, {"label": "B", "refs": ["gate"]}]}`: "gate is not a step of work",
		`{"shape": "loop", "ref": "work/do", "work": "work/do", "judge": "work/do", "noun": "draft"}`:                                       "is no gate",
		`{"shape": "fork", "ref": "gate", "pass": "On", "fail": "Back {count:work} times"}`:                                                 "",
	} {
		res := checkWith(t, `{"v": 3, "now": "Waiting", "focus": `+focus+`}`, Options{Refuse: true})
		if got := refusals(res); want == "" && got != "" || want != "" && !strings.Contains(got, want) {
			t.Errorf("%s: refusals %q, want %q", focus, got, want)
		}
	}
	res := checkWith(t, `{"v": 3, "now": "Waiting", "focus": {"shape": "fact", "ref": "work", "value": "{count:work}", "label": "parts done"}}`, Options{Refuse: true})
	if len(res.Refusals) > 0 || !strings.Contains(strings.Join(res.Warnings, "\n"), "focus has no why") {
		t.Errorf("no why: %+v", res)
	}
}

// A focus of the shape none clears the picture: the report holds none and
// keeps none of the last's, and what else it names is dropped.
func TestAFocusOfNoneClearsThePicture(t *testing.T) {
	last := &Report{V: Version, Now: "Old", Focus: &Focus{Shape: ShapeFact, Ref: "work", Value: "{clock:work}", Label: "working"}}
	res := checkWith(t, `{"v": 3, "now": "Waiting", "focus": {"shape": "none", "ref": "work"}}`, Options{Refuse: true, Last: last})
	r := res.Report
	r.Carry(last)
	if len(res.Refusals) > 0 || !r.Cleared || r.Focus != nil || !strings.Contains(strings.Join(res.Drops, "\n"), "focus.ref") {
		t.Errorf("cleared %v, focus %+v, refusals %q, drops %q", r.Cleared, r.Focus, res.Refusals, res.Drops)
	}
}

// A picture shows the steps it names at any depth, and a scene those in
// its frame and places.
func TestAPictureShowsItsSteps(t *testing.T) {
	f := &Focus{Shape: ShapeLoop, Ref: "edition/langs/parts/check", Work: "edition/langs/parts/write", Judge: "edition/langs/parts/check"}
	if !f.Shows("edition/langs[1]/parts[0]/write") || f.Shows("edition/langs[1]/parts[0]/set") || f.Name() != "loop:edition/langs/parts/check" {
		t.Errorf("a loop shows the wrong steps")
	}
	it := &Focus{Shape: ShapeItems, Of: "edition/langs[0]/parts"}
	if !it.Shows("edition/langs[0]/parts[1]/set") || it.Shows("edition/langs[1]/parts[1]/set") {
		t.Errorf("items of one language show the wrong steps")
	}
}

// The tokens are filled with the run's live values: a clock that counts
// on while its part runs, counts, rounds, what is left of a loop, an agent
// step's tool calls, files and silence, and how long a request waited.
func TestTheTokensAreFilled(t *testing.T) {
	run := testRun()
	snap := snapAfter(run, 90*time.Second)
	a := &Activity{}
	a.Add(1, Sign{Seq: 3, At: testAt.Add(20 * time.Second), Kind: SignThought, Block: "3", Text: "Reading."})
	a.Add(1, Sign{Seq: 5, At: testAt.Add(30 * time.Second), Kind: SignCall, Block: "5", Tool: "Edit"})
	a.Add(1, Sign{Seq: 6, At: testAt.Add(31 * time.Second), Kind: SignResult, Block: "5"})
	a.Add(1, Sign{Seq: 7, At: testAt.Add(31 * time.Second), Kind: SignFile, Path: "a.go", Edited: true})
	v := &Values{Find: NewFinder(snap), Run: run, Now: snap.Now, Logs: func(string) *Activity { return a }, Waits: snap.Waits}
	for tok, want := range map[string]string{
		"{clock:work}":         "1 min 30 s",
		"{clock:prepare}":      "0 s",
		"{clock:gate}":         "not started",
		"{count:work}":         "0 of 2",
		"{count:work:running}": "1",
		"{round:work/do}":      "1",
		"{left:gate}":          "some",
		"{tools:work/do}":      "1",
		"{files:work/do}":      "1",
		"{silence:work/do}":    "59 s",
	} {
		parts := v.Fill("x " + tok)
		if got := Plain(parts); got != "x "+want {
			t.Errorf("%s = %q, want %q", tok, got, want)
		}
		if len(parts) != 2 || !parts[1].Token {
			t.Errorf("%s: parts %+v", tok, parts)
		}
	}
	if p := v.Fill("{clock:work}"); p[0].Since.IsZero() {
		t.Error("a live clock does not count on")
	}
}

// On a short run a fact on its live step is kept, and on a run with a
// gate loop a loop of its critic and a fork of it; neither draws a step
// the other names.
func TestShapesOnAShortRunAndAGateLoop(t *testing.T) {
	res, err := Check([]byte(`{"v": 3, "now": "Sorting", "focus": {"shape": "fact", "why": "x", "ref": "sort", "value": "{clock:sort}", "label": "sorting"}}`), snapOf(flatRun()), Options{Refuse: true})
	if err != nil || len(res.Refusals) > 0 || !res.Report.Draws("sort", "") || res.Report.Draws("send", "") {
		t.Errorf("a short run: %+v, %v", res, err)
	}
	for _, focus := range []string{
		`{"shape": "loop", "why": "x", "ref": "critic", "work": "write", "judge": "critic", "noun": "draft"}`,
		`{"shape": "fork", "why": "x", "ref": "critic", "pass": "It is published.", "fail": "It is written again."}`,
	} {
		res, err := Check([]byte(`{"v": 3, "now": "Writing", "focus": `+focus+`}`), snapOf(loopRun()), Options{Refuse: true})
		if err != nil || len(res.Refusals) > 0 || !res.Report.Draws("critic", "") || res.Report.Draws("publish", "") {
			t.Errorf("%s: %+v, %v", focus, res, err)
		}
	}
}
