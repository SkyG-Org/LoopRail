package gen

import (
	"strings"
	"testing"
	"time"
)

// agentLog is an invented agent step's log: a thought in two pieces, a
// message, an open call, and an edit.
func agentLog() *Activity {
	a := &Activity{}
	for _, s := range []Sign{
		{Seq: 10, At: testAt.Add(5 * time.Second), Kind: SignThought, Block: "10", Text: "Reading the parser "},
		{Seq: 11, At: testAt.Add(6 * time.Second), Kind: SignThought, Block: "10", Text: "first."},
		{Seq: 13, At: testAt.Add(20 * time.Second), Kind: SignMessage, Block: "13", Text: "{\"not\": \"a line\"}"},
		{Seq: 14, At: testAt.Add(25 * time.Second), Kind: SignMessage, Block: "14", Text: "I will split the step in two."},
		{Seq: 15, At: testAt.Add(26 * time.Second), Kind: SignFile, Path: "x.go", Edited: true},
		{Seq: 16, At: testAt.Add(27 * time.Second), Kind: SignCall, Block: "16", Tool: "Bash"},
	} {
		a.Add(1, s)
	}
	return a
}

// A step's log is read whole: a thought in pieces is one quote, a pin of
// any of its records finds it, a JSON blob is no quote, the open call is
// known, and the pulse turns amber past its typical gap, at least 90 s.
func TestTheLogOfAnAgentStep(t *testing.T) {
	a := agentLog()
	if len(a.Quotes) != 3 || a.Quotes[0].Text != "Reading the parser first." || a.Notes != 3 || a.Calls != 1 || len(a.Files) != 1 {
		t.Fatalf("read %+v", a)
	}
	if q := a.Find(11); q == nil || q.Seq() != 10 {
		t.Errorf("a pin of the second piece finds %+v", q)
	}
	if a.Find(15) != nil {
		t.Error("a file record is a quote")
	}
	if n := a.Newest(); n == nil || n.Seq() != 14 {
		t.Errorf("the newest quote is %+v", n)
	}
	if c := a.OpenCall(); c == nil || c.Tool != "Bash" {
		t.Errorf("the open call is %+v", c)
	}
	if q := a.Quiet(testAt.Add(2*time.Minute), testAt); q != 93*time.Second {
		t.Errorf("quiet for %s", q)
	}
	if am := a.Amber(testAt); am != MinQuiet {
		t.Errorf("amber past %s", am)
	}
	// Silent counts only inside a call with no result, or before any record.
	if s := a.Silent(testAt.Add(2*time.Minute), testAt); s != 93*time.Second {
		t.Errorf("silent inside its call for %s", s)
	}
	if s := (*Activity)(nil).Silent(testAt.Add(2*time.Minute), testAt); s != 2*time.Minute {
		t.Errorf("silent with no record for %s", s)
	}
	a.Add(1, Sign{Seq: 17, At: testAt.Add(30 * time.Second), Kind: SignResult, Block: "16"})
	if s := a.Silent(testAt.Add(10*time.Minute), testAt); s != 0 || a.OpenCall() != nil {
		t.Errorf("past its call's result, silent for %s", s)
	}
	// Two calls side by side: the result of the first leaves the second
	// open, so the step stays silent from its newest record.
	a.Add(1, Sign{Seq: 18, At: testAt.Add(31 * time.Second), Kind: SignCall, Block: "18", Tool: "Read"})
	a.Add(1, Sign{Seq: 19, At: testAt.Add(32 * time.Second), Kind: SignCall, Block: "19", Tool: "Bash"})
	a.Add(1, Sign{Seq: 20, At: testAt.Add(33 * time.Second), Kind: SignResult, Block: "18"})
	if s, c := a.Silent(testAt.Add(10*time.Minute), testAt), a.OpenCall(); s != 10*time.Minute-33*time.Second || c == nil || c.Tool != "Bash" {
		t.Errorf("a call left open beside another: silent for %s, open %+v", s, c)
	}
	a.Add(1, Sign{Seq: 21, At: testAt.Add(34 * time.Second), Kind: SignResult, Block: "19"})
	if s := a.Silent(testAt.Add(10*time.Minute), testAt); s != 0 {
		t.Errorf("past both results, silent for %s", s)
	}
	a.Add(2, Sign{Seq: 40, At: testAt.Add(5 * time.Minute), Kind: SignThought, Block: "40", Text: "Again."})
	if len(a.Quotes) != 1 || a.Before != 29*time.Second || a.Loop != 2 {
		t.Errorf("a later round starts again: %+v", a)
	}
	for s, want := range map[string]bool{"Reading.": true, "`go test` passes": true, "{\"a\":1}": false, "[1, 2]": false, "and then": false} {
		if Quotable(s) != want {
			t.Errorf("Quotable(%q) = %v", s, !want)
		}
	}
}

// The agent part names an agent step, its name, its quiet_ok from 1 to 15
// minutes, its plan with the part it is on, and a pin of a thought or a
// message of that step.
func TestTheAgentPart(t *testing.T) {
	a := agentLog()
	logs := func(key string) *Activity {
		if key == "work[0]/do" {
			return a
		}
		return nil
	}
	ok := `{"v": 3, "now": "Making the change", "agent": {"ref": "work/do", "as": "the maker", "doing": "Splitting the step.", "next": "Then {round:work/do} checks.",
		"quiet_ok": "4m", "plan": ["read", "write", "test"], "at": 1, "pin": {"seq": 11, "because": "Its plan."}}}`
	res := checkWith(t, ok, Options{Refuse: true, Logs: logs})
	if ag := res.Report.Agent; len(res.Refusals)+len(res.Drops) > 0 || ag == nil || ag.As != "the maker" || ag.QuietFor() != 4*time.Minute || ag.At != 1 || ag.Pin == nil || ag.Pin.Ref != "work/do" {
		t.Fatalf("kept %+v, refusals %q, drops %q", res.Report.Agent, res.Refusals, res.Drops)
	}
	for agent, want := range map[string]string{
		`{"ref": "prepare"}`: "prepare is no agent step",
		`{"ref": "work/do", "as": "the maker of all the parts"}`: "agent.as: 26 characters",
		`{"ref": "work/do", "quiet_ok": "30m"}`:                  "no time from 1m to 15m",
		`{"ref": "work/do", "quiet_ok": "20s"}`:                  "no time from 1m to 15m",
		`{"ref": "work/do", "plan": ["one"]}`:                    "agent.plan",
		`{"ref": "work/do", "plan": ["a", "b"], "at": 2}`:        "agent.at",
		`{"ref": "work/do", "pin": {"seq": 15, "because": "x"}}`: "15 is no thought or message",
		`{"ref": "work/do", "pin": {"seq": 11}}`:                 "say why this line is the news",
	} {
		res := checkWith(t, `{"v": 3, "now": "Making", "agent": `+agent+`}`, Options{Refuse: true, Logs: logs})
		if !strings.Contains(refusals(res), want) {
			t.Errorf("%s: refusals %q, want %q", agent, res.Refusals, want)
		}
	}
	// The pin names the last report's agent step when this one names none.
	last := &Report{Agent: &Agent{Ref: "work/do"}}
	if res := checkWith(t, `{"v": 3, "now": "Making", "agent": {"pin": {"seq": 14, "because": "Its plan."}}}`, Options{Refuse: true, Logs: logs, Last: last}); len(res.Refusals) > 0 {
		t.Errorf("a pin of the carried agent step: %q", res.Refusals)
	}
}

// The agent card shows the live agent step the report names, else the
// longest running.
func TestTheAgentCardsStep(t *testing.T) {
	snap := snapOf(nestedRun())
	if l, ok := AgentOf(snap, ""); !ok || l.Node.Key != "edition/langs[0]/parts[0]/write" {
		t.Errorf("by rule: %v %v", l.Node, ok)
	}
	if l, ok := AgentOf(snap, "edition/langs[1]/parts[1]/write"); !ok || l.Node.Key != "edition/langs[1]/parts[1]/write" {
		t.Errorf("named: %v", l.Node.Key)
	}
	if _, ok := AgentOf(snapOf(runFrom(nestedDesign())), ""); ok {
		t.Error("a run with no live agent step has one")
	}
}
