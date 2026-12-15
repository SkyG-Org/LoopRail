package simple

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/gen"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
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

// report posts body, as report.post validates and saves it.
func (g *genRun) report(body string) gen.Result {
	g.t.Helper()
	res, err := gen.Check([]byte(body), g.run, gen.Options{})
	if err != nil {
		g.t.Fatal(err)
	}
	res.Report.Posted = g.at
	b, err := json.Marshal(res.Report)
	if err != nil {
		g.t.Fatal(err)
	}
	g.apply(&events.Operator{Event: "operator", Kind: "report", Text: res.Report.Title, Report: b})
	return res
}

func (g *genRun) view() View { return g.viewIn("") }

// viewIn is the Gen view on the lens the address names.
func (g *genRun) viewIn(lens string) View {
	return Build(Input{Run: g.run, Now: g.at, Waits: g.w, View: ViewGen, Gen: true, Lens: lens})
}

func (g *genRun) page() string {
	g.t.Helper()
	b, err := Page(g.view())
	if err != nil {
		g.t.Fatal(err)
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

// With no report, the view draws every visual by rule: the hero with the
// run's own title, the rail map down to the live step, a card for it, and
// what asks a person only once something does.
func TestTheGenViewDrawsTheRunWithNoReport(t *testing.T) {
	g := newGenRun(t)
	g.started()
	v := g.view()
	gv := v.Gen
	if gv.Hero.Title != "demo" || gv.Hero.Reported || gv.Lens != gen.LensFlow || gv.Flow == nil || len(gv.Flow.Rails) != 2 {
		t.Fatalf("with no report: %+v", gv)
	}
	if len(gv.Cards) != 1 || gv.Cards[0].Name != "do" || gv.Cards[0].Way == "" || len(gv.Attention) != 0 {
		t.Errorf("cards %+v, attention %+v", gv.Cards, gv.Attention)
	}
	page := g.page()
	for _, no := range []string{"gn-att", "Operator's latest update", "Report by the operator", "Since this report", "Not covered by this report", `class="ssub mut">in `} {
		if strings.Contains(page, no) {
			t.Errorf("the page has %q", no)
		}
	}
	if n := strings.Count(page, `class="eta1`); n != 1 {
		t.Errorf("the page draws the estimate %d times", n)
	}
	g.apply(&events.Question{Event: "question", ID: "q1", Step: "work[0]/do", Ask: "Which way?", Choices: []string{"left", "right"}})
	gv = g.view().Gen
	if len(gv.Attention) != 1 || gv.Attention[0].Ask == nil || gv.Lens != gen.LensAttention {
		t.Errorf("once it asks: attention %+v, lens %s", gv.Attention, gv.Lens)
	}
	if page := g.page(); !strings.Contains(page, "Which way?") || !strings.Contains(page, "lv-answer") {
		t.Errorf("the attention row has no request and no Answer button")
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

// A flat run of three steps is one small rail and one card, with no empty
// block and no heading over nothing.
func TestAFlatRunDrawsOneSmallRail(t *testing.T) {
	run, w, now := flatRun(t)
	v := Build(Input{Run: run, Now: now, Waits: w, View: ViewGen, Gen: true})
	fl := v.Gen.Flow
	if fl == nil || !fl.Small || len(fl.Rails) != 1 || fl.Rails[0].Head != "" || len(fl.Rails[0].Ranks) != 3 || len(v.Gen.Cards) != 1 {
		t.Fatalf("the flow %+v, cards %d", fl, len(v.Gen.Cards))
	}
	b, err := Page(v)
	if err != nil {
		t.Fatal(err)
	}
	page := markup(b)
	for _, no := range []string{"gn-att", "gn-loose", "gn-sincechips", "gn-railh", "gn-tie", "gn-report"} {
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

// Steps that do not need each other share a rank, stacked.
func TestStepsThatDoNotNeedEachOtherShareARank(t *testing.T) {
	at := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	run, w := runOf(&events.Design{Event: "design", Looprail: "fan", Steps: []events.DesignStep{
		{Step: "a", Kind: "shell"}, {Step: "b", Kind: "agent", Needs: []string{"a"}}, {Step: "c", Kind: "agent", Needs: []string{"a"}}, {Step: "d", Kind: "shell", Needs: []string{"b", "c"}},
	}}, &events.Run{Event: "run", State: events.RunRunning, Operator: true},
		&events.Step{Event: "step", Step: "a", Status: "passed", Loops: 1, Started: &at, Finished: &at},
		&events.Step{Event: "step", Step: "b", Status: "running", Loops: 1, Started: &at},
		&events.Step{Event: "step", Step: "c", Status: "running", Loops: 1, Started: &at})
	v := Build(Input{Run: run, Now: at.Add(time.Minute), Waits: w, View: ViewGen, Gen: true})
	ranks := v.Gen.Flow.Rails[0].Ranks
	if len(ranks) != 3 || len(ranks[1].Stops) != 2 || ranks[1].Stops[0].Name != "b" || ranks[1].Stops[1].Name != "c" {
		t.Errorf("ranks %+v", ranks)
	}
	if len(v.Gen.Cards) != 2 {
		t.Errorf("%d cards for two running steps", len(v.Gen.Cards))
	}
}

// A gate that sent the run back draws an arc over the rail, with its round
// and its max_loops, and an attention row while its loop is live, with no
// request open.
func TestAGateThatSentTheRunBackDrawsAnArc(t *testing.T) {
	g := newGenRun(t)
	g.started()
	g.sentBack()
	gv := g.view().Gen
	arcs := gv.Flow.Rails[0].Arcs
	if len(arcs) != 1 || !strings.Contains(arcs[0].Label, "sent back once") || !strings.Contains(arcs[0].Label, "round 1 of at most 3") {
		t.Errorf("arcs %+v", arcs)
	}
	if len(gv.Attention) != 1 || gv.Attention[0].Class != "st-sent" || gv.Attention[0].Name != "gate" {
		t.Errorf("attention %+v", gv.Attention)
	}
	if a := g.viewIn(gen.LensAttention).Gen.Attn; a == nil || len(a.Rows) != 1 {
		t.Errorf("the attention lens %+v", a)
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
		switch i {
		case 5:
			st = "failed"
		case 7:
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

// A for_each step is a band of a cell per item up to 400, and past that one
// bar in proportion, with every failed and asking item still a cell.
func TestAForEachDrawsWithinTheFoldRules(t *testing.T) {
	for _, n := range []int{300, 500} {
		run, w, now := manyItems(t, n)
		v := Build(Input{Run: run, Now: now, Waits: w, View: ViewGen, Gen: true, Lens: gen.LensFlow})
		bands := v.Gen.Flow.Rails[0].Bands
		if len(bands) != 1 {
			t.Fatalf("%d items: bands %+v", n, bands)
		}
		bd := bands[0]
		switch {
		case n <= mostCells && (len(bd.Cells) != n || bd.Bar != nil):
			t.Errorf("%d items: %d cells, bar %v", n, len(bd.Cells), bd.Bar)
		case n > mostCells && (len(bd.Cells) != 2 || len(bd.Bar) == 0):
			t.Errorf("%d items: cells %+v, bar %v", n, bd.Cells, bd.Bar)
		}
		items := Build(Input{Run: run, Now: now, Waits: w, View: ViewGen, Gen: true, Lens: gen.LensItems}).Gen.Items
		if items == nil || len(items.Top) != 2 || len(items.Columns) != 3 {
			t.Errorf("%d items: the item flow %+v", n, items)
		}
	}
}

// The report draws each key where it belongs: the headline and why in the
// hero, the operator's lens tagged, a name beside its step, a do sticker
// as the request's row's note, stickers on the stops, and a mark on a part
// no visual draws listed with its live state.
func TestTheReportDrawsEachKeyWhereItBelongs(t *testing.T) {
	g := newGenRun(t)
	g.started()
	d := g.later(time.Minute)
	g.step("work", "running", 1, ptr(1), "", &d, nil)
	g.step("work[1]/do", "running", 1, nil, "work@1[1]/do", &d, nil)
	g.apply(&events.Question{Event: "question", ID: "q1", Step: "work[0]/do", Ask: "Which way?", Choices: []string{"left", "right"}})
	res := g.report(`{"v": 1, "title": "Parts wait on one answer", "why": "The answer sets the way for every part.", "lens": "flow", "focus": "work",
		"names": [{"ref": "work", "label": "each part"}],
		"marks": [{"ref": "request:q1", "tag": "do", "why": "answer first"}, {"ref": "prepare", "tag": "watch", "why": "slow to start"},
		          {"ref": "gate@1", "tag": "risk", "why": "may send it back"}, {"ref": "work[1]/verify", "tag": "slow", "why": "the big part"}]}`)
	if len(res.Drops) > 0 {
		t.Fatalf("drops %q", res.Drops)
	}
	gv := g.view().Gen
	if gv.Hero.Title != "Parts wait on one answer" || gv.Hero.Why == "" || !strings.HasPrefix(gv.Hero.By, "operator · ") || gv.Lens != gen.LensFlow {
		t.Errorf("the hero %+v, lens %s", gv.Hero, gv.Lens)
	}
	if !slices.ContainsFunc(gv.Tabs, func(tb LensTab) bool { return tb.Name == gen.LensFlow && tb.Picked && tb.Current }) {
		t.Errorf("the tabs %+v", gv.Tabs)
	}
	if len(gv.Attention) != 1 || gv.Attention[0].Note == nil || gv.Attention[0].Note.Why != "answer first" {
		t.Errorf("attention %+v", gv.Attention)
	}
	if len(gv.Loose) != 1 || gv.Loose[0].Where != "work[1]/verify" || gv.Loose[0].Words != "not started" {
		t.Errorf("loose %+v", gv.Loose)
	}
	page := g.page()
	for _, want := range []string{"work · each part", "slow to start", "may send it back", "tag-do"} {
		if !strings.Contains(page, want) {
			t.Errorf("the page has no %q", want)
		}
	}
	// A mark whose part moved since the report reads as of the report.
	f := g.later(time.Minute)
	g.step("prepare", "running", 2, nil, "", &f, nil)
	if page := g.page(); !strings.Contains(page, "as of the report") {
		t.Errorf("a mark on a part that changed is not marked so")
	}
}

// The lens the address names wins over the report's, with no script.
func TestTheAddressLensWins(t *testing.T) {
	g := newGenRun(t)
	g.started()
	g.report(`{"v": 1, "title": "Parts go one by one", "lens": "flow"}`)
	gv := g.viewIn(gen.LensItems).Gen
	if gv.Lens != gen.LensItems || gv.Items == nil || gv.Flow != nil {
		t.Fatalf("lens %s, items %+v", gv.Lens, gv.Items)
	}
	if !slices.ContainsFunc(gv.Tabs, func(tb LensTab) bool { return tb.Name == gen.LensFlow && tb.Picked && !tb.Current }) {
		t.Errorf("the operator's pick lost its tag: %+v", gv.Tabs)
	}
	for _, lens := range gen.Lenses {
		if v := g.viewIn(lens); v.Gen.Lens != lens {
			t.Errorf("lens %s drew %s", lens, v.Gen.Lens)
		}
		b, err := Page(g.viewIn(lens))
		if err != nil {
			t.Fatalf("lens %s: %v", lens, err)
		}
		if !strings.Contains(string(b), `href="simple?view=gen&amp;lens=`+lens+`"`) {
			t.Errorf("lens %s: no tab links to it", lens)
		}
	}
}

// A second report with another lens, focus and stickers replaces the first
// whole.
func TestASecondReportReplacesTheFirst(t *testing.T) {
	g := newGenRun(t)
	g.started()
	g.report(`{"v": 1, "title": "First", "lens": "flow", "focus": "prepare", "names": [{"ref": "prepare", "label": "getting set"}], "marks": [{"ref": "prepare", "tag": "watch", "why": "first sticker"}]}`)
	g.later(4 * time.Minute)
	g.report(`{"v": 1, "title": "Second", "lens": "time", "marks": [{"ref": "work", "tag": "slow", "why": "second sticker"}]}`)
	page := g.page()
	for _, no := range []string{"first sticker", "getting set", ">First<"} {
		if strings.Contains(page, no) {
			t.Errorf("the second report's page has %q", no)
		}
	}
	if !strings.Contains(page, "second sticker") || g.view().Gen.Lens != gen.LensTime {
		t.Errorf("the second report is not drawn")
	}
}

// No text of a report reaches the page as markup.
func TestNoReportTextReachesThePageUnescaped(t *testing.T) {
	const bad = `<script>alert(1)</script>`
	g := newGenRun(t)
	g.started()
	g.report(`{"v": 1, "title": "` + bad + `", "why": "` + bad + `", "names": [{"ref": "prepare", "label": "<b>x</b>"}], "marks": [{"ref": "prepare", "tag": "do", "why": "` + bad + `"}],
		"body": [{"el": "facts", "rows": [{"label": "<script>alert(9)</script>", "ref": "input:parts"}], "show": "tiles"}]}`)
	page := g.page()
	if strings.Contains(page, "<script>alert") || strings.Contains(page, "<b>x</b>") {
		t.Errorf("the page holds a report's markup")
	}
	if !strings.Contains(page, "&lt;script&gt;alert(1)") {
		t.Errorf("the title's tag is not shown as text")
	}
}

// A report recorded before this view's fourth version still draws: its
// body under the visuals.
func TestAnOlderReportStillDraws(t *testing.T) {
	g := newGenRun(t)
	g.started()
	old := `{"v":1,"title":"Working through the parts","body":[{"el":"text","md":"Each part is done and then verified, one at a time, with a check after each so that nothing is left half done."},{"el":"section","label":"Getting ready","ref":"prepare","note":"Reads what the run needs."},{"el":"callout","kind":"risk","md":"It may take long."}],"posted":"2026-12-06T10:00:41Z"}`
	g.apply(&events.Operator{Event: "operator", Kind: "report", Text: "Working through the parts", Report: []byte(old)})
	gv := g.view().Gen
	if len(gv.Body) != 3 || gv.Hero.Title != "Working through the parts" {
		t.Fatalf("body %+v", gv.Body)
	}
	page := g.page()
	for _, want := range []string{"Each part is done and then verified", "Reads what the run needs.", "It may take long."} {
		if !strings.Contains(page, want) {
			t.Errorf("the page has no %q", want)
		}
	}
}

// On each recorded run with an operator, at several moments, the Gen page
// shows the estimate once, no line of the operator's latest update and no
// breadcrumb line, and draws on every lens.
func TestTheGenViewOfRecordedRuns(t *testing.T) {
	for _, name := range []string{"ci_fix", "file_issue", "gen_ci_fix", "gen_file_issue", "release", "single_ticket", "wave_tickets"} {
		for _, line := range []int{60, 200, 1000, 1 << 30} {
			r := replayRun(t, name, atLine(line))
			if r.run.Operator == nil {
				break
			}
			for _, lens := range append([]string{""}, gen.Lenses...) {
				v := r.view(Input{View: ViewGen, Gen: true, Lens: lens})
				if v.Gen == nil {
					t.Fatalf("%s at %d: no Gen view", name, line)
				}
				b, err := Page(v)
				if err != nil {
					t.Fatalf("%s at %d, lens %q: %v", name, line, lens, err)
				}
				page := markup(b)
				if n := strings.Count(page, `class="eta1`); n != 1 {
					t.Errorf("%s at %d, lens %q: the estimate is drawn %d times", name, line, lens, n)
				}
				for _, no := range []string{"Operator's latest update", `class="ssub mut">in `, "gn-live"} {
					if strings.Contains(page, no) {
						t.Errorf("%s at %d, lens %q: the page has %q", name, line, lens, no)
					}
				}
			}
			if r.lines < line {
				break
			}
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
	g.report(`{"v":1,"title":"Working","body":[]}`)
	off := Build(Input{Run: g.run, Now: g.at, Waits: g.w, View: ViewGen})
	if off.Gen != nil || off.OffersGen || off.Selector().Gen != "" || off.Selector().Here != "simple" || off.Layers == nil {
		t.Errorf("with the flag off: gen %v, selector %+v", off.Gen, off.Selector())
	}
}

// The Gen view draws on each lens in the light and the dark theme, at a
// phone's 380 px and at a desktop's width: the page is never wider than
// the window, and the hero, the tabs and a card show.
func TestTheGenViewAtAPhonesWidthInEachTheme(t *testing.T) {
	browsertest.Chromium(t)
	g := newGenRun(t)
	g.started()
	g.sentBack()
	g.apply(&events.Question{Event: "question", ID: "q1", Step: "prepare", Ask: "Which way?", Choices: []string{"left", "right"}})
	g.report(`{"v": 1, "title": "Parts wait on one answer", "why": "The answer sets the way for every part.", "names": [{"ref": "work", "label": "each part"}],
		"marks": [{"ref": "request:q1", "tag": "do", "why": "answer first"}, {"ref": "gate", "tag": "risk", "why": "may send it back again"}]}`)
	probe := `<script>window.EventSource = class { close() {} };
document.addEventListener('DOMContentLoaded', function () { setTimeout(function () {
  var fail = function (why) { if (!document.body.dataset.failure) document.body.dataset.failure = why; };
  var w = document.documentElement.clientWidth;
  ['.gn-hero', '.gn-tabs', '.gn-lens'].forEach(function (s) { if (!document.querySelector(s)) fail('no ' + s); });
  if (document.documentElement.scrollWidth > w) { var wide = Array.from(document.querySelectorAll('body *')).filter(function (e) { return e.getBoundingClientRect().right > w + 1; }).slice(0, 4).map(function (e) { return e.tagName + '.' + e.className + ' ' + Math.round(e.getBoundingClientRect().right); }); fail('the page is ' + document.documentElement.scrollWidth + 'px wide in ' + w + ': ' + wide.join(', ')); }
  var hero = document.querySelector('.gn-hero');
  if (hero && hero.getBoundingClientRect().right > w + 1) fail('the hero runs past the window');
  if (!document.body.dataset.failure) document.body.dataset.test = 'passed';
}, 0); });</script>`
	for _, lens := range gen.Lenses {
		b, err := Page(g.viewIn(lens))
		if err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(t.TempDir(), "gen-"+lens+".html")
		if err := os.WriteFile(file, []byte(strings.Replace(string(b), "<head>", "<head>"+probe, 1)), 0o600); err != nil {
			t.Fatal(err)
		}
		for _, size := range []string{"1440,900", "380,800"} {
			for _, opts := range [][]browsertest.Option{nil, {browsertest.Dark}} {
				browsertest.Browse(t, 4*time.Second, size, "file://"+file, opts...)
			}
		}
	}
}
