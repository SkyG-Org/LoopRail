package simple

import (
	"encoding/json"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/gen"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/progress"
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
		{Step: "gate", Kind: "shell-gate", Description: "Passes when all is well.", Needs: []string{"work"}, OnFail: "prepare"},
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
	res, err := gen.Check([]byte(body), g.run)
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

func (g *genRun) view() View {
	return Build(Input{Run: g.run, Now: g.at, Waits: g.w, View: ViewGen, Gen: true})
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

const genReport = `{"v": 1, "title": "Working through the parts", "body": [
 {"el": "text", "md": "Each part is done and then verified."},
 {"el": "section", "label": "Getting ready", "ref": "prepare", "note": "Reads what the run needs."},
 {"el": "items", "ref": "work", "label": "part {n}: {label}", "phases": [{"label": "Doing", "refs": ["do"]}, {"label": "Checking", "refs": ["verify"]}]},
 {"el": "rounds", "ref": "gate", "label": "pass {n}"},
 {"el": "facts", "rows": [{"label": "Home", "ref": "input:home"}, {"label": "Parts", "ref": "input:parts"}]}
]}`

// clockOf finds the time a part drew for the line that holds label.
var countOf = regexp.MustCompile(`\d+ of \d+`)

// The report's sentences stay as written while every status, count, clock
// and row is the run's own as it is drawn: an item and a round that came
// after the report show, and its counts move.
func TestTheGenViewDrawsTheReportLive(t *testing.T) {
	g := newGenRun(t)
	g.started()
	res := g.report(genReport)
	// It draws a component of each kind, so it is warned of only as the
	// inventory it is, and kept whole.
	inventory := func(w string) bool {
		return strings.Contains(w, "components, over") || strings.Contains(w, "steps of the run")
	}
	if len(res.Drops) > 0 || len(res.Warnings) != 2 || !inventory(res.Warnings[0]) || !inventory(res.Warnings[1]) {
		t.Fatalf("the report: drops %q, warnings %q", res.Drops, res.Warnings)
	}
	first := g.page()
	for _, want := range []string{"Working through the parts", "Each part is done and then verified.", "Reads what the run needs.", "part 1:", "Report by the operator · written just now", `href="https://example.org/x"`} {
		if !strings.Contains(first, want) {
			t.Errorf("the first drawing has no %q", want)
		}
	}
	if strings.Contains(first, "part 2:") || strings.Contains(first, "pass 2") {
		t.Errorf("the first drawing shows an item or a round that has not come")
	}
	firstGen := g.view().Gen

	// The first part ends, a second one comes, and the gate sends the run
	// back for a second pass.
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
	g.step("gate", "running", 2, nil, "", &again, nil)
	second := g.page()
	for _, want := range []string{"Working through the parts", "Each part is done and then verified.", "Reads what the run needs.", "part 1:", "part 2:", "pass 1", "pass 2", "written 3 min ago"} {
		if !strings.Contains(second, want) {
			t.Errorf("the second drawing has no %q", want)
		}
	}
	secondGen := g.view().Gen
	if firstGen.Title != secondGen.Title || firstGen.Blocks[0].MD != secondGen.Blocks[0].MD || firstGen.Blocks[1].Note != secondGen.Blocks[1].Note {
		t.Errorf("the report's words changed")
	}
	items1, items2 := firstGen.Blocks[2], secondGen.Blocks[2]
	if items1.Count == items2.Count || len(items1.Rows) != 1 || len(items2.Rows) != 2 {
		t.Errorf("the items did not move: %q with %d rows, then %q with %d rows", items1.Count, len(items1.Rows), items2.Count, len(items2.Rows))
	}
	if rows := secondGen.Blocks[3].Rows; len(rows) != 2 || rows[0].State != progress.Sent || rows[1].Name != "pass 2" {
		t.Errorf("the rounds: %+v", rows)
	}
	sec1, sec2 := firstGen.Blocks[1], secondGen.Blocks[1]
	if sec1.State != progress.Passed || sec2.State != progress.Running || sec1.Time == sec2.Time {
		t.Errorf("the section's state and time did not move: %s %q, then %s %q", sec1.State, sec1.Time, sec2.State, sec2.Time)
	}
	if !countOf.MatchString(items2.Count) {
		t.Errorf("the items' count is %q", items2.Count)
	}
}

// Each reference of a report leads to its part of the run on the Simple
// page, which pins it, and on the Expert page, whose node is the loop path
// with each looprail step's loop left out.
func TestAReportLinksToEachPartItNames(t *testing.T) {
	g := newGenRun(t)
	g.started()
	g.report(`{"v": 1, "title": "t", "body": [
 {"el": "section", "label": "a", "ref": "prepare"},
 {"el": "section", "label": "b", "ref": "work[0]"},
 {"el": "section", "label": "c", "ref": "work[0]/do"},
 {"el": "callout", "kind": "info", "md": "x", "ref": "gate"}]}`)
	v := g.view()
	want := map[string]string{"a": "prepare", "b": "work@1[0]", "c": "work@1[0]/do"}
	snap := progress.New(g.run, g.w.Waits, g.at, progress.Options{})
	for _, bl := range v.Gen.Blocks {
		if bl.Links == nil {
			t.Errorf("%s %q has no links", bl.El, bl.Label)
			continue
		}
		pin := strings.TrimPrefix(bl.Links.Simple, "simple?pin=")
		node := strings.TrimPrefix(bl.Links.Expert, "expert?node=")
		loop, err := url.QueryUnescape(pin)
		if err != nil || pin != node {
			t.Errorf("%q: the links %+v differ", bl.Label, bl.Links)
		}
		if w, ok := want[bl.Label]; ok && loop != w {
			t.Errorf("%q links to %s, want %s", bl.Label, loop, w)
		}
		if progress.Locate(snap.Root, loop) == nil {
			t.Errorf("%q: the Simple page pins nothing at %s", bl.Label, loop)
		}
		pinned := Build(Input{Run: g.run, Now: g.at, Waits: g.w, Pin: loop})
		if pinned.Steps == nil {
			t.Errorf("%q: the Simple page opens no Steps panel at %s", bl.Label, loop)
		}
	}
}

// No text of a report reaches the page as markup: a tag shows as text, and
// a link only as its words.
func TestNoReportTextReachesThePageUnescaped(t *testing.T) {
	const bad = `<script>alert(1)</script> [go](javascript:alert(2)) <a href=\"javascript:alert(3)\">x</a>`
	g := newGenRun(t)
	g.started()
	g.report(`{"v": 1, "title": "` + bad + `", "body": [
 {"el": "text", "md": "` + bad + `"},
 {"el": "section", "label": "<script>alert(4)</script>", "note": "<script>alert(5)</script>", "ref": "prepare", "body": [{"el": "text", "md": "` + bad + `"}]},
 {"el": "steps", "of": "", "phases": [{"label": "<script>alert(6)</script>", "refs": ["prepare"]}]},
 {"el": "items", "ref": "work", "label": "<script>alert(7)</script> {label}"},
 {"el": "rounds", "ref": "gate", "label": "<script>alert(8)</script> {n}"},
 {"el": "callout", "kind": "risk", "md": "` + bad + `"},
 {"el": "facts", "rows": [{"label": "<script>alert(9)</script>", "ref": "input:parts"}]}]}`)
	page := g.page()
	for _, no := range []string{"<script>alert", `href="javascript:`, "<a href=\"javascript"} {
		if strings.Contains(page, no) {
			t.Errorf("the page holds %s", no)
		}
	}
	if !strings.Contains(page, "&lt;script&gt;alert(1)") {
		t.Errorf("the title's tag is not shown as text")
	}
}

// A report with parts that break the rules still draws: they are dropped,
// or drawn as plain text marked not in this run, and the rest draws.
func TestABrokenReportStillDraws(t *testing.T) {
	g := newGenRun(t)
	g.started()
	res := g.report(`{"v": 1, "title": "Still here", "body": [
 {"el": "chart", "md": "x"},
 {"el": "text", "md": "Kept words.", "colour": "red"},
 {"el": "section", "label": "Odd icon", "icon": "rocket", "ref": "prepare"},
 {"el": "text", "md": "` + strings.Repeat("y", gen.MaxText+1) + `"},
 {"el": "section", "label": "Gone", "ref": "nowhere"}]}`)
	if len(res.Drops) != 4 {
		t.Errorf("drops %q", res.Drops)
	}
	page := g.page()
	for _, want := range []string{"Still here", "Kept words.", "Odd icon", "Gone", gen.NotInRun} {
		if !strings.Contains(page, want) {
			t.Errorf("the page has no %q", want)
		}
	}
	if strings.Contains(page, "yyyyyyyyyy") || strings.Contains(page, "chart") {
		t.Errorf("a dropped part shows")
	}
}

// Before the first report, and with a report of an empty body, the page
// draws the whole run by rule; a step that asks or failed is always shown,
// with the open request, whatever the report covers.
func TestTheRunDrawsByRuleWhereNoReportCovers(t *testing.T) {
	g := newGenRun(t)
	g.started()
	g.apply(&events.Question{Event: "question", ID: "q1", Step: "work[0]/do", Ask: "Which way?", Choices: []string{"left", "right"}})
	v := g.view()
	if v.Gen.Report || v.Gen.RestHead != headOutline || len(v.Gen.Rest) == 0 || v.Gen.SinceHead != headLatest {
		t.Fatalf("before a report: %+v", v.Gen)
	}
	page := g.page()
	for _, want := range []string{"Which way?", headOutline, "prepare", "asks you", "Needs you", `<details class="gn-rest" data-keep="gn-outline" open>`} {
		if !strings.Contains(page, want) {
			t.Errorf("before a report, the page has no %q", want)
		}
	}
	g.report(`{"v": 1, "title": "Nothing more to say", "body": []}`)
	v = g.view()
	if !v.Gen.Report || v.Gen.RestHead != headRest || len(v.Gen.Blocks) != 0 {
		t.Fatalf("with an empty report: %+v", v.Gen)
	}
	page = g.page()
	// The page opens on the report: the parts drawn by rule are shut.
	for _, want := range []string{"Nothing more to say", headRest, "Which way?", "asks you", `<details class="gn-rest" data-keep="gn-rest">`} {
		if !strings.Contains(page, want) {
			t.Errorf("with an empty report, the page has no %q", want)
		}
	}

	// A report that covers only prepare leaves work, which asks, to the rule.
	g.report(`{"v": 1, "title": "Only the start", "body": [{"el": "section", "label": "Start", "ref": "prepare"}]}`)
	var rest []string
	for _, bl := range g.view().Gen.Rest {
		for _, r := range bl.Rows {
			rest = append(rest, r.Name+" "+r.State)
		}
	}
	if got := strings.Join(rest, ", "); !strings.Contains(got, "work asking") || strings.Contains(got, "prepare") {
		t.Errorf("not covered: %s", got)
	}
}

// What a report can never hide shows with a report of 40 components that
// tries to cover the whole page: the open request, the run's state, the
// status headline, and the place of the run's controls.
func TestARunsRequestsAndStateShowWhateverTheReportSays(t *testing.T) {
	g := newGenRun(t)
	g.started()
	g.apply(&events.Question{Event: "question", ID: "q1", Step: "work[0]/do", Ask: "Which way?", Choices: []string{"left", "right"}},
		&events.Operator{Event: "operator", Kind: "status", Headline: "Going well.", Confidence: "low"})
	var body []string
	for range gen.MaxComponents + 5 {
		body = append(body, `{"el": "callout", "kind": "blocked", "md": "Look only here."}`)
	}
	res := g.report(`{"v": 1, "title": "All of it", "body": [` + strings.Join(body, ",") + `]}`)
	if len(res.Report.Body) != gen.MaxComponents {
		t.Errorf("%d components kept", len(res.Report.Body))
	}
	page := g.page()
	for _, want := range []string{"Which way?", "Going well.", `data-part="state"`, `id="runbar"`, `<section id="requests"`, `class="btn primary lv-answer"`} {
		if !strings.Contains(page, want) {
			t.Errorf("the page has no %s", want)
		}
	}
}

// Since this report lists what finished after it, newest first: a step's
// note once it came, a line by rule until then, and an item's end.
func TestSinceThisReportListsWhatFinished(t *testing.T) {
	g := newGenRun(t)
	g.started()
	g.report(`{"v": 1, "title": "t", "body": [{"el": "section", "label": "Start", "ref": "prepare"}]}`)
	if since := g.view().Gen.Since; len(since) != 0 {
		t.Errorf("since the report, at once: %+v", since)
	}
	w := g.run.Step("work").Started
	d := g.later(time.Minute)
	g.step("work[0]/do", "passed", 1, nil, "work@1[0]/do", w, &d)
	since := g.view().Gen.Since
	if len(since) != 1 || since[0].By != byRule || !strings.Contains(since[0].Text, "passed in 1 min") {
		t.Fatalf("a step that ended with no note: %+v", since)
	}
	g.apply(&events.Operator{Event: "operator", Kind: "note", Step: "work[0]/do", Text: "It did what was asked, at the second try."})
	since = g.view().Gen.Since
	if len(since) != 1 || since[0].By != byOperator || since[0].Text != "It did what was asked, at the second try." {
		t.Fatalf("a step whose note came: %+v", since)
	}
	e := g.later(time.Minute)
	g.step("work[0]/verify", "passed", 1, nil, "work@1[0]/verify", &d, &e)
	g.step("work", "passed", 1, ptr(0), "", w, &e)
	g.step("work", "running", 1, ptr(1), "", &e, nil)
	since = g.view().Gen.Since
	var names []string
	for _, s := range since {
		names = append(names, s.Name)
	}
	if len(since) != 3 || !strings.HasPrefix(since[0].Name, "work · ") && !strings.HasPrefix(since[1].Name, "work · ") {
		t.Errorf("since the report: %q", names)
	}

	// A section about one step shows its latest note, and the newer one
	// once the step runs again.
	g.report(`{"v": 1, "title": "t", "body": [{"el": "section", "label": "Doing", "ref": "work[0]/do"}]}`)
	if n := g.view().Gen.Blocks[0].OpNote; n == nil || n.Text != "It did what was asked, at the second try." || n.By != byOperator {
		t.Errorf("the section's note: %+v", n)
	}
	g.apply(&events.Operator{Event: "operator", Kind: "note", Step: "work[0]/do", Text: "work[0]/do passed on its first loop in 2s, with no retry and no error.", Plain: true})
	if n := g.view().Gen.Blocks[0].OpNote; n == nil || !strings.Contains(n.Text, "first loop") || n.By != byRule {
		t.Errorf("the section's newer note: %+v", n)
	}
	// Who wrote a note is the event's to say, not its wording's.
	g.apply(&events.Operator{Event: "operator", Kind: "note", Step: "work[0]/do", Text: "It passed on its first loop in 2s, with no retry and no error."})
	if n := g.view().Gen.Blocks[0].OpNote; n == nil || n.By != byOperator {
		t.Errorf("the operator's note in the rule's words: %+v", n)
	}
}

// The selector offers Gen for a run with an operator, first and marked
// current on the Gen view, and the Gen view draws the Simple page with no
// operator.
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

// genStop is a moment of a recorded run the Gen view is drawn at, and
// what it shows then.
type genStop struct {
	line int
	want []string
	// since is how many lines since the report it shows, at least.
	since int
}

// The Gen view of recorded runs of two shapes, each with notes and a
// report added to a copy of its events: a flat one, and one whose looprail
// steps run per item and nest, with a gate that can send the run back. At
// each moment the report's words stay, its values are the run's, and each
// part it names links to its place.
func TestTheGenViewOfRecordedRuns(t *testing.T) {
	for name, stops := range map[string][]genStop{
		"gen_file_issue": {
			{line: 36, want: []string{"Filing one issue", "It looks for open duplicates", headRest, headSince}},
			{line: 83, want: []string{"Filing one issue", "status", "file passed on its first loop"}, since: 4},
		},
		"gen_ci_fix": {
			{line: 90, want: []string{"Mending what made the checks fail", "Reading the checks", "Fixing", "The list is not known yet.", headRest, `href="simple?pin=status"`, `href="expert?node=status"`}},
			{line: 125, want: []string{"Mending what made the checks fail", "Reading the checks", "and 22 more items: 6 passed"}},
			{line: 200, want: []string{"Mending what made the checks fail", "round 1", "Verdict", "red", `href="simple?pin=checks%401%5B0%5D%2Fchecks"`, "and 22 more items: 22 passed"}, since: 8},
		},
	} {
		var said, was []string
		for i, s := range stops {
			r := replayRun(t, name, atLine(s.line))
			if r.run.Operator == nil || r.run.Operator.Report == nil {
				t.Fatalf("%s at %d: no report", name, s.line)
			}
			var posted map[string]any
			json.Unmarshal(r.run.Operator.Report.Report, &posted)
			delete(posted, "posted")
			delete(posted, "notes")
			raw, _ := json.Marshal(posted)
			res, err := gen.Check(raw, r.run)
			if err != nil || len(res.Drops) > 0 {
				t.Errorf("%s: the report drops %q, %v", name, res.Drops, err)
			}
			v := r.view(Input{View: ViewGen, Gen: true})
			if v.Gen == nil || !v.Gen.Report {
				t.Fatalf("%s at %d: no Gen view", name, s.line)
			}
			b, err := Page(v)
			if err != nil {
				t.Fatal(err)
			}
			page := markup(b)
			for _, w := range s.want {
				if !strings.Contains(page, w) {
					t.Errorf("%s at %d: the page has no %q", name, s.line, w)
				}
			}
			var words []string
			for _, bl := range v.Gen.Blocks {
				words = append(words, string(bl.MD), bl.Label, bl.Note)
			}
			if len(v.Gen.Since) < s.since {
				t.Errorf("%s at %d: %d lines since, want %d", name, s.line, len(v.Gen.Since), s.since)
			}
			// The words stand while the numbers move: each moment draws some
			// state, count, clock or row anew from the run, in the report's
			// own components when they name parts of it, else in what the
			// page draws by rule under a report of words alone.
			now := liveOf(v.Gen.Blocks)
			if !slices.ContainsFunc(now, func(l string) bool { return strings.Trim(l, "|") != "" }) {
				now = liveOf(v.Gen.Rest)
				for _, row := range v.Gen.Since {
					now = append(now, "since|"+row.Name+"|"+row.State)
				}
			}
			if i > 0 && slices.Equal(now, was) {
				t.Errorf("%s at %d: the live values did not change since line %d: %q", name, s.line, stops[i-1].line, now)
			}
			if i > 0 && strings.Join(words, "|") != strings.Join(said, "|") {
				t.Errorf("%s: the report's words changed between moments", name)
			}
			said = words
			was = now
		}
	}
}

// liveOf is what the page drew from the run into blocks, one line each:
// every state, count, clock, live step and row, none of the report's words.
func liveOf(blocks []Block) []string {
	var out []string
	for _, bl := range blocks {
		line := strings.Join([]string{bl.State, bl.Words, bl.Count, bl.Time, bl.More}, "|")
		if bl.Live != nil {
			line += "|live " + bl.Live.Name + " " + bl.Live.State
		}
		out = append(out, line)
		for _, p := range bl.Phases {
			out = append(out, strings.Join([]string{"phase", p.State, p.Words, p.Count, p.Time, p.Live}, "|"))
		}
		for _, r := range bl.Rows {
			out = append(out, strings.Join([]string{"row", r.Name, r.State, r.Words, r.Time, r.Sub}, "|"))
		}
		out = append(out, liveOf(bl.Body)...)
	}
	return out
}
