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
// time and the count of the notes, answers with what it dropped and warns
// of, and posts at most three times a turn.
func TestReportPostAnswersWithItsDropsAndWarnings(t *testing.T) {
	c, dir, now, _ := replayRun(t, "ci_fix", 186)
	report := map[string]any{"v": 2, "title": "Mending the build", "why": "All of it passed.", "marks": []any{map[string]any{"ref": "status", "tag": "urgent"}}, "scene": map[string]any{
		"places": []any{map[string]any{"label": "Reading the checks", "icon": "shell", "refs": []any{"status"}}},
	}}
	startTurn(t, dir, operator.TurnNote)
	if msg := c.fails("report.post", report); !strings.Contains(msg, "report") {
		t.Errorf("report.post in a note turn: %s", msg)
	}
	startTurn(t, dir, operator.TurnReport)
	var out reportPostOut
	c.call("report.post", report, &out)
	if len(out.Dropped) != 1 || !strings.Contains(out.Dropped[0], "watch is used") || len(out.Warnings) == 0 || out.Places != 1 || out.Marks != 1 || slices.Contains(out.OffPicture, "status") {
		t.Errorf("the answer %+v", out)
	}
	b, err := os.ReadFile(filepath.Join(dir, operator.Dir, "reports.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	rep, err := gen.Parse([]byte(strings.TrimSpace(string(b))))
	if err != nil || rep.Title != "Mending the build" || !rep.Posted.Equal(now.UTC()) || rep.Scene == nil || rep.Scene.Places[0].Refs[0] != "status" || rep.Drawn.IsZero() {
		t.Errorf("the saved report %+v, %v", rep, err)
	}
	c.call("report.post", report, &out)
	c.call("report.post", report, &out)
	if msg := c.fails("report.post", report); !strings.Contains(msg, "most a turn posts") {
		t.Errorf("a fourth post: %s", msg)
	}
}

// report.post refuses a why over its limit on a turn's first and second
// try, naming the excess and saving nothing, and saves it cut on the
// third. Each counts as a try, a report that fails its check too, and the
// count is the turn journal's, so a restarted tool server keeps it.
func TestReportPostRefusesThenCuts(t *testing.T) {
	c, dir, now, _ := replayRun(t, "ci_fix", 186)
	turn := startTurn(t, dir, operator.TurnReport)
	why := strings.Repeat("The checks wait on one flaky test. ", 8)
	report := map[string]any{"v": 2, "title": "The build waits on one flaky test", "why": why}
	n := len(strings.TrimSpace(why))
	if msg := c.fails("report.post", report); !strings.Contains(msg, "why: "+strconv.Itoa(n)+" characters, "+strconv.Itoa(n-gen.MaxWhy)+" over") || !strings.Contains(msg, "try 1 of 3") {
		t.Errorf("try 1: %s", msg)
	}
	c = connect(t, dir)
	c.srv.now = func() time.Time { return now }
	if msg := c.fails("report.post", map[string]any{"v": 3, "title": "The build waits on one flaky test"}); !strings.Contains(msg, "try 2 of 3 failed") {
		t.Errorf("try 2, a report of v 3 on a restarted server: %s", msg)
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
	if len(reps) != 1 || len(reps[0].Why) > gen.MaxWhy || !strings.HasSuffix(reps[0].Why, "test.") {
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

// A report that changes the scene within the redraw interval of the last
// that did is saved with that report's scene and its own words, and says
// when a redraw is allowed; after the interval, or with no limit, it
// redraws. A first scene after a report with none is never held.
func TestReportPostHoldsARedrawThatComesTooSoon(t *testing.T) {
	at := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	draft := &gen.Scene{Places: []gen.Place{{Label: "Drafting", Refs: []string{"draft"}}}}
	review := &gen.Scene{Places: []gen.Place{{Label: "Under review", Refs: []string{"review"}}}}
	first := gen.Report{V: gen.Version, Title: "a", Scene: draft, Posted: at, Drawn: at}
	for _, c := range []struct {
		name   string
		after  time.Duration
		every  time.Duration
		redraw bool
	}{{"2 min after", 2 * time.Minute, 3 * time.Minute, false}, {"3 min after", 3 * time.Minute, 3 * time.Minute, true},
		{"no limit", time.Second, 0, true}, {"1 min limit, 30 s after", 30 * time.Second, time.Minute, false}, {"1 min limit, 1 min after", time.Minute, time.Minute, true}} {
		rep := gen.Report{V: gen.Version, Title: "b", Why: "c", Scene: review, Marks: []gen.Mark{{Ref: "draft", Tag: gen.TagWatch}}}
		now := at.Add(c.after)
		held := redraw(&rep, &first, c.every, now)
		switch {
		case c.redraw && (held != "" || rep.Scene != review || !rep.Drawn.Equal(now)):
			t.Errorf("%s: held %q, %+v", c.name, held, rep)
		case !c.redraw && (!strings.Contains(held, "allowed in "+(c.every-c.after).String()) || rep.Scene != draft || rep.Title != "b" || len(rep.Marks) != 1 || !rep.Drawn.Equal(at)):
			t.Errorf("%s: held %q, %+v", c.name, held, rep)
		}
	}
	same := gen.Report{V: gen.Version, Title: "d", Scene: draft}
	if held := redraw(&same, &first, 3*time.Minute, at.Add(time.Minute)); held != "" || !same.Drawn.Equal(at) {
		t.Errorf("a revision on the same scene: %q, %+v", held, same)
	}
	none := gen.Report{V: gen.Version, Title: "e", Posted: at, Drawn: at}
	rep := gen.Report{V: gen.Version, Title: "f", Scene: draft}
	if held := redraw(&rep, &none, 3*time.Minute, at.Add(time.Minute)); held != "" || rep.Scene != draft {
		t.Errorf("a first scene after a report with none is held: %q", held)
	}
}
