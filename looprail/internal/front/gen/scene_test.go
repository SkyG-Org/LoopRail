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

// partsScene is a scene of testRun: each part a piece, through one place
// that leaves the check out.
const partsScene = `{"shape": "scene", "why": "Each part moves on its own.", "frame": "work", "pieces": {"of": "work", "noun": "part"}, "places": [{"label": "Making the change", "icon": "agent", "refs": ["work/do"], "show": {"last": true}}]}`

// A focus of the shape scene is kept as written: its frame, lanes, pieces
// and places, each place's label, icon, steps and live fact.
func TestASceneIsKeptAsWritten(t *testing.T) {
	res := checkWith(t, `{"v": 3, "now": "Parts wait on one answer", "focus": `+partsScene+`}`, Options{Refuse: true})
	s := res.Report.Focus.Scene()
	if len(res.Drops)+len(res.Refusals) > 0 || s == nil || s.Frame != "work" || s.Pieces == nil || s.Pieces.Of != "work" || s.Pieces.Noun != "part" ||
		len(s.Places) != 1 || s.Places[0].Icon != "agent" || s.Places[0].Show == nil || !s.Places[0].Show.Last {
		t.Fatalf("kept %+v, drops %q, refusals %q", s, res.Drops, res.Refusals)
	}
	raw := `{"v": 3, "now": "Languages move part by part", "focus": {"shape": "scene", "why": "Lanes of parts.", "frame": "edition/langs", "lanes": {"of": "edition/langs", "label": "$.code"},
		"pieces": {"of": "edition/langs[0]/parts", "noun": "part"}, "places": [{"label": "Drafting and review", "icon": "agent-gate", "refs": ["edition/langs/parts/write", "edition/langs/parts/check"]},
		{"label": "Typesetting", "refs": ["edition/langs/parts/set"], "show": {"round": true}}]}}`
	res, err := Check([]byte(raw), snapOf(nestedRun()), Options{Refuse: true})
	if err != nil {
		t.Fatal(err)
	}
	s = res.Report.Focus.Scene()
	if len(res.Drops)+len(res.Refusals) > 0 || s == nil || s.Lanes == nil || s.Lanes.Label != "$.code" || s.Pieces.Of != "edition/langs/parts" || len(s.Places) != 2 {
		t.Errorf("nested: kept %+v, drops %q, refusals %q", s, res.Drops, res.Refusals)
	}
}

// What breaks a rule of a scene is refused on the first and second try,
// and dropped, cut or kept in its first place on the third, as a scene of
// version 2 was.
func TestASceneThatBreaksARuleIsRefusedThenDropped(t *testing.T) {
	place := func(label string, refs ...string) string {
		b, _ := json.Marshal(map[string]any{"label": label, "refs": refs})
		return string(b)
	}
	scene := func(rest string) string { return `{"shape": "scene", "why": "Stages.", ` + rest + `}` }
	eight := []string{}
	for i, ref := range []string{"plan", "edition", "edition/collect", "edition/langs", "edition/langs/bind", "edition/langs/parts/write", "edition/langs/parts/set", "publish"} {
		eight = append(eight, place("Stage "+string(rune('A'+i)), ref))
	}
	cases := []struct{ name, scene, refusal string }{
		{"the steps one to one", scene(`"frame": "work", "pieces": {"of": "work"}, "places": [` + place("Making", "work/do") + `,` + place("Proving", "work/verify") + `]`), "one to one"},
		{"a step's name", scene(`"places": [` + place("Verify", "work/verify") + `]`), "the name or the description of its step work/verify"},
		{"a step's description", scene(`"places": [` + place("Does it.", "work/do") + `]`), "the name or the description of its step work/do"},
		{"a frame not in the run", scene(`"frame": "nowhere", "places": [` + place("Making", "work/do") + `]`), "focus.frame: nowhere is no looprail step"},
		{"pieces of no for_each", scene(`"pieces": {"of": "prepare"}, "places": [` + place("Making", "prepare") + `]`), "prepare is no step with for_each"},
		{"lanes with no pieces", scene(`"lanes": {"of": "work"}, "places": [` + place("Making", "work/do") + `]`), "lanes need pieces"},
		{"a ref not in the run", scene(`"places": [` + place("Making", "work/do", "work/nowhere") + `]`), "work/nowhere is no step of this run"},
		{"a ref outside the pieces", scene(`"frame": "work", "pieces": {"of": "work"}, "places": [` + place("Making", "work/do", "gate") + `]`), "gate is not a step a piece moves through"},
		{"a ref in two places", scene(`"places": [` + place("Making", "work/do") + `,` + place("Again", "work/do", "work/verify") + `]`), "work/do is in places[0] already"},
		{"a status", scene(`"places": [` + place("Checks passed", "work/verify") + `]`), "a count or a status"},
		{"a time in a fact's label", scene(`"places": [{"label": "Making", "refs": ["work/do"], "show": {"value": "state:seen", "label": "seen 5 min ago"}}]`), "a time or a round"},
	}
	for _, c := range cases {
		raw := `{"v": 3, "now": "Parts wait", "focus": ` + c.scene + `}`
		res := checkWith(t, raw, Options{Refuse: true})
		if !strings.Contains(refusals(res), c.refusal) {
			t.Errorf("%s: refusals %q, want %q", c.name, res.Refusals, c.refusal)
		}
		if res = checkWith(t, raw, Options{}); len(res.Refusals) > 0 || len(res.Drops) == 0 {
			t.Errorf("%s, the last try: refusals %q, drops %q", c.name, res.Refusals, res.Drops)
		}
	}
	res := checkWith(t, `{"v": 3, "now": "Parts wait", "focus": `+scene(`"places": [`+place("Making", "work/do")+`,`+place("Again", "work/do", "work/verify")+`]`)+`}`, Options{})
	if p := res.Report.Focus.Places; len(p) != 2 || !slices.Equal(p[0].Refs, []string{"work/do"}) || !slices.Equal(p[1].Refs, []string{"work/verify"}) {
		t.Errorf("a ref in two places is kept in the first: %+v", p)
	}
	raw := `{"v": 3, "now": "Parts wait", "focus": ` + scene(`"places": [`+strings.Join(eight, ",")+`]`) + `}`
	nested := snapOf(nestedRun())
	if res, _ := Check([]byte(raw), nested, Options{Refuse: true}); !strings.Contains(refusals(res), "8 places, 1 over the limit of 7") {
		t.Errorf("8 places: refusals %q", res.Refusals)
	}
	if res, _ := Check([]byte(raw), nested, Options{}); res.Report.Focus == nil || len(res.Report.Focus.Places) != MaxPlaces {
		t.Errorf("8 places on the last try: %+v", res.Report.Focus)
	}
}

// What a report draws: the steps of its picture, at any depth, and its
// agent step; the rest of the live steps are off its picture.
func TestWhatIsOffThePicture(t *testing.T) {
	snap := snapOf(nestedRun())
	s := &Focus{Shape: ShapeScene, Frame: "edition/langs[0]", Pieces: &Group{Of: "edition/langs/parts"}, Places: []Place{{Label: "Drafting", Refs: []string{"edition/langs/parts/write"}}}}
	r := Report{Focus: s}
	for key, want := range map[string]bool{
		"edition/langs[0]/parts[1]/write": true,
		"edition/langs[1]/parts[1]/write": false,
		"edition/langs[0]/parts[1]/set":   false,
		"plan":                            false,
	} {
		if got := r.Draws(key, ""); got != want {
			t.Errorf("Draws(%s) = %v", key, got)
		}
	}
	if off := r.OffPicture(snap); len(off) != 2 {
		t.Errorf("off the picture: %d", len(off))
	}
	// With no picture the agent card draws one of the four writing parts:
	// the one the report names, else the longest running, never off.
	for _, ref := range []string{"", "edition/langs[1]/parts[1]/write"} {
		r = Report{Agent: &Agent{Ref: ref}}
		shown, _ := AgentOf(snap, ref)
		off := r.OffPicture(snap)
		if len(off) != 3 || slices.ContainsFunc(off, func(l progress.Leaf) bool { return l.Node.Key == shown.Node.Key }) || ref != "" && shown.Node.Key != ref {
			t.Errorf("agent %q: the card shows %s, off the picture %d", ref, shown.Node.Key, len(off))
		}
	}
	r = Report{Focus: &Focus{Shape: ShapeItems, Of: "edition/langs"}, Agent: &Agent{Ref: "plan"}}
	if off := r.OffPicture(snap); len(off) != 0 || !r.Draws("plan", "plan") || r.Draws("plan", "") {
		t.Errorf("items of the languages leave %d off", len(off))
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
