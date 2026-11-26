package std

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
)

// askState is the questions waiting for their answers, and how many were
// asked, which numbers their ids.
type askState struct {
	mu      sync.Mutex
	waiting []*waiter
	asked   int
}

// waiter is a question waiting for its answer.
type waiter struct {
	id      string
	step    string
	item    *int
	choices []string
	ch      chan engine.Answer
}

// Ask sends a question event and waits for its answer on stdin. The
// question's id is given and its event sent under the lock that queues it,
// so the ids go out in the order the questions wait. A question the run
// stops waiting for, as when ctx is cancelled, is sent as closed.
func (s *Std) Ask(ctx context.Context, q engine.Question) (engine.Answer, error) {
	w := &waiter{step: q.Step, item: q.Item, choices: q.Choices, ch: make(chan engine.Answer, 1)}
	s.ask.mu.Lock()
	s.ask.asked++
	w.id = questionID(s.ask.asked)
	s.ask.waiting = append(s.ask.waiting, w)
	s.emit(questionEvent(w.id, q))
	s.ask.mu.Unlock()
	var err error
	select {
	case a := <-w.ch:
		return a, nil
	case <-ctx.Done():
		err = ctx.Err()
	case <-s.eof:
		err = errClosed
	}
	s.ask.mu.Lock()
	n := len(s.ask.waiting)
	s.ask.waiting = slices.DeleteFunc(s.ask.waiting, func(o *waiter) bool { return o == w })
	// The run stops waiting for a question no answer took. With stdin
	// closed no answer can come, and the run ends on it.
	if len(s.ask.waiting) < n && err != errClosed {
		s.emit(events.Closed{Event: "closed", ID: w.id})
	}
	s.ask.mu.Unlock()
	select {
	case a := <-w.ch:
		return a, nil
	default:
		return engine.Answer{}, err
	}
}

// Revise sends the question event of the question waiting for q's step and
// item again, under its id, with q's content, and the question takes q's
// choices from then on. It makes Std an engine.Reviser. A question no
// longer waiting is left alone.
func (s *Std) Revise(q engine.Question) {
	s.ask.mu.Lock()
	defer s.ask.mu.Unlock()
	i := slices.IndexFunc(s.ask.waiting, func(w *waiter) bool { return w.step == q.Step && sameItem(w.item, q.Item) })
	if i < 0 {
		return
	}
	w := s.ask.waiting[i]
	w.choices = q.Choices
	s.emit(questionEvent(w.id, q))
}

func sameItem(a, b *int) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

func questionID(n int) string {
	return "q" + strconv.Itoa(n)
}

func questionEvent(id string, q engine.Question) events.Question {
	return events.Question{Event: "question", ID: id, Step: q.Step, Item: q.Item, Ask: q.Ask, Choices: q.Choices, Failure: failure(q.Failure), About: q.About}
}

func failure(f *engine.Failure) *events.Failure {
	if f == nil {
		return nil
	}
	return &events.Failure{Error: f.Error, Output: f.Output, Log: f.Log, Summary: f.Summary, Reply: f.Reply,
		SessionError: f.SessionError, Operator: operatorResponse(f.Operator)}
}

func operatorResponse(o *engine.OperatorResponse) *events.OperatorResponse {
	if o == nil {
		return nil
	}
	out := &events.OperatorResponse{Verdict: o.Verdict, WhatHappened: o.WhatHappened, LikelyCause: o.LikelyCause, Confidence: o.Confidence,
		WouldHelp: o.WouldHelp, LookedAt: o.LookedAt, RuledOut: o.RuledOut}
	if r := o.Recommended; r != nil {
		out.Recommended = &events.Recommendation{Choice: r.Choice, Text: r.Text, Evidence: r.Evidence}
	}
	if f := o.Fix; f != nil {
		out.Fix = &events.FixProposal{Number: f.Number, Kind: f.Kind, Description: f.Description, Commands: f.Commands, Brief: f.Brief}
	}
	for _, a := range o.AccessMissing {
		out.AccessMissing = append(out.AccessMissing, events.AccessRequest{What: a.What, Why: a.Why})
	}
	return out
}

// answerReply hands an answer to the question it names. An answer that
// carries an id closes the question with a closed event naming it.
func (s *Std) answerReply(_ json.RawMessage, line []byte) {
	var a struct {
		Answer *string `json:"answer"`
		Text   *string `json:"text"`
		Action *string `json:"action"`
		ID     *string `json:"id"`
	}
	if err := json.Unmarshal(line, &a); err != nil || a.Answer == nil || a.Text == nil && a.Action == nil {
		s.refuseReply(line, badInput("", `an answer is {"answer":"<question id or step>","text":"..."} or {"answer":"<question id or step>","action":"<choice>"}`))
		return
	}
	ans := engine.Answer{}
	if a.Text != nil {
		ans.Text = *a.Text
	}
	if a.Action != nil {
		ans.Action = *a.Action
	}
	w, wasID, bad := s.take(*a.Answer, ans.Action)
	switch {
	case bad != "":
		s.refuseReply(line, badInput("action", bad))
	case w != nil:
		// The closed event goes out before the run hears the answer, so it
		// comes ahead of what the answer makes the run send.
		if a.ID != nil {
			s.emit(events.Closed{Event: "closed", ID: w.id, Reply: *a.ID})
		}
		w.ch <- ans
	case wasID:
		s.refuseReply(line, events.Error{Error: events.NotWaiting, ID: *a.Answer})
	default:
		s.refuseReply(line, events.Error{Error: events.NotWaiting, Step: *a.Answer})
	}
}

// take removes and returns the question whose id is key or, when none
// waiting has that id, the oldest question waiting for the step named key.
// wasID says no question is taken and key is the id of one asked before.
// An action the question does not offer takes nothing, and bad says why.
func (s *Std) take(key, action string) (w *waiter, wasID bool, bad string) {
	s.ask.mu.Lock()
	defer s.ask.mu.Unlock()
	i := slices.IndexFunc(s.ask.waiting, func(w *waiter) bool { return w.id == key })
	if i < 0 {
		i = slices.IndexFunc(s.ask.waiting, func(w *waiter) bool { return w.step == key })
	}
	if i < 0 {
		n, err := strconv.Atoi(strings.TrimPrefix(key, "q"))
		return nil, err == nil && n >= 1 && n <= s.ask.asked && key == questionID(n), ""
	}
	w = s.ask.waiting[i]
	if action != "" && !slices.Contains(w.choices, action) {
		if len(w.choices) == 0 {
			return nil, false, fmt.Sprintf("question %s offers no choices; answer it with text", w.id)
		}
		return nil, false, fmt.Sprintf("%q is not a choice of question %s; choose %s", action, w.id, strings.Join(w.choices, ", "))
	}
	s.ask.waiting = slices.Delete(s.ask.waiting, i, i+1)
	return w, false, ""
}
