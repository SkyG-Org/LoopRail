package simple

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/gen"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/progress"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/render/browsertest"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// genRun is a run of a looprail with an operator, built event by event: a
// shell step, a looprail step per item with two steps of its own, a gate
// that sends the run back to the first, and a last step.
type genRun struct {
	t   *testing.T
	run *model.Run
	w   *Waits
	at  time.Time
}

func genDesign() *events.Design {
	return &events.Design{Event: "design", Looprail: "demo", Description: "Does the work.", Steps: []events.DesignStep{
		{Step: "prepare", Kind: "shell", Description: "Gets ready."},
		{Step: "work", Kind: "looprail", Description: "Works on one part.", ForEach: "{{ inputs.parts }}", Needs: []string{"prepare"}, Runs: &events.DesignRuns{Looprail: "one-part", Description: "Works on a part."}},
		{Step: "work/do", Kind: "agent", Description: "Does it."},
		{Step: "work/verify", Kind: "shell", Description: "Verifies it.", Needs: []string{"work/do"}},
		{Step: "gate", Kind: "shell-gate", Description: "Passes when all is well.", Needs: []string{"work"}, OnFail: "prepare", MaxLoops: 3},
		{Step: "finish", Kind: "shell", Description: "Wraps up.", Needs: []string{"gate"}},
	}}
}

func newGenRun(t *testing.T) *genRun {
	g := &genRun{t: t, run: model.New(), at: time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)}
	g.w = NewWaits(g.at)
	g.apply(genDesign(), &events.Run{Event: "run", State: events.RunRunning, Operator: true, Inputs: map[string]map[string]any{"": {"parts": "a,b", "home": "https://example.org/x"}}})
	return g
}

func (g *genRun) apply(evs ...any) {
	for _, ev := range evs {
		g.run.Apply(ev)
		g.w.Observe(g.run, g.at)
	}
}

// later moves the run's clock on by d.
func (g *genRun) later(d time.Duration) time.Time {
	g.at = g.at.Add(d)
	return g.at
}

func (g *genRun) step(name, status string, loops int, item *int, loopPath string, started, finished *time.Time) {
	g.apply(&events.Step{Event: "step", Step: name, Status: status, Loops: loops, Item: item, LoopPath: loopPath, Started: started, Finished: finished})
}

// report posts body, as report.post validates and saves it on its last
// try.
func (g *genRun) report(body string) gen.Result {
	g.t.Helper()
	return postReport(g.t, g.run, g.at, body, g.apply)
}

func postReport(t *testing.T, run *model.Run, at time.Time, body string, apply func(...any)) gen.Result {
	t.Helper()
	res, err := gen.Check([]byte(body), run, gen.Options{})
	if err != nil {
		t.Fatal(err)
	}
	res.Report.Posted, res.Report.Drawn = at, at
	b, err := json.Marshal(res.Report)
	if err != nil {
		t.Fatal(err)
	}
	apply(&events.Operator{Event: "operator", Kind: "report", Text: res.Report.Title, Report: b})
	return res
}

func (g *genRun) view() View {
	return Build(Input{Run: g.run, Now: g.at, Waits: g.w, View: ViewGen, Gen: true})
}

func (g *genRun) page() string {
	g.t.Helper()
	return pageOf(g.t, g.view())
}

func pageOf(t *testing.T, v View) string {
	t.Helper()
	b, err := Page(v)
	if err != nil {
		t.Fatal(err)
	}
	return markup(b)
}

func ptr[T any](v T) *T { return &v }

// started runs prepare and the first item of work, which asks nothing yet.
func (g *genRun) started() {
	s := g.at
	g.step("prepare", "running", 1, nil, "", &s, nil)
	f := g.later(40 * time.Second)
	g.step("prepare", "passed", 1, nil, "", &s, &f)
	w := g.later(time.Second)
	g.step("work", "running", 1, nil, "", &w, nil)
	g.step("work", "running", 1, ptr(0), "", &w, nil)
	g.step("work[0]/do", "running", 1, nil, "work@1[0]/do", &w, nil)
}

// sentBack ends the first item, runs a second, and has the gate send the
// run back for a second pass.
func (g *genRun) sentBack() {
	d := g.later(2 * time.Minute)
	w := g.run.Step("work").Started
	g.step("work[0]/do", "passed", 1, nil, "work@1[0]/do", w, &d)
	g.step("work[0]/verify", "passed", 1, nil, "work@1[0]/verify", &d, &d)
	g.step("work", "passed", 1, ptr(0), "", w, &d)
	g.step("work", "running", 1, ptr(1), "", &d, nil)
	g.step("work[1]/do", "running", 1, nil, "work@1[1]/do", &d, nil)
	e := g.later(time.Minute)
	g.step("work[1]/do", "passed", 1, nil, "work@1[1]/do", &d, &e)
	g.step("work[1]/verify", "passed", 1, nil, "work@1[1]/verify", &e, &e)
	g.step("work", "passed", 1, ptr(1), "", &d, &e)
	g.step("work", "passed", 1, nil, "", w, &e)
	g.step("gate", "running", 1, nil, "", &e, nil)
	ff := g.later(5 * time.Second)
	g.apply(&events.Step{Event: "step", Step: "gate", Status: "failed", Loops: 1, Outcome: "rejected", Started: &e, Finished: &ff})
	again := g.later(time.Second)
	g.step("prepare", "running", 2, nil, "", &again, nil)
}

// partsScene is a scene of genRun: the parts are the pieces, through one
// place that leaves the check out.
const partsScene = `{"frame": "work", "pieces": {"of": "work", "noun": "part"}, "places": [{"label": "Making the change", "icon": "agent", "refs": ["work/do"], "show": {"last": true}}]}`

// cards are every card of the scene, row by row.
func cards(sv *SceneView) []Card {
	var out []Card
	for _, l := range sv.Lanes {
		for _, c := range l.Cells {
			out = append(out, c.Cards...)
		}
	}
	return out
}

// With no report, the view draws the scene by rule and says so, with no
// lens, card list, tile or list of every step; what asks a person shows
// only once something does, above the scene.
func TestTheGenViewDrawsTheSceneByRuleWithNoReport(t *testing.T) {
	g := newGenRun(t)
	g.started()
	gv := g.view().Gen
	if gv.Hero.Title != "demo" || gv.Hero.Reported || !gv.Hero.Rule || !strings.Contains(gv.Hero.By, "drawn by rule") || gv.Scene == nil {
		t.Fatalf("with no report: %+v", gv.Hero)
	}
	if cs := cards(gv.Scene); len(cs) != 1 || cs[0].Name != "item 1" || len(gv.Attention) != 0 {
		t.Errorf("cards %+v, attention %+v", cs, gv.Attention)
	}
	page := g.page()
	for _, no := range []string{"gn-att", "gn-tab", "gn-tiles", "All steps", "gn-spend", "gn-report", "gn-ring"} {
		if strings.Contains(page, no) {
			t.Errorf("the page has %q", no)
		}
	}
	g.apply(&events.Question{Event: "question", ID: "q1", Step: "work[0]/do", Ask: "Which way?", Choices: []string{"left", "right"}})
	gv = g.view().Gen
	if len(gv.Attention) != 1 || gv.Attention[0].Ask == nil {
		t.Errorf("once it asks: attention %+v", gv.Attention)
	}
	page = g.page()
	if !strings.Contains(page, "Which way?") || strings.Count(page, "lv-answer") != 2 || strings.Index(page, "gn-att") > strings.Index(page, "gn-scene") {
		t.Errorf("the request has no attention row above the scene, or the piece no Answer button")
	}
}

// A flat run of three steps is one row, its live step a card, with no
// empty block.
func TestAFlatRunDrawsOneRow(t *testing.T) {
	run, w, now := flatRun(t)
	v := Build(Input{Run: run, Now: now, Waits: w, View: ViewGen, Gen: true})
	sv := v.Gen.Scene
	if sv == nil || !sv.One || len(sv.Lanes) != 1 || len(sv.Places) != 1 || len(cards(sv)) != 1 || sv.Places[0].State != "live" {
		t.Fatalf("the scene %+v", sv)
	}
	page := pageOf(t, v)
	for _, no := range []string{"gn-att", "gn-loose", "gn-trail", "gn-lane-h"} {
		if strings.Contains(page, no) {
			t.Errorf("a flat run's page has %q", no)
		}
	}
	for _, empty := range regexp.MustCompile(`<(section|ul|ol)\b[^>]*>\s*</(section|ul|ol)>`).FindAllString(page, -1) {
		if !strings.Contains(empty, " hidden") {
			t.Errorf("the page has an empty block: %s", empty)
		}
	}
}

// flatRun is a run of three steps, the second running.
func flatRun(t *testing.T) (*model.Run, *Waits, time.Time) {
	t.Helper()
	at := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	f := at.Add(time.Minute)
	run, w := runOf(&events.Design{Event: "design", Looprail: "three", Steps: []events.DesignStep{
		{Step: "fetch", Kind: "shell"}, {Step: "sort", Kind: "agent", Needs: []string{"fetch"}}, {Step: "send", Kind: "shell", Needs: []string{"sort"}},
	}}, &events.Run{Event: "run", State: events.RunRunning, Operator: true},
		&events.Step{Event: "step", Step: "fetch", Status: "passed", Loops: 1, Started: &at, Finished: &f},
		&events.Step{Event: "step", Step: "sort", Status: "running", Loops: 1, Started: &f})
	return run, w, f.Add(time.Minute)
}

// A gate that sent the run back draws a loop over the places with its
// round and its max_loops, and an attention row while its loop is live.
func TestAGateThatSentTheRunBackDrawsALoop(t *testing.T) {
	g := newGenRun(t)
	g.started()
	g.sentBack()
	g.report(`{"v": 2, "title": "The check wants another pass", "scene": {"places": [{"label": "Getting set", "refs": ["prepare"]}, {"label": "The parts", "refs": ["work"]}, {"label": "Is it well", "icon": "shell-gate", "refs": ["gate"]}]}}`)
	gv := g.view().Gen
	if gv.Hero.Rule {
		t.Fatalf("the operator's scene is not drawn: %+v", gv.Hero)
	}
	arcs := gv.Scene.Arcs
	if len(arcs) != 1 || !strings.Contains(arcs[0].Label, "sent back once") || !strings.Contains(arcs[0].Label, "round 1 of at most 3") || arcs[0].Style != "grid-column:1 / 4" {
		t.Errorf("arcs %+v", arcs)
	}
	if len(gv.Attention) != 1 || gv.Attention[0].Class != "st-sent" || gv.Attention[0].Name != "gate" {
		t.Errorf("attention %+v", gv.Attention)
	}
	if p := gv.Scene.Places; p[0].State != "live" || p[1].State != "ahead" {
		t.Errorf("places %+v", p)
	}
}

// manyItems is a run whose one step runs per item, n of them, with one
// failed and one asking among those that passed.
func manyItems(t *testing.T, n int) (*model.Run, *Waits, time.Time) {
	t.Helper()
	at := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	evs := []any{&events.Run{Event: "run", State: events.RunRunning, Operator: true},
		&events.Step{Event: "step", Step: "each", Status: "running", Loops: 1, Started: &at}}
	for i := range n {
		st := "passed"
		switch {
		case i == 5:
			st = "failed"
		case i == 7 || i >= n-20:
			st = "running"
		}
		var fin *time.Time
		if st != "running" {
			fin = &at
		}
		evs = append(evs, &events.Step{Event: "step", Step: "each", Status: st, Loops: 1, Item: ptr(i), Started: &at, Finished: fin})
	}
	evs = append(evs, &events.Question{Event: "question", ID: "q7", Step: "each", Item: ptr(7), Ask: "Keep it?"})
	run, w := runOf(&events.Design{Event: "design", Looprail: "many", Steps: []events.DesignStep{{Step: "each", Kind: "shell", ForEach: "{{ inputs.list }}"}}}, evs...)
	return run, w, at.Add(time.Minute)
}

// A lane of 300 pieces draws 12 and counts the rest by state, every asking
// and failed piece among those drawn.
func TestALaneOfManyPiecesDrawsTwelve(t *testing.T) {
	run, w, now := manyItems(t, 300)
	sv := Build(Input{Run: run, Now: now, Waits: w, View: ViewGen, Gen: true}).Gen.Scene
	cs := cards(sv)
	if len(sv.Lanes) != 1 || len(cs) != gen.MaxPieces || !strings.Contains(sv.Lanes[0].More, "passed") || !strings.Contains(sv.Lanes[0].More, "not finished") {
		t.Fatalf("%d cards, more %q", len(cs), sv.Lanes[0].More)
	}
	if more := sv.Lanes[0]; !strings.HasPrefix(more.More, "and 288 more pieces: ") || more.MoreHref != "simple?pin=each" {
		t.Errorf("the rest %q links to %q", more.More, more.MoreHref)
	}
	if !slices.ContainsFunc(cs, func(c Card) bool { return c.Class == "st-stopped" }) || !slices.ContainsFunc(cs, func(c Card) bool { return c.Class == "st-asking" && c.Ask != nil }) {
		t.Errorf("the failed or the asking piece is not drawn: %+v", cs)
	}
}

// The report's scene is drawn as written: its places with the operator's
// labels and icons, its pieces at them, no place it did not name, a step
// in no place left out and counted in the footer, and the stickers where
// they belong.
func TestTheOperatorsSceneIsDrawnAsWritten(t *testing.T) {
	g := newGenRun(t)
	g.started()
	d := g.later(time.Minute)
	g.step("work", "running", 1, ptr(1), "", &d, nil)
	g.step("work[1]/do", "running", 1, nil, "work@1[1]/do", &d, nil)
	g.apply(&events.Question{Event: "question", ID: "q1", Step: "work[0]/do", Ask: "Which way?", Choices: []string{"left", "right"}})
	res := g.report(`{"v": 2, "title": "Parts wait on one answer", "why": "The answer sets the way for every part.", "scene": ` + partsScene + `,
		"marks": [{"ref": "request:q1", "tag": "do", "why": "answer first"}, {"ref": "work/do", "tag": "watch", "why": "slow to start"}, {"ref": "finish", "tag": "risk", "why": "may need a person"}]}`)
	if len(res.Drops) > 0 {
		t.Fatalf("drops %q", res.Drops)
	}
	gv := g.view().Gen
	if gv.Hero.Title != "Parts wait on one answer" || gv.Hero.Why == "" || gv.Hero.Rule || !strings.HasPrefix(gv.Hero.By, "drawn by the operator") {
		t.Errorf("the hero %+v", gv.Hero)
	}
	sv := gv.Scene
	if len(sv.Places) != 1 || sv.Places[0].Label != "Making the change" || !strings.Contains(string(sv.Places[0].Icon), "agent") || len(sv.Places[0].Marks) != 1 {
		t.Errorf("places %+v", sv.Places)
	}
	if cs := cards(sv); len(cs) != 2 || cs[0].Name != "item 1" || cs[0].Ask == nil || cs[1].Name != "item 2" {
		t.Errorf("cards %+v", cs)
	}
	if gv.Foot.On != 1 || gv.Foot.Of != 5 {
		t.Errorf("the footer %+v", gv.Foot)
	}
	if len(gv.Attention) != 1 || gv.Attention[0].Note == nil || gv.Attention[0].Note.Why != "answer first" {
		t.Errorf("attention %+v", gv.Attention)
	}
	if len(gv.Loose) != 1 || gv.Loose[0].Where != "finish" {
		t.Errorf("loose %+v", gv.Loose)
	}
	if len(gv.Trail) != 2 || gv.Trail[0].Name != "prepare" || gv.Trail[1].Name != "work" || !gv.Trail[1].Frame {
		t.Errorf("the trail %+v", gv.Trail)
	}
	page := g.page()
	for _, want := range []string{"Making the change", "slow to start", "tag-do", `href="simple"`, `href="expert"`, "1 of 5 steps of the run on the picture"} {
		if !strings.Contains(page, want) {
			t.Errorf("the page has no %q", want)
		}
	}
	for _, no := range []string{">verify<", ">gate<", ">prepare<"} {
		if strings.Contains(page[strings.Index(page, "gn-scene"):], no) {
			t.Errorf("the scene draws %s, which no place holds", no)
		}
	}
	// A step that passes, fails or asks changes its piece with no report.
	f := g.later(time.Second)
	g.step("work[1]/do", "failed", 1, nil, "work@1[1]/do", &d, &f)
	if cs := cards(g.view().Gen.Scene); len(cs) != 2 || !slices.ContainsFunc(cs, func(c Card) bool { return c.Name == "item 2" && (c.Class == "st-stopped" || c.Class == "st-failed") }) {
		t.Errorf("after a failure: %+v", cs)
	}
	g.step("work[0]/do", "passed", 1, nil, "work@1[0]/do", &d, &f)
	g.step("work[0]/verify", "running", 1, nil, "work@1[0]/verify", &f, nil)
	gv = g.view().Gen
	if cs := cards(gv.Scene); len(cs) != 2 || !slices.ContainsFunc(cs, func(c Card) bool { return c.Between && c.Way == "verify" }) {
		t.Errorf("a piece at a step in no place is not drawn between the places with its name: %+v", cs)
	}
}

// A second report with another scene replaces the first whole.
func TestASecondReportReplacesTheFirst(t *testing.T) {
	g := newGenRun(t)
	g.started()
	g.report(`{"v": 2, "title": "First", "scene": ` + partsScene + `, "marks": [{"ref": "prepare", "tag": "watch", "why": "first sticker"}]}`)
	g.later(4 * time.Minute)
	g.report(`{"v": 2, "title": "Second", "scene": {"places": [{"label": "Readying", "refs": ["prepare"]}, {"label": "All of the parts", "refs": ["work", "gate"]}]}, "marks": [{"ref": "work", "tag": "slow", "why": "second sticker"}]}`)
	page := g.page()
	for _, no := range []string{"first sticker", "Making the change", ">First<"} {
		if strings.Contains(page, no) {
			t.Errorf("the second report's page has %q", no)
		}
	}
	if !strings.Contains(page, "second sticker") || !strings.Contains(page, "All of the parts") {
		t.Errorf("the second report is not drawn")
	}
}

// No text of a report reaches the page as markup.
func TestNoReportTextReachesThePageUnescaped(t *testing.T) {
	const bad = `<script>alert(1)</script>`
	g := newGenRun(t)
	g.started()
	g.report(`{"v": 2, "title": "` + bad + `", "why": "` + bad + `", "scene": {"places": [{"label": "<b>x</b>", "refs": ["prepare"]}]}, "marks": [{"ref": "prepare", "tag": "do", "why": "` + bad + `"}]}`)
	page := g.page()
	if strings.Contains(page, "<script>alert") || strings.Contains(page, "<b>x</b>") {
		t.Errorf("the page holds a report's markup")
	}
	if !strings.Contains(page, "&lt;script&gt;alert(1)") {
		t.Errorf("the title's tag is not shown as text")
	}
}

// A report of the first version still draws its title, why and marks, on
// the scene by rule.
func TestAFirstVersionReportStillDraws(t *testing.T) {
	g := newGenRun(t)
	g.started()
	old := `{"v":1,"title":"Working through the parts","why":"Each part waits on the last.","lens":"flow","marks":[{"ref":"work","tag":"slow","why":"the big part"}],"body":[{"el":"text","md":"Old body."}],"posted":"2026-12-06T10:00:41Z"}`
	g.apply(&events.Operator{Event: "operator", Kind: "report", Text: "Working through the parts", Report: []byte(old)})
	gv := g.view().Gen
	if gv.Hero.Title != "Working through the parts" || gv.Hero.Why == "" || !gv.Hero.Rule {
		t.Fatalf("the hero %+v", gv.Hero)
	}
	page := g.page()
	if !strings.Contains(page, "the big part") || strings.Contains(page, "Old body.") {
		t.Errorf("the marks are not drawn, or the old body is")
	}
}

// While more than half of the live steps are off the operator's picture,
// the page draws its scene by rule and says the picture is behind.
func TestABehindSceneIsDrawnByRule(t *testing.T) {
	g := newGenRun(t)
	g.started()
	g.report(`{"v": 2, "title": "Getting ready", "scene": {"places": [{"label": "Readying", "refs": ["prepare"]}]}}`)
	gv := g.view().Gen
	if !gv.Hero.Rule || !strings.Contains(gv.Hero.By, "behind") || len(cards(gv.Scene)) != 1 {
		t.Errorf("a scene behind the run: %+v", gv.Hero)
	}
}

// nestedRun is an invented looprail with a for_each inside a for_each
// inside a nested looprail, its first phase ended: two languages of two
// parts each, every part writing, one of them asking.
func nestedRun(t *testing.T) (*model.Run, *Waits, time.Time) { return nestedRunOf(t, true) }

// nestedRunOf is nestedRun, or with all false, one part of the first
// language writing and the other parts done.
func nestedRunOf(t *testing.T, all bool) (*model.Run, *Waits, time.Time) {
	t.Helper()
	at := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	design := &events.Design{Event: "design", Looprail: "handbook", Steps: []events.DesignStep{
		{Step: "plan", Kind: "agent"},
		{Step: "edition", Kind: "looprail", Needs: []string{"plan"}, Runs: &events.DesignRuns{Looprail: "edition"}},
		{Step: "edition/collect", Kind: "shell"},
		{Step: "edition/langs", Kind: "looprail", ForEach: "{{ inputs.langs }}", Needs: []string{"edition/collect"}, Runs: &events.DesignRuns{Looprail: "one-language"}},
		{Step: "edition/langs/parts", Kind: "looprail", ForEach: "{{ inputs.parts }}", Runs: &events.DesignRuns{Looprail: "one-part"}},
		{Step: "edition/langs/parts/write", Kind: "agent"},
		{Step: "edition/langs/parts/check", Kind: "agent-gate", Needs: []string{"edition/langs/parts/write"}, OnFail: "edition/langs/parts/write"},
		{Step: "edition/langs/parts/set", Kind: "shell", Needs: []string{"edition/langs/parts/check"}},
		{Step: "edition/langs/bind", Kind: "shell", Needs: []string{"edition/langs/parts"}},
		{Step: "publish", Kind: "shell", Needs: []string{"edition"}},
	}}
	st := func(key, loop, status string, item int) *events.Step {
		ev := &events.Step{Event: "step", Step: key, LoopPath: loop, Status: status, Loops: 1, Started: &at}
		if item >= 0 {
			ev.Item = ptr(item)
		}
		if status != "running" {
			ev.Finished = &at
		}
		return ev
	}
	evs := []any{&events.Run{Event: "run", State: events.RunRunning, Operator: true},
		st("plan", "", "passed", -1), st("edition", "", "running", -1),
		st("edition/collect", "edition@1/collect", "passed", -1), st("edition/langs", "edition@1/langs", "running", -1)}
	for l := range 2 {
		ls := strconv.Itoa(l)
		evs = append(evs, st("edition/langs", "edition@1/langs", "running", l), st("edition/langs["+ls+"]/parts", "edition@1/langs@1["+ls+"]/parts", "running", -1))
		for p := range 2 {
			ps := strconv.Itoa(p)
			st2 := "running"
			if !all && (l != 0 || p != 1) {
				st2 = "passed"
			}
			evs = append(evs, st("edition/langs["+ls+"]/parts", "edition@1/langs@1["+ls+"]/parts", st2, p),
				st("edition/langs["+ls+"]/parts["+ps+"]/write", "edition@1/langs@1["+ls+"]/parts@1["+ps+"]/write", st2, -1))
		}
	}
	if all {
		evs = append(evs, &events.Question{Event: "question", ID: "q1", Step: "edition/langs[1]/parts[0]/write", Ask: "Which term?"})
	}
	run, w := runOf(design, evs...)
	return run, w, at.Add(time.Minute)
}

// On a run whose live steps are all inside a for_each of a for_each of a
// nested looprail, the scene by rule is framed inside it: a row per outer
// item with its inner items as pieces, and the trail of what finished on
// the way in. A frame three levels down draws only what is inside it.
func TestANestedRunReadsClearly(t *testing.T) {
	run, w, now := nestedRun(t)
	v := Build(Input{Run: run, Now: now, Waits: w, View: ViewGen, Gen: true})
	gv := v.Gen
	if len(gv.Scene.Lanes) != 2 || len(gv.Scene.Lanes[0].Cells) != 2 || len(cards(gv.Scene)) != 4 || gv.Scene.Lanes[0].Meter == nil {
		t.Fatalf("the scene by rule %+v", gv.Scene)
	}
	if names := chipNames(gv.Trail); !slices.Equal(names, []string{"plan", "collect", "langs"}) || !gv.Trail[2].Frame {
		t.Errorf("the trail %q", names)
	}
	if gv.Scene.Lanes[0].Name != "item 2" && gv.Scene.Lanes[0].Class != "st-asking" {
		t.Errorf("the asking lane is not first: %+v", gv.Scene.Lanes[0])
	}
	one, ow, onow := nestedRunOf(t, false)
	postReport(t, one, onow, `{"v": 2, "title": "One part of one language", "scene": {"frame": "edition/langs[0]/parts[1]", "places": [{"label": "Drafting", "refs": ["edition/langs/parts/write"]}, {"label": "Typesetting", "refs": ["edition/langs/parts/set"]}]}}`,
		func(evs ...any) {
			for _, ev := range evs {
				one.Apply(ev)
			}
		})
	gv = Build(Input{Run: one, Now: onow, Waits: ow, View: ViewGen, Gen: true}).Gen
	if cs := cards(gv.Scene); gv.Hero.Rule || len(cs) != 1 || cs[0].Name != "write" || len(gv.Scene.Lanes) != 1 {
		t.Errorf("a frame three levels down draws %+v, by rule %v", cs, gv.Hero.Rule)
	}
	if names := chipNames(gv.Trail); !slices.Equal(names, []string{"plan", "collect", "parts · item 2"}) || !gv.Trail[len(gv.Trail)-1].Frame {
		t.Errorf("the trail into a deep frame %q", names)
	}
}

func chipNames(chips []TrailChip) []string {
	var out []string
	for _, c := range chips {
		out = append(out, c.Name)
	}
	return out
}

// Every place, piece, lane and trail chip links to that step's panel on
// the Simple page, with no script.
func TestEveryPartOfTheSceneLinks(t *testing.T) {
	run, w, now := nestedRun(t)
	gv := Build(Input{Run: run, Now: now, Waits: w, View: ViewGen, Gen: true}).Gen
	var hrefs []string
	for _, c := range gv.Trail {
		hrefs = append(hrefs, c.Href)
	}
	for _, p := range gv.Scene.Places {
		hrefs = append(hrefs, p.Href)
	}
	for _, l := range gv.Scene.Lanes {
		hrefs = append(hrefs, l.Href)
	}
	for _, c := range cards(gv.Scene) {
		hrefs = append(hrefs, c.Href)
	}
	for i, h := range hrefs {
		if !strings.HasPrefix(h, "simple?pin=") {
			t.Errorf("link %d is %q", i, h)
		}
	}
}

// genScenes are scenes the property test draws on a run: the scene by
// rule, and scenes the operator might write, framed on each looprail step
// of the run with its own steps as places, half of them, and none.
func genScenes(run *model.Run) []*gen.Scene {
	snap := progress.New(run, nil, time.Now(), progress.Options{})
	out := []*gen.Scene{gen.DefaultScene(snap), {Places: []gen.Place{{Label: "x", Refs: []string{"nowhere"}}}}}
	if run.Design == nil {
		return out
	}
	kids := map[string][]string{}
	for _, st := range run.Design.Steps {
		parent := ""
		if i := strings.LastIndex(st.Step, "/"); i >= 0 {
			parent = st.Step[:i]
		}
		kids[parent] = append(kids[parent], st.Step)
	}
	for _, st := range append([]events.DesignStep{{Step: ""}}, run.Design.Steps...) {
		if st.Step != "" && st.Kind != "looprail" {
			continue
		}
		s := &gen.Scene{Frame: st.Step}
		if st.ForEach != "" {
			s.Pieces = &gen.Group{Of: st.Step}
		}
		for i, k := range kids[st.Step] {
			if i%2 == 0 {
				s.Places = append(s.Places, gen.Place{Label: "Stage " + strconv.Itoa(i), Refs: []string{k}})
			}
		}
		if len(s.Places) > 0 {
			out = append(out, s)
		}
	}
	return out
}

// For any scene, every asking, failed or running step of the run is on a
// piece, in Attention, or counted in the footer with a link: on each
// recorded run, at several moments, with generated scenes.
func TestEveryLiveStepIsOnThePage(t *testing.T) {
	for _, name := range []string{"ci_fix", "file_issue", "gen_ci_fix", "gen_file_issue", "release", "single_ticket", "wave_tickets"} {
		for _, line := range []int{60, 200, 1000, 1 << 30} {
			r := replayRun(t, name, atLine(line))
			if r.run.Operator == nil {
				break
			}
			for i, s := range genScenes(r.run) {
				b, _ := json.Marshal(gen.Report{V: gen.Version, Title: "x", Scene: s, Posted: r.now})
				run := *r.run
				op := *run.Operator
				op.Report = &events.Operator{Event: "operator", Kind: "report", Report: b}
				run.Operator = &op
				v := Build(Input{Run: &run, Now: r.now, Waits: r.waits, View: ViewGen, Gen: true})
				gv := v.Gen
				cs := cards(gv.Scene)
				// A card is of the step, or of an item of a for_each step
				// that runs no looprail, as each@1[0].
				onCard := func(loop string) bool {
					return slices.ContainsFunc(cs, func(c Card) bool {
						return c.key == loop || strings.HasPrefix(c.key, loop+"[") || strings.HasPrefix(c.key, loop+"@")
					})
				}
				hrefs := func(chips []TrailChip) map[string]bool {
					out := map[string]bool{}
					for _, c := range chips {
						if c.Href == "" {
							t.Errorf("%s at %d, scene %d: %s in the footer has no link", name, line, i, c.Name)
						}
						out[c.Href] = true
					}
					return out
				}
				inFoot := hrefs(gv.Foot.Off)
				inAttention := map[string]bool{}
				for _, a := range gv.Attention {
					inAttention[a.Href] = true
				}
				page, err := Page(v)
				if err != nil {
					t.Fatalf("%s at %d, scene %d: %v", name, line, i, err)
				}
				if gv.Foot.More > 0 && !strings.Contains(string(page), `href="simple">+`) {
					t.Errorf("%s at %d, scene %d: the footer counts %d more with no link", name, line, i, gv.Foot.More)
				}
				snap := progress.New(&run, r.waits.Waits, r.now, progress.Options{})
				notOnCard, counted := 0, 0
				for _, l := range snap.Tree.Leaves {
					if !gen.Live(l.Node.St) {
						continue
					}
					if onCard(l.Node.Loop) {
						continue
					}
					notOnCard++
					href := ""
					if ln := links(l.Node.Loop); ln != nil {
						href = ln.Simple
					}
					switch {
					case inFoot[href]:
					case l.Node.St != progress.Running && inAttention[href]:
					case counted < gv.Foot.More:
						counted++
					default:
						t.Errorf("%s at %d, scene %d: the live step %s (%s) is on no piece, in no attention row and not in the footer", name, line, i, l.Node.Key, l.Node.St)
					}
				}
				if shown := len(gv.Foot.Off) + gv.Foot.More; shown != notOnCard {
					t.Errorf("%s at %d, scene %d: %d live steps on no card, the footer counts %d", name, line, i, notOnCard, shown)
				}
			}
			if r.lines < line {
				break
			}
		}
	}
}

// sceneText is the scene of v as the golden file has it: the trail, the
// places with their states, and each row with its cards by place.
func sceneText(v View) string {
	var b strings.Builder
	gv := v.Gen
	fmt.Fprintf(&b, "by: %s\n", gv.Hero.By)
	fmt.Fprintf(&b, "trail: %s\n", strings.Join(chipNames(gv.Trail), " › "))
	for _, p := range gv.Scene.Places {
		fmt.Fprintf(&b, "place %q %s", p.Label, p.State)
		if p.Show != "" {
			fmt.Fprintf(&b, " show %q", p.Show)
		}
		b.WriteString("\n")
	}
	for _, a := range gv.Scene.Arcs {
		fmt.Fprintf(&b, "loop %s %s\n", a.Style, a.Label)
	}
	for _, l := range gv.Scene.Lanes {
		fmt.Fprintf(&b, "row %q %s", l.Name, l.Class)
		if l.Meter != nil {
			fmt.Fprintf(&b, " %d/%d", l.Meter.Used, l.Meter.Max)
		}
		b.WriteString("\n")
		for _, c := range l.Cells {
			for _, k := range c.Cards {
				fmt.Fprintf(&b, "  at %q: %s %s", c.Place, k.Name, k.Class)
				if k.Way != "" {
					fmt.Fprintf(&b, " (%s)", k.Way)
				}
				b.WriteString("\n")
			}
		}
		if l.More != "" {
			fmt.Fprintf(&b, "  %s\n", l.More)
		}
	}
	for _, f := range gv.Scene.Folded {
		fmt.Fprintf(&b, "folded %s: %s\n", f.Words, strings.Join(chipNames(f.Lanes), ", "))
	}
	fmt.Fprintf(&b, "foot: %d of %d on the picture, %d off\n", gv.Foot.On, gv.Foot.Of, len(gv.Foot.Off)+gv.Foot.More)
	return b.String()
}

// The scenes of three shapes, by rule and as an operator wrote them, and
// of the recorded runs by rule, are the golden file's: a flat run, a run
// with a loop and no for_each, and a for_each inside a for_each inside a
// nested looprail. Two shapes with a scene each differ in frame, pieces
// and places, and neither has the rows of its Steps panel.
func TestTheScenesOfThreeShapes(t *testing.T) {
	var b strings.Builder
	flat, fw, fnow := flatRun(t)
	fmt.Fprintf(&b, "## a flat run, by rule\n%s\n", sceneText(Build(Input{Run: flat, Now: fnow, Waits: fw, View: ViewGen, Gen: true})))
	postReport(t, flat, fnow, `{"v": 2, "title": "Sorting the batch", "scene": {"places": [{"label": "Sorting", "icon": "agent", "refs": ["sort"], "show": {"last": true}}]}}`, func(evs ...any) {
		for _, ev := range evs {
			flat.Apply(ev)
		}
	})
	flatView := Build(Input{Run: flat, Now: fnow, Waits: fw, View: ViewGen, Gen: true})
	fmt.Fprintf(&b, "## a flat run, the operator's\n%s\n", sceneText(flatView))
	g := newGenRun(t)
	g.started()
	g.sentBack()
	fmt.Fprintf(&b, "## a run with a loop, by rule\n%s\n", sceneText(g.view()))
	nested, nw, nnow := nestedRun(t)
	fmt.Fprintf(&b, "## a for_each in a for_each in a nested looprail, by rule\n%s\n", sceneText(Build(Input{Run: nested, Now: nnow, Waits: nw, View: ViewGen, Gen: true})))
	postReport(t, nested, nnow, `{"v": 2, "title": "Two languages, part by part", "scene": {"frame": "edition/langs", "lanes": {"of": "edition/langs"}, "pieces": {"of": "edition/langs/parts", "noun": "part"},
		"places": [{"label": "Drafting and review", "icon": "agent-gate", "refs": ["edition/langs/parts/write", "edition/langs/parts/check"]}, {"label": "Typesetting", "refs": ["edition/langs/parts/set"]}]}}`, func(evs ...any) {
		for _, ev := range evs {
			nested.Apply(ev)
		}
	})
	nestedView := Build(Input{Run: nested, Now: nnow, Waits: nw, View: ViewGen, Gen: true})
	fmt.Fprintf(&b, "## a for_each in a for_each in a nested looprail, the operator's\n%s\n", sceneText(nestedView))
	for _, name := range []string{"gen_ci_fix", "gen_file_issue", "wave_tickets"} {
		r := replayRun(t, name, atLine(1000))
		fmt.Fprintf(&b, "## %s at line 1000, by rule\n%s\n", name, sceneText(r.view(Input{View: ViewGen, Gen: true})))
	}
	got := b.String()
	golden := filepath.Join("testdata", "gen_scenes.txt")
	if *update {
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("the scenes differ from %s; run with -update and check the diff:\n%s", golden, got)
	}
	a, c := flatView.Gen.Scene, nestedView.Gen.Scene
	if len(a.Places) == len(c.Places) || a.One == c.One {
		t.Errorf("two shapes draw alike scenes")
	}
	for _, v := range []View{flatView, nestedView} {
		if steps := len(v.Gen.Foot.Off) + v.Gen.Foot.On; steps == v.Gen.Foot.Of && len(v.Gen.Scene.Places) == v.Gen.Foot.Of {
			t.Errorf("a scene has the rows of its Steps panel")
		}
	}
}

func TestGenIsOfferedOnlyWithAnOperator(t *testing.T) {
	g := newGenRun(t)
	g.started()
	if s := g.view().Selector(); s.Gen != GenURL || s.Here != ViewGen {
		t.Errorf("on the Gen view the selector is %+v", s)
	}
	if s := Build(Input{Run: g.run, Now: g.at, Waits: g.w, Gen: true}).Selector(); s.Gen != GenURL || s.Here != "simple" {
		t.Errorf("on the Simple page the selector is %+v", s)
	}
	run, w := runOf(genDesign(), &events.Run{Event: "run", State: events.RunRunning})
	v := Build(Input{Run: run, Now: g.at, Waits: w, View: ViewGen, Gen: true})
	if v.Gen != nil || v.Selector().Gen != "" || v.Selector().Here != "simple" {
		t.Errorf("with no operator: gen %v, selector %+v", v.Gen, v.Selector())
	}
	page, err := Page(v)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(page), `data-to="gen"`) || strings.Contains(string(page), `data-part="gen"`) {
		t.Errorf("a run with no operator offers Gen")
	}
	// With the flag features.gen off, a run with an operator, even one that
	// recorded a report, offers no Gen, and the Gen view is the Simple page.
	g.report(`{"v":2,"title":"Working"}`)
	off := Build(Input{Run: g.run, Now: g.at, Waits: g.w, View: ViewGen})
	if off.Gen != nil || off.OffersGen || off.Selector().Gen != "" || off.Selector().Here != "simple" || off.Layers == nil {
		t.Errorf("with the flag off: gen %v, selector %+v", off.Gen, off.Selector())
	}
}

// The Gen view of each shape, and of each recorded run that has an
// operator, draws in the light and the dark theme, at a phone's 380 px and
// at a desktop's 1280 px: the page is never wider than the window, its
// scene fits one screen on a desktop and two on a phone.
func TestTheGenViewAtAPhonesWidthInEachTheme(t *testing.T) {
	browsertest.Chromium(t)
	g := newGenRun(t)
	g.started()
	g.sentBack()
	g.apply(&events.Question{Event: "question", ID: "q1", Step: "prepare", Ask: "Which way?", Choices: []string{"left", "right"}})
	g.report(`{"v": 2, "title": "Parts wait on one answer", "why": "The answer sets the way for every part.", "scene": {"places": [{"label": "Getting set", "refs": ["prepare"]}, {"label": "The parts", "refs": ["work"]}, {"label": "Is it well", "refs": ["gate"]}]},
		"marks": [{"ref": "request:q1", "tag": "do", "why": "answer first"}, {"ref": "gate", "tag": "risk", "why": "may send it back again"}]}`)
	views := []View{g.view()}
	nested, nw, nnow := nestedRun(t)
	views = append(views, Build(Input{Run: nested, Now: nnow, Waits: nw, View: ViewGen, Gen: true}))
	many, mw, mnow := manyItems(t, 300)
	views = append(views, Build(Input{Run: many, Now: mnow, Waits: mw, View: ViewGen, Gen: true}))
	for _, name := range []string{"gen_ci_fix", "gen_file_issue"} {
		views = append(views, replayRun(t, name, atLine(1000)).view(Input{View: ViewGen, Gen: true}))
	}
	probe := `<script>window.EventSource = class { close() {} };
document.addEventListener('DOMContentLoaded', function () { setTimeout(function () {
  var fail = function (why) { if (!document.body.dataset.failure) document.body.dataset.failure = why; };
  var w = document.documentElement.clientWidth, h = window.innerHeight;
  ['.gn-hero', '.gn-scene', '.gn-foot'].forEach(function (s) { if (!document.querySelector(s)) fail('no ' + s); });
  if (document.documentElement.scrollWidth > w) { var wide = Array.from(document.querySelectorAll('body *')).filter(function (e) { return e.getBoundingClientRect().right > w + 1; }).slice(0, 4).map(function (e) { return e.tagName + '.' + e.className + ' ' + Math.round(e.getBoundingClientRect().right); }); fail('the page is ' + document.documentElement.scrollWidth + 'px wide in ' + w + ': ' + wide.join(', ')); }
  var gen = document.querySelector('.gen'), foot = document.querySelector('.gn-foot');
  if (gen && foot) { var tall = foot.getBoundingClientRect().bottom - gen.getBoundingClientRect().top, screens = w < 600 ? 2 : 1; if (tall > screens * h) fail('the view is ' + Math.round(tall) + 'px tall, over ' + screens + ' screens of ' + h); }
  if (!document.body.dataset.failure) document.body.dataset.test = 'passed';
}, 0); });</script>`
	for i, v := range views {
		b, err := Page(v)
		if err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(t.TempDir(), "gen-"+strconv.Itoa(i)+".html")
		if err := os.WriteFile(file, []byte(strings.Replace(string(b), "<head>", "<head>"+probe, 1)), 0o600); err != nil {
			t.Fatal(err)
		}
		for _, size := range []string{"1280,800", "380,800"} {
			for _, opts := range [][]browsertest.Option{nil, {browsertest.Dark}} {
				browsertest.Browse(t, 4*time.Second, size, "file://"+file, opts...)
			}
		}
	}
}
