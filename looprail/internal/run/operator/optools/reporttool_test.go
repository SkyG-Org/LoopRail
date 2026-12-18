package optools

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/gen"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
)

// run.outline answers with this run alone, its folder's: the descriptions
// of its looprail, of each step and of each nested looprail, with the refs
// a report copies; a looprail step that passed is folded unless asked for.
func TestRunOutlineGivesThisRunsWords(t *testing.T) {
	c, _, _, _ := replayRun(t, "ci_fix", 186)
	var o gen.Outline
	c.call("run.outline", nil, &o)
	b, _ := json.Marshal(o)
	for _, want := range []string{`"looprail":"ci-fix"`, `"ref":"status"`, `"ref":"passing"`, `"sends_back_to":"fix"`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("the outline has no %s", want)
		}
	}
	if o.Description == "" || strings.Contains(string(b), `"ref":"checks[0]/list"`) {
		t.Errorf("the outline of an ended run: description %q, a passed looprail step unfolded", o.Description)
	}
	var whole gen.Outline
	c.call("run.outline", map[string]any{"all": true}, &whole)
	b, _ = json.Marshal(whole)
	for _, want := range []string{`"ref":"checks[0]/list"`, `"description":"Lists the checks to run."`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("the whole outline has no %s", want)
		}
	}
	if msg := c.fails("run.outline", map[string]any{"run": "another"}); msg == "" {
		t.Error("run.outline took the name of another run")
	}
}

// outlineBudget is the most a report turn's outline may take: half a tool
// result, so none is cut, and at about 3 bytes a token near 11,000 tokens,
// a ninth of the report turn's budget of 100,000 (oprun's reportTokens),
// which leaves the brief, the prompt and the post room.
const outlineBudget = 32 << 10

// foldedRefs are the refs an outline folds or leaves unlisted, which a
// report turn opens to see them.
func foldedRefs(steps []gen.OutlineStep) []string {
	var out []string
	for _, s := range steps {
		if s.Folded != "" || (s.Items != nil && s.Items.Unlisted > 0) {
			out = append(out, s.Ref)
		}
		out = append(out, foldedRefs(s.Steps)...)
		if s.Items == nil {
			continue
		}
		for _, it := range s.Items.List {
			if len(it.Steps) == 0 {
				out = append(out, it.Ref)
			}
			out = append(out, foldedRefs(it.Steps)...)
		}
	}
	return out
}

// On the deepest recorded runs, at every moment, the outline a report turn
// reads, and the outline with any one folded part opened, are whole and
// within outlineBudget.
func TestTheOutlineOfADeepRunFitsAReportTurn(t *testing.T) {
	for _, rec := range []struct {
		name  string
		lines int
	}{{"wave_tickets", 3777}, {"single_ticket", 2096}} {
		for at := 100; at < rec.lines+400; at += 400 {
			lines := min(at, rec.lines)
			c, _, _, _ := replayRun(t, rec.name, lines)
			fits := func(open []string) string {
				args := map[string]any{}
				if open != nil {
					args["open"] = open
				}
				text := c.text("run.outline", args)
				if strings.HasSuffix(text, cutResult) || len(text) > outlineBudget {
					t.Errorf("%s at line %d, open %v: the outline is %d bytes, over %d or cut", rec.name, lines, open, len(text), outlineBudget)
				}
				return text
			}
			var o gen.Outline
			if err := json.Unmarshal([]byte(fits(nil)), &o); err != nil {
				t.Fatalf("%s at line %d: %v", rec.name, lines, err)
			}
			for _, ref := range foldedRefs(o.Steps) {
				fits([]string{ref})
			}
		}
	}
}

// report.post works only in a report turn, saves what it keeps with the
// time, the count of the notes and its now as the page says it, answers
// with what it dropped and warns of and the live steps the page does not
// draw, and posts at most three times a turn.
func TestReportPostAnswersWithItsDropsAndWarnings(t *testing.T) {
	c, dir, now, _ := replayRun(t, "ci_fix", 186)
	report := map[string]any{"v": 3, "matters": "Whether main turns green.", "now": "Reading the checks of main", "because": "All of it passed.",
		"focus": map[string]any{"shape": "fact", "ref": "status", "value": "{clock:status}", "label": "reading the checks"}}
	startTurn(t, dir, operator.TurnNote)
	if msg := c.fails("report.post", report); !strings.Contains(msg, "report") {
		t.Errorf("report.post in a note turn: %s", msg)
	}
	startTurn(t, dir, operator.TurnReport)
	var out reportPostOut
	c.call("report.post", report, &out)
	if !strings.Contains(strings.Join(out.Warnings, "\n"), "focus has no why") || out.Shape != gen.ShapeFact || slices.Contains(out.OffPicture, "status") {
		t.Errorf("the answer %+v", out)
	}
	reps := savedReports(t, dir)
	if len(reps) != 1 || reps[0].Now != "Reading the checks of main" || !reps[0].Posted.Equal(now.UTC()) || reps[0].Focus == nil || reps[0].Focus.Ref != "status" ||
		reps[0].Drawn.IsZero() || reps[0].Said == "" || strings.Contains(reps[0].Said, "{") {
		t.Errorf("the saved report %+v", reps)
	}
	// A second report keeps what it leaves out of the last, and the last's
	// sentence among the earlier ones.
	c.call("report.post", map[string]any{"v": 3, "now": "Still reading the checks"}, &out)
	reps = savedReports(t, dir)
	if last := reps[len(reps)-1]; last.Matters != "Whether main turns green." || last.Focus == nil || last.Because != "" || len(last.Earlier) != 1 || last.Earlier[0].Now != "Reading the checks of main" ||
		!slices.Contains(out.Kept, "matters") {
		t.Errorf("the second report %+v, answer %+v", last, out)
	}
	c.call("report.post", report, &out)
	if msg := c.fails("report.post", report); !strings.Contains(msg, "most a turn posts") {
		t.Errorf("a fourth post: %s", msg)
	}
}

// report.post refuses what breaks a rule on a turn's first and second
// try, naming it and saving nothing, and saves it cut or dropped on the
// third. Each counts as a try, a report that fails its check too, and the
// count is the turn journal's, so a restarted tool server keeps it.
func TestReportPostRefusesThenCuts(t *testing.T) {
	c, dir, now, _ := replayRun(t, "ci_fix", 186)
	turn := startTurn(t, dir, operator.TurnReport)
	because := strings.Repeat("The checks wait on one flaky test. ", 8)
	report := map[string]any{"v": 3, "now": "The build waits on one flaky test", "because": because}
	n := len(strings.TrimSpace(because))
	if msg := c.fails("report.post", report); !strings.Contains(msg, "because: "+strconv.Itoa(n)+" characters, "+strconv.Itoa(n-gen.MaxBecause)+" over") || !strings.Contains(msg, "try 1 of 3") {
		t.Errorf("try 1: %s", msg)
	}
	c = connect(t, dir)
	c.srv.now = func() time.Time { return now }
	if msg := c.fails("report.post", map[string]any{"v": 3, "now": "The build waits on 1 flaky test"}); !strings.Contains(msg, "try 2 of 3") || !strings.Contains(msg, "types a number") {
		t.Errorf("try 2, a digit, on a restarted server: %s", msg)
	}
	if _, err := os.Stat(filepath.Join(dir, operator.Dir, "reports.jsonl")); err == nil {
		t.Error("a refused report was saved")
	}
	if es := journal(t, dir, turn); len(es) != 2 || es[0].Kind != operator.EntryReportRefused || es[1].Kind != operator.EntryReportRefused || len(es[1].Refused) == 0 {
		t.Errorf("the journal of the two tries: %+v", es)
	}
	var out reportPostOut
	c.call("report.post", report, &out)
	reps := savedReports(t, dir)
	if len(reps) != 1 || len(reps[0].Because) > gen.MaxBecause || !strings.HasSuffix(reps[0].Because, "test.") {
		t.Errorf("the third try saved %+v", reps)
	}
	if msg := c.fails("report.post", report); !strings.Contains(msg, "most a turn posts") {
		t.Errorf("a fourth try: %s", msg)
	}
}

func savedReports(t *testing.T, dir string) []gen.Report {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, operator.Dir, "reports.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var out []gen.Report
	for line := range strings.Lines(string(b)) {
		r, err := gen.Parse([]byte(line))
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

// A report that changes the picture within the redraw interval of the
// last that did is saved with that report's picture and its own words,
// and says when a redraw is allowed; after the interval, or with no
// limit, it redraws. A first picture after a report with none is never
// held.
func TestReportPostHoldsARedrawThatComesTooSoon(t *testing.T) {
	at := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	draft := &gen.Focus{Shape: gen.ShapeFact, Ref: "draft", Value: "{clock:draft}", Label: "drafting"}
	review := &gen.Focus{Shape: gen.ShapeFact, Ref: "review", Value: "{clock:review}", Label: "under review"}
	first := gen.Report{V: gen.Version, Now: "a", Focus: draft, Posted: at, Drawn: at}
	for _, c := range []struct {
		name   string
		after  time.Duration
		every  time.Duration
		redraw bool
	}{{"2 min after", 2 * time.Minute, 3 * time.Minute, false}, {"3 min after", 3 * time.Minute, 3 * time.Minute, true},
		{"no limit", time.Second, 0, true}, {"1 min limit, 30 s after", 30 * time.Second, time.Minute, false}, {"1 min limit, 1 min after", time.Minute, time.Minute, true}} {
		rep := gen.Report{V: gen.Version, Now: "b", Because: "c", Focus: review}
		now := at.Add(c.after)
		held := redraw(&rep, &first, c.every, now)
		switch {
		case c.redraw && (held != "" || rep.Focus != review || !rep.Drawn.Equal(now)):
			t.Errorf("%s: held %q, %+v", c.name, held, rep)
		case !c.redraw && (!strings.Contains(held, "allowed in "+(c.every-c.after).String()) || rep.Focus != draft || rep.Now != "b" || !rep.Drawn.Equal(at)):
			t.Errorf("%s: held %q, %+v", c.name, held, rep)
		}
	}
	same := gen.Report{V: gen.Version, Now: "d", Focus: draft}
	if held := redraw(&same, &first, 3*time.Minute, at.Add(time.Minute)); held != "" || !same.Drawn.Equal(at) {
		t.Errorf("a revision on the same picture: %q, %+v", held, same)
	}
	none := gen.Report{V: gen.Version, Now: "e", Posted: at}
	if redraw(&none, nil, 3*time.Minute, at); !none.Drawn.IsZero() {
		t.Errorf("a first report with no picture notes a redraw at %s", none.Drawn)
	}
	rep := gen.Report{V: gen.Version, Now: "f", Focus: draft}
	if held := redraw(&rep, &none, 3*time.Minute, at.Add(time.Minute)); held != "" || rep.Focus != draft {
		t.Errorf("a first picture after a report with none is held: %q", held)
	}
	cleared := gen.Report{V: gen.Version, Now: "e", Cleared: true}
	cleared.Carry(&first)
	if held := redraw(&cleared, &first, 3*time.Minute, at.Add(3*time.Minute)); held != "" || cleared.Focus != nil {
		t.Fatalf("a clear after the interval: held %q, %+v", held, cleared)
	}
	again := gen.Report{V: gen.Version, Now: "f", Focus: review}
	if held := redraw(&again, &cleared, 3*time.Minute, at.Add(4*time.Minute)); !strings.Contains(held, "cleared") || again.Focus != nil {
		t.Errorf("a picture a minute after a clear: held %q, %+v", held, again)
	}
	for _, c := range []struct {
		after time.Duration
		held  bool
	}{{time.Minute, true}, {3 * time.Minute, false}} {
		clear := gen.Report{V: gen.Version, Now: "g", Cleared: true}
		clear.Carry(&first)
		held := redraw(&clear, &first, 3*time.Minute, at.Add(c.after))
		if c.held && (held == "" || clear.Focus != draft) || !c.held && (held != "" || clear.Focus != nil) {
			t.Errorf("a picture cleared %s after: held %q, focus %+v", c.after, held, clear.Focus)
		}
	}
}
