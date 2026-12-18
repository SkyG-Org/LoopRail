package web

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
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

const inputsLooprail = `
[metadata]
spec_version = "1.0.0"
name = "inputs"

[inputs.static]
count = { description = "How many.", schema = { type = "integer", minimum = 1 } }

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
	if form["id"] != "inputs" || field["describe"] != "integer, minimum 1" || field["required"] != true || field["given"] != "0" {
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

// The offer to update comes before the run has a design: the page begins
// and shows it with each file's counts and the choices in the terminal
// UI's words, refuses an update the run could not write, and sends the
// migrate reply, which the run takes once the confirmation opens.
func TestTheOfferToUpdateIsAMigrateReply(t *testing.T) {
	a := attachTo(t, t.TempDir())
	if err := a.w.Begin(Page{}); err != nil {
		t.Fatal(err)
	}
	a.feed(t, events.Run{Event: "run", State: events.RunStarting}, events.Migrate{Event: "migrate", File: "ship.toml", From: "0.9.0", To: "1.0.0",
		Files:    []events.MigrateFile{{Path: "ship.toml", Version: "0.9.0", Automatic: 3, ByHand: 1, Places: []events.MigratePlace{{Fix: "llm-removed-provider", Text: "Replace the row.", Line: 4}}}},
		Warnings: []events.MigrateWarning{{Path: "deploy.toml", Step: "ship", Kind: events.WarnFailed, Messages: []string{"no such file"}}}})
	snap := a.snapshot(t)
	if snap["design"] != nil {
		t.Errorf("a design before the file loaded: %v", snap["design"])
	}
	offer := snap["requests"].([]any)[0].(map[string]any)
	m := offer["migrate"].(map[string]any)
	file := m["files"].([]any)[0].(map[string]any)
	first := m["actions"].([]any)[0].(map[string]any)
	warning := m["warnings"].([]any)[0].(map[string]any)
	if warning["kind"] != "failed" || warning["line"] != "deploy.toml (run by step ship) cannot be updated: no such file" || warning["listed"] != nil {
		t.Errorf("the warning %v", warning)
	}
	if offer["id"] != "migrate" || m["to_version"] != "1.0.0" || m["by_hand"] != true || file["counts"] != "3 automatic, 1 by hand" ||
		file["places"].([]any)[0].(map[string]any)["fix"] != "llm-removed-provider" || first["label"] != "update what is automatic and stop" || first["key"] != "u" {
		t.Errorf("the offer %v", offer)
	}
	if p := answer(t, a.post("answer", `{"id":"migrate"}`, nil)); p.code != http.StatusBadRequest || a.replied() != 0 {
		t.Errorf("no choice: %d %v", p.code, p.body)
	}
	got := a.post("answer", `{"id":"migrate","migrate":{"update":true}}`, nil)
	r := a.reply(t, 1)
	a.feed(t, events.Error{Event: "error", Error: events.BadInput, Message: "ship.toml is not writable", Reply: r["id"].(string)})
	if p := answer(t, got); p.code != http.StatusConflict || !strings.Contains(fmt.Sprint(p.body["error"]), "not writable") {
		t.Errorf("an update the run could not write: %d %v", p.code, p.body)
	}
	got = a.post("answer", `{"id":"migrate","migrate":{"update":false}}`, nil)
	if r := a.reply(t, 2); fmt.Sprint(r["migrate"]) != "map[update:false]" {
		t.Errorf("the migrate reply %v", r)
	}
	a.feed(t, events.Confirm{Event: "confirm", File: "ship.toml"})
	if p := answer(t, got); p.code != http.StatusOK {
		t.Errorf("the offer's answer: %d %v", p.code, p.body)
	}
}

// A run that ended at the offer to update, with no design, tells a page
// that opens after its end the offer and what the run chose, cancel or
// update, with the places left by hand.
func TestARunEndedAtTheOfferSaysSoAfterAReload(t *testing.T) {
	offer := events.Migrate{Event: "migrate", File: "ship.toml", From: "0.9.0", To: "1.0.0",
		Files: []events.MigrateFile{{Path: "ship.toml", Version: "0.9.0", Automatic: 3, ByHand: 1, Places: []events.MigratePlace{{Fix: "llm-removed-provider", Text: "Replace the row.", Line: 4}}}}}
	for _, c := range []struct {
		name  string
		evs   []any
		exit  int
		chose string
	}{
		{"cancel", []any{events.Done{Event: "done", Exit: 130, End: "cancelled"}}, 130, "cancel"},
		{"update", []any{events.Migrated{Event: "migrated", File: "ship.toml", To: "1.0.0", ByHand: 1, Files: []events.MigratedFile{{Path: "ship.toml", ByHand: 1}}},
			events.Done{Event: "done", Exit: 1, End: "failed"}}, 1, "update"},
	} {
		t.Run(c.name, func(t *testing.T) {
			a := attachTo(t, t.TempDir())
			a.w.flushWait = 0
			a.feed(t, events.Run{Event: "run", State: events.RunStarting}, offer)
			if run := a.snapshot(t)["run"].(map[string]any); run["migrate"] != nil {
				t.Errorf("the ending before the run ended: %v", run["migrate"])
			}
			a.feed(t, c.evs...)
			a.w.Done(c.exit)
			snap := a.snapshot(t)
			if reqs, _ := snap["requests"].([]any); len(reqs) != 0 || snap["design"] != nil {
				t.Errorf("the requests %v, the design %v", snap["requests"], snap["design"])
			}
			m, _ := snap["run"].(map[string]any)["migrate"].(map[string]any)
			if m == nil || m["file"] != "ship.toml" || m["chose"] != c.chose || m["by_hand"] != true {
				t.Fatalf("the ending %v", m)
			}
			file := m["files"].([]any)[0].(map[string]any)
			if file["path"] != "ship.toml" || file["places"].([]any)[0].(map[string]any)["fix"] != "llm-removed-provider" || file["diff"] != nil {
				t.Errorf("the ending's file %v", file)
			}
		})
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

// The Expert page's case: a confirmation the run took on a run with a
// checkpoint closes once the checkpoint question opens, so the page shows
// the question, and a second Start is the page's own conflict, sent to no
// run. A late answer to the checkpoint question never answers the
// mismatch after it, which takes a reply that names it.
func TestTheCheckpointQuestionReplacesTheConfirmation(t *testing.T) {
	a := attachTo(t, t.TempDir())
	page := a.page()
	a.feed(t, events.Run{Event: "run", State: events.RunStarting}, events.Confirm{Event: "confirm", File: "release.toml"})
	got := a.post("answer", `{"id":"confirm","confirm":{"start":true}}`, nil)
	a.reply(t, 1)
	a.feed(t, events.Checkpoint{Event: "checkpoint", Dir: "/runs/x", Saved: time.Now().UTC(), Finished: []string{"build"}})
	if p := answer(t, got); p.code != http.StatusOK {
		t.Fatalf("the confirmation's answer: %d %v", p.code, p.body)
	}
	reqs := a.snapshot(t)["requests"].([]any)
	if len(reqs) != 1 || reqs[0].(map[string]any)["kind"] != "checkpoint" {
		t.Errorf("the page's requests after the confirmation: %v", reqs)
	}
	closed := false
	for _, m := range heard(t, page) {
		closed = closed || m.Type == "closed" && m.ID == "confirm"
	}
	if !closed {
		t.Error("the page did not hear the confirmation close")
	}
	if p := answer(t, a.post("answer", `{"id":"confirm","confirm":{"start":true}}`, nil)); p.code != http.StatusConflict || a.replied() != 1 {
		t.Errorf("a second Start: %d %v, %d replies", p.code, p.body, a.replied())
	}
	got = a.post("answer", `{"id":"checkpoint","continue":true}`, nil)
	if r := a.reply(t, 2); r["continue"] != true || r["question"] != "checkpoint" {
		t.Errorf("the checkpoint's reply %v", r)
	}
	a.feed(t, events.Proceed{Event: "proceed", Dir: "/runs/x", Why: "the looprail file changed since the checkpoint"})
	if p := answer(t, got); p.code != http.StatusOK {
		t.Errorf("the checkpoint's answer: %d %v", p.code, p.body)
	}
	if p := answer(t, a.post("answer", `{"id":"checkpoint","continue":true}`, nil)); p.code != http.StatusConflict || a.replied() != 2 {
		t.Errorf("a late Continue at the mismatch: %d %v, %d replies", p.code, p.body, a.replied())
	}
	a.post("answer", `{"id":"proceed","continue":true}`, nil)
	if r := a.reply(t, 3); r["continue"] != true || r["question"] != "proceed" {
		t.Errorf("the mismatch's reply %v", r)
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

// A release or a failure a page posts goes to the run as a signal reply,
// and the post answers with what became of it: taken, or refused with the
// run's reason, which changes nothing (LRP-0044).
func TestASignalIsAReplyAnsweredWithItsOutcome(t *testing.T) {
	a := attachTo(t, t.TempDir())
	a.feed(t, events.Run{Event: "run", State: events.RunRunning})
	if p := answer(t, a.post(replySignal, `{"fail":true}`, nil)); p.code != http.StatusBadRequest {
		t.Errorf("a signal that names no step: %d %v", p.code, p.body)
	}
	got := a.post(replySignal, `{"signal":"deploy","fail":true,"message":"not today"}`, nil)
	r := a.reply(t, 1)
	if r["signal"] != "deploy" || r["fail"] != true || r["message"] != "not today" || r["id"] == nil {
		t.Errorf("the signal reply %v", r)
	}
	a.feed(t, events.Signal{Event: "signal", Signal: "deploy", Outcome: events.SignalTaken, Reply: r["id"].(string)})
	if p := answer(t, got); p.code != http.StatusOK || p.body["outcome"] != "taken" || p.body["said"] != "step deploy took the failure" {
		t.Errorf("a signal the run took: %d %v", p.code, p.body)
	}
	got = a.post(replySignal, `{"signal":"deploy"}`, nil)
	r = a.reply(t, 2)
	a.feed(t, events.Error{Event: "error", Error: events.Refused, Message: "step deploy waits no more: it passed", Reply: r["id"].(string)})
	if p := answer(t, got); p.code != http.StatusConflict || p.body["outcome"] != "refused" || p.body["error"] != "step deploy waits no more: it passed" ||
		!strings.Contains(fmt.Sprint(p.body["said"]), "refused the release to step deploy") {
		t.Errorf("a signal the run refused: %d %v", p.code, p.body)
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

// The run message carries the operator's latest status update, with its
// estimate's times, and the earlier ones under it, oldest first.
func TestTheRunMessageCarriesTheOperatorsStatusUpdates(t *testing.T) {
	dir := t.TempDir()
	a := attachTo(t, dir)
	page := a.page()
	from := time.Date(2026, 12, 6, 10, 12, 0, 0, time.UTC)
	eta := &events.ETA{From: from, To: from.Add(8 * time.Minute), Basis: "two steps left"}
	a.feed(t, events.Run{Event: "run", State: events.RunRunning, Dir: dir, Operator: true},
		events.Operator{Event: "operator", Kind: "status", Headline: "Coding the parser.", Worries: []string{"a flaky test"}, Confidence: "medium"})
	latest := func() *operatorView {
		var op *operatorView
		for _, m := range heard(t, page) {
			if m.Type == "run" && m.Run != nil {
				op = m.Run.Operator
			}
		}
		return op
	}
	if op := latest(); op == nil || op.Status == nil || op.Status.Headline != "Coding the parser." || op.Status.ETA != nil || len(op.Statuses) != 0 {
		t.Fatalf("the first update: %+v", op)
	}
	a.feed(t, events.Operator{Event: "operator", Kind: "status", Headline: "Testing.", Detail: "The tests run.", ETA: eta, Confidence: "high"})
	op := latest()
	if op == nil || op.Status == nil || op.Status.Headline != "Testing." || op.Status.Detail != "The tests run." || op.Status.Confidence != "high" ||
		op.Status.ETA == nil || !op.Status.ETA.To.Equal(eta.To) || op.Status.ETA.Basis != "two steps left" {
		t.Fatalf("the second update: %+v", op)
	}
	if len(op.Statuses) != 1 || op.Statuses[0].Headline != "Coding the parser." || fmt.Sprint(op.Statuses[0].Worries) != "[a flaky test]" {
		t.Errorf("the earlier updates: %+v", op.Statuses)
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

// ended is an attached Web whose run, with an operator, ended, which no
// page follows, and whose Self-reflect is reflect. Linger waits wait for a
// page once none is connected.
func ended(t *testing.T, wait time.Duration, reflect func(ctx context.Context, dir string) (string, string, error)) *attached {
	t.Helper()
	dir := t.TempDir()
	a := attachTo(t, dir)
	a.w.flushWait, a.w.reflectWait = 0, wait
	a.w.SetAfterEnd(AfterEnd{Reflect: reflect})
	a.feed(t, events.Run{Event: "run", State: events.RunRunning, Dir: dir, Operator: true},
		events.Run{Event: "run", State: events.RunDone, Dir: dir, Operator: true}, events.Done{Event: "done", Exit: 1})
	a.w.Done(1)
	return a
}

// linger runs Linger with ctx, and closes the channel it returns once
// Linger returned.
func linger(ctx context.Context, w *Web) <-chan struct{} {
	out := make(chan struct{})
	go func() {
		w.Linger(ctx)
		close(out)
	}()
	return out
}

// awaitHeld waits until Linger, in its loop, found something keeping the
// server up, so it waits with no grace period, and fails when Linger
// returned first, or has returned once it does.
func awaitHeld(t *testing.T, w *Web, lingered <-chan struct{}) {
	t.Helper()
	gone := false
	waitfor.WaitFor(t, "Linger to find something keeping the server up", func() bool {
		select {
		case <-lingered:
			gone = true
			return true
		default:
		}
		w.mu.Lock()
		defer w.mu.Unlock()
		return w.held > 0
	})
	select {
	case <-lingered:
		gone = true
	default:
	}
	if gone {
		t.Fatal("Linger returned while something keeps the server up")
	}
}

func returned(t *testing.T, what string, lingered <-chan struct{}) {
	t.Helper()
	select {
	case <-lingered:
	case <-time.After(30 * time.Second):
		t.Fatalf("Linger did not return %s", what)
	}
}

// eventStream is a page following w's events over HTTP, as a browser's
// EventSource does.
type eventStream struct {
	msgs   chan map[string]any
	closed chan struct{}
	cancel context.CancelFunc
}

func streamOf(t *testing.T, w *Web) *eventStream {
	t.Helper()
	srv := httptest.NewServer(w.Handler())
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/test/events", nil)
	req.Host = "127.0.0.1:1"
	resp, err := srv.Client().Do(req)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		cancel()
		t.Fatalf("GET events: %s", resp.Status)
	}
	s := &eventStream{msgs: make(chan map[string]any, 100), closed: make(chan struct{}), cancel: cancel}
	go func() {
		defer close(s.closed)
		defer resp.Body.Close()
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 64<<10), 4<<20)
		for sc.Scan() {
			if data, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
				var m map[string]any
				if json.Unmarshal([]byte(data), &m) == nil {
					s.msgs <- m
				}
			}
		}
	}()
	t.Cleanup(func() {
		cancel()
		<-s.closed
	})
	return s
}

// find waits for the first message match accepts.
func (s *eventStream) find(t *testing.T, what string, match func(map[string]any) bool) map[string]any {
	t.Helper()
	deadline := time.After(30 * time.Second)
	for {
		select {
		case m := <-s.msgs:
			if match(m) {
				return m
			}
		case <-s.closed:
			t.Fatalf("the events ended before %s", what)
		case <-deadline:
			t.Fatalf("no %s", what)
		}
	}
}

func runDone(m map[string]any) bool {
	run, _ := m["run"].(map[string]any)
	return run["state"] == events.RunDone
}

// Once the run ended, a Self-reflect runs the function the command line
// gave, in this process, and Linger keeps the server up while it runs,
// with no page connected.
func TestASelfReflectAfterTheEndRunsHere(t *testing.T) {
	hold := make(chan struct{})
	var reflected string
	a := ended(t, 0, func(_ context.Context, dir string) (string, string, error) {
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
		t.Fatal("the run with an operator ended, and the page offers no Self-reflect")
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
	lingered := linger(context.Background(), a.w)
	awaitHeld(t, a.w, lingered)
	close(hold)
	p := answer(t, got)
	turn, _ := p.body["turn"].(map[string]any)
	if p.code != http.StatusOK || p.body["reflection"] != "# Reflection" || turn["result"] != "# Reflection" || reflected != a.dir {
		t.Errorf("the reflection: %d %v, in %s", p.code, p.body, reflected)
	}
	returned(t, "once the reflection returned", lingered)
	if a.replied() != 0 {
		t.Error("a Self-reflect after the end went to the run's replies")
	}
	if p := answer(t, a.post("reflect", `{}`, nil)); p.code != http.StatusConflict {
		t.Errorf("a reflection after Linger returned: %d %v", p.code, p.body)
	}
}

// A page that connects after the run ended gets its snapshot and stays
// connected, and Linger keeps the server up while it does, past the grace
// period. Once it leaves, the grace period runs.
func TestAPageConnectedAfterTheEndKeepsTheServerUp(t *testing.T) {
	a := ended(t, 0, func(context.Context, string) (string, string, error) { return "", "", errors.New("unused") })
	page := streamOf(t, a.w)
	page.find(t, "the ended run's snapshot", func(m map[string]any) bool { return m["type"] == "snapshot" && runDone(m) })
	lingered := linger(context.Background(), a.w)
	awaitHeld(t, a.w, lingered)
	page.cancel()
	returned(t, "once the page left", lingered)
	if p := answer(t, a.post("reflect", `{}`, nil)); p.code != http.StatusConflict {
		t.Errorf("a reflection once Linger returned: %d %v", p.code, p.body)
	}
}

// Linger ends at once when its ctx ends, as Ctrl-C ends it, while a page
// is connected.
func TestLingerEndsWithItsContext(t *testing.T) {
	a := ended(t, time.Hour, func(context.Context, string) (string, string, error) { return "", "", errors.New("unused") })
	page := streamOf(t, a.w)
	page.find(t, "the snapshot", func(m map[string]any) bool { return m["type"] == "snapshot" })
	ctx, cancel := context.WithCancel(context.Background())
	lingered := linger(ctx, a.w)
	awaitHeld(t, a.w, lingered)
	cancel()
	returned(t, "once its ctx ended", lingered)
}

// With no page connected, Linger keeps the server up for the grace period
// only, and the page offers no Self-reflect after.
func TestLingerEndsAfterTheGraceWithNoPage(t *testing.T) {
	a := ended(t, 20*time.Millisecond, func(context.Context, string) (string, string, error) { return "", "", errors.New("unused") })
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	a.w.Linger(ctx)
	if ctx.Err() != nil {
		t.Fatal("Linger waited past its grace period with no page")
	}
	if a.w.Offers() {
		t.Error("the page offers a Self-reflect once Linger returned")
	}
	if p := answer(t, a.post("reflect", `{}`, nil)); p.code != http.StatusConflict || !strings.Contains(fmt.Sprint(p.body["error"]), "looprail runs reflect") {
		t.Errorf("a reflection after the grace period: %d %v", p.code, p.body)
	}
}

func TestLingerEndsAtOnceWithNoReflect(t *testing.T) {
	a := ended(t, time.Hour, nil)
	page := streamOf(t, a.w)
	page.find(t, "the snapshot", func(m map[string]any) bool { return m["type"] == "snapshot" })
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	a.w.Linger(ctx)
	if ctx.Err() != nil {
		t.Error("Linger waited for a run whose page offers no Self-reflect")
	}
}

// A page that followed the run gets its end and stays connected; Close
// ends its events.
func TestAPageKeepsItsEventsAfterTheEndUntilClose(t *testing.T) {
	dir := t.TempDir()
	a := attachTo(t, dir)
	a.feed(t, events.Run{Event: "run", State: events.RunRunning, Dir: dir})
	page := streamOf(t, a.w)
	page.find(t, "the snapshot", func(m map[string]any) bool { return m["type"] == "snapshot" })
	a.feed(t, events.Run{Event: "run", State: events.RunDone, Dir: dir}, events.Done{Event: "done", Exit: 0})
	a.w.Done(0)
	page.find(t, "the run's end", func(m map[string]any) bool { return m["type"] == "run" && runDone(m) })
	a.w.mu.Lock()
	watching := a.w.watching
	a.w.mu.Unlock()
	if watching != 1 {
		t.Errorf("%d pages follow the events once the run ended, want 1", watching)
	}
	select {
	case <-page.closed:
		t.Fatal("the events ended with the run")
	default:
	}
	a.w.Close()
	select {
	case <-page.closed:
	case <-time.After(30 * time.Second):
		t.Fatal("Close did not end the page's events")
	}
}

// The inputs form takes cancel, which goes to the run as an inputs reply that
// declines, answered once the run ends; any other request refuses it with
// what it takes, and sends nothing.
func TestOnlyTheInputsFormTakesCancel(t *testing.T) {
	a := attachTo(t, t.TempDir())
	a.feed(t, events.Run{Event: "run", State: events.RunStarting}, events.Inputs{Event: "inputs", Fields: []events.Field{{Name: "count"}}})
	got := a.post("answer", `{"id":"inputs","cancel":true}`, nil)
	r := a.reply(t, 1)
	if in, ok := r["inputs"].(map[string]any); r["cancel"] != true || !ok || len(in) != 0 {
		t.Errorf("the inputs reply %v", r)
	}
	a.feed(t, events.Done{Event: "done", Exit: 130, End: "cancelled"})
	if p := answer(t, got); p.code != http.StatusOK {
		t.Errorf("the cancel: %d %v", p.code, p.body)
	}
	for _, c := range []struct {
		id    string
		ev    any
		takes string
	}{
		{"q1", events.Question{Event: "question", ID: "q1", Step: "ask", Ask: "Go on?"}, takesQuestion},
		{"confirm", events.Confirm{Event: "confirm", File: "x.toml"}, takesConfirm},
		{"checkpoint", events.Checkpoint{Event: "checkpoint", Dir: "/runs/x", Saved: time.Now().UTC()}, takesCheckpoint},
		{"proceed", events.Proceed{Event: "proceed", Dir: "/runs/x", Why: "the file changed"}, takesProceed},
		{"authorize-1", events.Authorize{Event: "authorize", ID: "authorize-1", Servers: []events.AuthorizeServer{{Name: "tracker", State: events.AuthorizePending}}}, takesAuthorize},
	} {
		a := attachTo(t, t.TempDir())
		a.feed(t, events.Run{Event: "run", State: events.RunStarting}, c.ev)
		p := answer(t, a.post("answer", `{"id":"`+c.id+`","cancel":true}`, nil))
		if p.code != http.StatusBadRequest || !strings.Contains(fmt.Sprint(p.body["error"]), c.takes) {
			t.Errorf("a cancel of %s: %d %v", c.id, p.code, p.body)
		}
		if a.replied() != 0 {
			t.Errorf("a cancel of %s went to the run", c.id)
		}
	}
}

// The sign-in form takes paste with an address, retry or cancel, as an
// authorize reply that names the form, answered once the form changes. The
// paste's address goes in the reply, which rundir.AppendReply hands to the
// run's redirect address and keeps out of the run folder.
func TestTheSignInIsAnAuthorizeReply(t *testing.T) {
	a := attachTo(t, t.TempDir())
	form := events.Authorize{Event: "authorize", ID: "authorize-3", Redirect: "http://127.0.0.1:33418/callback",
		Servers: []events.AuthorizeServer{{Name: "tracker", URL: "https://mcp.example.com/mcp", State: events.AuthorizeFailed, Error: "access_denied"}}}
	a.feed(t, events.Run{Event: "run", State: events.RunStarting}, form)
	reqs := a.snapshot(t)["requests"].([]any)
	if r := reqs[0].(map[string]any); r["kind"] != "authorize" || r["authorize"].(map[string]any)["id"] != "authorize-3" {
		t.Fatalf("the page's request %v", r)
	}
	for _, bad := range []string{`{"id":"authorize-3"}`, `{"id":"authorize-3","authorize":{"action":"jump"}}`, `{"id":"authorize-3","authorize":{"action":"paste"}}`} {
		if p := answer(t, a.post("answer", bad, nil)); p.code != http.StatusBadRequest || a.replied() != 0 {
			t.Errorf("%s: %d %v", bad, p.code, p.body)
		}
	}
	got := a.post("answer", `{"id":"authorize-3","authorize":{"action":"retry","url":"ignored"}}`, nil)
	if r := a.reply(t, 1)["authorize"].(map[string]any); r["form"] != "authorize-3" || r["action"] != "retry" || r["url"] != nil {
		t.Errorf("the retry reply %v", r)
	}
	form.Servers[0].State, form.Servers[0].Link = events.AuthorizeOpen, "https://login.example.com/authorize?state=s2"
	a.feed(t, form)
	if p := answer(t, got); p.code != http.StatusOK {
		t.Errorf("the retry: %d %v", p.code, p.body)
	}
	got = a.post("answer", `{"id":"authorize-3","authorize":{"action":"paste","url":" http://127.0.0.1:33418/callback?code=c&state=s2 "}}`, nil)
	if r := a.reply(t, 2)["authorize"].(map[string]any); r["action"] != "paste" || r["url"] != "http://127.0.0.1:33418/callback?code=c&state=s2" {
		t.Errorf("the paste reply %v", r)
	}
	a.feed(t, events.Closed{Event: "closed", ID: "authorize-3"})
	if p := answer(t, got); p.code != http.StatusOK {
		t.Errorf("the paste: %d %v", p.code, p.body)
	}
}

// A form of harnesses takes method with a method's id, input with the
// text typed and skip, each an authorize reply that names the form. The
// input's text goes in the reply, which rundir.AppendReply hands to the
// form's intake and keeps out of the run folder.
func TestTheHarnessSignInTakesMethodInputAndSkip(t *testing.T) {
	a := attachTo(t, t.TempDir())
	form := events.Authorize{Event: "authorize", ID: "authorize-harness-1", Servers: []events.AuthorizeServer{}, Intake: "http://127.0.0.1:33419/intake",
		Harnesses: []events.AuthorizeHarness{{Name: "pi", Command: []string{"pi", "--acp"}, State: events.AuthorizeChoose, Skippable: true,
			Methods: []events.AuthorizeMethod{{ID: "login", Name: "Log in", Type: events.MethodTerminal, Args: []string{"login"}}}}}}
	a.feed(t, events.Run{Event: "run", State: events.RunStarting}, form)
	if p := answer(t, a.post("answer", `{"id":"authorize-harness-1","authorize":{"action":"method"}}`, nil)); p.code != http.StatusBadRequest || a.replied() != 0 {
		t.Errorf("a method with no id: %d %v", p.code, p.body)
	}
	got := a.post("answer", `{"id":"authorize-harness-1","authorize":{"action":"method","method":" login "}}`, nil)
	if r := a.reply(t, 1)["authorize"].(map[string]any); r["form"] != "authorize-harness-1" || r["action"] != "method" || r["method"] != "login" {
		t.Errorf("the method reply %v", r)
	}
	form.Harnesses[0].State, form.Harnesses[0].Method, form.Harnesses[0].Terminal = events.AuthorizeOpen, "login", []string{"Email:"}
	a.feed(t, form)
	if p := answer(t, got); p.code != http.StatusOK {
		t.Errorf("the method: %d %v", p.code, p.body)
	}
	got = a.post("answer", `{"id":"authorize-harness-1","authorize":{"action":"input","text":"me@example.com"}}`, nil)
	if r := a.reply(t, 2)["authorize"].(map[string]any); r["action"] != "input" || r["text"] != "me@example.com" || r["method"] != nil {
		t.Errorf("the input reply %v", r)
	}
	form.Harnesses[0].Terminal = []string{"Email: ***", "Code:"}
	a.feed(t, form)
	if p := answer(t, got); p.code != http.StatusOK {
		t.Errorf("the input: %d %v", p.code, p.body)
	}
	got = a.post("answer", `{"id":"authorize-harness-1","authorize":{"action":"skip","text":"ignored"}}`, nil)
	if r := a.reply(t, 3)["authorize"].(map[string]any); r["action"] != "skip" || r["text"] != nil {
		t.Errorf("the skip reply %v", r)
	}
	a.feed(t, events.Closed{Event: "closed", ID: "authorize-harness-1"})
	if p := answer(t, got); p.code != http.StatusOK {
		t.Errorf("the skip: %d %v", p.code, p.body)
	}
}
