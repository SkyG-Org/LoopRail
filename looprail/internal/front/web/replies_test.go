package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// An answer goes to the run as an answer reply to the question's id, and
// the page hears it took when the closed event names the reply.
func TestAnAnswerIsAReplyTheClosedEventSettles(t *testing.T) {
	a := attachTo(t, t.TempDir())
	a.feed(t, events.Step{Event: "step", Step: "ci", Status: "failed", Loops: 1},
		events.Question{Event: "question", ID: "q1", Step: "ci", Ask: "Step ci failed.", Choices: []string{"retry", "skip", "stop"}})
	if p := answer(t, a.post("answer", `{"id":"q1","action":"fix"}`, nil)); p.code != http.StatusBadRequest {
		t.Errorf("a choice the question does not offer: %d %v", p.code, p.body)
	}
	if a.replied() != 0 {
		t.Error("a refused answer went to the run")
	}
	got := a.post("answer", `{"id":"q1","action":"skip"}`, nil)
	r := a.reply(t, 1)
	if r["answer"] != "q1" || r["action"] != "skip" || r["id"] == nil || r["text"] != nil {
		t.Errorf("the answer reply %v", r)
	}
	a.feed(t, events.Closed{Event: "closed", ID: "q1", Reply: r["id"].(string)})
	if p := answer(t, got); p.code != http.StatusOK {
		t.Errorf("the answer: %d %v", p.code, p.body)
	}
	if p := answer(t, a.post("answer", `{"id":"q1","text":"again"}`, nil)); p.code != http.StatusConflict {
		t.Errorf("a second answer: %d %v", p.code, p.body)
	}
}

// A question one page answers closes on another, which then hears its own
// answer was not taken.
func TestAQuestionAnsweredElsewhereCloses(t *testing.T) {
	a := attachTo(t, t.TempDir())
	page := a.page()
	a.feed(t, events.Question{Event: "question", ID: "q1", Step: "ask", Ask: "Go on?"})
	got := a.post("answer", `{"id":"q1","text":"yes"}`, nil)
	a.reply(t, 1)
	a.feed(t, events.Closed{Event: "closed", ID: "q1", Reply: "r-another-page"})
	if p := answer(t, got); p.code != http.StatusConflict {
		t.Errorf("an answer another page's beat: %d %v", p.code, p.body)
	}
	closed := false
	for _, m := range heard(t, page) {
		closed = closed || m.Type == "closed" && m.ID == "q1"
	}
	if !closed {
		t.Error("the page did not hear the question close")
	}
}

// The run's refusal of an answer is the post's conflict, with its reason.
func TestARefusedAnswerSaysWhy(t *testing.T) {
	a := attachTo(t, t.TempDir())
	a.feed(t, events.Question{Event: "question", ID: "q1", Step: "ask", Ask: "Go on?", Choices: []string{"retry"}})
	got := a.post("answer", `{"id":"q1","action":"retry"}`, nil)
	r := a.reply(t, 1)
	a.feed(t, events.Error{Event: "error", Error: events.BadInput, Field: "action", Message: "retry is gone", Reply: r["id"].(string)})
	if p := answer(t, got); p.code != http.StatusConflict || !strings.Contains(fmt.Sprint(p.body["error"]), "retry is gone") {
		t.Errorf("a refused answer: %d %v", p.code, p.body)
	}
}

// A run folder an older looprail wrote takes no reply: an answer to it is
// a conflict that says so.
func TestARunFolderWithNoEventsTakesNoAnswer(t *testing.T) {
	a := attachTo(t, t.TempDir())
	a.refuse = attach.ErrNoReplies
	a.feed(t, events.Question{Event: "question", ID: "q1", Step: "ask", Ask: "Go on?"})
	if p := answer(t, a.post("answer", `{"id":"q1","text":"yes"}`, nil)); p.code != http.StatusConflict || !strings.Contains(fmt.Sprint(p.body["error"]), "older looprail") {
		t.Errorf("an answer to a replayed run: %d %v", p.code, p.body)
	}
}

const inputsLooprail = `
[metadata]
spec_version = "0.1.0"
name = "inputs"

[inputs.static]
count = { type = "int", description = "How many.", min = 1 }

[[step.write]]
kind = "shell"
description = "Writes."
run = ["echo {{ inputs.count }}"]
`

// The inputs form shows each input as the looprail declares it, turns the
// text a page posts into values, and sends them as an inputs reply: what
// the run finds wrong with one comes back as its errors.
func TestTheInputsFormRepliesWithTheValues(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "inputs.toml")
	if err := os.WriteFile(path, []byte(inputsLooprail), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := spec.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	a := attachTo(t, dir)
	if err := a.w.Begin(Page{Given: map[string]any{"count": json.Number("0")}}); err != nil {
		t.Fatal(err)
	}
	a.feed(t, events.Run{Event: "run", State: events.RunStarting}, events.Inputs{Event: "inputs", Fields: events.Fields(f.Static)})
	reqs := a.snapshot(t)["requests"].([]any)
	form := reqs[0].(map[string]any)
	field := form["fields"].([]any)[0].(map[string]any)
	if form["id"] != "inputs" || field["describe"] != "int, min 1" || field["required"] != true || field["given"] != "0" {
		t.Errorf("the form %v", form)
	}
	for _, bad := range []string{"many", "0"} {
		if p := answer(t, a.post("answer", `{"id":"inputs","values":{"count":"`+bad+`"}}`, nil)); p.code != http.StatusUnprocessableEntity || a.replied() != 0 {
			t.Errorf("a count of %s: %d %v", bad, p.code, p.body)
		}
	}
	got := a.post("answer", `{"id":"inputs","values":{"count":"2"}}`, nil)
	r := a.reply(t, 1)
	if in := r["inputs"].(map[string]any); in["count"] != float64(2) {
		t.Errorf("the inputs reply %v", r)
	}
	a.feed(t, events.Error{Event: "error", Error: events.BadInput, Field: "count", Message: "is not what the run takes", Reply: r["id"].(string)})
	if p := answer(t, got); p.code != http.StatusUnprocessableEntity || !strings.Contains(fmt.Sprint(p.body["errors"]), "not what the run takes") {
		t.Errorf("a count the run refused: %d %v", p.code, p.body)
	}
	got = a.post("answer", `{"id":"inputs","values":{"count":"3"}}`, nil)
	a.reply(t, 2)
	a.feed(t, events.Run{Event: "run", State: events.RunRunning, Inputs: map[string]map[string]any{"": {"count": 3}}})
	if p := answer(t, got); p.code != http.StatusOK {
		t.Errorf("the count the run took: %d %v", p.code, p.body)
	}
}

// A checkpoint is answered with a continue reply, which the run takes once
// it goes on.
func TestACheckpointIsAContinueReply(t *testing.T) {
	a := attachTo(t, t.TempDir())
	a.feed(t, events.Run{Event: "run", State: events.RunStarting}, events.Checkpoint{Event: "checkpoint", Dir: "/runs/x", Saved: time.Now().UTC()})
	if p := answer(t, a.post("answer", `{"id":"checkpoint"}`, nil)); p.code != http.StatusBadRequest {
		t.Errorf("no continue: %d %v", p.code, p.body)
	}
	got := a.post("answer", `{"id":"checkpoint","continue":true}`, nil)
	if r := a.reply(t, 1); r["continue"] != true {
		t.Errorf("the continue reply %v", r)
	}
	a.feed(t, events.Run{Event: "run", State: events.RunRunning})
	if p := answer(t, got); p.code != http.StatusOK {
		t.Errorf("the checkpoint's answer: %d %v", p.code, p.body)
	}
}

// Pause, resume and kill go to the run as control replies, while the run
// takes controls.
func TestControlsAreReplies(t *testing.T) {
	a := attachTo(t, t.TempDir())
	if p := answer(t, a.post("control", `{"action":"pause"}`, nil)); p.code != http.StatusConflict {
		t.Errorf("a pause before the run takes controls: %d %v", p.code, p.body)
	}
	a.feed(t, events.Run{Event: "run", State: events.RunRunning, Controls: true})
	for _, c := range []struct {
		body string
		edit func(*http.Request)
		want int
	}{
		{`{"action":"stop"}`, nil, http.StatusBadRequest},
		{`{"action":"resume"}`, nil, http.StatusConflict},
		{`{"action":"pause"}`, func(r *http.Request) { r.Header.Set("Origin", "http://evil.example") }, http.StatusForbidden},
		{`{"action":"pause"}`, func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") }, http.StatusForbidden},
	} {
		if p := answer(t, a.post("control", c.body, c.edit)); p.code != c.want {
			t.Errorf("%s: %d %v, want %d", c.body, p.code, p.body, c.want)
		}
	}
	got := a.post("control", `{"action":"pause"}`, nil)
	if r := a.reply(t, 1); r["control"] != "pause" || r["id"] == nil {
		t.Errorf("the control reply %v", r)
	}
	a.feed(t, events.Run{Event: "run", State: events.RunRunning, Controls: true, Pause: "pausing"})
	if p := answer(t, got); p.code != http.StatusOK {
		t.Errorf("the pause: %d %v", p.code, p.body)
	}
	if p := answer(t, a.post("control", `{"action":"pause"}`, nil)); p.code != http.StatusConflict {
		t.Errorf("a pause of a paused run: %d %v", p.code, p.body)
	}
	got = a.post("control", `{"action":"kill"}`, nil)
	r := a.reply(t, 2)
	a.feed(t, events.Error{Event: "error", Error: events.Refused, Message: "the run is ending", Reply: r["id"].(string)})
	if p := answer(t, got); p.code != http.StatusConflict || !strings.Contains(fmt.Sprint(p.body["error"]), "ending") {
		t.Errorf("a kill the run refused: %d %v", p.code, p.body)
	}
}

// writeTurn writes the operator's turn n, as the runner's operator does.
func writeTurn(t *testing.T, dir string, r operator.TurnRecord) {
	t.Helper()
	f, err := operator.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	turn, err := f.NewTurn(r.Kind)
	if err != nil {
		t.Fatal(err)
	}
	r.N = turn.N
	if err := f.WriteTurn(r); err != nil {
		t.Fatal(err)
	}
}

// A question to the operator goes to the run as an operator reply, and is
// answered by the turn that names it, with what its turn.json says it gave.
func TestAskIsAnsweredByTheTurnItMade(t *testing.T) {
	dir := t.TempDir()
	a := attachTo(t, dir)
	page := a.page()
	if p := answer(t, a.post("ask", `{"question":"why?"}`, nil)); p.code != http.StatusConflict {
		t.Errorf("an ask with no operator: %d %v", p.code, p.body)
	}
	a.feed(t, events.Run{Event: "run", State: events.RunRunning, Dir: dir, Operator: true})
	if run := a.snapshot(t)["run"].(map[string]any); fmt.Sprint(run["operator"]) != "map[ask:true state:running stop:true]" {
		t.Errorf("the run's operator %v", run["operator"])
	}
	got := a.post("ask", `{"question":"Why a fixture?"}`, nil)
	r := a.reply(t, 1)
	if r["operator"] != "ask" || r["question"] != "Why a fixture?" {
		t.Errorf("the operator reply %v", r)
	}
	now := time.Now().UTC()
	writeTurn(t, dir, operator.TurnRecord{Kind: operator.TurnAnswer, Ask: "Why a fixture?", Queued: now, Started: &now, Ended: &now,
		Outcome: operator.OutcomeDone, Result: "The test reads it."})
	a.feed(t, events.OperatorTurn{Event: "operator_turn", Turn: events.Turn{ID: "turn-1", Kind: "answer", Ask: "Why a fixture?", Queued: now,
		Started: &now, Ended: &now, Outcome: "done", Dir: "operator/turns/1", Reply: r["id"].(string)}})
	p := answer(t, got)
	turn, _ := p.body["turn"].(map[string]any)
	if p.code != http.StatusOK || p.body["answer"] != "The test reads it." || turn["n"] != float64(1) || turn["result"] != "The test reads it." {
		t.Errorf("the ask: %d %v", p.code, p.body)
	}
	var heardTurn *turnView
	for _, m := range heard(t, page) {
		if m.Type == "op_turn" {
			heardTurn = m.Turn
		}
	}
	if heardTurn == nil || heardTurn.Result != "The test reads it." {
		t.Errorf("the page heard the turn %+v", heardTurn)
	}
}

// A reflect while the run goes is refused by the run, and is a conflict.
func TestReflectIsAConflictWhileTheRunGoes(t *testing.T) {
	dir := t.TempDir()
	a := attachTo(t, dir)
	a.feed(t, events.Run{Event: "run", State: events.RunRunning, Dir: dir, Operator: true})
	got := a.post("reflect", `{}`, nil)
	r := a.reply(t, 1)
	if r["operator"] != "reflect" {
		t.Errorf("the reflect reply %v", r)
	}
	a.feed(t, events.Error{Event: "error", Error: events.Refused, Message: "the run goes", Reply: r["id"].(string)})
	if p := answer(t, got); p.code != http.StatusConflict || p.body["error"] != errRunGoes.Error() {
		t.Errorf("a reflect while the run goes: %d %v", p.code, p.body)
	}
}

// A stop goes to the run as an operator reply that names the turn.
func TestStopNamesTheTurn(t *testing.T) {
	dir := t.TempDir()
	a := attachTo(t, dir)
	if p := answer(t, a.post("stop", `{"id":"turn-2"}`, nil)); p.code != http.StatusConflict {
		t.Errorf("a stop with no operator: %d %v", p.code, p.body)
	}
	a.feed(t, events.Run{Event: "run", State: events.RunRunning, Dir: dir, Operator: true})
	if p := answer(t, a.post("stop", `{}`, nil)); p.code != http.StatusBadRequest {
		t.Errorf("a stop of no turn: %d %v", p.code, p.body)
	}
	got := a.post("stop", `{"id":"turn-2"}`, nil)
	if r := a.reply(t, 1); r["operator"] != "stop" || r["turn"] != "turn-2" {
		t.Errorf("the stop reply %v", r)
	}
	now := time.Now().UTC()
	a.feed(t, events.OperatorTurn{Event: "operator_turn", Turn: events.Turn{ID: "turn-2", Kind: "note", Queued: now, Ended: &now, Outcome: "stopped"}})
	if p := answer(t, got); p.code != http.StatusOK {
		t.Errorf("the stop: %d %v", p.code, p.body)
	}
}

// The operator's current turn shows the lines its folder holds, and a
// page hears each new one.
func TestTheCurrentTurnsLinesAreReadFromItsFolder(t *testing.T) {
	dir := t.TempDir()
	a := attachTo(t, dir)
	page := a.page()
	f, err := operator.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	turn, err := f.NewTurn(operator.TurnNote)
	if err != nil {
		t.Fatal(err)
	}
	lines, err := f.OpenLines(turn.N)
	if err != nil {
		t.Fatal(err)
	}
	defer lines.Close()
	lines.Append(operator.TurnLine{N: 0, Kind: "thought", Text: "Reading the log."})
	now := time.Now().UTC()
	a.feed(t, events.Run{Event: "run", State: events.RunRunning, Dir: dir, Operator: true},
		events.OperatorWork{Event: "operator_work", Current: &events.Turn{ID: "turn-1", Kind: "note", Queued: now, Started: &now, Dir: "operator/turns/1"}})
	a.w.Sync()
	lines.Append(operator.TurnLine{N: 1, Kind: "tool", Text: "notes.write"})
	a.w.Sync()
	var got []string
	for _, m := range heard(t, page) {
		if m.Type == "op_line" && m.ID == "turn-1" {
			got = append(got, m.OpLine.Text)
		}
	}
	if fmt.Sprint(got) != "[Reading the log. notes.write]" {
		t.Errorf("the page heard the lines %q", got)
	}
	work := a.snapshot(t)["work"].(map[string]any)
	cur := work["current"].(map[string]any)
	if cur["n"] != float64(1) || len(cur["lines"].([]any)) != 2 {
		t.Errorf("the snapshot's current turn %v", cur)
	}
}

// Every running turn's lines are read from its own folder, under its own
// id, and a turn that ends keeps the others' lines.
func TestEachRunningTurnsLinesAreReadFromItsFolder(t *testing.T) {
	dir := t.TempDir()
	a := attachTo(t, dir)
	page := a.page()
	f, err := operator.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []operator.TurnKind{operator.TurnNote, operator.TurnInvestigation} {
		turn, err := f.NewTurn(kind)
		if err != nil {
			t.Fatal(err)
		}
		lines, err := f.OpenLines(turn.N)
		if err != nil {
			t.Fatal(err)
		}
		lines.Append(operator.TurnLine{N: 0, Kind: "thought", Text: "turn " + strconv.Itoa(turn.N)})
		lines.Close()
	}
	now := time.Now().UTC()
	note := events.Turn{ID: "t1", Kind: "note", Step: "a", Steps: []string{"a", "b"}, Queued: now, Started: &now, Dir: "operator/turns/1"}
	inv := events.Turn{ID: "t2", Kind: "investigation", Step: "ci", Queued: now, Started: &now, Dir: "operator/turns/2"}
	a.feed(t, events.Run{Event: "run", State: events.RunRunning, Dir: dir, Operator: true},
		events.OperatorWork{Event: "operator_work", Current: &note, Running: []events.Turn{note, inv}})
	a.w.Sync()
	got := map[string]string{}
	for _, m := range heard(t, page) {
		if m.Type == "op_line" {
			got[m.ID] = m.OpLine.Text
		}
	}
	if got["t1"] != "turn 1" || got["t2"] != "turn 2" {
		t.Errorf("the page heard the lines %v", got)
	}
	a.feed(t, events.OperatorWork{Event: "operator_work", Current: &inv, Running: []events.Turn{inv}})
	a.w.Sync()
	work := a.snapshot(t)["work"].(map[string]any)
	running := work["running"].([]any)
	if len(running) != 1 {
		t.Fatalf("the snapshot runs %v", running)
	}
	if r := running[0].(map[string]any); r["id"] != "t2" || len(r["lines"].([]any)) != 1 {
		t.Errorf("the turn left running %v", r)
	}
}

// The whole note is read from operator/notes.md, and the cut one the
// events carried stands in while it holds none; a turn's transcript is
// read from its folder.
func TestTheNoteAndTheTranscriptAreReadFromTheRunFolder(t *testing.T) {
	dir := t.TempDir()
	a := attachTo(t, dir)
	page := a.page()
	a.feed(t, events.Run{Event: "run", State: events.RunRunning, Dir: dir, Operator: true},
		events.Step{Event: "step", Step: "code", Status: "passed", Loops: 1},
		events.Operator{Event: "operator", Kind: "note", Step: "code", Text: "The coder read the fixture…"})
	noted := false
	for _, m := range heard(t, page) {
		noted = noted || m.Type == "note" && m.Name == "code" && m.Note == "The coder read the fixture…"
	}
	if !noted {
		t.Error("the page did not hear the note")
	}
	note := func() operatorReply {
		rec := get(a.w, "content?of=note&step=code", "127.0.0.1:1")
		var r operatorReply
		json.Unmarshal(rec.Body.Bytes(), &r)
		return r
	}
	if r := note(); r.Note != "The coder read the fixture…" {
		t.Errorf("the note before notes.md holds it: %+v", r)
	}
	f, err := operator.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.AppendNote(operator.Note{Step: "code", Text: "The coder read the fixture first, then changed the test.", Issues: []string{"none"}}); err != nil {
		t.Fatal(err)
	}
	if r := note(); r.Note != "The coder read the fixture first, then changed the test." || fmt.Sprint(r.Issues) != "[none]" {
		t.Errorf("the whole note: %+v", r)
	}
	if rec := get(a.w, "content?of=note&step=test", "127.0.0.1:1"); rec.Code != http.StatusNotFound {
		t.Errorf("a step with no note: %d %s", rec.Code, rec.Body)
	}
	turn, err := f.NewTurn(operator.TurnNote)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.TurnDir(turn.N), "transcript.md"), []byte("### thought\n\nReading.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rec := get(a.w, "content?of=transcript&n=1", "127.0.0.1:1")
	var r operatorReply
	json.Unmarshal(rec.Body.Bytes(), &r)
	if rec.Code != http.StatusOK || !strings.Contains(r.Transcript, "Reading.") {
		t.Errorf("the transcript: %d %s", rec.Code, rec.Body)
	}
	if rec := get(a.w, "content?of=transcript&n=2", "127.0.0.1:1"); rec.Code != http.StatusNotFound {
		t.Errorf("a turn with no transcript: %d", rec.Code)
	}
}

// ended is an attached Web whose run, with an operator, ended, which a
// page heard, and whose Self-reflect is reflect.
func ended(t *testing.T, reflect func(ctx context.Context, dir string) (string, string, error)) *attached {
	t.Helper()
	dir := t.TempDir()
	a := attachTo(t, dir)
	a.w.flushWait, a.w.reflectWait = 0, time.Hour
	a.w.SetAfterEnd(AfterEnd{Reflect: reflect})
	a.feed(t, events.Run{Event: "run", State: events.RunRunning, Dir: dir, Operator: true},
		events.Run{Event: "run", State: events.RunDone, Dir: dir, Operator: true}, events.Done{Event: "done", Exit: 1})
	a.w.mu.Lock()
	a.w.watching = 1
	a.w.mu.Unlock()
	a.w.Done(1)
	return a
}

// Once the run ended, a Self-reflect runs the function the command line
// gave, in this process, and Linger keeps the page up while it runs.
func TestASelfReflectAfterTheEndRunsHere(t *testing.T) {
	hold := make(chan struct{})
	var reflected string
	a := ended(t, func(_ context.Context, dir string) (string, string, error) {
		reflected = dir
		<-hold
		now := time.Now().UTC()
		writeTurn(t, dir, operator.TurnRecord{Kind: operator.TurnReflection, Queued: now, Started: &now, Ended: &now, Outcome: operator.OutcomeDone, Result: "# Reflection"})
		return "# Reflection", filepath.Join(dir, "operator", "reflection.md"), nil
	})
	if run := a.snapshot(t)["run"].(map[string]any); fmt.Sprint(run["operator"]) != "map[ask:true state:running]" {
		t.Errorf("the ended run's operator %v", run["operator"])
	}
	if !a.w.Offers() {
		t.Fatal("a page heard the run end, and the page offers no Self-reflect")
	}
	got := a.post("reflect", `{}`, nil)
	waitfor.WaitFor(t, "the reflection to run", func() bool {
		a.w.mu.Lock()
		defer a.w.mu.Unlock()
		return a.w.reflecting != nil
	})
	if p := answer(t, a.post("reflect", `{}`, nil)); p.code != http.StatusConflict {
		t.Errorf("a second reflection: %d %v", p.code, p.body)
	}
	lingered := make(chan struct{})
	go func() {
		a.w.Linger(context.Background())
		close(lingered)
	}()
	waitfor.WaitFor(t, "Linger to wait for the reflection", func() bool {
		a.w.mu.Lock()
		defer a.w.mu.Unlock()
		return a.w.lingered
	})
	select {
	case <-lingered:
		t.Fatal("Linger returned while the reflection runs")
	default:
	}
	close(hold)
	p := answer(t, got)
	turn, _ := p.body["turn"].(map[string]any)
	if p.code != http.StatusOK || p.body["reflection"] != "# Reflection" || turn["result"] != "# Reflection" || reflected != a.dir {
		t.Errorf("the reflection: %d %v, in %s", p.code, p.body, reflected)
	}
	<-lingered
	if a.replied() != 0 {
		t.Error("a Self-reflect after the end went to the run's replies")
	}
	if p := answer(t, a.post("reflect", `{}`, nil)); p.code != http.StatusConflict {
		t.Errorf("a reflection after Linger returned: %d %v", p.code, p.body)
	}
}

func TestLingerEndsAtOnceWithNoPageOrNoReflect(t *testing.T) {
	for name, a := range map[string]*attached{
		"no reflect": ended(t, nil),
		"no page": func() *attached {
			a := ended(t, func(context.Context, string) (string, string, error) { return "", "", errors.New("unused") })
			a.w.mu.Lock()
			a.w.heard = false
			a.w.mu.Unlock()
			return a
		}(),
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		a.w.Linger(ctx)
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			t.Errorf("%s: Linger waited", name)
		}
		cancel()
	}
}
