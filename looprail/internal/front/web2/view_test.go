package web2

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/icons"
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
		{"an agent asks while other items run", "wave_tickets", atQuestion("q1"), "code is asking you", "item 3 of 3 · in single-ticket for 4 min", "partly", icons.Running, 3},
		{"the second round of a for_each", "wave_tickets", atLine(2000), "code", "item 3 of 3 · single-ticket round 2 · step 2 of 5", "", icons.Running, 3},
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

// looprailWords are the words of the repo's own looprails.
var looprailWords = regexp.MustCompile(`\b(waves?|tickets?|plans?|reviews?|code|land(ed)?)\b`)

// codeElement is the HTML element code in a CSS selector, which rendered
// Markdown holds: a tag, not a word the page shows.
var codeElement = regexp.MustCompile(`(^|[\s,>(])code([\s,.:>)\[{])`)

// Nothing on the page names a looprail's own words: it says round, item
// and step, and the names it shows are the design's.
func TestThePageHoldsNoLooprailsWords(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	files = append(files, "assets/page.html.tmpl", "assets/page.css")
	for _, dir := range []string{"common", "simple"} {
		ts, err := filepath.Glob(filepath.Join("..", "ts", dir, "*.ts"))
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
		text := strings.ToLower(string(b))
		if strings.HasSuffix(name, ".css") {
			text = codeElement.ReplaceAllString(text, "$1$2")
		}
		if w := looprailWords.FindString(text); w != "" {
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

// A step run again after a send-back is estimated from its earlier passes
// as a range, with where it comes from and what it leaves out; one pass
// is no range.
func TestARepeatIsARange(t *testing.T) {
	one := replayRun(t, "single_ticket", atLine(400)).view(Input{}).Time
	if one.Kind != "Unknown" || !strings.Contains(one.Source, "the one earlier pass of code took 19 min") {
		t.Errorf("one earlier pass: %q [%s] %q", one.Head, one.Kind, one.Source)
	}
	tl := replayRun(t, "single_ticket", atLine(1500)).view(Input{}).Time
	if tl.Kind != "Range" || !strings.HasPrefix(tl.Head, "tests: about ") || !strings.Contains(tl.Head, " to ") ||
		!strings.HasPrefix(tl.Source, "Repeat: 4 earlier passes of tests took ") || !strings.Contains(tl.NotCounted, "waits for you") {
		t.Errorf("four earlier passes: %q [%s] %q %q", tl.Head, tl.Kind, tl.Source, tl.NotCounted)
	}
}

// The time a run waits for a person is shown apart, as the page saw it,
// and the run's duration still holds it.
func TestPersonTimeIsShownApart(t *testing.T) {
	v := replayRun(t, "wave_tickets", nil).view(Input{})
	if v.Time.Waited == nil || v.Time.Waited.Base < 60 || v.Time.WaitedNote != "measured while this page was open" {
		t.Fatalf("waited %+v %q", v.Time.Waited, v.Time.WaitedNote)
	}
	if !strings.Contains(v.Now.Sub, "waiting for you") || !strings.HasPrefix(v.Summary.Lines[0], "Took 55 min, of which") {
		t.Errorf("the end: %q %q", v.Now.Sub, v.Summary.Lines)
	}
}

// A gate's send-backs are counted as the gate's own, and its cap shows
// only when the server knows it.
func TestSendBacksShowTheirCapOnlyWhenKnown(t *testing.T) {
	r := replayRun(t, "wave_tickets", atLine(2000))
	if arcs := r.view(Input{}).Bar.Arcs; len(arcs) != 1 || arcs[0].Label != "sent back once" {
		t.Errorf("no cap: %+v", arcs)
	}
	if arcs := r.view(Input{Caps: map[string]int{"more": 60}}).Bar.Arcs; len(arcs) != 1 || arcs[0].Label != "sent back once (max 60)" {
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
		{"wave_tickets", atQuestion("q1"), []string{`<b>code</b> <span>is asking you</span>`, `class="segs"`, `aria-label="Items: single-ticket"`, `data-shape="agent"`, `value="poll-only"`, `href="expert?node=single-ticket%401%5b2%5d%2fcode%401%5b0%5d%2fimplement%401%5b0%5d%2fcode"`}},
		{"single_ticket", atLine(400), []string{`<b>code</b>`, `aria-label="Now in: code › implement"`, `sent back once`}},
		{"release", atQuestion("q1"), []string{`<b>check</b> <span>failed and asks what to do</span>`, `value="retry"`, `value="stop" class="kill"`}},
		{"file_issue", nil, []string{`<b>Finished: passed</b>`, `data-end="passed"`, `How it ended`}},
	} {
		b, err := Page(replayRun(t, c.run, c.at).view(Input{Controls: true}))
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
	if v.Now.Verb != "" || !strings.HasPrefix(v.Now.Where, "single-ticket main/901") || v.Auto == "" {
		t.Errorf("pinned: %q %q in %q, auto %q", v.Now.Name, v.Now.Verb, v.Now.Where, v.Auto)
	}
	if tiles := v.Layers[1].Tiles.Tiles; !tiles[0].Selected || tiles[2].Selected {
		t.Errorf("the pinned tile is not the one selected: %+v", tiles)
	}
	if v.Ask == nil || v.Ask.Card.ID != "q1" {
		t.Errorf("a pinned item hides the question: %+v", v.Ask)
	}
}

// A page that began following the run after it started says so, and an
// estimate drawn from passes it did not see says they may hold time the run
// waited for a person.
func TestALatePageSaysWhatItMayNotKnow(t *testing.T) {
	r := replayRun(t, "single_ticket", atLine(1500))
	seen := r.view(Input{}).Time
	if seen.Late != "" || strings.Contains(seen.Source, "before this page") {
		t.Errorf("a page that saw the run start: %q %q", seen.Late, seen.Source)
	}
	r.waits = NewWaits(r.now)
	r.waits.Observe(r.run, r.now)
	late := r.view(Input{}).Time
	if late.Kind != "Range" || !strings.Contains(late.Source, "Some of these passes ran before this page began following the run") ||
		!strings.Contains(late.NotCounted, "only the time the run waited for you while this page was open") ||
		!strings.Contains(late.Late, "sent-back counts") {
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
		return !slices.ContainsFunc(newTree(r.run, nil).leaves, func(l leaf) bool { return live(l.n.st) })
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
	if !strings.Contains(first.Parts["ask"], "data-since=") || !strings.Contains(first.Parts["now"], "data-since=") {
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

// The header shows what the Expert page's does: the looprail's name, the
// short run id, the run's title and a chip for each path the run has, none
// for a path it has not yet, and the name alone while it has no title.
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
			for part, want := range map[string]bool{`class="runid"`: c.id != "", `class="runtitle"`: c.wantTitle != "", `class="runchips"`: len(c.chips) > 0, `data-chip="checkpoint"`: c.checkpoint != ""} {
				if strings.Contains(page, part) != want {
					t.Errorf("the page holds %s: %v, want %v", part, !want, want)
				}
			}
			if !strings.Contains(page, ">"+r.run.Design.Looprail+"</h1>") {
				t.Errorf("the header does not name %s", r.run.Design.Looprail)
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
	for _, want := range []string{`<p class="runtitle">&lt;b&gt;Ho&amp;me&lt;/b&gt;</p>`, `data-path="/l/a&#34;b.toml"`} {
		if !strings.Contains(page, want) {
			t.Errorf("the page holds no %s", want)
		}
	}
}

// The header shows a path as looprail.chips.relative in
// ../ts/common/live-chips.ts does, whose tests hold the same cases, and the run
// id as the Expert page does.
func TestTheHeaderShowsPathsAsTheExpertPageDoes(t *testing.T) {
	for _, c := range []struct{ path, root, want string }{
		{"/home/a/proj/.looprail/runs/x-0123456789ab", "/home/a/proj", ".looprail/runs/x-0123456789ab"},
		{"/home/a/proj/ship.toml", "/home/a/proj/", "ship.toml"},
		{"/home/a/proj", "/home/a/proj", "."},
		{"/home/a/project2/ship.toml", "/home/a/proj", "…/project2/ship.toml"},
		{"/srv/looprails/ship.toml", "", "…/looprails/ship.toml"},
		{"a/b", "", "a/b"},
	} {
		if got := relative(c.path, c.root); got != c.want {
			t.Errorf("relative(%q, %q) = %q, want %q", c.path, c.root, got, c.want)
		}
	}
	for dir, want := range map[string]string{"/r/20261206-0123456789ab/": "0123456789ab", `C:\r\plain`: "plain", "": ""} {
		if got := runID(dir); got != want {
			t.Errorf("runID(%q) = %q, want %q", dir, got, want)
		}
	}
}
