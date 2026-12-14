package web

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// The page's snapshot is the model's run: where it is, its steps, what it
// asks and its limits.
func TestTheSnapshotIsTheRunTheEventsTell(t *testing.T) {
	dir := t.TempDir()
	a := attachTo(t, dir)
	now := time.Now().UTC()
	a.feed(t,
		events.Run{Event: "run", State: events.RunRunning, Dir: dir, Logs: "logs", Checkpoint: "checkpoint.json", Controls: true,
			Inputs: map[string]map[string]any{"": {"count": 3}}},
		events.Step{Event: "step", Step: "write", Status: "passed", Loops: 1, Started: &now, Finished: &now, Output: "wrote"},
		events.Step{Event: "step", Step: "checks[1]/probe", Status: "running", Loops: 1, Started: &now},
		events.Step{Event: "step", Step: "approve", Status: "running", Loops: 1, Started: &now},
		events.Question{Event: "question", ID: "q1", Step: "approve", Ask: "Ship it?"},
		events.Limits{Event: "limits", Limits: map[string]events.Limit{"shell": {Max: 2, InUse: 1}}},
	)
	snap := a.snapshot(t)
	run := snap["run"].(map[string]any)
	if run["dir"] != dir || run["checkpoint"] != filepath.Join(dir, "checkpoint.json") || run["state"] != "running" || run["controls"] != true {
		t.Errorf("the snapshot's run %v", run)
	}
	if in := run["inputs"].(map[string]any)[""].(map[string]any); in["count"] != float64(3) {
		t.Errorf("the run's inputs %v", run["inputs"])
	}
	s := steps(snap)
	if s["write"]["status"] != "passed" || s["write"]["output"] != "wrote" || s["approve"]["status"] != "running" ||
		s["checks[1]/probe"]["path"] != "checks/probe" {
		t.Errorf("the snapshot's steps %v", s)
	}
	reqs := snap["requests"].([]any)
	if len(reqs) != 1 {
		t.Fatalf("the snapshot's requests %v", reqs)
	}
	if q := reqs[0].(map[string]any); q["id"] != "q1" || q["kind"] != "question" || q["path"] != "approve" || q["ask"] != "Ship it?" {
		t.Errorf("the question %v", q)
	}
	if l := snap["limits"].(map[string]any)["shell"].(map[string]any); l["max"] != float64(2) || l["in_use"] != float64(1) {
		t.Errorf("the limits %v", snap["limits"])
	}
}

// A wait step waiting on its condition is no request: its step view says
// what it waits for and since when, and a run that waits only on it is
// idle (LRP-0041).
func TestAWaitIsShownOnItsStepNotAsARequest(t *testing.T) {
	dir := t.TempDir()
	a := attachTo(t, dir)
	now := time.Now().UTC()
	a.feed(t,
		events.Run{Event: "run", State: events.RunRunning, Dir: dir},
		events.Step{Event: "step", Step: "ready", Status: "running", Loops: 1, Started: &now},
		events.Question{Event: "question", ID: "w1", Step: "ready", WaitingOn: events.WaitingOnWait, Description: "the build is out",
			Until: "file", Since: &now},
	)
	snap := a.snapshot(t)
	if reqs, _ := snap["requests"].([]any); len(reqs) != 0 {
		t.Errorf("the snapshot's requests %v", reqs)
	}
	w, _ := steps(snap)["ready"]["wait"].(map[string]any)
	if w["description"] != "the build is out" || w["until"] != "file" || w["since"] == nil {
		t.Errorf("the step's wait %v", w)
	}
	if run := snap["run"].(map[string]any); run["state"] != "running" || run["idle"] != true {
		t.Errorf("the snapshot's run %v", run)
	}
	a.feed(t, events.Closed{Event: "closed", ID: "w1"})
	snap = a.snapshot(t)
	if w := steps(snap)["ready"]["wait"]; w != nil || snap["run"].(map[string]any)["idle"] != nil {
		t.Errorf("the wait %v and run %v after it closed", w, snap["run"])
	}
}

// A wait's view carries what every front end says of it, as an api wait's
// last status and unanswered requests, and the step a signal names only
// on a wait on until.signal that takes one (LRP-0044).
func TestAWaitsViewSaysItsFactsAndWhetherItTakesASignal(t *testing.T) {
	dir := t.TempDir()
	a := attachTo(t, dir)
	now := time.Now().UTC()
	a.feed(t,
		events.Run{Event: "run", State: events.RunRunning, Dir: dir},
		events.Step{Event: "step", Step: "ci", Status: "running", Loops: 1, Started: &now},
		events.Question{Event: "question", ID: "w1", Step: "ci", WaitingOn: events.WaitingOnWait, Description: "the CI build", Until: "api", Since: &now,
			Attempt: 1, Attempts: 1, API: &events.WaitAPI{Requests: 4, Status: 503, Unanswered: 2, MaxUnanswered: 5}},
		events.Step{Event: "step", Step: "deploy", Status: "running", Loops: 1, Started: &now},
		events.Question{Event: "question", ID: "w2", Step: "deploy", WaitingOn: events.WaitingOnWait, Description: "a go", Until: "signal", Since: &now,
			TakesSignal: true},
	)
	all := steps(a.snapshot(t))
	ci, _ := all["ci"]["wait"].(map[string]any)
	facts := fmt.Sprint(ci["facts"])
	if !strings.Contains(facts, "last status 503") || !strings.Contains(facts, "2 of 5 unanswered in a row") || ci["signal"] != nil {
		t.Errorf("the api wait %v", ci)
	}
	deploy, _ := all["deploy"]["wait"].(map[string]any)
	if deploy["signal"] != "deploy" || !strings.Contains(fmt.Sprint(deploy["facts"]), "takes a signal: release or fail") {
		t.Errorf("the signal wait %v", deploy)
	}
}

// A wait's words move with the time, and its view says when they changed,
// so the page gets its step again then and only then.
func TestAWaitsWordsAreRetimed(t *testing.T) {
	at := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	until := at.Add(90 * time.Minute)
	v := waitOf(&model.Wait{Step: "ready", Until: "file", Since: &at, Timeout: "90m", TimeoutAt: &until}, at.Add(time.Minute))
	if v.Waited != "1m" || v.Left != "1h29m" {
		t.Errorf("waited %q, left %q", v.Waited, v.Left)
	}
	if !v.retime(at.Add(2*time.Minute)) || v.Left != "1h28m" || v.retime(at.Add(2*time.Minute)) {
		t.Errorf("retimed to %q left, %q waited", v.Left, v.Waited)
	}
}

// Each message the page gets goes out once, when what it shows changed.
func TestAMessageGoesOutWhenWhatItShowsChanged(t *testing.T) {
	dir := t.TempDir()
	a := attachTo(t, dir)
	page := a.page()
	run := events.Run{Event: "run", State: events.RunRunning, Dir: dir}
	a.feed(t, run, run, events.Step{Event: "step", Step: "write", Status: "running", Loops: 1})
	a.feed(t, events.Question{Event: "question", ID: "q1", Step: "write", Ask: "Go on?"}, events.Closed{Event: "closed", ID: "q1"})
	var kinds []string
	for _, m := range heard(t, page) {
		kinds = append(kinds, m.Type)
	}
	if want := []string{"run", "step", "request", "closed"}; !slices.Equal(kinds, want) {
		t.Errorf("the page heard %v, want %v", kinds, want)
	}
}

// A step's lines come from its log folder, and a run it made before keeps
// the lines it wrote and the decision the run made about it.
func TestAStepsRunsKeepTheirLines(t *testing.T) {
	dir := t.TempDir()
	a := attachTo(t, dir)
	l, err := logs.Open(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	first, second := time.Now().UTC(), time.Now().UTC().Add(time.Second)
	a.feed(t, events.Run{Event: "run", State: events.RunRunning, Dir: dir},
		events.Step{Event: "step", Step: "code", Status: "running", Loops: 1, Started: &first, Log: "logs/0001/code~1"})
	try := l.Step("code", 1, nil, nil)
	try.Write(logs.Entry{Source: logs.SourceAgent, Kind: logs.KindCall, Text: "read go.mod"})
	try.Close()
	a.w.Sync()
	a.feed(t, events.Step{Event: "step", Step: "code", Status: "failed", Loops: 1, Error: "exit 1\nmore", Started: &first, Finished: &first},
		events.Step{Event: "step", Step: "code", Status: "running", Loops: 1, Retry: 1, Started: &second})
	l.Close()
	code := steps(a.snapshot(t))["code"]
	attempts, _ := code["attempts"].([]any)
	if len(attempts) != 1 {
		t.Fatalf("code's attempts %v", code["attempts"])
	}
	past := fmt.Sprint(attempts[0].(map[string]any)["recent"])
	if !strings.Contains(past, "call: read go.mod") || !strings.Contains(past, "failed: exit 1") || strings.Contains(past, "more") {
		t.Errorf("the failed run's lines %s", past)
	}
	if now := fmt.Sprint(code["recent"]); !strings.Contains(now, "retried by a person: retry 1") || strings.Contains(now, "read go.mod") {
		t.Errorf("the retry's lines %s", now)
	}
	if recs, _ := a.snapshot(t)["records"].([]any); len(recs) != 1 {
		t.Errorf("the snapshot's records %v", recs)
	}
}

// A for_each step's items are named by their values, and timed from the
// first line each wrote to its end.
func TestItemsAreNamedAndTimedFromTheirLines(t *testing.T) {
	dir := t.TempDir()
	a := attachTo(t, dir)
	l, err := logs.Open(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	now := time.Now().UTC()
	a.feed(t, events.Step{Event: "step", Step: "each", Status: "running", Loops: 1, Started: &now},
		events.Step{Event: "step", Step: "each", Item: ptr(0), Status: "running", Loops: 1, Label: `"a"`},
		events.Step{Event: "step", Step: "each", Item: ptr(1), Status: "running", Loops: 1, Label: `"b"`, OutputLog: "steps/each/1/items/1/output.log"})
	l.Step("each", 1, ptr(1), nil).Write(logs.Entry{Source: logs.SourceShell, Kind: logs.KindCall, Text: "probe b"})
	a.w.Sync()
	end := time.Now().UTC().Add(time.Minute)
	a.feed(t, events.Step{Event: "step", Step: "each", Item: ptr(1), Status: "passed", Loops: 1, Finished: &end})
	each := steps(a.snapshot(t))["each"]
	if fmt.Sprint(each["labels"]) != `["a" "b"]` {
		t.Errorf("the labels %v", each["labels"])
	}
	begun, _ := each["begun"].(map[string]any)
	items, _ := each["items"].([]any)
	if begun["1"] == nil || begun["0"] != nil || len(items) != 2 {
		t.Fatalf("each's items %v, begun %v", items, begun)
	}
	if b := items[1].(map[string]any); b["ended"] == nil || items[0].(map[string]any)["ended"] != nil {
		t.Errorf("the items' ends %v", items)
	}
	if lines, _ := each["lines"].(map[string]any); !strings.Contains(fmt.Sprint(lines["1"]), "probe b") {
		t.Errorf("each's lines by item %v", each["lines"])
	}
}

// A shell step's output comes from its output.log, a line at a time, and
// not from the output records of the same command too.
func TestAShellStepsOutputComesFromItsOutputLog(t *testing.T) {
	dir := t.TempDir()
	a := attachTo(t, dir)
	unit := filepath.Join(dir, "steps", "build", "1")
	if err := os.MkdirAll(unit, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(unit, "output.log"), []byte("compiling\nFAIL x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	started := time.Now().UTC().Add(-time.Minute)
	a.feed(t, events.Step{Event: "step", Step: "build", Status: "running", Loops: 1, Started: &started, OutputLog: "steps/build/1/output.log"})
	a.w.Sync()
	l, err := logs.Open(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	l.Step("build", 1, nil, nil).Write(logs.Entry{Source: logs.SourceShell, Kind: logs.KindOutput, Text: "FAIL x\n"})
	l.Close()
	waitfor.WaitFor(t, "build's output lines", func() bool {
		a.w.Sync()
		a.w.mu.Lock()
		defer a.w.mu.Unlock()
		return len(a.w.stepNow("build").Recent) >= 2
	})
	a.w.Sync()
	a.w.mu.Lock()
	recent := slices.Clone(a.w.stepNow("build").Recent)
	a.w.mu.Unlock()
	var texts []string
	for _, l := range recent {
		texts = append(texts, l.Kind+": "+l.Text)
	}
	if want := []string{"log: compiling", "log: FAIL x"}; !slices.Equal(texts, want) {
		t.Errorf("build's lines %q, want %q", texts, want)
	}
}

// A shell step's output.log keeps no times, so each of its lines comes
// after the command whose "$ " line is before it and before the next,
// however late the page knows or reads it, and the page hears them so.
func TestAShellStepsOutputFollowsItsCommand(t *testing.T) {
	dir := t.TempDir()
	a := attachTo(t, dir)
	page := a.page()
	started := time.Now().UTC().Add(-time.Minute)
	a.feed(t, events.Step{Event: "step", Step: "build", Status: "running", Loops: 1, Started: &started})
	l, err := logs.Open(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	build := l.Step("build", 1, nil, nil)
	build.Start(logs.Entry{Source: logs.SourceShell, Kind: logs.KindCall, Text: "make"})
	build.Start(logs.Entry{Source: logs.SourceShell, Kind: logs.KindCall, Text: "make test"})
	l.Close()
	a.w.Sync()
	unit := filepath.Join(dir, "steps", "build", "1")
	if err := os.MkdirAll(unit, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(unit, "output.log"), []byte("$ make\ncompiling\n$ make test\nok\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.feed(t, events.Step{Event: "step", Step: "build", Status: "running", Loops: 1, Started: &started, OutputLog: "steps/build/1/output.log"})
	a.w.Sync()
	a.w.Sync()
	want := []string{"command: make", "log: $ make", "log: compiling", "command: make test", "log: $ make test", "log: ok"}
	a.w.mu.Lock()
	var shown []string
	for _, l := range a.w.stepNow("build").Recent {
		shown = append(shown, l.Kind+": "+l.Text)
	}
	a.w.mu.Unlock()
	if !slices.Equal(shown, want) {
		t.Errorf("build's lines %q, want %q", shown, want)
	}
	var live []string
	for _, m := range heard(t, page) {
		if m.Type == "live" && m.Name == "build" {
			live = append(live, m.Line.Kind+": "+m.Line.Text)
		}
	}
	if !slices.Equal(live, want) {
		t.Errorf("the page heard build's lines %q, want %q", live, want)
	}
}

// The output records a page heard before it knew a step's output.log are
// what the output.log holds, so they give way to it.
func TestOutputRecordsGiveWayToTheOutputLog(t *testing.T) {
	dir := t.TempDir()
	a := attachTo(t, dir)
	l, err := logs.Open(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	l.Step("build", 1, nil, nil).Write(logs.Entry{Source: logs.SourceShell, Kind: logs.KindOutput, Text: "FAIL x\n"})
	l.Close()
	started := time.Now().UTC().Add(-time.Minute)
	a.feed(t, events.Step{Event: "step", Step: "build", Status: "running", Loops: 1, Started: &started})
	a.w.Sync()
	if got := fmt.Sprint(a.w.stepNow("build").Recent); !strings.Contains(got, "FAIL x") {
		t.Fatalf("build's lines before its output.log is known %s", got)
	}
	unit := filepath.Join(dir, "steps", "build", "1")
	if err := os.MkdirAll(unit, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(unit, "output.log"), []byte("FAIL x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	finished := time.Now().UTC()
	a.feed(t, events.Step{Event: "step", Step: "build", Status: "failed", Loops: 1, Error: "exit 1", Started: &started, Finished: &finished,
		OutputLog: "steps/build/1/output.log"})
	a.w.Sync()
	var texts []string
	for _, l := range a.w.stepNow("build").Recent {
		texts = append(texts, l.Kind+": "+l.Text)
	}
	if want := []string{"log: FAIL x", "decision: failed: exit 1"}; !slices.Equal(texts, want) {
		t.Errorf("build's lines %q, want %q", texts, want)
	}
}

// The run's end reaches the page as the page ends: its exit and verdict,
// and how to continue a run that stopped with its checkpoint.
func TestTheEndSaysHowTheRunEnded(t *testing.T) {
	dir := t.TempDir()
	a := attachTo(t, dir)
	a.w.flushWait = 0
	a.feed(t, events.Run{Event: "run", State: events.RunRunning, Dir: dir, Controls: true, Pause: "paused"},
		events.Run{Event: "run", State: events.RunDone, Dir: dir, Resume: "looprail runs resume x"}, events.Done{Event: "done", Exit: 130})
	if exit, ok := a.w.Exit(); !ok || exit != 130 {
		t.Errorf("the exit %d, %v", exit, ok)
	}
	if run := a.snapshot(t)["run"].(map[string]any); run["state"] != "running" {
		t.Errorf("the page ended before it was told: %v", run)
	}
	a.w.Done(130)
	run := a.snapshot(t)["run"].(map[string]any)
	if run["state"] != "done" || run["exit"] != float64(130) || run["end"] != "failed" || run["verdict"] != "the run stopped" || run["resume"] != "looprail runs resume x" ||
		run["controls"] != nil || run["pause"] != nil {
		t.Errorf("the page's end %v", run)
	}
}

// The page is told how the run ended from the done event's end, never from
// its exit alone, and from the exit for a producer that sends no end.
func TestTheEndNamesHowTheRunEnded(t *testing.T) {
	for _, c := range []struct {
		exit         int
		end          string
		want, reason string
	}{
		{0, "passed", "passed", "every step passed or was skipped"},
		{1, "failed", "failed", "a step failed"},
		{1, "cancelled", "cancelled", "a signal or its client stopped it"},
		{130, "cancelled", "cancelled", "a signal or its client stopped it"},
		{1, "interrupted", "interrupted", "its server went away"},
		{0, "", "passed", "every step passed or was skipped"},
		{2, "", "failed", "the run could not start"},
	} {
		dir := t.TempDir()
		a := attachTo(t, dir)
		a.w.flushWait = 0
		a.feed(t, events.Run{Event: "run", State: events.RunRunning, Dir: dir}, events.Done{Event: "done", Exit: c.exit, End: c.end})
		a.w.Done(c.exit)
		run := a.snapshot(t)["run"].(map[string]any)
		if run["end"] != c.want || run["verdict"] != c.reason {
			t.Errorf("exit %d, end %q: the page's end %v, %v, want %s, %s", c.exit, c.end, run["end"], run["verdict"], c.want, c.reason)
		}
	}
}

// The run's outputs, which the done event carries, reach the page with its
// end, and the server hands them to the terminal that started the run.
func TestTheEndCarriesTheRunsOutputs(t *testing.T) {
	dir := t.TempDir()
	a := attachTo(t, dir)
	a.w.flushWait = 0
	a.feed(t, events.Run{Event: "run", State: events.RunRunning, Dir: dir},
		events.Done{Event: "done", Exit: 1, Outputs: map[string]any{"artifact": "out/app"}})
	a.w.Done(1)
	run := a.snapshot(t)["run"].(map[string]any)
	if got, _ := run["outputs"].(map[string]any); len(got) != 1 || got["artifact"] != "out/app" {
		t.Errorf("the page's run %v, want the artifact output", run)
	}
	if got := a.w.Outputs(); got["artifact"] != "out/app" {
		t.Errorf("the server's outputs %v", got)
	}
}

// The page names a step of a looprail step's item's run by the item's
// title, from the item's step event, and keys it on its name; a step of an
// item with no title, or of none, shows no other name.
func TestTheStepListNamesANestedStepByItsItemsTitle(t *testing.T) {
	dir := t.TempDir()
	a := attachTo(t, dir)
	now := time.Now().UTC()
	zero, one := 0, 1
	a.feed(t,
		events.Run{Event: "run", State: events.RunRunning, Dir: dir},
		events.Step{Event: "step", Step: "single-ticket", Status: "running", Loops: 1, Started: &now},
		events.Step{Event: "step", Step: "single-ticket", Item: &zero, Status: "running", Loops: 1, Started: &now, Title: "#1563"},
		events.Step{Event: "step", Step: "single-ticket", Item: &one, Status: "running", Loops: 1, Started: &now},
		events.Step{Event: "step", Step: "single-ticket[0]/code", Status: "running", Loops: 1, Started: &now},
		events.Step{Event: "step", Step: "single-ticket[1]/code", Status: "running", Loops: 1, Started: &now},
	)
	s := steps(a.snapshot(t))
	if s["single-ticket[0]/code"]["shown"] != "single-ticket[#1563]/code" {
		t.Errorf("the titled item's step %v", s["single-ticket[0]/code"])
	}
	if _, ok := s["single-ticket[1]/code"]["shown"]; ok {
		t.Errorf("the untitled item's step %v", s["single-ticket[1]/code"])
	}
	if _, ok := s["single-ticket"]["shown"]; ok {
		t.Errorf("the looprail step %v", s["single-ticket"])
	}
}
