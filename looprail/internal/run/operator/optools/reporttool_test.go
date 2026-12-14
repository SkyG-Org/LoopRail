package optools

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
	report := map[string]any{"v": 1, "title": "Mending the build", "body": []any{
		map[string]any{"el": "section", "label": "Reading", "ref": "status", "colour": "red"},
		map[string]any{"el": "steps", "of": ""},
		map[string]any{"el": "text", "md": "All of it passed."},
	}}
	startTurn(t, dir, operator.TurnNote)
	if msg := c.fails("report.post", report); !strings.Contains(msg, "report") {
		t.Errorf("report.post in a note turn: %s", msg)
	}
	startTurn(t, dir, operator.TurnReport)
	var out reportPostOut
	c.call("report.post", report, &out)
	if len(out.Dropped) != 1 || !strings.Contains(out.Dropped[0], "colour") || len(out.Warnings) != 2 || out.Components != 3 {
		t.Errorf("the answer %+v", out)
	}
	b, err := os.ReadFile(filepath.Join(dir, operator.Dir, "reports.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	rep, err := gen.Parse([]byte(strings.TrimSpace(string(b))))
	if err != nil || rep.Title != "Mending the build" || !rep.Posted.Equal(now.UTC()) || len(rep.Body) != 3 || rep.Body[0].Ref != "status" {
		t.Errorf("the saved report %+v, %v", rep, err)
	}
	c.call("report.post", report, &out)
	c.call("report.post", report, &out)
	if msg := c.fails("report.post", report); !strings.Contains(msg, "most a turn posts") {
		t.Errorf("a fourth post: %s", msg)
	}
}
