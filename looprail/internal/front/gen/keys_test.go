package gen

import (
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/progress"
)

func refusals(res Result) string { return strings.Join(res.Refusals, "\n") }

// A sentence of now is a whole report, warned that it says nothing of
// what matters.
func TestNowAloneIsAReport(t *testing.T) {
	res := checkWith(t, `{"v": 3, "now": "Parts go through one at a time"}`, Options{Refuse: true})
	if res.Report.Now != "Parts go through one at a time" || res.Report.Focus != nil || len(res.Drops)+len(res.Refusals) > 0 ||
		len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "no matters") {
		t.Errorf("now alone: %+v", res)
	}
	if res := checkWith(t, `{"v": 3, "matters": "Whether the parts hold."}`, Options{Refuse: true}); !strings.Contains(refusals(res), "now: every report") {
		t.Errorf("no now: %q", res.Refusals)
	}
}

// A text over its limit is refused, then cut on the last try; a key of
// the scene format is warned of, and an unknown key dropped.
func TestOverALimitIsRefusedThenCut(t *testing.T) {
	long := strings.Repeat("Parts wait on one answer. ", 8)
	raw := `{"v": 3, "now": "` + long + `"}`
	if res := checkWith(t, raw, Options{Refuse: true}); !strings.Contains(refusals(res), "now: ") || !strings.Contains(refusals(res), "over its limit of 140") {
		t.Errorf("refusals %q", res.Refusals)
	}
	if res := checkWith(t, raw, Options{}); len(res.Report.Now) > MaxNow || !strings.HasSuffix(res.Report.Now, ".") || len(res.Refusals) > 0 {
		t.Errorf("cut to %q, refusals %q", res.Report.Now, res.Refusals)
	}
	res := checkWith(t, `{"v": 3, "now": "Waiting", "title": "Old", "lens": "x"}`, Options{Refuse: true})
	if !strings.Contains(strings.Join(res.Warnings, "\n"), `"title" is a key of the scene format`) || !strings.Contains(strings.Join(res.Drops, "\n"), `"lens"`) {
		t.Errorf("old and unknown keys: warnings %q, drops %q", res.Warnings, res.Drops)
	}
}

// The operator never types a state, count, clock or round: a digit
// outside a token, an id or backticks is refused; a count spelled out is
// warned of; a token is refused unless it is one of Tokens on a part of
// the run.
func TestTheOperatorTypesNoNumber(t *testing.T) {
	for _, now := range []string{"Part 2 of 5 is done", "Waited 10 minutes", "Review round 3", "On round-3", "Pass -3 failed", "Draft.2 is out", "Scaled x10", "The LRP-0046 draft waits", "Fixing #12b"} {
		res := checkWith(t, `{"v": 3, "now": "`+now+`"}`, Options{Refuse: true})
		if !strings.Contains(refusals(res), "types a number") {
			t.Errorf("%q: refusals %q", now, res.Refusals)
		}
		if res := checkWith(t, `{"v": 3, "now": "`+now+`"}`, Options{}); res.Report.Now != "" || len(res.Drops) == 0 {
			t.Errorf("%q on the last try: %+v", now, res)
		}
	}
	for _, now := range []string{"Part {count:work} is done after {clock:work}", "Fixing #123 in `v2.go`", "The `LRP-0046` draft waits", "Waiting on {waited:q1}"} {
		if res := checkWith(t, `{"v": 3, "now": "`+now+`"}`, Options{Refuse: true}); len(res.Refusals) > 0 || res.Report.Now != now {
			t.Errorf("%q: refusals %q", now, res.Refusals)
		}
	}
	if res := checkWith(t, `{"v": 3, "now": "Three of five parts are done"}`, Options{Refuse: true}); len(res.Refusals) > 0 || !strings.Contains(strings.Join(res.Warnings, "\n"), "spells out a count") {
		t.Errorf("a spelled count: %+v", res)
	}
	for tok, want := range map[string]string{
		"{speed:work}":           "none of the tokens",
		"{clock:nowhere}":        "names no step",
		"{left:work/do}":         "sends the run back",
		"{tools:prepare}":        "names no agent step",
		"{waited:q9}":            "no open request",
		"{count:work:finished}":  "takes no :finished",
		"{count:work:running}":   "",
		"{left:gate}":            "",
		"{silence:work/do}":      "",
		"{round:work[0]/do}":     "",
		"{waited:request:q1}":    "",
		"{files:work/do}":        "",
		"{tools:work[0]/do}":     "",
		"{clock:work[0]/verify}": "",
	} {
		res := checkWith(t, `{"v": 3, "now": "Now `+tok+`"}`, Options{Refuse: true})
		if got := refusals(res); want == "" && got != "" || want != "" && !strings.Contains(got, want) {
			t.Errorf("%s: refusals %q, want %q", tok, got, want)
		}
	}
}

// A note on a row of what asks a person needs that row open now, and a
// lean an option of its request with sure and why.
func TestANoteNeedsAnOpenRow(t *testing.T) {
	for note, want := range map[string]string{
		`{"ref": "request:q1", "crux": "Which way the parts go"}`:                               "",
		`{"ref": "request:q1", "lean": "left", "sure": "some", "why": "Short is enough here."}`: "",
		`{"ref": "request:q9", "crux": "Gone"}`:                                                 "no open request",
		`{"ref": "request:q1", "lean": "up", "sure": "some", "why": "Up."}`:                     `"up" is no option of request:q1, whose options are left, right`,
		`{"ref": "request:q1", "lean": "left"}`:                                                 "a lean needs sure",
		`{"ref": "request:q1", "lean": "left", "sure": "very", "why": "Yes."}`:                  "a lean needs sure",
		`{"ref": "fault:prepare", "crux": "It broke"}`:                                          "no step that failed",
		`{"ref": "stall:work/do", "crux": "Stuck"}`:                                             "is no live agent step",
		`{"ref": "gate", "crux": "Watch it"}`:                                                   "none of request",
	} {
		res := checkWith(t, `{"v": 3, "now": "Waiting", "attention": [`+note+`]}`, Options{Refuse: true})
		if got := refusals(res); want == "" && got != "" || want != "" && !strings.Contains(got, want) {
			t.Errorf("%s: refusals %q, want %q", note, got, want)
		}
	}
}

// A live agent step quiet past its quiet_ok is a row a note may name;
// one that wrote within it is not.
func TestAStallNoteNeedsAQuietStep(t *testing.T) {
	run := nestedRun()
	a := &Activity{}
	a.Add(1, Sign{Seq: 4, At: sceneAt.Add(10 * time.Second), Kind: SignCall, Block: "4", Tool: "Bash"})
	logs := func(string) *Activity { return a }
	at := func(d time.Duration) *progress.Snapshot {
		return progress.New(run, nil, sceneAt.Add(d), progress.Options{})
	}
	raw := `{"v": 3, "now": "Waiting", "agent": {"ref": "edition/langs/parts/write", "quiet_ok": "3m"}, "attention": [{"ref": "stall:edition/langs/parts/write", "crux": "It may wait on input"}]}`
	if res, _ := Check([]byte(raw), at(5*time.Minute), Options{Refuse: true, Logs: logs}); len(res.Refusals) > 0 || len(res.Report.Attention) != 1 {
		t.Errorf("quiet past its quiet_ok: %+v", res)
	}
	if res, _ := Check([]byte(raw), at(2*time.Minute), Options{Refuse: true, Logs: logs}); !strings.Contains(refusals(res), "not quiet past its quiet_ok of 3 min") {
		t.Errorf("within its quiet_ok: %q", res.Refusals)
	}
	if res, _ := Check([]byte(raw), at(5*time.Minute), Options{Refuse: true}); !strings.Contains(refusals(res), "no live agent step") {
		t.Errorf("with no logs: %q", res.Refusals)
	}
}

// What a report leaves out of matters, focus and the agent's ref, as and
// quiet_ok carries over from the last; nothing else does, and an agent of
// another step keeps none of the last one's.
func TestWhatCarriesOver(t *testing.T) {
	last := &Report{V: Version, Matters: "Whether the parts hold.", Now: "Old", Because: "Old because.", Focus: &Focus{Shape: ShapeFact, Ref: "work", Value: "{clock:work}", Label: "working"},
		Agent: &Agent{Ref: "work/do", As: "the maker", QuietOK: "4m", Doing: "Making."}, Attention: []Note{{Ref: "request:q1", Crux: "x"}}}
	r := Report{V: Version, Now: "New"}
	r.Carry(last)
	if r.Matters != last.Matters || r.Focus == nil || r.Focus.Ref != "work" || r.Agent == nil || r.Agent.As != "the maker" || r.Agent.QuietOK != "4m" ||
		r.Agent.Doing != "" || r.Because != "" || r.Attention != nil {
		t.Errorf("carried %+v, agent %+v", r, r.Agent)
	}
	r = Report{V: Version, Now: "New", Agent: &Agent{Ref: "gate"}}
	r.Carry(last)
	if r.Agent.As != "" || r.Agent.QuietOK != "" {
		t.Errorf("another step keeps %+v", r.Agent)
	}
	r = Report{V: Version, Now: "New", Cleared: true}
	r.Carry(last)
	if r.Focus != nil {
		t.Errorf("a cleared picture carried %+v", r.Focus)
	}
}

// A report that says what the last said is warned of.
func TestTheSameReportIsWarnedOf(t *testing.T) {
	raw := `{"v": 3, "now": "Parts wait", "matters": "Whether they hold."}`
	first := checkWith(t, raw, Options{Refuse: true})
	last := first.Report
	last.Posted = testAt
	res := checkWith(t, raw, Options{Refuse: true, Last: &last})
	if !strings.Contains(strings.Join(res.Warnings, "\n"), "unchanged") {
		t.Errorf("warnings %q", res.Warnings)
	}
}

// more names earlier pictures of this run, at most two, kept in the
// shelf.
func TestMoreNamesEarlierPictures(t *testing.T) {
	pics := []Focus{{Shape: ShapeItems, Of: "work", Noun: "part"}, {Shape: ShapeFork, Ref: "gate", Pass: "On.", Fail: "Back."}}
	res := checkWith(t, `{"v": 3, "now": "Waiting", "more": ["items:work"]}`, Options{Refuse: true, Pictures: pics})
	if len(res.Refusals) > 0 || len(res.Report.Shelf) != 1 || res.Report.Shelf[0].Of != "work" {
		t.Errorf("more: %+v", res)
	}
	res = checkWith(t, `{"v": 3, "now": "Waiting", "more": ["loop:gate"]}`, Options{Refuse: true, Pictures: pics})
	if !strings.Contains(refusals(res), "no picture of an earlier report") {
		t.Errorf("an unknown picture: %q", res.Refusals)
	}
	res = checkWith(t, `{"v": 3, "now": "Waiting", "more": ["items:work", "fork:gate", "items:work"]}`, Options{Refuse: true, Pictures: pics})
	if !strings.Contains(refusals(res), "3 pictures, over the limit of 2") {
		t.Errorf("three more: %q", res.Refusals)
	}
}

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
