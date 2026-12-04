package std

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/acptest"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/flow"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

func TestFakeAgent(t *testing.T) { acptest.Serve() }

func operatorWork() operator.Work {
	queued := time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC)
	started := queued.Add(time.Second)
	item := 2
	return operator.Work{
		Running: []operator.TurnRecord{
			{ID: "t3", N: 3, Kind: operator.TurnInvestigation, Step: "test", Item: &item, Queued: queued, Started: &started},
			{ID: "t5", N: 4, Kind: operator.TurnNote, Step: "lint", Steps: []string{"lint", "build"}, Queued: queued, Started: &started},
		},
		Queue: []operator.TurnRecord{{ID: "t4", Kind: operator.TurnAnswer, Ask: "Why?", Queued: queued, Reply: "r1"}},
	}
}

// The operator's work and its turns are lines of their own, each turn with
// its folder relative to the run folder once it started, every running
// turn with the oldest as current, and no line of a turn's text goes out.
func TestTheOperatorsWorkAndTurnsAreLines(t *testing.T) {
	a := newAttached(t)
	s := a.s
	s.OperatorWork(operatorWork())
	ev := a.next()
	cur := ev["current"].(map[string]any)
	want(t, ev, map[string]any{"event": "operator_work"})
	want(t, cur, map[string]any{"id": "t3", "kind": "investigation", "step": "test", "item": 2.0, "dir": "operator/turns/3", "started": "2026-11-24T10:00:01Z"})
	running := ev["running"].([]any)
	if len(running) != 2 {
		t.Fatalf("running %v", running)
	}
	want(t, running[0].(map[string]any), map[string]any{"id": "t3", "dir": "operator/turns/3"})
	note := running[1].(map[string]any)
	want(t, note, map[string]any{"id": "t5", "kind": "note", "step": "lint", "dir": "operator/turns/4"})
	if steps, _ := note["steps"].([]any); len(steps) != 2 || steps[0] != "lint" || steps[1] != "build" {
		t.Errorf("the batched note's steps %v", note["steps"])
	}
	queued := ev["queue"].([]any)[0].(map[string]any)
	want(t, queued, map[string]any{"id": "t4", "kind": "answer", "ask": "Why?", "reply": "r1"})
	if queued["dir"] != nil || queued["started"] != nil {
		t.Errorf("a waiting turn %v", queued)
	}
	s.OperatorLine("t3", 0, "thought", "Reading the log.")
	a.none()
	s.OperatorWork(operator.Work{})
	if ev := a.next(); ev["event"] != "operator_work" || ev["current"] != nil || ev["running"] != nil || ev["queue"] != nil {
		t.Errorf("an idle operator %v", ev)
	}
	ended := time.Date(2026, 11, 24, 10, 1, 0, 0, time.UTC)
	r := operatorWork().Running[0]
	r.Ended, r.Outcome, r.Verdict, r.Result = &ended, operator.OutcomeDone, "answer", "the whole result"
	s.OperatorTurn(r)
	ev = a.next()
	turn := ev["turn"].(map[string]any)
	want(t, turn, map[string]any{"id": "t3", "dir": "operator/turns/3", "outcome": "done", "verdict": "answer", "ended": "2026-11-24T10:01:00Z"})
	if turn["result"] != nil {
		t.Errorf("the turn carries its result: %v", turn)
	}
}

// fakeOperator answers each question with one turn it reports to s, under
// the id of the reply that asked, refuses a reflection, and stops only t1.
type fakeOperator struct {
	s *Std
}

func (f fakeOperator) Ask(ctx context.Context, question string) (string, string, error) {
	f.s.OperatorTurn(operator.TurnRecord{ID: "t1", N: 1, Kind: operator.TurnAnswer, Ask: question, Outcome: operator.OutcomeFailed, Reply: operator.ReplyOf(ctx)})
	return "", "", errors.New("turn 1 failed")
}

func (f fakeOperator) Reflect(context.Context) (string, string, error) {
	return "", "", errors.New("the run still goes")
}

func (f fakeOperator) Stop(id string) error {
	if id != "t1" {
		return operator.ErrNoSuchTurn
	}
	return nil
}

// An operator reply is refused while the run has no operator, and when it
// is malformed; with one, an ask's outcome is the turn it made, a reflect
// the operator refuses is an error naming the reply, and so is a stop of
// no turn.
func TestAnOperatorReplyGoesToTheOperator(t *testing.T) {
	a := newAttached(t)
	s := a.s
	s.Begin(designFile(), ".")
	a.until("run")
	a.send(`{"operator":"ask","question":"Why?","id":"r0"}`)
	want(t, a.next(), map[string]any{"error": "not waiting", "reply": "r0"})
	s.SetOperator(fakeOperator{s: s})
	want(t, a.next(), map[string]any{"event": "run", "operator": true})
	for _, line := range []string{`{"operator":"ask","id":"b1"}`, `{"operator":"stop","id":"b1"}`, `{"operator":"nap","id":"b1"}`, `{"operator":3,"id":"b1"}`} {
		a.send(line)
		want(t, a.next(), map[string]any{"error": "bad input", "field": "operator", "reply": "b1"})
	}
	a.send(`{"operator":"ask","question":"Why?","id":"r1"}`)
	want(t, a.until("operator_turn")["turn"].(map[string]any), map[string]any{"reply": "r1", "outcome": "failed", "dir": "operator/turns/1"})
	a.send(`{"operator":"reflect","id":"r2"}`)
	want(t, a.next(), map[string]any{"error": "refused", "message": "the run still goes", "reply": "r2"})
	a.send(`{"operator":"stop","turn":"t9","id":"r3"}`)
	want(t, a.next(), map[string]any{"error": "refused", "message": operator.ErrNoSuchTurn.Error(), "reply": "r3"})
	a.send(`{"operator":"stop","turn":"t1","id":"r4"}`)
	a.none()
}

// TestAnAskedTurnIsReadFromItsFolder runs a looprail whose operator the
// fake harness plays, and asks it two questions once the run ended. The
// first's outcome is the operator_turn naming the reply, whose folder holds
// the answer. The second hangs: its lines are read from its folder while it
// runs, and a stop reply ends it.
func TestAnAskedTurnIsReadFromItsFolder(t *testing.T) {
	work, dir := t.TempDir(), filepath.Join(t.TempDir(), "run")
	plays := filepath.Join(work, "plays.json")
	respond, err := json.Marshal(operator.Entry{Kind: operator.EntryResponse, Response: &operator.Response{WhatHappened: "The fixture was missing."}})
	if err != nil {
		t.Fatal(err)
	}
	tool := "mcp__" + operator.ToolsServerName + "__"
	acptest.WritePlays(t, plays, acptest.Plays{TurnFile: filepath.Join(dir, operator.Dir, "turns", "current-{mcp:"+operator.SessionEnv+"}.json"), Plays: []acptest.Play{
		{When: "Hold on", Hang: true, Calls: []acptest.PlayCall{{Tool: tool + "log_read"}}},
		{When: "## Question", Reply: "It was missing.", Calls: []acptest.PlayCall{{Tool: tool + "respond",
			Append: filepath.Join(dir, operator.Dir, "turns", "{turn}", "journal.jsonl"), Line: string(respond)}}},
	}})
	argv := acptest.Command(t, "TestFakeAgent", "-play", plays, "-log", filepath.Join(work, "agent.log"))
	quoted := make([]string, len(argv))
	for i, arg := range argv {
		quoted[i] = strconv.Quote(arg)
	}
	path := filepath.Join(work, "w.toml")
	text := "[metadata]\nspec_version = \"1.0.0\"\nname = \"w\"\n\n[agents.watcher]\nlifetime = \"run\"\n\n[[agents.watcher.llm]]\ncommand = [" + strings.Join(quoted, ", ") + "]\n\n[operator]\nagent = { name = \"watcher\" }\n\n" +
		"[[step.ok]]\nkind = \"shell\"\ndescription = \"Passes.\"\nrun = [\"true\"]\n"
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := spec.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	a := newAttached(t)
	s := a.s
	s.Begin(f, ".")
	if _, err := flow.Run(context.Background(), flow.Config{File: f, Static: map[string]any{}, Dir: dir, Mode: flow.Fresh, Front: s, Output: io.Discard}); err != nil {
		t.Fatal(err)
	}
	for {
		if a.until("run")["operator"] == true {
			break
		}
	}

	a.send(`{"operator":"ask","question":"Why did it pass?","id":"r1"}`)
	var turn map[string]any
	for turn == nil {
		if got := a.until("operator_turn")["turn"].(map[string]any); got["reply"] == "r1" {
			turn = got
		}
	}
	want(t, turn, map[string]any{"kind": "answer", "ask": "Why did it pass?", "outcome": "done"})
	turnDir := filepath.Join(dir, filepath.FromSlash(turn["dir"].(string)))
	b, err := os.ReadFile(filepath.Join(turnDir, "turn.json"))
	if err != nil || !strings.Contains(string(b), "The fixture was missing.") {
		t.Fatalf("turn.json %s %v", b, err)
	}

	a.send(`{"operator":"ask","question":"Hold on, why?","id":"r2"}`)
	var current map[string]any
	for current == nil {
		ev := a.until("operator_work")
		if c, ok := ev["current"].(map[string]any); ok && c["reply"] == "r2" && c["dir"] != nil {
			current = c
		}
	}
	folder, err := operator.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	n, err := strconv.Atoi(filepath.Base(current["dir"].(string)))
	if err != nil {
		t.Fatal(err)
	}
	waitfor.WaitFor(t, "the held turn's tool call in its lines", func() bool {
		lines, _ := folder.Lines(n)
		for _, l := range lines {
			if l.Kind == "tool" && strings.Contains(l.Text, tool+"log_read") {
				return true
			}
		}
		return false
	})
	a.send(`{"operator":"stop","turn":"` + current["id"].(string) + `","id":"r3"}`)
	for {
		ev := a.next()
		if ev["event"] == "error" {
			t.Fatalf("an error came: %v", ev)
		}
		if ev["event"] == "operator_turn" && ev["turn"].(map[string]any)["reply"] == "r2" {
			want(t, ev["turn"].(map[string]any), map[string]any{"outcome": "stopped"})
			break
		}
	}
}
