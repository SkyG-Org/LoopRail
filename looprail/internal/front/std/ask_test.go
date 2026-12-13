package std

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

func TestAnswersGoToTheOldestQuestion(t *testing.T) {
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	s := New(inR, outW)
	lines := bufio.NewScanner(outR)
	next := func() map[string]any {
		t.Helper()
		if !lines.Scan() {
			t.Fatal("stdout closed")
		}
		var m map[string]any
		if err := json.Unmarshal(lines.Bytes(), &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	type answer struct {
		text string
		err  error
	}
	answers := make(chan answer, 2)
	ask := func(item int) {
		a, err := s.Ask(context.Background(), engine.Question{Step: "q", Item: &item, Ask: "?"})
		answers <- answer{a.Text, err}
	}
	go ask(0)
	if ev := next(); ev["event"] != "question" || ev["item"] != 0.0 {
		t.Fatalf("event %v", ev)
	}
	go ask(1)
	if ev := next(); ev["item"] != 1.0 {
		t.Fatalf("event %v", ev)
	}
	go io.WriteString(inW, "{\"answer\":\"q\",\"text\":\"first\"}\n[1]\n{\"answer\":\"q\"}\n")
	if a := <-answers; a.text != "first" {
		t.Errorf("first answer %+v", a)
	}
	for _, want := range []string{"not a JSON object", `an answer is`} {
		if ev := next(); ev["error"] != "bad input" || !strings.Contains(ev["message"].(string), want) {
			t.Errorf("event %v, want %s", ev, want)
		}
	}
	inW.Close()
	if a := <-answers; a.err != errClosed {
		t.Errorf("after stdin closed: %+v", a)
	}
}

func TestQuestionsCarryIDsAndAnswersFindThem(t *testing.T) {
	s, in, out := pipe(t)
	type answer struct {
		item int
		text string
	}
	answers := make(chan answer, 3)
	ask := func(step string, item int) {
		a, _ := s.Ask(context.Background(), engine.Question{Step: step, Item: &item, Ask: "?"})
		answers <- answer{item, a.Text}
	}
	for i, want := range []string{"q1", "q2", "q3"} {
		go ask("review", i)
		if ev := out.next(); ev["event"] != "question" || ev["id"] != want || ev["item"] != float64(i) || ev["waiting_on"] != "human" {
			t.Fatalf("event %v, want id %s", ev, want)
		}
	}
	io.WriteString(in, `{"answer":"q2","text":"second"}`+"\n")
	if a := <-answers; a != (answer{1, "second"}) {
		t.Errorf("answer by id reached %+v", a)
	}
	io.WriteString(in, `{"answer":"q2","text":"again"}`+"\n")
	if ev := out.next(); ev["error"] != "not waiting" || ev["id"] != "q2" || ev["step"] != nil {
		t.Errorf("event %v", ev)
	}
	io.WriteString(in, `{"answer":"review","text":"oldest"}`+"\n")
	if a := <-answers; a != (answer{0, "oldest"}) {
		t.Errorf("answer by step reached %+v", a)
	}
	io.WriteString(in, `{"answer":"q3","text":"third"}`+"\n")
	if a := <-answers; a != (answer{2, "third"}) {
		t.Errorf("answer by id reached %+v", a)
	}
	io.WriteString(in, `{"answer":"q9","text":"x"}`+"\n")
	if ev := out.next(); ev["error"] != "not waiting" || ev["step"] != "q9" {
		t.Errorf("an id never asked: %v", ev)
	}
}

func TestStepNamedLikeAnID(t *testing.T) {
	s, in, out := pipe(t)
	got := make(chan string, 1)
	go func() {
		a, _ := s.Ask(context.Background(), engine.Question{Step: "q7", Ask: "?"})
		got <- a.Text
	}()
	if ev := out.next(); ev["id"] != "q1" || ev["step"] != "q7" {
		t.Fatalf("event %v", ev)
	}
	io.WriteString(in, `{"answer":"q7","text":"by step"}`+"\n")
	if a := <-got; a != "by step" {
		t.Errorf("answer %q", a)
	}
}

// A question id always wins over a step of that name, so a producer that
// answers by id, as the MCP server does, never answers the wrong
// question.
func TestAnIDWinsOverAStepOfThatName(t *testing.T) {
	s, in, out := pipe(t)
	got := map[string]chan string{"q2": make(chan string, 1), "other": make(chan string, 1)}
	ids := map[any]any{}
	for _, step := range []string{"q2", "other"} {
		go func() {
			a, _ := s.Ask(context.Background(), engine.Question{Step: step, Ask: "?"})
			got[step] <- a.Text
		}()
		ev := out.next()
		ids[ev["step"]] = ev["id"]
	}
	if ids["q2"] != "q1" || ids["other"] != "q2" {
		t.Fatalf("ids %v", ids)
	}
	io.WriteString(in, `{"answer":"q2","text":"by id"}`+"\n")
	if a := <-got["other"]; a != "by id" {
		t.Errorf("q2 answered step other with %q", a)
	}
	io.WriteString(in, `{"answer":"q1","text":"step q2"}`+"\n")
	if a := <-got["q2"]; a != "step q2" {
		t.Errorf("step q2 got %q", a)
	}
}

func failureQuestion() engine.Question {
	return engine.Question{Step: "test", Ask: engine.FailedAsk("test", spec.KindShell, errors.New("exit 1")), Choices: slices.Clone(engine.FailureChoices),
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
	if a := <-got; !reflect.DeepEqual(a, engine.Answer{Action: engine.ActionFix, Text: "cp testdata/g.json .tmp/"}) {
		t.Errorf("answer %+v", a)
	}
	s.Revise(q)
	go s.Operator(engine.OperatorEvent{Kind: engine.OperatorNote, Step: "test"})
	if ev := out.next(); ev["event"] != "operator" {
		t.Errorf("a question answered was sent again: %v", ev)
	}
}

// With no operator, a failure question goes out as it always has, in the
// words clients see, and says it waits on a person.
func TestAQuestionWithNoOperatorIsUnchanged(t *testing.T) {
	var buf bytes.Buffer
	s := New(strings.NewReader(""), &buf)
	s.Ask(context.Background(), failureQuestion())
	want := `{"event":"question","id":"q1","step":"test","ask":"Step test failed: exit 1. Continue, or stop?","choices":["retry","skip","stop"],"failure":{"error":"exit 1"},"waiting_on":"human"}` + "\n"
	if buf.String() != want {
		t.Errorf("got  %s\nwant %s", buf.String(), want)
	}
}

// A failure, with the operator's whole response, is written in the question
// event as the engine's JSON of it writes it.
func TestAFailureIsWrittenAsTheEngineWritesIt(t *testing.T) {
	failure := func(f *engine.Failure) json.RawMessage {
		var buf bytes.Buffer
		q := failureQuestion()
		q.Failure = f
		New(strings.NewReader(""), &buf).Ask(context.Background(), q)
		var ev struct {
			Failure json.RawMessage `json:"failure"`
		}
		if err := json.Unmarshal(buf.Bytes(), &ev); err != nil {
			t.Fatal(err)
		}
		return ev.Failure
	}
	for _, f := range []*engine.Failure{
		{Error: "exit 1"},
		{Error: "e", Output: "o", Log: "l", Summary: "s", Reply: "r", SessionError: "se", Operator: &engine.OperatorResponse{
			Verdict: engine.VerdictAnswer, WhatHappened: "w", LikelyCause: "c", Confidence: "high",
			Recommended: &engine.Recommendation{Choice: "retry", Text: "t", Evidence: "e"},
			Fix: &engine.FixProposal{Number: 1, Kind: "shell", Description: "d", Commands: []string{"cp a b"}, Script: true, Verify: []string{"test -f b"},
				Brief: "b", Reverts: "rm b", Checked: []string{"a exists"}},
			AccessMissing: []engine.AccessRequest{{What: "w", Why: "y"}, {What: "x"}}, WouldHelp: []string{"h"}, LookedAt: []string{"l"}, RuledOut: []string{"r"}}},
		{Error: "e", Operator: &engine.OperatorResponse{Verdict: engine.VerdictGiveUp}},
	} {
		want, err := json.Marshal(f)
		if err != nil {
			t.Fatal(err)
		}
		if got := failure(f); string(got) != string(want) {
			t.Errorf("got  %s\nwant %s", got, want)
		}
	}
	if failure(nil) != nil {
		t.Error("no failure is sent as one")
	}
}

// The operator's question of the turns it has queued at the run's end is
// about no step: its event carries about and an empty step, and its answer
// names one of its choices by its id.
func TestTheOperatorsQuestionIsAboutNoStep(t *testing.T) {
	if engine.AboutOperatorQueue != events.AboutOperatorQueue {
		t.Fatalf("engine says %q, events %q", engine.AboutOperatorQueue, events.AboutOperatorQueue)
	}
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	s := New(inR, outW)
	lines := bufio.NewScanner(outR)
	got := make(chan engine.Answer, 1)
	go func() {
		a, _ := s.Ask(context.Background(), engine.Question{About: engine.AboutOperatorQueue, Ask: "3 turns queued",
			Choices: []string{engine.OperatorFinish, engine.OperatorClose}})
		got <- a
	}()
	if !lines.Scan() {
		t.Fatal("stdout closed")
	}
	var ev map[string]any
	if err := json.Unmarshal(lines.Bytes(), &ev); err != nil {
		t.Fatal(err)
	}
	if step, ok := ev["step"]; ev["event"] != "question" || ev["about"] != "operator_queue" || !ok || step != "" {
		t.Fatalf("event %v", ev)
	}
	go io.WriteString(inW, `{"answer":"`+ev["id"].(string)+`","action":"finish"}`+"\n")
	if !lines.Scan() || !strings.Contains(lines.Text(), `"event":"closed"`) {
		t.Errorf("the answered question did not close: %s", lines.Text())
	}
	if a := <-got; a.Action != engine.OperatorFinish {
		t.Errorf("answer %+v", a)
	}
	inW.Close()
}

// The operator's question of a command it asks a person to run carries the
// command, and takes run_edited with the command to run as its text.
func TestTheOperatorsCommandQuestion(t *testing.T) {
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	s := New(inR, outW)
	lines := bufio.NewScanner(outR)
	got := make(chan engine.Answer, 1)
	go func() {
		a, _ := s.Ask(context.Background(), engine.Question{About: engine.AboutOperatorCommand, Ask: "Run make test?",
			Choices: []string{engine.CommandRun, engine.CommandRunEdited, engine.CommandDecline}, Command: &engine.CommandAsk{Run: "make test", Cwd: "/w", Why: "w"}})
		got <- a
	}()
	if !lines.Scan() {
		t.Fatal("stdout closed")
	}
	var ev events.Question
	if err := json.Unmarshal(lines.Bytes(), &ev); err != nil {
		t.Fatal(err)
	}
	if ev.About != events.AboutOperatorCommand || ev.Command == nil || ev.Command.Run != "make test" || ev.Command.Cwd != "/w" {
		t.Fatalf("event %s", lines.Bytes())
	}
	go io.WriteString(inW, `{"answer":"`+ev.ID+`","action":"run_edited","text":"make test -v"}`+"\n")
	if !lines.Scan() || !strings.Contains(lines.Text(), `"event":"closed"`) {
		t.Errorf("the answered question did not close: %s", lines.Text())
	}
	if a := <-got; a.Action != engine.CommandRunEdited || a.Text != "make test -v" {
		t.Errorf("answer %+v", a)
	}
	inW.Close()
}

// The actions a reply names that a question's choices need not list are
// the engine's, which decides what an answer means: a front end that
// builds a reply from the protocol's names asks for the action it means.
func TestTheReplyActionsAreTheEngines(t *testing.T) {
	for _, names := range [][2]string{
		{events.ActionDecline, engine.ActionDecline},
		{events.CommandRun, engine.CommandRun},
		{events.CommandRunEdited, engine.CommandRunEdited},
		{events.CommandDecline, engine.CommandDecline},
	} {
		if names[0] != names[1] {
			t.Errorf("the protocol names the action %q, the engine %q", names[0], names[1])
		}
	}
}
