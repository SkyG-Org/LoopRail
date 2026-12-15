package gen

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

func checkWith(t *testing.T, raw string, opts Options) Result {
	t.Helper()
	res, err := Check([]byte(raw), testRun(), opts)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// A title alone is a whole report.
func TestATitleAloneIsAReport(t *testing.T) {
	res := checkWith(t, `{"v": 1, "title": "Parts go through one at a time"}`, Options{Refuse: true})
	if res.Report.Title != "Parts go through one at a time" || len(res.Drops)+len(res.Warnings)+len(res.Refusals) > 0 {
		t.Errorf("a title alone: %+v", res)
	}
}

// Each key is kept as written.
func TestEachKeyIsKept(t *testing.T) {
	res := checkWith(t, `{"v": 1, "title": "Parts wait on one answer", "why": "The answer decides the way for every part.",
		"lens": "flow", "focus": "work[0]", "names": [{"ref": "work", "label": "each part"}],
		"marks": [{"ref": "request:q1", "tag": "do", "why": "answer first"}, {"ref": "gate@1", "tag": "risk", "why": "may send it back"}]}`, Options{Refuse: true})
	r := res.Report
	if len(res.Drops)+len(res.Refusals) > 0 || r.Why == "" || r.Lens != LensFlow || r.Focus != "work[0]" || len(r.Names) != 1 || len(r.Marks) != 2 || r.Marks[0].Tag != TagDo {
		t.Errorf("kept %+v, drops %q, refusals %q", r, res.Drops, res.Refusals)
	}
}

// Over a limit, a report is refused on the first and second try, naming
// the excess, and cut at the last sentence end on the third.
func TestOverALimitIsRefusedThenCut(t *testing.T) {
	why := strings.Repeat("Every part waits on the same answer. ", 7)
	raw := `{"v": 1, "title": "Parts wait", "why": "` + why + `"}`
	n := len(strings.TrimSpace(why))
	res := checkWith(t, raw, Options{Refuse: true})
	want := "why: " + strconv.Itoa(n) + " characters, " + strconv.Itoa(n-MaxWhy) + " over"
	if !strings.Contains(strings.Join(res.Refusals, "\n"), want) {
		t.Errorf("refusals %q, want %q", res.Refusals, want)
	}
	res = checkWith(t, raw, Options{})
	if len(res.Refusals) > 0 || len(res.Report.Why) > MaxWhy || !strings.HasSuffix(res.Report.Why, "answer.") {
		t.Errorf("the last try: why %q, refusals %q", res.Report.Why, res.Refusals)
	}
	for _, c := range []struct{ name, field string }{
		{"a mark's why", `"marks": [{"ref": "prepare", "tag": "watch", "why": "` + strings.Repeat("y", MaxMarkWhy+1) + `"}]`},
		{"a name's label", `"names": [{"ref": "prepare", "label": "` + strings.Repeat("y", MaxNameLabel+1) + `"}]`},
		{"a text", `"body": [{"el": "text", "md": "` + strings.Repeat("y", MaxText+1) + `"}]`},
		{"a note", `"body": [{"el": "section", "label": "x", "note": "` + strings.Repeat("y", MaxNote+1) + `"}]`},
		{"a callout", `"body": [{"el": "callout", "kind": "info", "md": "` + strings.Repeat("y", MaxCallout+1) + `"}]`},
		{"a title", `"title": "` + strings.Repeat("y", MaxTitle+1) + `"`},
	} {
		body := `{"v": 1, "title": "Parts wait", ` + c.field + `}`
		if c.name == "a title" {
			body = `{"v": 1, ` + c.field + `}`
		}
		if res := checkWith(t, body, Options{Refuse: true}); !strings.Contains(strings.Join(res.Refusals, "\n"), "1 over") {
			t.Errorf("%s: refusals %q", c.name, res.Refusals)
		}
	}
}

// A title that opens with the looprail's name is refused, and loses the
// name on the last try.
func TestATitleThatOpensWithTheNameIsRefused(t *testing.T) {
	raw := `{"v": 1, "title": "demo: parts wait on one answer"}`
	if res := checkWith(t, raw, Options{Refuse: true}); len(res.Refusals) != 1 {
		t.Errorf("refusals %q", res.Refusals)
	}
	if res := checkWith(t, raw, Options{}); res.Report.Title != "Parts wait on one answer" {
		t.Errorf("the last try: %q", res.Report.Title)
	}
	if res := checkWith(t, `{"v": 1, "title": "DEMO — été bloqué"}`, Options{}); res.Report.Title != "Été bloqué" {
		t.Errorf("the last try, before a wide letter: %q", res.Report.Title)
	}
	if res := checkWith(t, `{"v": 1, "title": "Demonstrating parts wait"}`, Options{Refuse: true}); len(res.Refusals) != 0 || res.Report.Title != "Demonstrating parts wait" {
		t.Errorf("a word the name only starts: refusals %q, title %q", res.Refusals, res.Report.Title)
	}
}

// What names no part of the run, or is one too many, is dropped with a
// line that says why; an unknown tag becomes watch.
func TestWhatTheKeysCannotTakeIsDropped(t *testing.T) {
	mark := `{"ref": "prepare", "tag": "watch", "why": "x"}`
	name := func(ref string) string { return `{"ref": "` + ref + `", "label": "x"}` }
	cases := []struct{ name, keys, drop string }{
		{"a mark on nothing", `"marks": [{"ref": "nowhere", "tag": "do"}]`, `"nowhere" is no step, item, round or request`},
		{"a mark on an input", `"marks": [{"ref": "input:parts", "tag": "do"}]`, `"input:parts" is no step`},
		{"a sixth mark", `"marks": [` + strings.Repeat(mark+",", 5) + mark + `]`, "at most 5 marks"},
		{"a seventh name", `"names": [` + strings.Join([]string{name("prepare"), name("work"), name("gate"), name("work/do"), name("work/verify"), name("work[0]"), name("work[1]")}, ",") + `]`, "at most 6 names"},
		{"a name on a request", `"names": [` + name("request:q1") + `]`, "is no step or item"},
		{"an unknown lens", `"lens": "graph"`, `"graph" is none of`},
		{"a focus on nothing", `"focus": "nowhere"`, "nowhere is no step"},
		{"a focus that does not fit", `"lens": "items", "focus": "prepare"`, "does not fit the lens items"},
		{"an unknown tag", `"marks": [{"ref": "prepare", "tag": "urgent"}]`, "watch is used"},
	}
	for _, c := range cases {
		res := checkWith(t, `{"v": 1, "title": "Parts wait", `+c.keys+`}`, Options{Refuse: true})
		if !strings.Contains(strings.Join(res.Drops, "\n"), c.drop) || len(res.Refusals) > 0 {
			t.Errorf("%s: drops %q, refusals %q", c.name, res.Drops, res.Refusals)
		}
	}
	res := checkWith(t, `{"v": 1, "title": "Parts wait", "marks": [{"ref": "prepare", "tag": "urgent"}]}`, Options{})
	if len(res.Report.Marks) != 1 || res.Report.Marks[0].Tag != TagWatch {
		t.Errorf("an unknown tag: %+v", res.Report.Marks)
	}
	res = checkWith(t, `{"v": 1, "title": "Parts wait", "lens": "items", "focus": "work[1]/do"}`, Options{})
	if res.Report.Focus != "work[1]/do" || len(res.Drops) > 0 {
		t.Errorf("a step of an item fits the items lens: %+v, %q", res.Report, res.Drops)
	}
}

// narratingRun is a run of an invented looprail, as a report shaped like
// those before the Gen view's fourth version narrates it.
func narratingRun() *model.Run {
	run := model.New()
	at := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	for _, ev := range []any{
		&events.Design{Event: "design", Looprail: "photo-archive", Description: "Archives the photos of each album.", Steps: []events.DesignStep{
			{Step: "scan-folders", Kind: "shell"},
			{Step: "resize", Kind: "agent", Needs: []string{"scan-folders"}},
			{Step: "upload", Kind: "shell", Needs: []string{"resize"}},
			{Step: "check-uploads", Kind: "shell-gate", Needs: []string{"upload"}, OnFail: "resize"},
		}},
		&events.Run{Event: "run", State: events.RunRunning, Operator: true},
		&events.Step{Event: "step", Step: "scan-folders", Status: "passed", Loops: 1, Started: &at, Finished: &at},
		&events.Step{Event: "step", Step: "resize", Status: "running", Loops: 1, Started: &at},
	} {
		run.Apply(ev)
	}
	return run
}

// A report that narrates the run, as the reports before this version did,
// draws the title refusal and the narration, sequence, ids and words
// warnings.
func TestANarratingReportIsWarnedOf(t *testing.T) {
	raw := `{"v": 1, "title": "photo-archive: resizing albums 3fa9c21e and 77be01d9",
		"why": "The run scanned the folders with scan-folders, then resize started on album #412 and it works through each album in turn now. Once resize has finished, upload follows and check-uploads checks each copy against the album list it read. After that the run ends and the albums are archived for good."}`
	res, err := Check([]byte(raw), narratingRun(), Options{Refuse: true})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(res.Refusals, "\n"), "title: it opens with \"photo-archive\"") {
		t.Errorf("no title refusal: %q", res.Refusals)
	}
	warns := strings.Join(res.Warnings, "\n")
	for _, want := range []string{"why has 3 sentences", "why names the steps", "why narrates", "ids with no gloss", "words, over 50"} {
		if !strings.Contains(warns, want) {
			t.Errorf("no warning %q in:\n%s", want, warns)
		}
	}
}

// A report that says what the last one said is warned of.
func TestTheSameReportIsWarnedOf(t *testing.T) {
	raw := `{"v": 1, "title": "Parts wait on one answer", "lens": "attention"}`
	first := checkWith(t, raw, Options{Refuse: true})
	last := first.Report
	last.Posted = time.Now()
	res := checkWith(t, raw, Options{Refuse: true, Last: &last})
	if !strings.Contains(strings.Join(res.Warnings, "\n"), "unchanged") {
		t.Errorf("warnings %q", res.Warnings)
	}
	if !first.Report.Same(last) || first.Report.Redraws(last) {
		t.Error("a report and the same report posted later differ")
	}
}

// The cut ends at the last sentence end inside the limit, else at a word
// with an ellipsis.
func TestCut(t *testing.T) {
	for _, c := range []struct {
		s    string
		most int
		want string
	}{
		{"One. Two three four.", 12, "One."},
		{"one two three four", 12, "one two…"},
		{"short", 10, "short"},
	} {
		if got := Cut(c.s, c.most); got != c.want {
			t.Errorf("Cut(%q, %d) = %q, want %q", c.s, c.most, got, c.want)
		}
	}
}
