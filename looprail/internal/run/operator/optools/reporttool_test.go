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
