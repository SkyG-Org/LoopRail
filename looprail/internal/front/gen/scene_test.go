package gen

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/progress"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

var sceneAt = time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)

// runFrom is the run of design after evs.
func runFrom(design *events.Design, evs ...any) *model.Run {
	run := model.New()
	run.Apply(design)
	run.Apply(&events.Run{Event: "run", State: events.RunRunning, Operator: true})
	for _, ev := range evs {
		run.Apply(ev)
	}
	return run
}

func snapOf(run *model.Run) *progress.Snapshot {
	return progress.New(run, nil, sceneAt.Add(time.Minute), progress.Options{})
}

// stepEv is a step event of key, its loop path loop, with item when it is
// 0 or more.
func stepEv(key, loop, status string, item int) *events.Step {
	ev := &events.Step{Event: "step", Step: key, LoopPath: loop, Status: status, Loops: 1, Started: &sceneAt}
	if item >= 0 {
		ev.Item = &item
	}
	if status != "running" {
		ev.Finished = &sceneAt
	}
	return ev
}

// flatRun is an invented looprail of three steps, the second running.
func flatRun() *model.Run {
	return runFrom(&events.Design{Event: "design", Looprail: "three", Steps: []events.DesignStep{
		{Step: "fetch", Kind: "shell"}, {Step: "sort", Kind: "agent", Needs: []string{"fetch"}}, {Step: "send", Kind: "shell", Needs: []string{"sort"}},
	}}, stepEv("fetch", "", "passed", -1), stepEv("sort", "", "running", -1))
}

// loopRun is an invented looprail with one loop and no for_each: a writer,
// a critic that sends the draft back, and a last step.
func loopRun() *model.Run {
	return runFrom(&events.Design{Event: "design", Looprail: "essay", Steps: []events.DesignStep{
		{Step: "outline", Kind: "agent"},
		{Step: "write", Kind: "agent", Needs: []string{"outline"}},
		{Step: "critic", Kind: "agent-gate", Needs: []string{"write"}, OnFail: "write", MaxLoops: 3},
		{Step: "publish", Kind: "shell", Needs: []string{"critic"}},
	}}, stepEv("outline", "", "passed", -1), stepEv("write", "", "running", -1))
}

// nestedDesign is an invented looprail with a for_each inside a for_each
// inside a nested looprail: an edition, its languages, and the parts of
// each.
func nestedDesign() *events.Design {
	return &events.Design{Event: "design", Looprail: "handbook", Steps: []events.DesignStep{
		{Step: "plan", Kind: "agent"},
		{Step: "edition", Kind: "looprail", Needs: []string{"plan"}, Runs: &events.DesignRuns{Looprail: "edition"}},
		{Step: "edition/collect", Kind: "shell"},
		{Step: "edition/langs", Kind: "looprail", ForEach: "{{ inputs.langs }}", Needs: []string{"edition/collect"}, Runs: &events.DesignRuns{Looprail: "one-language"}},
		{Step: "edition/langs/parts", Kind: "looprail", ForEach: "{{ inputs.parts }}", Runs: &events.DesignRuns{Looprail: "one-part"}},
		{Step: "edition/langs/parts/write", Kind: "agent", Description: "Writes the part."},
		{Step: "edition/langs/parts/check", Kind: "agent-gate", Needs: []string{"edition/langs/parts/write"}, OnFail: "edition/langs/parts/write"},
		{Step: "edition/langs/parts/set", Kind: "shell", Needs: []string{"edition/langs/parts/check"}},
		{Step: "edition/langs/bind", Kind: "shell", Needs: []string{"edition/langs/parts"}},
		{Step: "publish", Kind: "shell", Needs: []string{"edition"}},
	}}
}

// nestedRun is nestedDesign's run with its first phase ended: two
// languages of two parts each, every part writing.
func nestedRun() *model.Run {
	evs := []any{stepEv("plan", "", "passed", -1), stepEv("edition", "", "running", -1),
		stepEv("edition/collect", "edition@1/collect", "passed", -1), stepEv("edition/langs", "edition@1/langs", "running", -1)}
	for _, l := range []string{"0", "1"} {
		li := int(l[0] - '0')
		evs = append(evs, stepEv("edition/langs", "edition@1/langs", "running", li),
			stepEv("edition/langs["+l+"]/parts", "edition@1/langs@1["+l+"]/parts", "running", -1))
		for _, p := range []string{"0", "1"} {
			pi := int(p[0] - '0')
			evs = append(evs, stepEv("edition/langs["+l+"]/parts", "edition@1/langs@1["+l+"]/parts", "running", pi),
				stepEv("edition/langs["+l+"]/parts["+p+"]/write", "edition@1/langs@1["+l+"]/parts@1["+p+"]/write", "running", -1))
		}
	}
	return runFrom(nestedDesign(), evs...)
}

// What a scene names is kept: its frame, lanes, pieces and places, each
// place's label, icon, steps and live fact.
func TestASceneIsKeptAsWritten(t *testing.T) {
	res := checkWith(t, `{"v": 2, "title": "Parts wait on one answer", "scene": `+partsScene+`}`, Options{Refuse: true})
	s := res.Report.Scene
	if len(res.Drops)+len(res.Refusals) > 0 || s == nil || s.Frame != "work" || s.Pieces == nil || s.Pieces.Of != "work" || s.Pieces.Noun != "part" ||
		len(s.Places) != 1 || s.Places[0].Icon != "agent" || s.Places[0].Show == nil || !s.Places[0].Show.Last {
		t.Fatalf("kept %+v, drops %q, refusals %q", s, res.Drops, res.Refusals)
	}
	raw := `{"v": 2, "title": "Languages move part by part", "scene": {"frame": "edition/langs", "lanes": {"of": "edition/langs", "label": "$.code"},
		"pieces": {"of": "edition/langs[0]/parts", "noun": "part"}, "places": [{"label": "Drafting and review", "icon": "agent-gate", "refs": ["edition/langs/parts/write", "edition/langs/parts/check"]},
		{"label": "Typesetting", "refs": ["edition/langs/parts/set"], "show": {"round": true}}]}}`
	res, err := Check([]byte(raw), nestedRun(), Options{Refuse: true})
	if err != nil {
		t.Fatal(err)
	}
	s = res.Report.Scene
	if len(res.Drops)+len(res.Refusals) > 0 || s == nil || s.Lanes == nil || s.Lanes.Label != "$.code" || s.Pieces.Of != "edition/langs/parts" || len(s.Places) != 2 {
		t.Errorf("nested: kept %+v, drops %q, refusals %q", s, res.Drops, res.Refusals)
	}
}

// What breaks a rule of the scene is refused on the first and second try,
// and dropped, cut or kept in its first place on the third.
func TestASceneThatBreaksARuleIsRefusedThenDropped(t *testing.T) {
	place := func(label string, refs ...string) string {
		b, _ := json.Marshal(map[string]any{"label": label, "refs": refs})
		return string(b)
	}
	eight := []string{}
	for i, ref := range []string{"plan", "edition", "edition/collect", "edition/langs", "edition/langs/bind", "edition/langs/parts/write", "edition/langs/parts/set", "publish"} {
		eight = append(eight, place("Stage "+string(rune('A'+i)), ref))
	}
	cases := []struct{ name, scene, refusal string }{
		{"the steps one to one", `{"frame": "work", "pieces": {"of": "work"}, "places": [` + place("Making", "work/do") + `,` + place("Proving", "work/verify") + `]}`, "one to one"},
		{"a step's name", `{"places": [` + place("Verify", "work/verify") + `]}`, "the name or the description of its step work/verify"},
		{"a step's description", `{"places": [` + place("Does it.", "work/do") + `]}`, "the name or the description of its step work/do"},
		{"a frame not in the run", `{"frame": "nowhere", "places": [` + place("Making", "work/do") + `]}`, "scene.frame: nowhere is no looprail step"},
		{"pieces of no for_each", `{"pieces": {"of": "prepare"}, "places": [` + place("Making", "prepare") + `]}`, "prepare is no step with for_each"},
		{"lanes with no pieces", `{"lanes": {"of": "work"}, "places": [` + place("Making", "work/do") + `]}`, "lanes need pieces"},
		{"a ref not in the run", `{"places": [` + place("Making", "work/do", "work/nowhere") + `]}`, "work/nowhere is no step of this run"},
		{"a ref outside the pieces", `{"frame": "work", "pieces": {"of": "work"}, "places": [` + place("Making", "work/do", "gate") + `]}`, "gate is not a step a piece moves through"},
		{"a ref in two places", `{"places": [` + place("Making", "work/do") + `,` + place("Again", "work/do", "work/verify") + `]}`, "work/do is in places[0] already"},
		{"a status", `{"places": [` + place("Checks passed", "work/verify") + `]}`, "a count or a status"},
		{"a count", `{"places": [` + place("3 of 5 checks", "work/verify") + `]}`, "a count or a status"},
		{"a time", `{"places": [` + place("Checks, 10 min", "work/verify") + `]}`, "a time or a round"},
		{"a round", `{"places": [` + place("Review round 2", "work/verify") + `]}`, "a time or a round"},
		{"a status in a noun", `{"frame": "work", "pieces": {"of": "work", "noun": "failed parts"}, "places": [` + place("Making", "work/do") + `]}`, "scene.pieces.noun: \"failed parts\" says"},
		{"a count in a fact's label", `{"places": [{"label": "Making", "refs": ["work/do"], "show": {"value": "state:seen", "label": "3 of 5 seen"}}]}`, "scene.places[0].show.label: \"3 of 5 seen\" says"},
		{"a time in a fact's label", `{"places": [{"label": "Making", "refs": ["work/do"], "show": {"value": "state:seen", "label": "seen 5 min ago"}}]}`, "a time or a round"},
	}
	for _, c := range cases {
		raw := `{"v": 2, "title": "Parts wait", "scene": ` + c.scene + `}`
		res := checkWith(t, raw, Options{Refuse: true})
		if !strings.Contains(strings.Join(res.Refusals, "\n"), c.refusal) {
			t.Errorf("%s: refusals %q, want %q", c.name, res.Refusals, c.refusal)
		}
		if res = checkWith(t, raw, Options{}); len(res.Refusals) > 0 || len(res.Drops) == 0 {
			t.Errorf("%s, the last try: refusals %q, drops %q", c.name, res.Refusals, res.Drops)
		}
	}
	res := checkWith(t, `{"v": 2, "title": "Parts wait", "scene": {"places": [`+place("Making", "work/do")+`,`+place("Again", "work/do", "work/verify")+`]}}`, Options{})
	if p := res.Report.Scene.Places; len(p) != 2 || !slices.Equal(p[0].Refs, []string{"work/do"}) || !slices.Equal(p[1].Refs, []string{"work/verify"}) {
		t.Errorf("a ref in two places is kept in the first: %+v", p)
	}
	// On the last try a noun or a fact's label that states a count or a
	// status is dropped, and the rest of the scene kept.
	res = checkWith(t, `{"v": 2, "title": "Parts wait", "scene": {"frame": "work", "pieces": {"of": "work", "noun": "failed parts"},
		"places": [{"label": "Making", "refs": ["work/do"], "show": {"value": "state:seen", "label": "3 of 5 seen"}}]}}`, Options{})
	if s := res.Report.Scene; s == nil || s.Pieces == nil || s.Pieces.Noun != "" || len(s.Places) != 1 || s.Places[0].Show == nil ||
		s.Places[0].Show.Value != "state:seen" || s.Places[0].Show.Label != "" {
		t.Errorf("a stale noun and fact's label on the last try: %+v", s)
	}
	// A label is checked against the place's own steps only: the name of
	// a step in another place, or in none, is the operator's to use.
	if res := checkWith(t, `{"v": 2, "title": "Parts wait", "scene": {"places": [`+place("Verify", "work/do")+`]}}`, Options{Refuse: true}); len(res.Refusals) > 0 {
		t.Errorf("a label named after a step in no place is refused: %q", res.Refusals)
	}
	// On the last try a place named after its own step is kept, with a
	// note.
	res = checkWith(t, `{"v": 2, "title": "Parts wait", "scene": {"places": [`+place("Verify", "work/verify")+`]}}`, Options{})
	if s := res.Report.Scene; s == nil || len(s.Places) != 1 || s.Places[0].Label != "Verify" || len(res.Drops) == 0 {
		t.Errorf("a place named after its step on the last try: %+v, drops %q", s, res.Drops)
	}
	raw := `{"v": 2, "title": "Parts wait", "scene": {"places": [` + strings.Join(eight, ",") + `]}}`
	nested := nestedRun()
	if res, _ := Check([]byte(raw), nested, Options{Refuse: true}); !strings.Contains(strings.Join(res.Refusals, "\n"), "8 places, 1 over the limit of 7") {
		t.Errorf("8 places: refusals %q", res.Refusals)
	}
	if res, _ := Check([]byte(raw), nested, Options{}); res.Report.Scene == nil || len(res.Report.Scene.Places) != MaxPlaces {
		t.Errorf("8 places on the last try: %+v", res.Report.Scene)
	}
}

// The scene by rule, on three shapes: a flat run is one piece through one
// stage; a run with a loop ends a stage at its gate; a run whose live steps
// are all in a for_each inside a for_each of a nested looprail is framed
// inside it, the outer for_each its lanes and the inner its pieces.
func TestTheSceneByRuleOfThreeShapes(t *testing.T) {
	s := DefaultScene(snapOf(flatRun()))
	if s.Frame != "" || s.Pieces != nil || s.Lanes != nil || len(s.Places) != 1 || !slices.Equal(s.Places[0].Refs, []string{"fetch", "sort", "send"}) {
		t.Errorf("flat: %+v", s)
	}
	s = DefaultScene(snapOf(loopRun()))
	if s.Frame != "" || s.Pieces != nil || len(s.Places) != 2 || !slices.Equal(s.Places[0].Refs, []string{"outline", "write", "critic"}) || !slices.Equal(s.Places[1].Refs, []string{"publish"}) {
		t.Errorf("a loop: %+v", s)
	}
	s = DefaultScene(snapOf(nestedRun()))
	if s.Frame != "edition/langs" || s.Lanes == nil || s.Lanes.Of != "edition/langs" || s.Pieces == nil || s.Pieces.Of != "edition/langs/parts" ||
		len(s.Places) != 2 || !slices.Equal(s.Places[0].Refs, []string{"edition/langs/parts/write", "edition/langs/parts/check"}) {
		t.Errorf("nested: %+v", s)
	}
	if off := s.OffPicture(snapOf(nestedRun())); len(off) != 0 {
		t.Errorf("the scene by rule leaves %d live steps off its picture", len(off))
	}
}

// A live step outside the frame or in no place is off the picture; more
// than half of them off, the scene is behind.
func TestWhatIsOffThePicture(t *testing.T) {
	snap := snapOf(nestedRun())
	s := &Scene{Frame: "edition/langs[0]", Pieces: &Group{Of: "edition/langs/parts"}, Places: []Place{{Label: "Drafting", Refs: []string{"edition/langs/parts/write"}}}}
	for key, want := range map[string]bool{
		"edition/langs[0]/parts[1]/write": true,
		"edition/langs[1]/parts[1]/write": false,
		"edition/langs[0]/parts[1]/set":   false,
		"plan":                            false,
	} {
		if got := s.Shows(key); got != want {
			t.Errorf("Shows(%s) = %v", key, got)
		}
	}
	if off := s.OffPicture(snap); len(off) != 2 || s.Behind(snap) {
		t.Errorf("off the picture: %d, behind %v", len(off), s.Behind(snap))
	}
	s.Frame = "edition"
	s.Places[0].Refs = []string{"edition/collect"}
	if !s.Behind(snap) {
		t.Error("a scene of no live step is not behind")
	}
}

// No identifier, string or check of the scene, the page, the operator's
// report tools or its brief names a concept of one particular looprail.
func TestNothingNamesALooprailsOwnConcept(t *testing.T) {
	deny := regexp.MustCompile(`(?i)\b(waves?|tickets?|sprints?|epics?)\b`)
	root := filepath.Join("..", "..")
	var files []string
	for _, glob := range []string{"front/gen/*.go", "front/web/simple/gen*.go", "run/operator/optools/reporttool.go", "run/operator/oprun/report.go", "run/operator/oprun/brief.md", "protocol/events/operator.go"} {
		m, _ := filepath.Glob(filepath.Join(root, glob))
		files = append(files, m...)
	}
	if len(files) < 6 {
		t.Fatalf("found only %q", files)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(b), "\n") {
			if m := deny.FindString(line); m != "" {
				t.Errorf("%s:%d names %q", f, i+1, m)
			}
		}
	}
}
