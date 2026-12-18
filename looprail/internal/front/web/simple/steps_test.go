package simple

import (
	"encoding/json"
	"fmt"
	"html/template"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/icons"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/progress"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/render"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/render/browsertest"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// stopsOf are the stops of every rail the page draws, the Steps panel's
// too.
func stopsOf(v View) []Stop {
	var out []Stop
	for _, l := range v.Layers {
		if l.Rail != nil {
			out = append(out, l.Rail.Stops...)
		}
	}
	if v.Steps != nil && v.Steps.Rail != nil && !v.Steps.Design {
		out = append(out, v.Steps.Rail.Stops...)
	}
	return out
}

// The detail of a script step, pinned once the recorded run script of
// front/parity/testdata ended, names its runtime and links its log, as a
// shell step's its command; scriptDetail keeps it.
const scriptDetail = "testdata/script_detail.html"

func TestTheDetailOfAScriptStepKeepsItsGolden(t *testing.T) {
	got := part(t, replayParity(t, "script", nil).view(Input{Pin: "count"}), "detail")
	if *update {
		if err := os.WriteFile(scriptDetail, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(scriptDetail)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("the detail of count differs from %s; run with -update and check the diff:\n%s", scriptDetail, got)
	}
}

// Every stop and every item the page draws is a link that pins it: one
// that passed, failed, was skipped or has not started, a ghost item, and
// an item that runs no looprail.
func TestEveryStopIsALink(t *testing.T) {
	for _, c := range []struct {
		run string
		at  stop
		pin string
	}{
		{"single_ticket", atLine(400), ""},
		{"single_ticket", atLine(400), "code@1[0]/implement@1[0]"},
		{"wave_tickets", atLine(2000), ""},
		{"wave_tickets", atLine(2000), "single-ticket@2[0]/code@1[0]/implement@1[0]/checks@1/checks"},
	} {
		v := replayRun(t, c.run, c.at).view(Input{Pin: c.pin})
		stops := stopsOf(v)
		if len(stops) == 0 {
			t.Fatalf("%s %q: no stops", c.run, c.pin)
		}
		for _, s := range stops {
			if !strings.HasPrefix(s.Href, "?pin=") || s.Loop == "" {
				t.Errorf("%s %q: the stop %s (%s) is no link: %q", c.run, c.pin, s.Label, s.Class, s.Href)
			}
		}
		stack := part(t, v, "stack")
		named := func(name, words string) bool {
			return strings.Contains(stack, `aria-label="`+template.HTMLEscapeString(name)+", "+words+`: pin and open its steps"`)
		}
		for _, l := range v.Layers {
			if l.Tiles == nil {
				continue
			}
			for _, tile := range l.Tiles.Tiles {
				if !strings.HasPrefix(tile.Href, "?pin=") || tile.Words == "" || !named(tile.Name, tile.Words) {
					t.Errorf("%s: the tile %s is no link, or is not named as a stop is", c.run, tile.Label)
				}
			}
			for _, cell := range l.Tiles.Cells {
				if !strings.HasPrefix(cell.Href, "?pin=") || cell.Words == "" || !named(cell.Name, cell.Words) {
					t.Errorf("%s: the cell %s is no link, or is not named as a stop is", c.run, cell.Title)
				}
			}
		}
		if s := v.Steps; s != nil && s.Items != nil {
			for _, r := range slices.Concat(s.Items.Rows, s.Items.More) {
				if !strings.HasPrefix(r.Href, "?pin=") {
					t.Errorf("%s: the item %s is no link", c.run, r.Label)
				}
			}
		}
	}
}

// Pressing a stop pins it: the Now strip says how it went, the stop is
// the current one, the Steps panel shows it, and auto unpins it. A pin
// that names no stop pins nothing.
func TestPressingAStopPinsIt(t *testing.T) {
	r := replayRun(t, "single_ticket", atLine(400))
	for _, c := range []struct {
		pin, name, sub, state string
		check                 func(t *testing.T, v View)
	}{
		{"existing", "existing", "Passed in 0 s", progress.Passed, func(t *testing.T, v View) {
			s := v.Steps
			if s.Pending || s.Output == "" || len(s.Outputs) != 4 || s.Time == "" || !hasFact(s.Facts, "Started") || !hasFact(s.Facts, "Finished") || !hasFact(s.Facts, "Took") || !s.NoLog {
				t.Errorf("a passed step: %+v", s)
			}
			if f := s.Facts[0]; f.Name != "Started" || !strings.HasSuffix(f.Value, " UTC") || !strings.HasSuffix(f.At, "Z") {
				t.Errorf("a time of the panel says no zone: %+v", f)
			}
			if !slices.ContainsFunc(v.Layers[0].Rail.Stops, func(st Stop) bool { return st.Label == "existing" && st.Current }) {
				t.Error("the pressed stop is not the current one")
			}
		}},
		{"ask-reuse", "ask-reuse", "Skipped", progress.Skipped, nil},
		{"commit", "commit", "Not started", progress.Pending, func(t *testing.T, v View) {
			s := v.Steps
			if !s.Pending || s.Facts != nil || s.Log != nil || s.NoLog || s.Output != "" || !hasFact(s.Config, "needs") || !hasFact(s.Config, "takes") {
				t.Errorf("a step not started shows more than its design: %+v", s)
			}
			if html := part(t, v, "detail"); strings.Contains(html, "In this run") || strings.Contains(html, "lv-outputs") {
				t.Errorf("a step not started has an in and out section: %s", html)
			}
		}},
		{"code@1[0]/merge", "merge", "Not started", progress.Pending, func(t *testing.T, v View) {
			s := v.Steps
			if !s.Design || len(s.Steps) != 7 || s.Rail == nil {
				t.Fatalf("a looprail step not run: design %v, %d steps", s.Design, len(s.Steps))
			}
			for _, st := range s.Rail.Stops {
				if st.Href != "" {
					t.Errorf("a step of the design links to %s", st.Href)
				}
			}
			if s.Steps[0].Description == "" || s.Steps[0].Words != "not started" {
				t.Errorf("a step not started: %+v", s.Steps[0])
			}
		}},
		{"code@1[0]/implement@1[0]/code", "code", "The coder implements the task, or fixes the feedback.", progress.Running, func(t *testing.T, v View) {
			if !v.Layers[len(v.Layers)-1].Rail.Stops[0].Current || len(v.Steps.Attempts) != 2 {
				t.Errorf("the running step: %+v", v.Steps)
			}
			if v.Steps.NoLog || v.Steps.Log != nil {
				t.Errorf("an agent step, which writes no output.log, offers one: %v %+v", v.Steps.NoLog, v.Steps.Log)
			}
			if !strings.HasPrefix(v.Steps.Time, "running for") || slices.ContainsFunc(v.Steps.Facts, func(f Fact) bool { return f.Name == "Took" }) {
				t.Errorf("a running step says how long it took: %q %+v", v.Steps.Time, v.Steps.Facts)
			}
		}},
	} {
		t.Run(c.pin, func(t *testing.T) {
			v := r.view(Input{Pin: c.pin})
			if v.Steps == nil || v.Auto != "simple" {
				t.Fatalf("no panel, or no auto: %v %q", v.Steps != nil, v.Auto)
			}
			if !slices.ContainsFunc(v.Layers, func(l Layer) bool { return l.Auto == "simple" }) {
				t.Error("no card draws the auto link")
			}
			if v.Now.Name != c.name || v.Now.Sub != c.sub || v.Steps.State != c.state || v.Steps.Close != "simple" {
				t.Errorf("now %q %q, panel %s; want %q %q, %s", v.Now.Name, v.Now.Sub, v.Steps.State, c.name, c.sub, c.state)
			}
			if c.check != nil {
				c.check(t, v)
			}
			page, err := Page(v)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(page), part(t, v, "detail")) || !strings.Contains(string(page), `aria-current="true"`) {
				t.Error("the page served on a reload is not the one its update draws")
			}
		})
	}
	for _, pin := range []string{"no-such-step", "setup@1", "code@1[3]"} {
		if v := r.view(Input{Pin: pin}); v.Steps != nil || v.Auto != "" || v.Now.Name != "code" {
			t.Errorf("%s pins %v, auto %q, now %q", pin, v.Steps != nil, v.Auto, v.Now.Name)
		}
	}
}

// The Steps panel reads as the Expert page's details of a step: each of
// its headings and lv- classes is one of live-detail.ts, live-io.ts or
// live-signal.ts, but the two sections the Expert page draws elsewhere.
func TestTheStepsPanelReadsAsTheExpertPage(t *testing.T) {
	read := func(path ...string) string {
		b, err := os.ReadFile(filepath.Join(path...))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	tmpl := read("assets", "page.html.tmpl")
	expert := read("..", "..", "ts", "expert", "detail", "live-detail.ts") + read("..", "..", "ts", "expert", "line", "live-io.ts") + read("..", "..", "ts", "expert", "requests", "live-signal.ts")
	for _, label := range []string{"In this run", "Output", "Outputs", "Attempts", "Ran with each", "Configuration"} {
		if !hasHeading(tmpl, ">", label) || !hasHeading(expert, "'", label) {
			t.Errorf("the heading %q is not in both pages", label)
		}
	}
	own := map[string]bool{"lv-rounds": true, "lv-steps": true}
	for _, class := range regexp.MustCompile(`lv-[a-z-]+`).FindAllString(tmpl, -1) {
		if !own[class] && !hasClass(expert, class) {
			t.Errorf("the Expert page has no class %s", class)
		}
	}
}

// hasHeading says src holds the heading label whole, after open: a longer
// heading that starts with it, as Outputs does with Output, is not it.
func hasHeading(src, open, label string) bool {
	return regexp.MustCompile(regexp.QuoteMeta(open+label) + `($|[^\w])`).MatchString(src)
}

// hasClass says the code src, its comments left out, names the class
// whole: a longer class that starts with it is not it.
func hasClass(src, class string) bool {
	var code []string
	for line := range strings.Lines(src) {
		if l := strings.TrimSpace(line); !strings.HasPrefix(l, "//") && !strings.HasPrefix(l, "*") && !strings.HasPrefix(l, "/*") {
			code = append(code, line)
		}
	}
	return regexp.MustCompile(`(^|[^\w-])` + regexp.QuoteMeta(class) + `($|[^\w-])`).MatchString(strings.Join(code, ""))
}

// The match of the test above fails on a heading or a class that is only
// the start of a longer one, or only in a comment.
func TestTheStepsPanelMatchIsWhole(t *testing.T) {
	if hasHeading(`<h4>Outputs</h4>`, ">", "Output") || hasHeading(`label('Outputs')`, "'", "Output") {
		t.Error("Outputs holds the heading Output")
	}
	if !hasHeading(`<h4>Output</h4>`, ">", "Output") || !hasHeading(`<h3>In this run <span>`, ">", "In this run") || !hasHeading(`h('Attempts · ')`, "'", "Attempts") {
		t.Error("a heading whole is not found")
	}
	if hasClass(`el.className = 'lv-steps';`, "lv-step") || hasClass("// lv-step draws a step\nel.className = 'lv-x';", "lv-step") {
		t.Error("a longer class, or a comment, holds the class lv-step")
	}
	if !hasClass(`el.className = 'lv-step lv-x';`, "lv-step") {
		t.Error("a class whole is not found")
	}
}

// The Steps panel of a looprail step draws a row for each step its
// design gives it, in the design's order, whether the step has run or
// not: a step the panel loses fails this.
func TestTheStepsPanelDrawsEveryStep(t *testing.T) {
	r := replayRun(t, "single_ticket", atLine(400))
	rows := regexp.MustCompile(`<li class="st-[^"]*">.*?<b>([^<]*)</b>`)
	for _, c := range []struct{ pin, key string }{
		{"code@1[0]/merge", "code/merge"},
		{"code@1[0]/implement@1[0]", "code/implement"},
	} {
		t.Run(c.pin, func(t *testing.T) {
			var want []string
			for _, d := range r.run.Design.Steps {
				if name, ok := strings.CutPrefix(d.Step, c.key+"/"); ok && !strings.Contains(name, "/") {
					want = append(want, template.HTMLEscapeString(name))
				}
			}
			if len(want) < 2 {
				t.Fatalf("the design gives %s %d steps", c.key, len(want))
			}
			html := part(t, r.view(Input{Pin: c.pin}), "detail")
			_, panel, ok := strings.Cut(html, `<div class="lv-part lv-steps">`)
			if !ok {
				t.Fatalf("no steps section: %s", html)
			}
			_, list, _ := strings.Cut(panel, `<ul class="strows">`)
			list, _, _ = strings.Cut(list, "</ul>")
			var got []string
			for _, m := range rows.FindAllStringSubmatch(list, -1) {
				got = append(got, m[1])
			}
			if !slices.Equal(got, want) {
				t.Errorf("the panel draws the steps %q; the design has %q", got, want)
			}
			if heading := fmt.Sprintf("<h4>Steps · %d</h4>", len(want)); !strings.Contains(panel, heading) {
				t.Errorf("the panel does not head its steps %q", heading)
			}
		})
	}
}

func hasFact(fs []Fact, name string) bool {
	return slices.ContainsFunc(fs, func(f Fact) bool { return f.Name == name && f.Value != "" })
}

func part(t *testing.T, v View, name string) string {
	t.Helper()
	u, err := UpdateOf(v)
	if err != nil {
		t.Fatal(err)
	}
	return u.Parts[name]
}

// A failed step that asks shows its error, escaped, and a row that opens
// the failure modal of the Expert page's scripts, by its path; a question
// that comes while a person is pinned on a
// finished step still shows, and counts.
func TestAPinnedPageStillAsks(t *testing.T) {
	failed := replayEdited(t, "single_ticket", atLine(30), func(n int, v any) []any {
		if n != 30 {
			return []any{v}
		}
		s := *v.(*events.Step)
		s.Status, s.Error = "failed", "exit 1: <script>alert(1)</script>"
		return []any{&s, &events.Question{Event: "question", ID: "q9", Step: "existing", Ask: "Step existing failed.",
			Choices: []string{"retry", "skip", "stop"}, Failure: &events.Failure{Error: s.Error}}}
	})
	v := failed.view(Input{Pin: "existing"})
	if v.Steps == nil || v.Steps.Asking == nil || !v.Steps.Asking.Fail || v.Steps.Asking.Path != "existing" || !strings.HasPrefix(v.Steps.Error, "exit 1") || v.Steps.State != progress.Failed {
		t.Fatalf("the failed step: %+v", v.Steps)
	}
	html := part(t, v, "detail")
	if strings.Contains(html, "<script>") || !strings.Contains(html, "exit 1: &lt;script&gt;") || !strings.Contains(html, `class="btn primary lv-answer" data-path="existing">Open the failure</button>`) {
		t.Errorf("the failure is not escaped, or has no row that opens it: %s", html)
	}
	if strings.Contains(html, "data-reply-form") || strings.Contains(html, `value="retry"`) {
		t.Errorf("the panel draws a card of the failure: %s", html)
	}

	asked := replayEdited(t, "single_ticket", atLine(400), func(n int, v any) []any {
		if n != 400 {
			return []any{v}
		}
		return []any{v, &events.Question{Event: "question", ID: "q8", Step: "code[0]/implement[0]/code", Ask: "Which way?", Source: events.SourceAgent, Kind: "text"}}
	})
	v = asked.view(Input{Pin: "setup"})
	if v.Steps == nil || v.Steps.Name != "setup" || v.Now.Name != "setup" {
		t.Errorf("the question moved the pin: %+v %q", v.Steps, v.Now.Name)
	}
	if v.Needs != 1 || v.Asking != "Which way?" {
		t.Errorf("a pinned page hides the question: %q, %d", v.Asking, v.Needs)
	}
	if v.Icon != icons.Waiting || !strings.HasPrefix(v.Title, "Needs you · ") {
		t.Errorf("the tab of a pinned page waiting on a person: %s, %q", v.Icon, v.Title)
	}
}

// A running step shows the last lines it wrote, as the server read them.
func TestARunningStepShowsItsLastLines(t *testing.T) {
	r := replayRun(t, "single_ticket", atLine(400))
	var lines []Line
	for i := range 30 {
		lines = append(lines, Line{Kind: "output", Text: "line " + string(rune('a'+i%26))})
	}
	lines = append(lines, Line{Kind: "tool", Text: "call: <b>read</b>"})
	v := r.view(Input{Pin: "code@1[0]/implement@1[0]/code", Lines: map[string][]Line{"code[0]/implement[0]/code": lines}})
	if got := v.Steps.Lines; len(got) != mostLines || got[len(got)-1].Kind != "tool" {
		t.Fatalf("lines %+v", got)
	}
	if html := part(t, v, "detail"); !strings.Contains(html, `<span class="lv-tag">tool</span><span>call: &lt;b&gt;read&lt;/b&gt;</span>`) {
		t.Errorf("the lines are not drawn, escaped: %s", html)
	}
}

// The items of a for_each step are pressable whether or not they run a
// looprail: a ghost item, an item that ran a shell step, an item of a
// looprail step whose run has not started, and a step whose loop path
// holds the loop of each looprail step above it. A list not known yet
// says which step sets it.
func TestTheItemsOfAForEach(t *testing.T) {
	r := replayRun(t, "wave_tickets", atLine(2000))
	const checks = "single-ticket@2[0]/code@1[0]/implement@1[0]/checks@1/checks"
	v := r.view(Input{Pin: checks})
	if v.Steps == nil || v.Now.Name != "checks" || v.Steps.Items == nil || len(v.Steps.Items.Rows) != 22 || v.Steps.Items.Head != "Items · 22" {
		t.Fatalf("the for_each step: %+v", v.Steps)
	}
	ghost := r.view(Input{Pin: checks + "@1[17]"})
	if s := ghost.Steps; s == nil || s.State != progress.Open || !s.Pending || !strings.Contains(string(s.Ran), `&quot;web&quot;`) || ghost.Now.Sub != "Not finished" {
		t.Errorf("the ghost item: %+v %q", s, ghost.Now.Sub)
	}
	shell := r.view(Input{Pin: checks + "@1[0]"})
	if s := shell.Steps; s == nil || s.State != progress.Passed || s.Pending || s.Name != "checks · item 1 of 22 · conflicts" || !s.NoLog {
		t.Errorf("an item that runs no looprail: %+v", s)
	}
	if shell.Steps != nil && shell.Steps.Items != nil {
		t.Errorf("an item lists items: %+v", shell.Steps.Items)
	}
	docs := r.view(Input{Pin: "single-ticket@2[0]/docs@1[0]"})
	if s := docs.Steps; s == nil || !s.Design || len(s.Steps) == 0 || docs.Now.Sub != "Not started" {
		t.Errorf("an item whose run has not started: %+v", s)
	}
	hatch := r.view(Input{Pin: "single-ticket@2[0]/code@1[0]/review-round"})
	if s := hatch.Steps; s == nil || s.Items == nil || s.Items.Hatch != "list set by an earlier step" || len(s.Items.Rows) != 0 {
		t.Errorf("a list not known yet: %+v", s.Items)
	}
	// An item pinned before this page drew panels still pins it.
	item := replayRun(t, "wave_tickets", atQuestion("q1")).view(Input{Pin: "single-ticket@1[0]"})
	if s := item.Steps; s == nil || !strings.HasPrefix(s.Name, "single-ticket · ") || s.Rail == nil || s.Design || item.Auto == "" {
		t.Errorf("a pinned item: %+v", s)
	}
}

// A for_each step of many items lists the first and folds the rest away.
func TestABigListIsCut(t *testing.T) {
	var xs []any
	for i := range mostItems + 20 {
		xs = append(xs, i)
	}
	design := &events.Design{Event: "design", Looprail: "demo", Steps: []events.DesignStep{{Step: "fan", Kind: "shell", ForEach: "{{ inputs.xs }}"}}}
	run, waits := runOf(design, &events.Run{Event: "run", State: events.RunRunning, Inputs: map[string]map[string]any{"": {"xs": xs}}})
	v := Build(Input{Run: run, Waits: waits, Now: time.Now(), Pin: "fan"})
	if s := v.Steps; s == nil || len(s.Items.Rows) != mostItems || len(s.Items.More) != 20 || s.Items.Head != "Items · 120" {
		t.Fatalf("the big list: %+v", v.Steps)
	}
	if html := part(t, v, "detail"); !strings.Contains(html, "Show 20 more") {
		t.Error("the rest is not folded away")
	}
}

// Each item of a for_each step keeps its attempts open or closed apart
// from the others: their keys hold the item's loop path.
func TestTheAttemptsOfAnItemAreItsOwn(t *testing.T) {
	design := &events.Design{Event: "design", Looprail: "demo", Steps: []events.DesignStep{{Step: "fan", Kind: "shell", ForEach: "{{ inputs.xs }}"}}}
	at := func(m int) *time.Time { t := time.Date(2026, 12, 6, 10, m, 0, 0, time.UTC); return &t }
	evs := []any{&events.Run{Event: "run", State: events.RunRunning, Inputs: map[string]map[string]any{"": {"xs": []any{"a", "b"}}}},
		&events.Step{Event: "step", Step: "fan", Status: "running", Loops: 1, Started: at(0)}}
	for i := range 2 {
		evs = append(evs,
			&events.Step{Event: "step", Step: "fan", Item: &i, Status: "running", Started: at(1)},
			&events.Step{Event: "step", Step: "fan", Item: &i, Status: "failed", Started: at(1), Finished: at(2), Error: "exit 1"},
			&events.Step{Event: "step", Step: "fan", Item: &i, Status: "running", Started: at(3)})
	}
	run, waits := runOf(design, evs...)
	keys := map[string]bool{}
	for _, pin := range []string{"fan@1[0]", "fan@1[1]"} {
		s := Build(Input{Run: run, Waits: waits, Now: *at(4), Pin: pin}).Steps
		if s == nil || len(s.Attempts) != 2 {
			t.Fatalf("%s: %+v", pin, s)
		}
		for _, a := range s.Attempts {
			if !strings.Contains(a.Keep, pin) || keys[a.Keep] {
				t.Errorf("%s: the key %q is not the item's own", pin, a.Keep)
			}
			keys[a.Keep] = true
		}
	}
}

// A run continued from its checkpoint names no output.log of the steps
// its earlier session ran: their panels say so, and those of the steps
// after it read their log on Show log.
func TestAResumedRunsEarlierLogIsMissing(t *testing.T) {
	r := replayEdited(t, "single_ticket", atLine(400), func(n int, v any) []any {
		switch s, ok := v.(*events.Step); {
		case n == 52:
			return []any{v, &events.Run{Event: "run", State: events.RunStarting}, &events.Run{Event: "run", State: events.RunRunning, Controls: true}}
		case ok && n > 52 && s.Status != "pending":
			c := *s
			c.OutputLog = "logs/0002/" + s.Step + "/output.log"
			return []any{&c}
		}
		return []any{v}
	})
	if s := r.view(Input{Pin: "setup"}).Steps; s == nil || !s.NoLog || s.Log != nil {
		t.Errorf("a step of the earlier session: %+v", s)
	}
	v := r.view(Input{Pin: "code@1[0]/round"})
	if s := v.Steps; s == nil || s.NoLog || s.Log == nil || s.Log.Step != "code[0]/round" {
		t.Fatalf("a step after the resume: %+v", s)
	}
	if html := part(t, v, "detail"); !strings.Contains(html, `data-log data-step="code[0]/round"`) {
		t.Errorf("no Show log: %s", html)
	}
}

// In the page, a press on a stop pins it with no reload: the view stream
// follows the new address and the focus moves to the Steps panel's
// heading; its times read in the browser's time; Show log reads the log,
// and says when there is none; the panel keeps its scroll as it is drawn
// again, but the panel of another stop opens at its top; Close gives the
// focus back to the stop; and a press that draws no panel does not pull
// the focus to one drawn later.
func TestPressingAStopInThePage(t *testing.T) {
	browsertest.Chromium(t)
	r := replayRun(t, "single_ticket", atLine(400))
	page, err := Page(r.view(Input{}))
	if err != nil {
		t.Fatal(err)
	}
	pinned := r.view(Input{Pin: "setup"})
	pinned.Steps.NoLog, pinned.Steps.Log = false, &LogRef{Step: "setup"}
	u, err := UpdateOf(pinned)
	if err != nil {
		t.Fatal(err)
	}
	closed, err := UpdateOf(r.view(Input{}))
	if err != nil {
		t.Fatal(err)
	}
	another, err := UpdateOf(r.view(Input{Pin: "existing"}))
	if err != nil {
		t.Fatal(err)
	}
	open, err := json.Marshal(u)
	if err != nil {
		t.Fatal(err)
	}
	shut, err := json.Marshal(closed)
	if err != nil {
		t.Fatal(err)
	}
	other, err := json.Marshal(another)
	if err != nil {
		t.Fatal(err)
	}
	probe := `<style>#steps { max-height: 90px; overflow: auto; }</style><script>window.streams = [];
window.EventSource = class { constructor(u) { this.url = u; if (/^view/.test(u)) window.streams.push(this); } close() { this.closed = true; } };
window.fetches = [];
window.fetch = function (u) { window.fetches.push(u); return Promise.resolve({ ok: false, json: function () { return Promise.resolve({ error: 'the run names no output.log of setup' }); } }); };
function wait(ms) { return new Promise(function (r) { setTimeout(r, ms); }); }
document.addEventListener('DOMContentLoaded', function () { setTimeout(async function () {
  var fail = function (why) { document.body.dataset.failure = why; };
  var stop = document.querySelector('a.hlink[data-loop="setup"]');
  if (!stop || !stop.getAttribute('aria-label').startsWith('setup, passed: pin and open its steps')) return fail('no link on the stop');
  if (document.querySelector('#steps')) return fail('a panel before any press');
  stop.focus();
  stop.click();
  await wait(50);
  if (!location.search.includes('pin=setup')) return fail('the address is ' + location.search);
  if (window.streams.length !== 2 || !window.streams[0].closed || window.streams[1].url !== 'view?pin=setup') return fail('the stream follows ' + window.streams.map(function (s) { return s.url; }));
  window.streams[1].onmessage({ data: JSON.stringify(` + string(open) + `) });
  await wait(50);
  if (!document.activeElement || document.activeElement.id !== 'steps-h') return fail('the focus is on ' + (document.activeElement && document.activeElement.outerHTML.slice(0, 80)));
  if (document.querySelector('[data-live]').textContent !== 'Steps of setup open') return fail('a screen reader hears ' + document.querySelector('[data-live]').textContent);
  if (!document.querySelector('a.hlink[data-loop="setup"][aria-current="true"]')) return fail('the pressed stop is not current');
  var at = document.querySelector('#steps time[data-at]');
  if (!at || / UTC$/.test(at.textContent) || at.textContent !== looprail.format.dayTime(at.dateTime)) return fail('a time of the panel reads ' + (at && at.textContent));
  document.querySelector('#steps').scrollTop = 30;
  if (document.querySelector('#steps').scrollTop !== 30) return fail('the panel does not scroll');
  document.querySelector('button[data-log]').click();
  await wait(50);
  if (window.fetches.join() !== 'content?of=output&step=setup') return fail('fetched ' + window.fetches.join());
  var log = document.querySelector('[data-log-text]');
  if (log.hidden || log.textContent !== 'no log for this step') return fail('the log says ' + log.textContent);
  window.streams[1].onmessage({ data: JSON.stringify(` + string(open) + `).replace("lv-meta", "lv-meta ") });
  await wait(50);
  if (document.querySelector('[data-log-text]').textContent !== 'no log for this step') return fail('the log went as the panel was drawn again');
  if (document.querySelector('#steps').scrollTop !== 30) return fail('the panel lost its scroll as it was drawn again');
  if (document.documentElement.scrollWidth > innerWidth) return fail('the page is ' + document.documentElement.scrollWidth + 'px wide');
  document.querySelector('a.hlink[data-loop="existing"]').click();
  await wait(50);
  window.streams[2].onmessage({ data: JSON.stringify(` + string(other) + `) });
  await wait(50);
  if (document.querySelector('#steps .ttl').textContent !== 'existing') return fail('the panel shows ' + document.querySelector('#steps .ttl').textContent);
  if (document.querySelector('#steps').scrollTop !== 0) return fail('the panel of another stop opens scrolled to ' + document.querySelector('#steps').scrollTop);
  document.querySelector('#steps a[data-unpin]').click();
  await wait(50);
  if (location.search.includes('pin=') || window.streams[3].url !== 'view') return fail('Close left the pin: ' + location.search);
  window.streams[3].onmessage({ data: JSON.stringify(` + string(shut) + `) });
  await wait(50);
  if (document.querySelector('#steps')) return fail('the panel stayed');
  if (!document.activeElement || document.activeElement.dataset.loop !== 'existing') return fail('the focus did not go back to the stop');
  document.querySelector('a.hlink[data-loop="setup"]').focus();
  document.querySelector('a.hlink[data-loop="setup"]').click();
  await wait(50);
  window.streams[4].onmessage({ data: JSON.stringify(` + string(shut) + `) });
  await wait(50);
  window.streams[4].onmessage({ data: JSON.stringify(` + string(open) + `) });
  await wait(50);
  if (document.activeElement && document.activeElement.id === 'steps-h') return fail('a pin that drew no panel pulled the focus to a later one');
  document.body.dataset.test = 'passed';
}, 0); });</script>`
	dir := t.TempDir()
	file := filepath.Join(dir, "page.html")
	if err := os.WriteFile(file, []byte(strings.Replace(string(page), "<head>", "<head>"+probe, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	browsertest.Browse(t, 4*time.Second, "390,844", "file://"+file)
}

// A step's output too long to draw whole is a chip whose viewer shows a
// bounded tree, never text: one level open, each list cut with how many
// more it leaves out, each long string cut, and its secrets masked, so no
// update of the page carries it whole. A short one shows inline, text
// that is a JSON object or list is its value, and other text is text.
func TestAStepsLongOutputIsCut(t *testing.T) {
	var big []any
	for i := range 20000 {
		big = append(big, map[string]any{"n": i, "token": "hunter2", "note": strings.Repeat("y", 5000)})
	}
	fs := facts(map[string]any{"big": big, "small": map[string]any{"a": 1, "b": []any{1, 2}}, "text": `{"entries": ["a", "b \"c\""]}`, "plain": "[WIP] not JSON"})
	if len(fs) != 4 {
		t.Fatalf("facts = %d, want 4", len(fs))
	}
	got := string(fs[0].Tree)
	if len(got) > 2*render.ValueMost || !strings.Contains(got, `class="jv jv-chip"`) || !strings.Contains(got, `data-open="1"`) ||
		!strings.Contains(got, "more not shown") || strings.Contains(got, strings.Repeat("y", 500)) {
		t.Errorf("the long output is not a chip of a bounded value: %d bytes, %.300s", len(got), got)
	}
	if shown := regexp.MustCompile(` data-v="[^"]*"`).ReplaceAllString(got, ""); strings.Contains(shown, "hunter2") {
		t.Errorf("the long output's line shows a secret: %.300s", shown)
	}
	if text := string(fs[1].Tree); fs[1].Name != "plain" || text != `<span class="jv jv-line">[WIP] not JSON</span>` {
		t.Errorf("text that is not JSON is not text: %+v", fs[1])
	}
	if text := string(fs[2].Tree); text != `<span class="jv jv-line">{&quot;a&quot;:1,&quot;b&quot;:[1,2]}</span>` {
		t.Errorf("the short output is not inline: %s", text)
	}
	if text := string(fs[3].Tree); !strings.Contains(text, `<span class="jv jv-line">{&quot;entries&quot;:[&quot;a&quot;,&quot;b \&quot;c\&quot;&quot;]}</span>`) {
		t.Errorf("text that is JSON is not its value: %s", text)
	}
}

// A step whose output is a JSON object or list shows it as the value
// component draws it, as its outputs show; any other output shows as
// text.
func TestAJSONOutputIsATree(t *testing.T) {
	design := &events.Design{Event: "design", Looprail: "demo", Steps: []events.DesignStep{{Step: "a", Kind: "shell"}, {Step: "b", Kind: "shell"}}}
	at := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	run, waits := runOf(design, &events.Run{Event: "run", State: events.RunRunning},
		&events.Step{Event: "step", Step: "a", Status: "passed", Loops: 1, Started: &at, Finished: &at, Output: ` {"entries": [{"path": "internal/front/web2/details.go", "note": "line one\nline two"}, {"path": "internal/front/web2/steps.go"}]}`},
		&events.Step{Event: "step", Step: "b", Status: "passed", Loops: 1, Started: &at, Finished: &at, Output: "{not json"})
	a := Build(Input{Run: run, Waits: waits, Now: at, Pin: "a"})
	if s := a.Steps; s == nil || s.Output != "" || !strings.Contains(string(s.OutputTree), `class="jv jv-chip"`) {
		t.Fatalf("the JSON output: %+v", a.Steps)
	}
	if html := part(t, a, "detail"); !strings.Contains(html, `<h4>Outputs</h4><button type="button" class="jv jv-chip"`) || strings.Contains(html, `class="lv-block">`) {
		t.Errorf("the JSON output is not drawn as a chip: %s", html)
	}
	b := Build(Input{Run: run, Waits: waits, Now: at, Pin: "b"})
	if s := b.Steps; s == nil || s.Output != "{not json" || s.OutputTree != "" {
		t.Errorf("the text output: %+v", b.Steps)
	}
}

// A wait step that waits shows its facts on the Steps panel and in the
// Now strip's list of waits, which is apart from what the run asks; the
// run bar says waiting while only waits are unsettled. Only a wait on
// until.signal that takes a signal offers Release… and Fail…; its
// settings show as the design writes them, a template as its text; and a
// settled wait says how it ended.
func TestAWaitShowsItsFactsAndOnlyASignalWaitOffersReleaseAndFail(t *testing.T) {
	at := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	design := &events.Design{Event: "design", Looprail: "w", Steps: []events.DesignStep{
		{Step: "ci", Kind: "wait", Wait: &events.DesignWait{Until: "api", Timeout: "90m",
			API: &events.DesignWaitAPI{URL: "https://ci.example/{{ env.BUILD }}", Method: "GET", Poll: "30s", MaxUnanswered: 5}}},
		{Step: "go", Kind: "wait", Wait: &events.DesignWait{Until: "signal"}},
		{Step: "ready", Kind: "wait", Wait: &events.DesignWait{Until: "file", Path: "out/ready"}},
	}}
	evs := []any{&events.Run{Event: "run", State: events.RunRunning}}
	for _, q := range []events.Question{
		{Step: "ci", Until: "api", API: &events.WaitAPI{Requests: 4, Status: 503, Unanswered: 2, MaxUnanswered: 5}},
		{Step: "go", Until: "signal", TakesSignal: true},
		{Step: "ready", Until: "file"},
	} {
		q.Event, q.ID, q.WaitingOn, q.Description, q.Since = "question", "w-"+q.Step, events.WaitingOnWait, "the "+q.Step, &at
		evs = append(evs, &events.Step{Event: "step", Step: q.Step, Status: model.Running, Loops: 1, Started: &at}, &q)
	}
	run, waits := runOf(design, evs...)
	now := at.Add(3 * time.Minute)
	v := Build(Input{Run: run, Waits: waits, Now: now})
	if v.RunBar.State != "st-waiting" || v.RunBar.Words != "waiting" || v.Needs != 0 || len(v.Now.Waits) != 3 {
		t.Fatalf("the run bar %s %s, needs %d, waits %+v", v.RunBar.State, v.RunBar.Words, v.Needs, v.Now.Waits)
	}
	if w := v.Now.Waits[0]; w.Name != "ci" || w.Words != "waiting for: the ci" || !strings.Contains(w.Facts, "last status 503 · 2 of 5 unanswered in a row") {
		t.Errorf("the Now strip's wait %+v", w)
	}
	for _, c := range []struct {
		pin    string
		signal bool
		facts  []string
	}{
		{"ci", false, []string{"until.api", "waited 3m", "4 requests sent", "last status 503", "2 of 5 unanswered in a row"}},
		{"go", true, []string{"until.signal", "waited 3m", "takes a signal: release or fail"}},
		{"ready", false, []string{"until.file", "waited 3m"}},
	} {
		v := Build(Input{Run: run, Waits: waits, Now: now, Pin: c.pin})
		if v.Steps == nil || v.Steps.Wait == nil {
			t.Fatalf("%s: no wait on the panel: %+v", c.pin, v.Steps)
		}
		for _, f := range c.facts {
			if !slices.Contains(v.Steps.Wait.Facts, f) {
				t.Errorf("%s: the facts %q have no %q", c.pin, v.Steps.Wait.Facts, f)
			}
		}
		html := part(t, v, "detail")
		release := strings.Contains(html, `class="btn lv-release" data-signal="`+c.pin+`">Release…</button>`)
		fail := strings.Contains(html, `class="btn lv-fail" data-signal="`+c.pin+`" data-fail>Fail…</button>`)
		if release != c.signal || fail != c.signal {
			t.Errorf("%s: Release %v and Fail %v, want %v", c.pin, release, fail, c.signal)
		}
	}
	config := Build(Input{Run: run, Waits: waits, Now: now, Pin: "ci"}).Steps.Config
	if !slices.Contains(config, Fact{Name: "api.url", Value: "https://ci.example/{{ env.BUILD }}"}) || !slices.Contains(config, Fact{Name: "timeout", Value: "90m"}) {
		t.Errorf("the wait's settings %+v", config)
	}
	end := at.Add(4 * time.Minute)
	run.Apply(&events.Step{Event: "step", Step: "ci", Status: model.Failed, Outcome: model.OutcomeTimedOut, Error: "timed out after 90m", Loops: 1, Started: &at, Finished: &end})
	run.Apply(&events.Step{Event: "step", Step: "ready", Status: model.Passed, Loops: 1, Started: &at, Finished: &end})
	for pin, want := range map[string]string{"ci": "it timed out", "ready": "its condition held"} {
		d := Build(Input{Run: run, Waits: waits, Now: end, Pin: pin}).Steps
		if d.Wait != nil || !slices.Contains(d.Facts, Fact{Name: "How it ended", Value: want}) {
			t.Errorf("%s once settled: wait %+v, facts %+v", pin, d.Wait, d.Facts)
		}
	}
}
