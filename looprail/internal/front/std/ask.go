package std

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
)

// askState is the questions waiting for their answers, and how many were
// asked, which numbers their ids.
type askState struct {
	mu      sync.Mutex
	waiting []*waiter
	asked   int
}

// waiter is a question waiting for its answer. agent marks an agent's
// question, typed a question of a kind, an agent's or a human step's with
// input, which takes values, about a question about no step, and check is
// the question's check of an answer.
type waiter struct {
	id      string
	step    string
	item    *int
	choices []string
	agent   bool
	typed   bool
	about   bool
	// wait marks a wait step waiting on its condition, which takes no
	// answer.
	wait  bool
	check func(engine.Answer) error
	ch    chan engine.Answer
}

// Ask sends a question event and waits for its answer on stdin. The
// question's id is given and its event sent under the lock that queues it,
// so the ids go out in the order the questions wait. A question the run
// stops waiting for, as when ctx is cancelled, is sent as closed.
func (s *Std) Ask(ctx context.Context, q engine.Question) (engine.Answer, error) {
	w := &waiter{step: q.Step, item: q.Item, choices: q.Choices, agent: q.Source == engine.SourceAgent, typed: q.Typed(), about: q.About != "", check: q.Check, ch: make(chan engine.Answer, 1)}
	s.ask.mu.Lock()
	s.ask.asked++
	w.id = questionID(s.ask.asked)
	s.ask.waiting = append(s.ask.waiting, w)
	s.emit(questionEvent(w.id, q))
	s.ask.mu.Unlock()
	if q.Sent != nil {
		q.Sent(w.id)
	}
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
// choices from then on, and its check when it has one. It makes Std an
// engine.Reviser. A question no longer waiting is left alone.
func (s *Std) Revise(q engine.Question) {
	s.ask.mu.Lock()
	defer s.ask.mu.Unlock()
	i := slices.IndexFunc(s.ask.waiting, func(w *waiter) bool { return w.step == q.Step && sameItem(w.item, q.Item) && !w.wait })
	if i < 0 {
		return
	}
	w := s.ask.waiting[i]
	w.choices = q.Choices
	if q.Check != nil {
		w.check = q.Check
	}
	s.emit(questionEvent(w.id, q))
}

func sameItem(a, b *int) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

func questionID(n int) string {
	return "q" + strconv.Itoa(n)
}

func questionEvent(id string, q engine.Question) events.Question {
	return events.Question{Event: "question", ID: id, Step: q.Step, Item: q.Item, Ask: q.Ask, Choices: q.Choices, Failure: failure(q.Failure), About: q.About,
		Command: commandAsk(q.Command), Source: q.Source, Kind: q.Kind, Options: attach.OptionsOf(q.Options), Schema: q.Schema, Default: q.Default,
		Attachments: attach.AttachmentsOf(q.Attachments), Proposal: attach.ProposalOf(q.Proposal),
		WaitingOn: events.WaitingOnHuman}
}

func commandAsk(c *engine.CommandAsk) *events.CommandAsk {
	if c == nil {
		return nil
	}
	return &events.CommandAsk{Run: c.Run, Cwd: c.Cwd, Why: c.Why}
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
		out.Fix = &events.FixProposal{Number: f.Number, Kind: f.Kind, Description: f.Description, Commands: f.Commands, Script: f.Script,
			Verify: f.Verify, Brief: f.Brief, Reverts: f.Reverts, Checked: f.Checked}
	}
	for _, a := range o.AccessMissing {
		out.AccessMissing = append(out.AccessMissing, events.AccessRequest{What: a.What, Why: a.Why})
	}
	return out
}

// answerReply hands an answer to the question it names. An answer that
// carries an id closes the question with a closed event naming it, and so
// does any answer to an agent's question or to a question about no step:
// its step's status does not change when it is answered, or it has no
// step, so nothing else would close it.
func (s *Std) answerReply(_ json.RawMessage, line []byte) {
	var a struct {
		Answer *string         `json:"answer"`
		Text   *string         `json:"text"`
		Action *string         `json:"action"`
		Values json.RawMessage `json:"values"`
		Files  []string        `json:"files"`
		ID     *string         `json:"id"`
	}
	err := json.Unmarshal(line, &a)
	hasValues := len(a.Values) > 0 && string(a.Values) != "null"
	if err == nil && a.Answer != nil && string(a.Values) == "null" {
		s.refuseReply(line, badInput("values", "values is null; give a value, or answer with text or action"))
		return
	}
	if err != nil || a.Answer == nil || a.Text == nil && a.Action == nil && !hasValues && len(a.Files) == 0 {
		s.refuseReply(line, badInput("", `an answer is {"answer":"<question id or step>","text":"..."}, {"answer":"<question id or step>","action":"<choice>"} or {"answer":"<question id or step>","values":<value>}`))
		return
	}
	ans := engine.Answer{Files: a.Files}
	if a.Text != nil {
		ans.Text = *a.Text
	}
	if a.Action != nil {
		ans.Action = *a.Action
	}
	if hasValues {
		json.Unmarshal(a.Values, &ans.Values)
	}
	w, wasID, bad := s.take(*a.Answer, ans)
	switch {
	case bad != nil:
		s.refuseReply(line, *bad)
	case w != nil:
		if w.agent {
			ans.Declined = ans.Action == engine.ActionDecline
		}
		// The closed event goes out before the run hears the answer, so it
		// comes ahead of what the answer makes the run send.
		switch {
		case a.ID != nil:
			s.emit(events.Closed{Event: "closed", ID: w.id, Reply: *a.ID})
		case w.agent || w.about:
			s.emit(events.Closed{Event: "closed", ID: w.id})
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
// An answer the question refuses takes nothing, and bad says why: an
// action it does not offer, values or files for a question that is not
// typed, or what its check finds wrong, as files or text beside the value
// for a human step's typed question. An agent's question always takes
// decline, which its check does not see.
func (s *Std) take(key string, ans engine.Answer) (w *waiter, wasID bool, bad *events.Error) {
	s.ask.mu.Lock()
	defer s.ask.mu.Unlock()
	i := slices.IndexFunc(s.ask.waiting, func(w *waiter) bool { return w.id == key })
	if i < 0 {
		i = slices.IndexFunc(s.ask.waiting, func(w *waiter) bool { return w.step == key && !w.wait })
	}
	if i < 0 {
		n, err := strconv.Atoi(strings.TrimPrefix(key, "q"))
		return nil, err == nil && n >= 1 && n <= s.ask.asked && key == questionID(n), nil
	}
	if w = s.ask.waiting[i]; w.wait {
		e := badInput("answer", fmt.Sprintf("%s is step %s waiting on its condition, which no answer ends", w.id, w.step))
		e.ID = w.id
		return nil, false, &e
	}
	declined := w.agent && ans.Action == engine.ActionDecline
	if ans.Action != "" && !declined && !slices.Contains(w.choices, ans.Action) {
		e := badInput("action", fmt.Sprintf("%q is not a choice of question %s; choose %s", ans.Action, w.id, strings.Join(w.choices, ", ")))
		if len(w.choices) == 0 {
			e.Message = fmt.Sprintf("question %s offers no choices; answer it with text", w.id)
		}
		if w.typed {
			e.ID = w.id
		}
		return nil, false, &e
	}
	if !w.typed && (ans.Values != nil || len(ans.Files) > 0) {
		e := badInput("values", fmt.Sprintf("question %s takes no values or files; answer it with text or action", w.id))
		return nil, false, &e
	}
	if w.check != nil && !declined {
		if err := w.check(ans); err != nil {
			e := badInput("values", err.Error())
			var ba *engine.BadAnswer
			if errors.As(err, &ba) && ba.Field != "" {
				e.Field = ba.Field
			}
			e.ID = w.id
			return nil, false, &e
		}
	}
	s.ask.waiting = slices.Delete(s.ask.waiting, i, i+1)
	return w, false, nil
}

// ShowWait sends a wait step's wait as a question event that waits on its
// condition, under an id of its own: waiting_on wait, with the step's
// description, its condition, when it began to wait and what it met so
// far, and no ask or choices; each Update of what it returns sends it again
// under its id. An answer to it is refused. Its End sends it as closed, and
// counts the time it waited in the done event's wait_ms. It makes Std an
// engine.WaitShower.
func (s *Std) ShowWait(wt engine.Wait) engine.WaitShown {
	w := &waiter{step: wt.Step, item: wt.Item, wait: true}
	began := time.Now()
	s.ask.mu.Lock()
	s.ask.asked++
	w.id = questionID(s.ask.asked)
	s.ask.waiting = append(s.ask.waiting, w)
	s.emit(waitQuestion(w.id, wt))
	s.ask.mu.Unlock()
	var once sync.Once
	return engine.WaitShown{
		Update: func(wt engine.Wait) {
			s.ask.mu.Lock()
			defer s.ask.mu.Unlock()
			if slices.Contains(s.ask.waiting, w) {
				s.emit(waitQuestion(w.id, wt))
			}
		},
		End: func() {
			once.Do(func() {
				s.ask.mu.Lock()
				defer s.ask.mu.Unlock()
				n := len(s.ask.waiting)
				s.ask.waiting = slices.DeleteFunc(s.ask.waiting, func(o *waiter) bool { return o == w })
				if len(s.ask.waiting) < n {
					s.waitMs.Add(time.Since(began).Milliseconds())
					s.emit(events.Closed{Event: "closed", ID: w.id})
				}
			})
		},
	}
}

// waitQuestion is the question event of the wait wt, under id.
func waitQuestion(id string, wt engine.Wait) events.Question {
	since := wt.Since
	q := events.Question{Event: "question", ID: id, Step: wt.Step, Item: wt.Item, WaitingOn: events.WaitingOnWait,
		Description: wt.Description, Until: wt.Until, Since: &since, Attempt: wt.Attempt, Attempts: wt.Attempts, Timeout: wt.Timeout,
		TimeoutAt: wt.TimeoutAt, RetryAt: wt.RetryAt, TakesSignal: wt.Signal, Runs: wt.Command}
	if wt.API != nil {
		api := events.WaitAPI(*wt.API)
		q.API = &api
	}
	return q
}
