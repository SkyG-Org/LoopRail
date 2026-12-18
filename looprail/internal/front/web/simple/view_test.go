package simple

import (
	"encoding/json"
	"fmt"
	"html"
	"html/template"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/icons"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/progress"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/render"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/text"
)

// The page reads real runs as their events tell them, at points a person
// following them would have seen.
func TestTheNowStripOfRealRuns(t *testing.T) {
	for _, c := range []struct {
		name, run string
		at        stop
		// sentence is the strip's sentence, counts its counts, class and
		// icon its state.
		sentence, counts, class, icon string
		// layers is how many cards the stack holds.
		layers int
	}{
		{"three steps at once, none of which repeats", "file_issue", atLine(20), "submitter", "2 of 9 steps done", "", icons.Running, 1},
		{"a run of no for_each, passed", "file_issue", nil, "Finished: passed", "", "passed", icons.Passed, 1},
		{"one-item wrappers drawn as plain stops", "ci_fix", atStep("checks[0]/tests", "running"), "tests", "step 5 of 8", "", icons.Running, 2},
		{"one-item wrappers, passed", "ci_fix", nil, "Finished: passed", "", "passed", icons.Passed, 1},
		{"a failure that asks, and nothing else runs", "release", atQuestion("q1"), "check failed and asks what to do", "step 1 of 5", "blocked", icons.Waiting, 1},
		{"cancelled at the failure's question", "release", nil, "Cancelled", "", "cancelled", icons.Cancelled, 1},
		{"a step that holds the run, in a round a gate sent back", "single_ticket", atLine(400), "code", "round 2 · sent back once · in code for 26 min", "", icons.Running, 2},
		{"nested looprails, two steps at once", "single_ticket", atLine(1500), "tests", "implement round 4 · in code for 51 min", "", icons.Running, 2},
		{"an agent asks while other items run", "wave_tickets", atQuestion("q1"), "code is asking you", "item 3 of 3 · 900 · in single-ticket for 4 min", "partly", icons.Running, 3},
		{"the second round of a for_each", "wave_tickets", atLine(2000), "code", "item 3 of 3 · 897 · single-ticket round 2 · step 2 of 5", "", icons.Running, 3},
		{"the operator's queue, about no step", "wave_tickets", atQuestion("q2"), "The run is asking you", "", "blocked", icons.Waiting, 1},
		{"a long run with a long person wait, passed", "wave_tickets", nil, "Finished: passed", "", "passed", icons.Passed, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			v := replayRun(t, c.run, c.at).view(Input{})
			got := strings.TrimSpace(v.Now.Name + " " + v.Now.Verb)
			if got != c.sentence || v.Now.Counts != c.counts || v.Now.Class != c.class || v.Icon != c.icon || len(v.Layers) != c.layers {
				t.Errorf("now %q · %q, class %q, icon %s, %d cards; want %q · %q, class %q, icon %s, %d cards",
					got, v.Now.Counts, v.Now.Class, v.Icon, len(v.Layers), c.sentence, c.counts, c.class, c.icon, c.layers)
			}
		})
	}
}

// A paused run shows its pause while the page follows it, and none once
// the page stopped following it: its process may have died paused.
func TestARunThatIsOverShowsNoPause(t *testing.T) {
	run := model.New()
	run.Apply(&events.Run{Event: "run", State: events.RunRunning, Pause: "paused"})
	run.Apply(&events.Design{Event: "design", Looprail: "demo", Steps: []events.DesignStep{{Step: "build", Kind: "shell"}}})
	if v := Build(Input{Run: run, Now: time.Now()}); v.Now.Pause != "paused" {
		t.Errorf("a paused run shows the pause %q", v.Now.Pause)
	}
	if v := Build(Input{Run: run, Now: time.Now(), Over: true, Left: "the run's process died"}); v.Now.Pause != "" {
		t.Errorf("a run that is over shows the pause %q", v.Now.Pause)
	}
}

// looprailWords are the words of the repo's own looprails.
var looprailWords = regexp.MustCompile(`\b(waves?|tickets?|plans?|reviews?|code|land(ed)?)\b`)

// codeElement is the HTML element code in a CSS selector, which rendered
// Markdown holds: a tag, not a word the page shows.
var codeElement = regexp.MustCompile(`(^|[\s,>(])code([\s,.:>)\[{])`)

// Nothing on the page names a looprail's own words: it says round, item
// and step, and the names it shows are the design's. front/gen, which the
// Gen view draws a report with, holds none either.
func TestThePageHoldsNoLooprailsWords(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	files = append(files, "assets/page.html.tmpl", "assets/page.css")
	shared, err := filepath.Glob(filepath.Join("..", "..", "gen", "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	files = append(files, shared...)
	for _, dir := range []string{"common", "simple"} {
		ts, err := filepath.Glob(filepath.Join("..", "..", "ts", dir, "*.ts"))
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, ts...)
	}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") || name == "ts_gen.go" {
			continue
		}
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		page := strings.ToLower(string(b))
		// The header's CODE total, as the Expert page names it, counts the
		// lines any looprail's agents change: no looprail's own word.
		page = strings.ReplaceAll(page, `<span class="stat s-code" data-stat="code"><span class="slabel">code</span>`, "")
		// The key of a progress report's agent card that holds the parts an
		// agent named of its own work is the report format's, no looprail's
		// own word: front/gen names it once, as a constant and its json tag.
		if name == filepath.Join("..", "..", "gen", "agent.go") {
			page = strings.Replace(page, `json:"plan,omitempty"`, "", 1)
			page = strings.Replace(page, `const plankey = "plan"`, "", 1)
		}
		if strings.HasSuffix(name, ".css") {
			page = codeElement.ReplaceAllString(page, "$1$2")
		}
		if w := looprailWords.FindString(page); w != "" {
			t.Errorf("%s says %q", name, w)
		}
	}
}

// With no history of the run's own, the time line says it cannot tell,
// and says what it knows: never a number.
func TestTheTimeLineSaysWhenItCannotTell(t *testing.T) {
	for _, c := range []struct {
		run  string
		at   stop
		head string
	}{
		{"file_issue", atLine(20), "Can't tell yet · 5 more steps"},
		{"ci_fix", atStep("checks[0]/tests", "running"), "Can't tell yet · 3 more steps, 1 list not known yet"},
		{"wave_tickets", atQuestion("q1"), "Can't tell yet · 3 more steps"},
	} {
		tl := replayRun(t, c.run, c.at).view(Input{}).Time
		if tl.Head != c.head || tl.Kind != "Unknown" || tl.Source == "" {
			t.Errorf("%s: %q [%s] %q, want %q", c.run, tl.Head, tl.Kind, tl.Source, c.head)
		}
	}
}

// On a straight-line run the page cannot tell, the operator's own estimate
// is the time line's head, with its confidence and basis; an update whose
// estimate is looprail's, or none, or whose latest end passed, leaves the
// page's own, and one whose latest end passed says unknown on the presence
// line and the sheet, as with none. A run that ended shows no estimate.
func TestTheTimeLineShowsTheOperatorsOwnEstimate(t *testing.T) {
	r := replayRun(t, "ci_fix", atStep("checks[0]/tests", "running"))
	eta := func(source string) *events.ETA {
		return &events.ETA{From: r.now.Add(20 * time.Minute), To: r.now.Add(35 * time.Minute), Basis: "lint took 6 min; 4 steps left", Source: source}
	}
	r.run.Apply(status("Tests running", eta(events.ETAComputed), "high"))
	if tl := r.view(Input{}).Time; !strings.HasPrefix(tl.Head, "Can't tell yet") || tl.Kind != "Unknown" {
		t.Errorf("a computed estimate: %q [%s]", tl.Head, tl.Kind)
	}
	r.run.Apply(status("Tests running", eta(events.ETAOperator), "medium"))
	tl := r.view(Input{}).Time
	if tl.Head != "About 20 to 35 min more" || tl.Kind != "Operator" || tl.Confidence != "medium confidence" ||
		tl.Source != "Operator's estimate, from lint took 6 min; 4 steps left." || tl.NotCounted == "" {
		t.Errorf("the operator's own estimate: %q [%s] %q %q", tl.Head, tl.Kind, tl.Confidence, tl.Source)
	}
	if op := r.view(Input{}).Operator; op == nil || op.Left != "about 20 to 35 min more" || !op.Ring.Known {
		t.Errorf("the presence line: %+v", op)
	}
	long := eta(events.ETAOperator)
	long.Basis, long.Check = strings.Repeat("lint took 6 min, ", 20), "Looprail's range is "+strings.Repeat("about 2 h more, ", 20)
	r.run.Apply(status("Tests running", long, "medium"))
	if tl := r.view(Input{}).Time; len([]rune(tl.Source)) > 120 || !strings.HasSuffix(tl.Source, "….") ||
		!strings.HasPrefix(tl.Compare, "Looprail's check: Looprail's range is") || len([]rune(tl.Compare)) > 120 {
		t.Errorf("an operator's long basis and check, each one short sentence: %q %q", tl.Source, tl.Compare)
	}
	passed := &events.ETA{From: r.now.Add(-10 * time.Minute), To: r.now.Add(-time.Minute), Basis: "lint took 6 min", Source: events.ETAOperator}
	r.run.Apply(status("Tests running", passed, "medium"))
	v := r.view(Input{})
	if tl := v.Time; !strings.HasPrefix(tl.Head, "Can't tell yet") || tl.Kind != "Unknown" {
		t.Errorf("an estimate whose latest end passed: %q [%s]", tl.Head, tl.Kind)
	}
	if op := v.Operator; op == nil || op.Left != "unknown" || op.Ring.Known {
		t.Errorf("the presence line of an estimate whose latest end passed: %+v", op)
	}
	r.run.Apply(status("Tests running", nil, "low"))
	if tl := r.view(Input{}).Time; tl.Kind != "Unknown" {
		t.Errorf("no estimate: %q [%s]", tl.Head, tl.Kind)
	}
	// A run that ended has no estimate, though its latest end lies ahead.
	r.run.Apply(status("Tests running", eta(events.ETAOperator), "medium"))
	exit := 1
	r.run.Exit = &exit
	v = r.view(Input{})
	if tl := v.Time; tl.Kind == "Operator" || strings.Contains(tl.Head, "more") {
		t.Errorf("the time line of a run that ended: %q [%s]", tl.Head, tl.Kind)
	}
	if op := v.Operator; op == nil || strings.Contains(op.Left, "more") || op.Ring.Known {
		t.Errorf("the presence line of a run that ended: %+v", op)
	}
}

// A step run again after a send-back is estimated from its earlier passes
// as a range, with where it comes from and what it leaves out; one pass
// is no range.
func TestARepeatIsARange(t *testing.T) {
	one := replayRun(t, "single_ticket", atLine(400)).view(Input{}).Time
	if one.Kind != "Unknown" || !strings.HasPrefix(one.Source, "Repeat of code: its one earlier pass took 19 min") {
		t.Errorf("one earlier pass: %q [%s] %q", one.Head, one.Kind, one.Source)
	}
	tl := replayRun(t, "single_ticket", atLine(1500)).view(Input{}).Time
	if tl.Kind != "Range" || !strings.HasPrefix(tl.Head, "tests: about ") || !strings.Contains(tl.Head, " to ") ||
		!strings.HasPrefix(tl.Source, "Repeat of tests: 4 earlier passes took ") || !strings.Contains(tl.NotCounted, "waiting on you") {
		t.Errorf("four earlier passes: %q [%s] %q %q", tl.Head, tl.Kind, tl.Source, tl.NotCounted)
	}
}

// The time line shows the range progress gives a reader of the same run,
// at the points the page's tests read the real runs; an empty head is no
// range.
func TestTheTimeLineShowsTheRangeOfProgress(t *testing.T) {
	for _, c := range []struct {
		run  string
		at   stop
		head string
	}{
		{"file_issue", atLine(20), ""},
		{"ci_fix", atStep("checks[0]/tests", "running"), ""},
		{"release", atQuestion("q1"), ""},
		{"single_ticket", atLine(400), ""},
		{"single_ticket", atLine(1500), "tests: about 1 min 20 s to 7 min 10 s more"},
		{"single_ticket", atLine(1810), "review: at least about 1 min 30 s more"},
		{"wave_tickets", atQuestion("q1"), ""},
		{"wave_tickets", atLine(2000), ""},
		{"wave_tickets", atQuestion("q2"), ""},
	} {
		r := replayRun(t, c.run, c.at)
		tl := r.view(Input{}).Time
		e := progress.New(r.run, r.waits.Waits, r.now, progress.Options{}).Estimate()
		want := ""
		switch e.Kind {
		case progress.Range:
			want = fmt.Sprintf("%s: about %s to %s more", e.Step, roughly(e.Lo), roughly(e.Hi))
		case progress.Floor:
			want = fmt.Sprintf("%s: at least about %s more", e.Step, roughly(e.Lo))
		}
		if want != c.head || c.head != "" && (tl.Head != c.head || tl.Kind != string(e.Kind)) || c.head == "" && tl.Kind != "Unknown" {
			t.Errorf("%s: the page shows %q [%s], progress gives %q [%s], want %q", c.run, tl.Head, tl.Kind, want, e.Kind, c.head)
		}
	}
}

// The time a run waits for a person is shown apart, as the page saw it,
// and the run's duration still holds it.
func TestPersonTimeIsShownApart(t *testing.T) {
	v := replayRun(t, "wave_tickets", nil).view(Input{})
	if v.Time.Waited == nil || v.Time.Waited.Base < 60 || v.Time.WaitedNote != "measured since the run started" {
		t.Fatalf("waited %+v %q", v.Time.Waited, v.Time.WaitedNote)
	}
	if !strings.Contains(v.Now.Sub, "waiting for you") || !strings.HasPrefix(v.Summary.Lines[0], "Took 55 min, of which") {
		t.Errorf("the end: %q %q", v.Now.Sub, v.Summary.Lines)
	}
}

// A wait step waiting on its condition shows as waiting for its
// description: it asks nothing, and its time is held apart from the time
// the run waited for a person.
func TestAWaitStepShowsWhatItWaitsFor(t *testing.T) {
	start := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	run := model.New()
	run.Apply(&events.Design{Event: "design", Looprail: "w", Steps: []events.DesignStep{{Step: "ready", Kind: "wait"}}})
	run.Apply(&events.Run{Event: "run", State: events.RunRunning})
	run.Apply(&events.Step{Event: "step", Step: "ready", Status: model.Running, Loops: 1, Started: &start})
	run.Apply(&events.Question{Event: "question", ID: "q1", Step: "ready", WaitingOn: events.WaitingOnWait, Description: "the build is out", Until: "file", Since: &start})
	waits := NewWaits(start)
	waits.Observe(run, start)
	v := Build(Input{Run: run, Now: start.Add(3 * time.Minute), Waits: waits})
	if v.Now.Verb != "is waiting for: the build is out" || v.Needs != 0 || v.Asking != "" || v.Time.Stopped {
		t.Errorf("now %+v, needs %d, asking %q, stopped %v", v.Now, v.Needs, v.Asking, v.Time.Stopped)
	}
	if v.Time.Waited != nil || v.Time.Held == nil || v.Time.Held.Text != "3:00" {
		t.Errorf("waited %+v, held %+v", v.Time.Waited, v.Time.Held)
	}
}

// A gate's send-backs are counted as the gate's own, and its cap shows
// only when its design step carries max_loops.
func TestSendBacksShowTheirCapOnlyWhenKnown(t *testing.T) {
	r := replayRun(t, "wave_tickets", atLine(2000))
	if arcs := r.view(Input{}).Bar.Arcs; len(arcs) != 1 || arcs[0].Label != "sent back once" {
		t.Errorf("no cap: %+v", arcs)
	}
	d := *r.run.Design
	d.Steps = slices.Clone(d.Steps)
	for i := range d.Steps {
		if d.Steps[i].Step == "more" {
			d.Steps[i].MaxLoops = 60
		}
	}
	r.run.Design = &d
	if arcs := r.view(Input{}).Bar.Arcs; len(arcs) != 1 || arcs[0].Label != "sent back once (max 60)" {
		t.Errorf("a known cap: %+v", arcs)
	}
}

// Red is for a failure that asks a person: a failed step that asks
// nothing is not.
func TestRedIsAFailureThatAsks(t *testing.T) {
	asking := replayRun(t, "release", atQuestion("q1")).view(Input{})
	if asking.Bar.Segs[0].Class != "bad" || asking.Layers[0].Rail.Stops[0].Class != "st-failed is-active sel" {
		t.Errorf("the failure that asks: %q %q", asking.Bar.Segs[0].Class, asking.Layers[0].Rail.Stops[0].Class)
	}
	ended := replayRun(t, "release", nil).view(Input{})
	if ended.Bar.Segs[0].Class != "stopped" || ended.Layers[0].Rail.Stops[0].Class != "st-stopped" {
		t.Errorf("the failure once nobody is asked: %q %q", ended.Bar.Segs[0].Class, ended.Layers[0].Rail.Stops[0].Class)
	}
}

// The page served first, with no script, already holds the Now strip,
// the bar, the stack and the open question.
func TestThePageIsRenderedWhole(t *testing.T) {
	for _, c := range []struct {
		run   string
		at    stop
		wants []string
	}{
		{"wave_tickets", atQuestion("q1"), []string{`<b>code</b> <span>is asking you</span>`, `class="segs"`, `aria-label="Items: single-ticket"`, `<a class="needs" href="#requests">needs you · 1</a>`, `<section id="requests"`}},
		{"single_ticket", atLine(400), []string{`<b>code</b>`, `aria-label="Now in: code › implement"`, `sent back once`}},
		{"release", atQuestion("q1"), []string{`<b>check</b> <span>failed and asks what to do</span>`, `<a class="needs" href="#requests">needs you · 1</a>`}},
		{"file_issue", nil, []string{`<b>Finished: passed</b>`, `data-end="passed"`, `How it ended`}},
	} {
		b, err := Page(replayRun(t, c.run, c.at).view(Input{}))
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range c.wants {
			if !strings.Contains(string(b), want) {
				t.Errorf("%s: the page holds no %s", c.run, want)
			}
		}
	}
}

// A pinned item narrows the focus to the steps in it; the focus otherwise
// follows a question first, then a failure that asks, then the step
// running longest.
func TestTheFocusRule(t *testing.T) {
	r := replayRun(t, "wave_tickets", atQuestion("q1"))
	if v := r.view(Input{}); v.Now.Name != "code" || v.Now.Verb != "is asking you" {
		t.Errorf("the focus is %q %q, not the question", v.Now.Name, v.Now.Verb)
	}
	v := r.view(Input{Pin: "single-ticket@1[0]"})
	if v.Now.Verb != "" || !strings.HasPrefix(v.Now.Where, "single-ticket · item 1 of 3 · 901") || v.Auto == "" {
		t.Errorf("pinned: %q %q in %q, auto %q", v.Now.Name, v.Now.Verb, v.Now.Where, v.Auto)
	}
	if tiles := v.Layers[1].Tiles.Tiles; !tiles[0].Selected || tiles[2].Selected {
		t.Errorf("the pinned tile is not the one selected: %+v", tiles)
	}
	if v.Needs != 1 || v.Asking == "" {
		t.Errorf("a pinned item hides the question: %d %q", v.Needs, v.Asking)
	}
}

// A page that began following the run after it started says so, and an
// estimate drawn from passes it did not see says they may hold time the run
// waited for a person.
func TestALatePageSaysWhatItMayNotKnow(t *testing.T) {
	r := replayRun(t, "single_ticket", atLine(1500))
	seen := r.view(Input{}).Time
	if seen.Late != "" || strings.Contains(seen.NotCounted, "before this page") {
		t.Errorf("a page that saw the run start: %q %q", seen.Late, seen.NotCounted)
	}
	r.waits = NewWaits(r.now)
	r.waits.Observe(r.run, r.now)
	late := r.view(Input{}).Time
	if late.Kind != "Range" || !strings.Contains(late.NotCounted, "passes run before this page joined may include time waiting on you") ||
		late.Late != "Page joined mid-run; earlier history may be incomplete." {
		t.Errorf("a late page: %q [%s] %q %q %q", late.Head, late.Kind, late.Source, late.NotCounted, late.Late)
	}
}

// Between steps the strip names no step: the one that started last has
// passed, and the stack marks none as the current one.
func TestBetweenStepsNamesNoStep(t *testing.T) {
	idle := func(r *replay, line events.Line) bool {
		s, ok := line.Value.(*events.Step)
		if !ok || s.Status != "passed" || r.run.State == events.RunDone {
			return false
		}
		return !slices.ContainsFunc(progress.NewTree(r.run).Leaves, func(l progress.Leaf) bool { return progress.Live(l.Node.St) })
	}
	v := replayRun(t, "ci_fix", idle).view(Input{})
	if v.Now.Name != "Between steps" || v.Now.Counts != "" || v.Icon != icons.Running {
		t.Errorf("now %q · %q, icon %s", v.Now.Name, v.Now.Counts, v.Icon)
	}
	for _, l := range v.Layers {
		if l.Rail == nil {
			continue
		}
		for _, s := range l.Rail.Stops {
			if strings.Contains(s.Class, "is-active") || l.Level > 1 && strings.Contains(s.Class, "sel") {
				t.Errorf("card %d marks %s current: %q", l.Level, s.Label, s.Class)
			}
		}
	}
}

// While nothing changes, the parts the page is sent are the same from one
// render to the next: the running clocks count on in the page's script,
// so the page does not swap a question a person reads every few seconds.
// The words of how long a step runs change only with the minute, which
// the two renders here fall within.
func TestUnchangedStateRendersTheSameParts(t *testing.T) {
	r := replayRun(t, "wave_tickets", atQuestion("q1"))
	r.now = r.now.Add(20 * time.Second)
	first, err := UpdateOf(r.view(Input{}))
	if err != nil {
		t.Fatal(err)
	}
	r.now = r.now.Add(7*time.Second + 300*time.Millisecond)
	later := r.view(Input{})
	again, err := UpdateOf(later)
	if err != nil {
		t.Fatal(err)
	}
	for name, html := range first.Parts {
		if again.Parts[name] != html {
			t.Errorf("part %s changed with time alone:\n%s", name, firstDiff(html, again.Parts[name]))
		}
	}
	if !strings.Contains(first.Parts["runclock"], "data-since=") {
		t.Error("the running clocks are not counted on by the page's script")
	}
	page, err := Page(later)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(page), ">"+later.Time.Elapsed.Text+"</time>") || later.Time.Elapsed.Text == "" {
		t.Errorf("the whole page does not show the run time %q", later.Time.Elapsed.Text)
	}
}

// firstDiff is where a and b first differ, with a little of each around it.
func firstDiff(a, b string) string {
	i := 0
	for i < len(a) && i < len(b) && a[i] == b[i] {
		i++
	}
	from := max(i-60, 0)
	return a[from:min(i+60, len(a))] + "\n---\n" + b[from:min(i+60, len(b))]
}

// named gives r's run the folder dir, its checkpoint, the title title and
// the looprail file toml, as a run event and the design would: the replays
// were trimmed of them.
func (r *replay) named(dir, checkpoint, title, toml string) *replay {
	r.run.Apply(&events.Run{Event: "run", State: events.RunRunning, Controls: true, Dir: dir, Checkpoint: checkpoint, Title: title})
	d := *r.run.Design
	d.Path = toml
	r.run.Design = &d
	return r
}

// The header shows what the Expert page's does: the run's title, or the
// looprail's name while it has none, a chip for each path the run has, none
// for a path it has not yet, and the looprail's name with the short run id
// under them.
func TestTheHeaderNamesTheRun(t *testing.T) {
	const root = "/home/a/proj"
	dir := root + "/.looprail/runs/20261206-0123456789ab"
	for _, c := range []struct {
		name, run             string
		at                    stop
		dir, checkpoint, toml string
		title                 string
		// input is the title the server set once the run ended; nil for
		// none, "" for one a person cleared.
		input *string
		// id is the short run id, title the header's title and tab what the
		// tab's title ends with; chips are the chips' names and rels.
		id, wantTitle, tab string
		chips              []string
	}{
		{name: "a replay with no folder", run: "single_ticket", at: atLine(400), tab: "single_ticket"},
		{name: "a replay with no folder, ended", run: "file_issue", tab: "file_issue"},
		{name: "a folder before its checkpoint", run: "wave_tickets", at: atLine(2000), dir: dir, toml: root + "/.looprail/wave.toml",
			id: "0123456", tab: "wave_tickets", chips: []string{"toml .looprail/wave.toml", "run .looprail/runs/20261206-0123456789ab"}},
		{name: "retitled, with its checkpoint", run: "single_ticket", at: atLine(400), dir: dir, checkpoint: "checkpoint.json", toml: "/srv/lr/single.toml", title: "Home",
			id: "0123456", wantTitle: "Home", tab: "Home", chips: []string{"toml …/lr/single.toml", "run .looprail/runs/20261206-0123456789ab", "checkpoint .looprail/runs/20261206-0123456789ab/checkpoint.json"}},
		{name: "retitled once it ended", run: "file_issue", dir: "/r/plain", title: "Old", input: new("New"), id: "plain", wantTitle: "New", tab: "New", chips: []string{"run /r/plain"}},
		{name: "cleared once it ended", run: "file_issue", dir: "/r/plain", title: "Old", input: new(""), id: "plain", tab: "file_issue", chips: []string{"run /r/plain"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := replayRun(t, c.run, c.at)
			if c.dir != "" {
				r.named(c.dir, c.checkpoint, c.title, c.toml)
			}
			v := r.view(Input{Root: root, Title: c.input})
			var chips []string
			for _, ch := range v.Head.Chips {
				chips = append(chips, ch.Chip+" "+ch.Rel)
			}
			if v.Head.Short != c.id || v.Head.Title != c.wantTitle || !strings.HasSuffix(v.Title, c.tab) || !slices.Equal(chips, c.chips) {
				t.Errorf("id %q, title %q, tab %q, chips %q; want %q, %q, … %q, %q", v.Head.Short, v.Head.Title, v.Title, chips, c.id, c.wantTitle, c.tab, c.chips)
			}
			b, err := Page(v)
			if err != nil {
				t.Fatal(err)
			}
			page := string(b)
			for part, want := range map[string]bool{`class="runid"`: c.id != "", `class="runchips"`: len(c.chips) > 0, `data-chip="checkpoint"`: c.checkpoint != ""} {
				if strings.Contains(page, part) != want {
					t.Errorf("the page holds %s: %v, want %v", part, !want, want)
				}
			}
			shown := `<span class="runtitle untitled">` + r.run.Design.Looprail + "</span>"
			if c.wantTitle != "" {
				shown = `<span class="runtitle">` + c.wantTitle + "</span>"
			}
			if !strings.Contains(page, shown) || !strings.Contains(page, `<span class="lrname">`+r.run.Design.Looprail+"</span>") {
				t.Errorf("the header does not show %s under the name %s", shown, r.run.Design.Looprail)
			}
		})
	}
}

// The header escapes the names and paths it shows, in its text and in the
// attributes the chips copy from.
func TestTheHeaderEscapesNamesAndPaths(t *testing.T) {
	r := replayRun(t, "single_ticket", atLine(400)).named(`/r/"><script>x</script>`, "", `<b>Ho&me</b>`, `/l/a"b.toml`)
	b, err := Page(r.view(Input{}))
	if err != nil {
		t.Fatal(err)
	}
	page := string(b)
	for _, bad := range []string{"<script>x", "<b>Ho", `a"b.toml`} {
		if strings.Contains(page, bad) {
			t.Errorf("the page holds %s unescaped", bad)
		}
	}
	for _, want := range []string{`<span class="runtitle">&lt;b&gt;Ho&amp;me&lt;/b&gt;</span>`, `data-path="/l/a&#34;b.toml"`} {
		if !strings.Contains(page, want) {
			t.Errorf("the page holds no %s", want)
		}
	}
}

// The header shows a path and the run id as looprail.chips.relative and
// looprail.chips.runId in ../../ts/common/live-chips.ts do: both follow the
// cases of ../../ts/common/head.cases.json, which live-chips.test.js holds the
// script to.
func TestTheHeaderShowsPathsAsTheExpertPageDoes(t *testing.T) {
	b, err := os.ReadFile("../../ts/common/head.cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases struct {
		Relative []struct{ Name, Path, Root, Rel string }
		RunID    []struct{ Name, Dir, ID string } `json:"runId"`
	}
	if err := json.Unmarshal(b, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases.Relative) == 0 || len(cases.RunID) == 0 {
		t.Fatal("head.cases.json holds no cases")
	}
	for _, c := range cases.Relative {
		if got := relative(c.Path, c.Root); got != c.Rel {
			t.Errorf("%s: relative(%q, %q) = %q, want %q", c.Name, c.Path, c.Root, got, c.Rel)
		}
	}
	for _, c := range cases.RunID {
		if got := runID(c.Dir); got != c.ID {
			t.Errorf("%s: runID(%q) = %q, want %q", c.Name, c.Dir, got, c.ID)
		}
	}
}

// runOf is a run of design that went through evs, hand-built, and the
// waits of a page that followed it from the start.
func runOf(design *events.Design, evs ...any) (*model.Run, *Waits) {
	run := model.New()
	at := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	w := NewWaits(at)
	run.Apply(design)
	for _, ev := range evs {
		run.Apply(ev)
		w.Observe(run, at)
	}
	return run, w
}

func demoDesign(state ...events.DesignState) *events.Design {
	return &events.Design{Event: "design", Looprail: "demo", State: state, Steps: []events.DesignStep{
		{Step: "build", Kind: "shell"}, {Step: "ask", Kind: "agent", Needs: []string{"build"}},
	}}
}

func running(inputs map[string]map[string]any) *events.Run {
	return &events.Run{Event: "run", State: events.RunRunning, Inputs: inputs}
}

// tag is an HTML tag.
var tag = regexp.MustCompile(`<[^>]*>`)

// shown is the text markup shows.
func shown(markup template.HTML) string {
	return html.UnescapeString(tag.ReplaceAllString(string(markup), ""))
}

// rowsOf is each row of g as name=value, the value as its line shows it,
// with its default marker, the default it differs from, or its note.
func rowsOf(g Group) []string {
	var out []string
	for _, r := range g.Rows {
		s := r.Name + "=" + shown(r.Value)
		if r.AtDefault {
			s += " (default)"
		}
		if r.Default != "" {
			s += " (view default: " + shown(r.Default) + ")"
		}
		if r.Note != "" {
			s += " (" + r.Note + ")"
		}
		out = append(out, s)
	}
	return out
}

// The Run details card shows the run's inputs and its state, each value
// as the value component draws it: an input left at its default is marked
// default, and one given in place of its default says its default, when
// the page saw them asked, and each entry has its last writer under its
// value; with neither, there is no card and no chip.
func TestTheRunDetailsCard(t *testing.T) {
	n, failures := events.DesignState{Name: "n", Schema: map[string]any{"type": "integer"}, Default: 0.0},
		events.DesignState{Name: "failures", Schema: map[string]any{"type": "array"}}
	long := strings.Repeat("a long body of text ", 20)
	for _, c := range []struct {
		name   string
		design *events.Design
		evs    []any
		// sum is what the closed card says, chips the header's chips and
		// groups each group's heading and rows; no card when all are empty.
		sum    string
		chips  []string
		groups map[string][]string
		// page holds each of wants and none of bans.
		wants, bans []string
	}{
		{name: "no inputs", design: demoDesign(), evs: []any{running(nil)}, bans: []string{`id="run-details"`, `class="inchips"`}},
		{name: "an empty inputs key", design: demoDesign(), evs: []any{running(map[string]map[string]any{"": {}})}, bans: []string{`id="run-details"`, "No inputs"}},
		{name: "inputs only", design: demoDesign(), evs: []any{running(map[string]map[string]any{"": {"slug": "fix-login", "issue": 927.0, "labels": []any{"bug", "ui"}, "draft": false}})},
			sum: "4 inputs", chips: []string{"draft=false", "issue=927", "labels=2 items: bug, ui", "+1"},
			groups: map[string][]string{"Inputs": {"draft=false", "issue=927", "labels=2 items: bug, ui", "slug=fix-login"}},
			wants:  []string{`<details class="layer rundetails" id="run-details" data-keep="details">`, `data-inputs-all-open`, `<template data-inputs-all data-title="Inputs · 4"><dl class="jv-rows"><dt>draft</dt>`}, bans: []string{"State", "No inputs", " open"}},
		{name: "inputs as the confirmation asked them", design: demoDesign(), evs: []any{
			&events.Confirm{Event: "confirm", Inputs: []events.ConfirmInput{{Name: "slug", Value: "a", Source: "given"}, {Name: "issue", Default: 1.0, Value: 1.0, Source: "default"},
				{Name: "draft", Default: false, Value: false, Source: "default"}, {Name: "branch", Default: "main", Value: "main", Source: "given"},
				{Name: "api_token", Default: "old-token", Value: "t1", Source: "given"}}},
			&events.Closed{Event: "closed", ID: "confirm"},
			running(map[string]map[string]any{"": {"slug": "a", "issue": 1.0, "draft": true, "branch": "main", "api_token": "t1", "extra": "x"}})},
			sum: "6 inputs", chips: []string{"slug=a", "issue=1", "draft=true", "+3"},
			groups: map[string][]string{"Inputs": {"slug=a", "issue=1 (default)", "draft=true (view default: false)", "branch=main", "api_token=••••", "extra=x"}},
			wants: []string{`<span class="jv jv-line">1</span> <span class="dtag" title="The input's default, left as it was">default</span>`,
				`<span class="jv jv-line">true</span><p class="dsub">default <span class="jv jv-line">false</span></p>`},
			bans: []string{"dsrc", "old-token"}},
		{name: "inputs and state", design: demoDesign(n, failures), evs: []any{running(map[string]map[string]any{"": {}}),
			&events.State{Event: "state", Values: map[string]any{"n": 0.0, "failures": []any{}}},
			&events.State{Event: "state", Values: map[string]any{"n": 1.0, "failures": []any{}}, Change: &events.StateChange{Step: "build", Loop: 1, Op: "set", Name: "n"}},
			&events.State{Event: "state", Values: map[string]any{"n": 1.0, "failures": []any{map[string]any{"file": "a.go"}}}, Change: &events.StateChange{Step: "ask", Loop: 1, Op: "append", Name: "failures"}},
			&events.State{Event: "state", Values: map[string]any{"n": 2.0, "failures": []any{map[string]any{"file": "a.go"}}}, Change: &events.StateChange{Step: "ask", Loop: 1, Op: "set", Name: "n"}},
		}, sum: "0 inputs · 2 state entries",
			groups: map[string][]string{"Inputs": nil, "State": {"n=2 (2 changes · last set by ask)", `failures=1 item: {"file":"a.go"} (1 change · last appended by ask)`}},
			wants:  []string{"No inputs", `<span class="jv jv-line">2</span><p class="dsub">2 changes · last set by ask</p></td>`}, bans: []string{`class="inchips"`, "dsrc"}},
		{name: "state declared, before its first event", design: demoDesign(n, failures), evs: []any{running(nil)}, sum: "2 state entries",
			groups: map[string][]string{"State": {"n=0 (at start)", "failures=empty list (at start)"}}},
		{name: "a long value", design: demoDesign(), evs: []any{running(map[string]map[string]any{"": {"body": long}})}, sum: "1 input",
			chips: []string{"body=" + text.Clip(long, render.ValueLine)}, groups: map[string][]string{"Inputs": {"body=" + text.Clip(long, render.ValueLine)}},
			wants: []string{`<button type="button" class="jv jv-chip" data-v="&quot;` + long + `&quot;" data-name="body"`}},
		{name: "a secret-named input", design: demoDesign(), evs: []any{running(map[string]map[string]any{"": {"github_token": "ghp_0123", "API_KEY": "k"}})}, sum: "2 inputs",
			chips: []string{"API_KEY=••••", "github_token=••••"}, groups: map[string][]string{"Inputs": {"API_KEY=••••", "github_token=••••"}},
			wants: []string{`data-name="github_token" aria-haspopup="dialog" aria-label="View all of github_token">••••</button>`}},
		{name: "values are text", design: demoDesign(), evs: []any{running(map[string]map[string]any{"": {"title": "<script>x</script> **bold**"}})}, sum: "1 input",
			chips: []string{"title=<script>x</script> **bold**"}, groups: map[string][]string{"Inputs": {"title=<script>x</script> **bold**"}},
			wants: []string{"&lt;script&gt;x&lt;/script&gt; **bold**"}, bans: []string{"<script>x", "<strong>"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			run, w := runOf(c.design, c.evs...)
			v := Build(Input{Run: run, Now: time.Now(), Waits: w})
			d := v.Details
			if d == nil {
				if c.sum != "" || len(c.chips) > 0 || len(c.groups) > 0 {
					t.Fatalf("no card, want %q %q %q", c.sum, c.chips, c.groups)
				}
			} else {
				var chips []string
				for _, ch := range d.Chips {
					chips = append(chips, ch.Name+"="+shown(ch.Value))
				}
				if d.More > 0 {
					chips = append(chips, "+"+strconv.Itoa(d.More))
				}
				groups := map[string][]string{}
				for _, g := range d.Groups {
					groups[g.Head] = rowsOf(g)
				}
				if d.Sum != c.sum || !slices.Equal(chips, c.chips) || !reflect.DeepEqual(groups, c.groups) {
					t.Errorf("card %q, chips %q, groups %q;\nwant %q, %q, %q", d.Sum, chips, groups, c.sum, c.chips, c.groups)
				}
			}
			b, err := Page(v)
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range c.wants {
				if !strings.Contains(string(b), want) {
					t.Errorf("the page holds no %s", want)
				}
			}
			u, err := UpdateOf(v)
			if err != nil {
				t.Fatal(err)
			}
			for _, ban := range c.bans {
				if strings.Contains(u.Parts["details"]+u.Parts["head"], ban) {
					t.Errorf("the card or the header holds %s", ban)
				}
			}
			if strings.Contains(shown(template.HTML(u.Parts["inputs"])), "ghp_0123") {
				t.Error("the header shows a secret")
			}
		})
	}
}

// A page that attaches once the confirmation and the inputs form were
// answered, and so never saw them open, marks the inputs as one that
// followed the run from its start: the input left at its default, the
// one given in place of its default with that default, and the one the
// confirmation says takes a null default, which its event leaves out.
func TestAPageThatAttachesLateMarksTheDefaults(t *testing.T) {
	run := model.New()
	for _, ev := range []any{demoDesign(),
		&events.Confirm{Event: "confirm", Inputs: []events.ConfirmInput{{Name: "slug", Source: "required"}, {Name: "issue", Default: 1.0, Value: 1.0, Source: "default"},
			{Name: "draft", Default: false, Value: false, Source: "default"}, {Name: "note", Source: "default"}}},
		&events.Inputs{Event: "inputs", Fields: []events.Field{{Name: "slug"}}},
		running(map[string]map[string]any{"": {"slug": "a", "issue": 1.0, "draft": true, "note": nil}}),
	} {
		run.Apply(ev)
	}
	if len(run.Requests) > 0 {
		t.Fatalf("the confirmation or the form is still open: %+v", run.Requests)
	}
	w := NewWaits(time.Now())
	w.Observe(run, time.Now())
	d := Build(Input{Run: run, Now: time.Now(), Waits: w}).Details
	if d == nil {
		t.Fatal("no card")
	}
	want := []string{"slug=a", "issue=1 (default)", "draft=true (view default: false)", "note=empty (default)"}
	if got := rowsOf(d.Groups[0]); !slices.Equal(got, want) {
		t.Errorf("rows %q, want %q", got, want)
	}
}

// withInputs is an edit that gives each run event of a replay, once it
// runs, the inputs inputs, as the engine's do, and adds evs after line n.
func withInputs(inputs map[string]map[string]any, n int, evs ...any) edit {
	return func(at int, v any) []any {
		if r, ok := v.(*events.Run); ok && r.State != events.RunStarting {
			cp := *r
			cp.Inputs = inputs
			v = &cp
		}
		if at == n {
			return append([]any{v}, evs...)
		}
		return []any{v}
	}
}

// Copies of real runs, with inputs in their run events and a state event
// added, show them in the card; the pinned item's run shows its own under
// it, and only while it is pinned. An entry's note is under its value,
// with no third column.
func TestTheRunDetailsOfRealRuns(t *testing.T) {
	r := replayEdited(t, "file_issue", nil, withInputs(map[string]map[string]any{"": {"title": "Add a details card", "labels": []any{"ui"}}}, 10,
		&events.State{Event: "state", Values: map[string]any{"rated": false}},
		&events.State{Event: "state", Values: map[string]any{"rated": true}, Change: &events.StateChange{Step: "submitter", Loop: 1, Op: "set", Name: "rated"}}))
	v := r.view(Input{})
	if d := v.Details; d == nil || d.Sum != "2 inputs · 1 state entry" || !slices.Equal(rowsOf(d.Groups[1]), []string{"rated=true (1 change · last set by submitter)"}) {
		t.Errorf("file_issue: %+v", d)
	}
	if u, err := UpdateOf(v); err != nil || !strings.Contains(u.Parts["details"], `<span class="jv jv-line">true</span><p class="dsub">1 change · last set by submitter</p></td></tr>`) ||
		strings.Count(u.Parts["details"], "<td") != 3 {
		t.Errorf("file_issue's card: %v\n%s", err, u.Parts["details"])
	}
	r = replayEdited(t, "single_ticket", atLine(400), withInputs(map[string]map[string]any{"": {"issue": 927.0}, "implement/": {"issue": 927.0}}, 100))
	if d := r.view(Input{}).Details; d == nil || len(d.Groups) != 1 || !slices.Equal(rowsOf(d.Groups[0]), []string{"issue=927"}) {
		t.Errorf("single_ticket: %+v", d)
	}
	nested := map[string]map[string]any{"": {"wave": 1.0}, "single-ticket[0]/": {"ticket": "main/901", "pr_token": "t"}}
	r = replayEdited(t, "wave_tickets", atQuestion("q1"), withInputs(nested, 50,
		&events.State{Event: "state", Run: "single-ticket[0]/", LoopPath: "single-ticket@1[0]/", Values: map[string]any{"tries": 0.0}},
		&events.State{Event: "state", Run: "single-ticket[0]/", LoopPath: "single-ticket@1[0]/", Values: map[string]any{"tries": 1.0},
			Change: &events.StateChange{Step: "single-ticket[0]/code", Loop: 1, Op: "set", Name: "tries"}}))
	if d := r.view(Input{}).Details; d == nil || len(d.Groups) != 1 {
		t.Errorf("unpinned, the card shows a nested run's: %+v", d)
	}
	d := r.view(Input{Pin: "single-ticket@1[0]"}).Details
	var heads []string
	for _, g := range d.Groups {
		heads = append(heads, g.Head+": "+strings.Join(rowsOf(g), ", "))
	}
	want := []string{"Inputs: wave=1", "Inputs of single-ticket · item 1 of 3 · 901: pr_token=••••, ticket=main/901", "State of single-ticket · item 1 of 3 · 901: tries=1 (1 change · last set by single-ticket[0]/code)"}
	if !slices.Equal(heads, want) {
		t.Errorf("pinned: %q\nwant %q", heads, want)
	}
}

// The details part is sent again only when what it shows changed.
func TestTheDetailsPartChangesWithTheState(t *testing.T) {
	run, w := runOf(demoDesign(), running(map[string]map[string]any{"": {"slug": "a"}}), &events.State{Event: "state", Values: map[string]any{"n": 0.0}})
	now := time.Date(2026, 12, 6, 10, 0, 5, 0, time.UTC)
	part := func() string {
		u, err := UpdateOf(Build(Input{Run: run, Now: now, Waits: w}))
		if err != nil {
			t.Fatal(err)
		}
		return u.Parts["details"]
	}
	first := part()
	if again := part(); again != first || first == "" {
		t.Errorf("the part changed with nothing new:\n%s", firstDiff(first, again))
	}
	run.Apply(&events.State{Event: "state", Values: map[string]any{"n": 1.0}, Change: &events.StateChange{Step: "build", Loop: 1, Op: "set", Name: "n"}})
	if part() == first {
		t.Error("the part did not change with the state")
	}
}

// The card hides a secret by the rules of looprail.values, in
// ../../ts/common/values.ts, and says a value by render's, which
// looprail.json's tests, in ../../ts/common/json.test.js, hold to the same
// cases.
func TestDetailsFollowTheSharedRules(t *testing.T) {
	ts, err := os.ReadFile(filepath.Join("..", "..", "ts", "common", "values.ts"))
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`export const secretName = /(.+)/i;`).FindSubmatch(ts)
	if m == nil || "(?i)"+string(m[1]) != secretName.String() {
		t.Errorf("values.ts's secretName is %q, details.go's %q", m, secretName)
	}
	if !strings.Contains(string(ts), "export const mask = '"+mask+"';") {
		t.Errorf("values.ts's mask is not %q", mask)
	}
	for name, want := range map[string]bool{"token": true, "GITHUB_TOKEN": true, "apiKey": true, "db_password": true, "client-secret": true, "Keyring": true,
		"slug": false, "issue": false, "tok": false, "pass": false, "ticket": false} {
		if secretName.MatchString(name) != want {
			t.Errorf("secret(%q) is %v", name, !want)
		}
	}
	for _, c := range []struct {
		got, want string
	}{
		{render.ValueTextOf("a <b>"), "a <b>"}, {render.ValueTextOf(3.0), "3"}, {render.ValueTextOf(true), "true"},
		{render.ValueTextOf(map[string]any{"a": []any{1.0, "<"}}), `{"a":[1,"<"]}`}, {render.ValueTextOf(nil), "null"},
		{text.Clip("the quick brown fox jumps over the lazy dog", 24), "the quick brown fox…"}, {text.Clip("abcdefghijklmnopqrstuvwxyz0123", 24), "abcdefghijklmnopqrstuvw…"},
		{render.Words([]any{}, nil), "empty list"}, {render.Words([]any{1.0}, nil), "1 item"}, {render.Words([]any{1.0, 2.0}, nil), "2 items"},
		{render.Words("", nil), "empty"}, {render.Words(nil, nil), "empty"}, {render.Words("", map[string]any{"type": "array"}), "empty list"}, {render.Words(7.0, nil), "7"},
		{render.Summary([]any{"a", "b", "c"}, 40, nil), "3 items: a, b, c"}, {render.Summary([]any{"alpha", "beta", "gamma", "delta", "epsilon", "zeta"}, 30, nil), "6 items: alpha, beta, gamma, …"},
		{render.Summary([]any{map[string]any{"n": 1.0}}, 40, nil), `1 item: {"n":1}`}, {render.Summary([]any{}, 40, nil), "empty list"},
		{render.Summary("the quick brown fox jumps over the lazy dog", 24, nil), "the quick brown fox…"},
		{changeNote(1, nil), "1 change"}, {changeNote(3, &events.StateChange{Step: "build", Op: "set"}), "3 changes · last set by build"},
		{changeNote(2, &events.StateChange{Step: "checks[1]/lint", Op: "append"}), "2 changes · last appended by checks[1]/lint"},
	} {
		if c.got != c.want {
			t.Errorf("got %q, want %q", c.got, c.want)
		}
	}
	// A list is long whenever its line leaves anything out: an item
	// clipped mid-line with a whole one after it, or a last item cut. The
	// first item is cut at its last space, well short of its limit, which
	// leaves room for the short item after it.
	long := strings.Repeat("word ", 8) + strings.Repeat("x", 60)
	for _, c := range []struct {
		v    []any
		long bool
	}{
		{[]any{long, "b"}, true}, {[]any{"b", long}, true}, {[]any{"a", "b"}, false}, {[]any{}, false}, {[]any{"x…"}, false},
	} {
		line := render.ValueLineOf(c.v, "list", nil)
		if render.ValueLong(line, c.v, "list") != c.long {
			t.Errorf("%q has line %q, want long: %v", c.v, line, c.long)
		}
		if row := valueRow("list", c.v, nil); strings.Contains(string(row.Value), "jv-chip") != c.long {
			t.Errorf("the row of %q draws %s", c.v, row.Value)
		}
	}
}

// The page announces the request that keeps the run from starting in the
// words the Now strip shows, a proceed's with its reason, rather than an
// empty ask or the question opened after it, and announces nothing once it
// stops following the run.
func TestAskingStartup(t *testing.T) {
	saved := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		ev   any
		want string
	}{
		{&events.Migrate{Event: "migrate", File: "demo.looprail", From: "1", To: "2"}, "Update the looprail files first?"},
		{&events.Confirm{Event: "confirm"}, "Confirm to start the run"},
		{&events.Inputs{Event: "inputs", Fields: []events.Field{{Name: "slug"}}}, "The run needs its inputs"},
		{&events.Checkpoint{Event: "checkpoint", Dir: "/runs/1", Saved: saved}, "Continue from the checkpoint?"},
		{&events.Proceed{Event: "proceed", Dir: "/runs/1", Why: "The looprail changed.\n\nMore."}, "Proceed although it changed? The looprail changed."},
	} {
		run := model.New()
		run.Apply(demoDesign())
		run.Apply(c.ev)
		now := time.Now()
		w := NewWaits(now)
		w.Observe(run, now)
		in := Input{Run: run, Now: now, Waits: w}
		v := Build(in)
		u, err := UpdateOf(v)
		if err != nil {
			t.Fatal(err)
		}
		if v.Asking != c.want || u.Asking != c.want {
			t.Errorf("%T: asking %q, update %q, want %q", c.ev, v.Asking, u.Asking, c.want)
		}
		run.Apply(&events.Question{Event: "question", ID: "q1", Step: "build", Ask: "Which branch?"})
		w.Observe(run, now)
		if v := Build(in); v.Needs != 2 || v.Asking != c.want {
			t.Errorf("%T beside a question: needs %d, asking %q, want %q", c.ev, v.Needs, v.Asking, c.want)
		}
		in.Over = true
		if v := Build(in); v.Asking != "" {
			t.Errorf("%T once the page stopped following: asking %q", c.ev, v.Asking)
		}
	}
}

// The Now strip names what a sign-in signs in to: the run's MCP servers,
// or its agent harnesses.
func TestTheSignInSaysWhatItSignsInTo(t *testing.T) {
	servers := &model.Request{Kind: model.KindAuthorize, Authorize: &events.Authorize{Servers: []events.AuthorizeServer{{Name: "tracker"}}}}
	harnesses := &model.Request{Kind: model.KindAuthorize, Authorize: &events.Authorize{Servers: []events.AuthorizeServer{}, Harnesses: []events.AuthorizeHarness{{Name: "pi"}}}}
	if got := startWords(servers); got != "Sign in to the run's MCP servers" {
		t.Errorf("a form of servers says %q", got)
	}
	if got := startWords(harnesses); got != "Sign in to the run's agent harnesses" {
		t.Errorf("a form of harnesses says %q", got)
	}
}
