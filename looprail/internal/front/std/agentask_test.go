package std

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
)

// agentQuestion is an agent's question with every field, whose check takes
// only a form whose n is 2.
func agentQuestion() engine.Question {
	return engine.Question{Step: "code", Ask: "How many?", Source: engine.SourceAgent, Kind: engine.QuestionForm,
		Options:     []engine.Option{{ID: "a", Label: "A", Description: "The first."}},
		Schema:      json.RawMessage(`{"type":"object","properties":{"n":{"type":"integer"}}}`),
		Default:     map[string]any{"n": 1.0},
		Attachments: []engine.Attachment{{Path: "/w/plan.md", Label: "plan", Size: 12, Type: "text/markdown"}},
		Check: func(a engine.Answer) error {
			if v, _ := a.Values.(map[string]any); v["n"] != 2.0 {
				return &engine.BadAnswer{Field: "values.n", Msg: "n must be 2"}
			}
			return nil
		}}
}

func asJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// An agent's question goes out with every field, and again with the
// operator's proposal under its id. An answer its check refuses is bad
// input naming the question and the field, and the question waits for the
// good answer, whose values and files reach the asker.
func TestAnAgentsQuestionCarriesEveryFieldAndChecksItsAnswer(t *testing.T) {
	s, in, out := pipe(t)
	q := agentQuestion()
	sent := make(chan string, 1)
	q.Sent = func(id string) { sent <- id }
	got := make(chan engine.Answer, 1)
	go func() {
		a, _ := s.Ask(context.Background(), q)
		got <- a
	}()
	ev := out.next()
	want := `{"event":"question","id":"q1","step":"code","ask":"How many?","source":"agent","kind":"form",` +
		`"options":[{"id":"a","label":"A","description":"The first."}],"schema":{"type":"object","properties":{"n":{"type":"integer"}}},` +
		`"default":{"n":1},"attachments":[{"path":"/w/plan.md","label":"plan","size":12,"type":"text/markdown"}],"waiting_on":"human"}`
	if g := asJSON(t, ev); g != asJSON(t, decode(t, want)) {
		t.Errorf("question\ngot  %s\nwant %s", g, want)
	}
	if id := <-sent; id != "q1" {
		t.Errorf("sent under %q", id)
	}

	q.Proposal = &engine.Proposal{Value: map[string]any{"n": 2.0}, Text: "two", Evidence: "the plan says two"}
	go s.Revise(q)
	ev = out.next()
	if ev["id"] != "q1" || asJSON(t, ev["proposal"]) != `{"evidence":"the plan says two","text":"two","value":{"n":2}}` {
		t.Errorf("revised question %v", ev)
	}

	io.WriteString(in, `{"answer":"q1","values":{"n":3},"id":"r1"}`+"\n")
	if ev := out.next(); ev["error"] != "bad input" || ev["field"] != "values.n" || ev["id"] != "q1" || ev["reply"] != "r1" || ev["message"] != "n must be 2" {
		t.Errorf("refused answer %v", ev)
	}
	io.WriteString(in, `{"answer":"q1","values":{"n":2},"files":["/w/up.txt"],"id":"r2"}`+"\n")
	if ev := out.next(); ev["event"] != "closed" || ev["id"] != "q1" || ev["reply"] != "r2" {
		t.Errorf("closed %v", ev)
	}
	a := <-got
	if !reflect.DeepEqual(a, engine.Answer{Values: map[string]any{"n": 2.0}, Files: []string{"/w/up.txt"}}) {
		t.Errorf("answer %+v", a)
	}
}

func decode(t *testing.T, s string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// An agent's question takes decline though its choices do not list it, and
// its check does not see it; answered by step name, it is still closed. An
// action it does not offer is refused naming the question. Any
// other question refuses decline as a choice it does not offer, and values
// or files. Values of null are refused as null.
func TestDeclineAnswersOnlyAnAgentsQuestion(t *testing.T) {
	s, in, out := pipe(t)
	got := make(chan engine.Answer, 1)
	go func() {
		a, _ := s.Ask(context.Background(), engine.Question{Step: "human", Ask: "Pick", Choices: []string{"a"}})
		got <- a
	}()
	out.next()
	io.WriteString(in, `{"answer":"q1","action":"decline"}`+"\n")
	if ev := out.next(); ev["error"] != "bad input" || ev["field"] != "action" || ev["id"] != nil {
		t.Errorf("decline of a human step's question %v", ev)
	}
	io.WriteString(in, `{"answer":"q1","values":"a"}`+"\n")
	if ev := out.next(); ev["error"] != "bad input" || ev["field"] != "values" {
		t.Errorf("values for a human step's question %v", ev)
	}
	io.WriteString(in, `{"answer":"q1","files":["/w/x"]}`+"\n")
	if ev := out.next(); ev["error"] != "bad input" || ev["field"] != "values" || !strings.Contains(fmt.Sprint(ev["message"]), "takes no values or files") {
		t.Errorf("files for a human step's question %v", ev)
	}
	io.WriteString(in, `{"answer":"q1","action":"a"}`+"\n")
	<-got

	q := agentQuestion()
	q.Step, q.Kind, q.Choices = "code", engine.QuestionChoice, []string{"a"}
	go func() {
		a, _ := s.Ask(context.Background(), q)
		got <- a
	}()
	out.next()
	io.WriteString(in, `{"answer":"q2","values":null}`+"\n")
	if ev := out.next(); ev["error"] != "bad input" || ev["field"] != "values" || !strings.HasPrefix(fmt.Sprint(ev["message"]), "values is null") {
		t.Errorf("null values for an agent's question %v", ev)
	}
	io.WriteString(in, `{"answer":"code","action":"nope"}`+"\n")
	if ev := out.next(); ev["error"] != "bad input" || ev["field"] != "action" || ev["id"] != "q2" {
		t.Errorf("a refused action on an agent's question %v", ev)
	}
	io.WriteString(in, `{"answer":"code","action":"decline"}`+"\n")
	if ev := out.next(); ev["event"] != "closed" || ev["id"] != "q2" || ev["reply"] != nil {
		t.Errorf("closed %v", ev)
	}
	if a := <-got; !reflect.DeepEqual(a, engine.Answer{Action: engine.ActionDecline, Declined: true}) {
		t.Errorf("answer %+v", a)
	}
}
