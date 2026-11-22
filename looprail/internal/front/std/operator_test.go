package std

import (
	"bytes"
	"context"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/LoopRail/looprail/internal/run/engine"
)

func failureQuestion() engine.Question {
	return engine.Question{Step: "test", Ask: "Step test failed. Continue, or stop?", Choices: slices.Clone(engine.FailureChoices),
		Failure: &engine.Failure{Error: "exit 1"}}
}

func TestARevisedQuestionIsSentAgainAndTakesFix(t *testing.T) {
	s, in, out := pipe(t)
	got := make(chan engine.Answer, 1)
	q := failureQuestion()
	go func() {
		a, _ := s.Ask(context.Background(), q)
		got <- a
	}()
	if ev := out.next(); ev["event"] != "question" || ev["id"] != "q1" {
		t.Fatalf("event %v", ev)
	}
	io.WriteString(in, `{"answer":"q1","action":"fix","text":"cp a b"}`+"\n")
	if ev := out.next(); ev["error"] != "bad input" || ev["field"] != "action" || !strings.Contains(ev["message"].(string), `"fix" is not a choice`) {
		t.Fatalf("fix before any proposal: %v", ev)
	}

	q.Choices = append(q.Choices, engine.ActionFix)
	q.Failure = &engine.Failure{Error: "exit 1", Operator: &engine.OperatorResponse{Verdict: engine.VerdictAnswer, WhatHappened: "No fixture.",
		Fix: &engine.FixProposal{Number: 1, Kind: "shell", Description: "Copy the fixture.", Commands: []string{"cp testdata/f.json .tmp/"}}}}
	s.Revise(engine.Question{Step: "other", Choices: []string{"x"}})
	go s.Revise(q)
	ev := out.next()
	if ev["event"] != "question" || ev["id"] != "q1" || !slices.Contains(ev["choices"].([]any), any("fix")) {
		t.Fatalf("revised question %v", ev)
	}
	op := ev["failure"].(map[string]any)["operator"].(map[string]any)
	if op["fix"].(map[string]any)["commands"].([]any)[0] != "cp testdata/f.json .tmp/" {
		t.Errorf("revised question lacks the fix: %v", op)
	}

	io.WriteString(in, `{"answer":"q1","action":"fix","text":"cp testdata/g.json .tmp/"}`+"\n")
	if a := <-got; a != (engine.Answer{Action: engine.ActionFix, Text: "cp testdata/g.json .tmp/"}) {
		t.Errorf("answer %+v", a)
	}
	s.Revise(q)
	go s.Operator(engine.OperatorEvent{Kind: engine.OperatorNote, Step: "test"})
	if ev := out.next(); ev["event"] != "operator" {
		t.Errorf("a question answered was sent again: %v", ev)
	}
}

func TestAnOperatorEventIsAnOperatorLine(t *testing.T) {
	s, _, out := pipe(t)
	item := 1
	go s.Operator(engine.OperatorEvent{Kind: engine.OperatorInvestigation, Step: "test", Item: &item, Text: strings.Repeat("n", 400),
		Tokens: &engine.Tokens{In: 10, Out: 2}, Seconds: 3.5, Verdict: engine.VerdictGiveUp})
	ev := out.next()
	want := map[string]any{"event": "operator", "kind": "investigation", "step": "test", "item": 1.0, "seconds": 3.5, "verdict": "give_up"}
	for k, v := range want {
		if ev[k] != v {
			t.Errorf("%s is %v, want %v: %v", k, ev[k], v, ev)
		}
	}
	if text := ev["text"].(string); len([]rune(text)) != 301 || !strings.HasSuffix(text, "…") {
		t.Errorf("text not cut to 300 characters: %d", len([]rune(text)))
	}
	if tok := ev["tokens"].(map[string]any); tok["in"] != 10.0 || tok["out"] != 2.0 {
		t.Errorf("tokens %v", tok)
	}
}

// With no operator, a failure question goes out as it always has.
func TestAQuestionWithNoOperatorIsUnchanged(t *testing.T) {
	var buf bytes.Buffer
	s := New(strings.NewReader(""), &buf)
	s.Ask(context.Background(), failureQuestion())
	want := `{"event":"question","id":"q1","step":"test","ask":"Step test failed. Continue, or stop?","choices":["retry","skip","stop"],"failure":{"error":"exit 1"}}` + "\n"
	if buf.String() != want {
		t.Errorf("got  %s\nwant %s", buf.String(), want)
	}
}
