// Package std is the --std front end: events go to stdout and answers come
// from stdin, one JSON object per line.
package std

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SkyG-Org/LoopRail/looprail/internal/run/engine"
	"github.com/SkyG-Org/LoopRail/looprail/internal/run/flow"
	"github.com/SkyG-Org/LoopRail/looprail/internal/spec"
)

var errClosed = errors.New("stdin is closed")

type Std struct {
	out io.Writer
	wmu sync.Mutex

	mu      sync.Mutex
	inputs  chan map[string]any
	resume  chan bool
	waiting []*waiter
	asked   int
	eof     chan struct{}

	// lmu guards the limits event: the latest usage, what was sent and
	// when, so it goes out at most once per limitsEvery.
	lmu         sync.Mutex
	limitsEvery time.Duration
	latest      map[string]engine.Usage
	sent        map[string]engine.Usage
	sentAt      time.Time
	// timer sends the latest usage once limitsEvery has passed; it is nil
	// when none is due, and Done stops it.
	timer *time.Timer
	done  bool

	// smu guards whether the file's steps were listed, and the state each
	// step was listed with ahead of its own event.
	smu    sync.Mutex
	listed bool
	early  map[string]engine.Event
	// changes is the run's total as the latest step events carry it.
	changes *engine.Changes

	// vmu guards the unfinished line of thinking of each step and item.
	vmu     sync.Mutex
	partial map[string]thought
}

type thought struct {
	step string
	item *int
	text string
}

// waiter is a question waiting for its answer.
type waiter struct {
	id      string
	step    string
	item    *int
	choices []string
	ch      chan engine.Answer
}

// New starts reading answers from in.
func New(in io.Reader, out io.Writer) *Std {
	s := &Std{out: out, eof: make(chan struct{}), limitsEvery: 250 * time.Millisecond}
	go s.read(in)
	return s
}

type errorEvent struct {
	Event   string `json:"event"`
	Error   string `json:"error"`
	Field   string `json:"field,omitempty"`
	ID      string `json:"id,omitempty"`
	Step    string `json:"step,omitempty"`
	Message string `json:"message,omitempty"`
}

func badInput(field, msg string) errorEvent {
	return errorEvent{Event: "error", Error: "bad input", Field: field, Message: msg}
}

func (s *Std) emit(v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	s.wmu.Lock()
	defer s.wmu.Unlock()
	s.out.Write(append(b, '\n'))
}

func (s *Std) read(in io.Reader) {
	defer close(s.eof)
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 64<<10), 16<<20)
	for sc.Scan() {
		if line := bytes.TrimSpace(sc.Bytes()); len(line) > 0 {
			s.dispatch(line)
		}
	}
}

func (s *Std) dispatch(line []byte) {
	var msg map[string]json.RawMessage
	if err := json.Unmarshal(line, &msg); err != nil || msg == nil {
		s.emit(badInput("", "not a JSON object"))
		return
	}
	switch {
	case msg["inputs"] != nil:
		s.inputsLine(msg["inputs"])
	case msg["continue"] != nil:
		s.continueLine(msg["continue"])
	case msg["answer"] != nil:
		s.answerLine(line)
	default:
		s.emit(badInput("", "expected inputs, continue or answer"))
	}
}

func (s *Std) inputsLine(raw json.RawMessage) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var values map[string]any
	if err := dec.Decode(&values); err != nil || values == nil {
		s.emit(badInput("", "inputs must be a JSON object"))
		return
	}
	s.mu.Lock()
	ch := s.inputs
	s.mu.Unlock()
	select {
	case ch <- values:
	default:
		s.emit(errorEvent{Event: "error", Error: "not waiting", Message: "the inputs are already in"})
	}
}

func (s *Std) answerLine(line []byte) {
	var a struct {
		Answer *string `json:"answer"`
		Text   *string `json:"text"`
		Action *string `json:"action"`
	}
	if err := json.Unmarshal(line, &a); err != nil || a.Answer == nil || a.Text == nil && a.Action == nil {
		s.emit(badInput("", `an answer is {"answer":"<question id or step>","text":"..."} or {"answer":"<question id or step>","action":"<choice>"}`))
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
		s.emit(badInput("action", bad))
	case w != nil:
		w.ch <- ans
	case wasID:
		s.emit(errorEvent{Event: "error", Error: "not waiting", ID: *a.Answer})
	default:
		s.emit(errorEvent{Event: "error", Error: "not waiting", Step: *a.Answer})
	}
}

// take removes and returns the question whose id is key or, when none
// waiting has that id, the oldest question waiting for the step named key.
// wasID says no question is taken and key is the id of one asked before.
// An action the question does not offer takes nothing, and bad says why.
func (s *Std) take(key, action string) (w *waiter, wasID bool, bad string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.waiting, func(w *waiter) bool { return w.id == key })
	if i < 0 {
		i = slices.IndexFunc(s.waiting, func(w *waiter) bool { return w.step == key })
	}
	if i < 0 {
		n, err := strconv.Atoi(strings.TrimPrefix(key, "q"))
		return nil, err == nil && n >= 1 && n <= s.asked && key == questionID(n), ""
	}
	w = s.waiting[i]
	if action != "" && !slices.Contains(w.choices, action) {
		if len(w.choices) == 0 {
			return nil, false, fmt.Sprintf("question %s offers no choices; answer it with text", w.id)
		}
		return nil, false, fmt.Sprintf("%q is not a choice of question %s; choose %s", action, w.id, strings.Join(w.choices, ", "))
	}
	s.waiting = slices.Delete(s.waiting, i, i+1)
	return w, false, ""
}

func questionID(n int) string {
	return "q" + strconv.Itoa(n)
}

type question struct {
	Event   string          `json:"event"`
	ID      string          `json:"id"`
	Step    string          `json:"step"`
	Item    *int            `json:"item,omitempty"`
	Ask     string          `json:"ask"`
	Choices []string        `json:"choices,omitempty"`
	Failure *engine.Failure `json:"failure,omitempty"`
}

// Ask sends a question event and waits for its answer on stdin. The
// question's id is given and its event sent under the lock that queues it,
// so the ids go out in the order the questions wait.
func (s *Std) Ask(ctx context.Context, q engine.Question) (engine.Answer, error) {
	w := &waiter{step: q.Step, item: q.Item, choices: q.Choices, ch: make(chan engine.Answer, 1)}
	s.mu.Lock()
	s.asked++
	w.id = questionID(s.asked)
	s.waiting = append(s.waiting, w)
	s.emit(question{Event: "question", ID: w.id, Step: q.Step, Item: q.Item, Ask: q.Ask, Choices: q.Choices, Failure: q.Failure})
	s.mu.Unlock()
	var err error
	select {
	case a := <-w.ch:
		return a, nil
	case <-ctx.Done():
		err = ctx.Err()
	case <-s.eof:
		err = errClosed
	}
	s.mu.Lock()
	s.waiting = slices.DeleteFunc(s.waiting, func(o *waiter) bool { return o == w })
	s.mu.Unlock()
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
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.waiting, func(w *waiter) bool { return w.step == q.Step && sameItem(w.item, q.Item) })
	if i < 0 {
		return
	}
	w := s.waiting[i]
	w.choices = q.Choices
	s.emit(question{Event: "question", ID: w.id, Step: q.Step, Item: q.Item, Ask: q.Ask, Choices: q.Choices, Failure: q.Failure})
}

func sameItem(a, b *int) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

// operatorEvent is one thing the run's operator did.
type operatorEvent struct {
	Event   string         `json:"event"`
	Kind    string         `json:"kind"`
	Step    string         `json:"step,omitempty"`
	Item    *int           `json:"item,omitempty"`
	Text    string         `json:"text,omitempty"`
	Tokens  *engine.Tokens `json:"tokens,omitempty"`
	Seconds float64        `json:"seconds,omitempty"`
	Verdict string         `json:"verdict,omitempty"`
	Edited  bool           `json:"edited,omitempty"`
}

// Operator sends an operator event, its text cut to 300 characters. It
// makes Std a flow.OperatorObserver.
func (s *Std) Operator(ev engine.OperatorEvent) {
	text := strings.TrimSpace(ev.Text)
	if r := []rune(text); len(r) > liveLineMax {
		text = string(r[:liveLineMax]) + "…"
	}
	s.emit(operatorEvent{Event: "operator", Kind: ev.Kind, Step: ev.Step, Item: ev.Item, Text: text, Tokens: ev.Tokens,
		Seconds: ev.Seconds, Verdict: ev.Verdict, Edited: ev.Edited})
}

// inputsEvent is the inputs line: the static inputs still to ask for.
type inputsEvent struct {
	Event  string  `json:"event"`
	Fields []Field `json:"fields"`
}

// doneEvent is the last line of a run.
type doneEvent struct {
	Event string `json:"event"`
	Exit  int    `json:"exit"`
	// End is how the run ended, one of the rundir End values.
	End string `json:"end,omitempty"`
	// Changes is what the run's agents changed and read.
	Changes *engine.Changes `json:"changes,omitempty"`
}

// checkpointEvent asks whether to continue a run the folder already started.
type checkpointEvent struct {
	Event    string    `json:"event"`
	Dir      string    `json:"dir"`
	Saved    time.Time `json:"saved"`
	Finished []string  `json:"finished"`
}

// limitsEvent is how many units hold or wait for each limit key.
type limitsEvent struct {
	Event  string           `json:"event"`
	Limits map[string]limit `json:"limits"`
}

// Field is one static input as the inputs event shows it: what a form needs
// to ask for it. An input with no default is required.
type Field struct {
	Name        string    `json:"name"`
	Type        string    `json:"type"`
	Description string    `json:"description,omitempty"`
	Values      []string  `json:"values,omitempty"`
	Min         *float64  `json:"min,omitempty"`
	Max         *float64  `json:"max,omitempty"`
	MinLength   *spec.Int `json:"min_length,omitempty"`
	MaxLength   *spec.Int `json:"max_length,omitempty"`
	Default     any       `json:"default,omitempty"`
}

func Fields(inputs []spec.Input) []Field {
	fields := make([]Field, len(inputs))
	for i, in := range inputs {
		fields[i] = Field{Name: in.Name, Type: in.Type, Description: in.Description, Values: in.Values, Min: in.Min, Max: in.Max, MinLength: in.MinLength, MaxLength: in.MaxLength, Default: in.Default}
	}
	return fields
}

// Collect sends the inputs event, reports what was wrong with the inputs
// the invocation gave, and waits until try accepts a reply.
func (s *Std) Collect(ctx context.Context, inputs []spec.Input, _ map[string]any, initial []spec.InputError, try func(map[string]any) []spec.InputError) error {
	ch := make(chan map[string]any, 1)
	s.mu.Lock()
	s.inputs = ch
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.inputs = nil
		s.mu.Unlock()
	}()
	fields := Fields(inputs)
	s.emit(inputsEvent{Event: "inputs", Fields: fields})
	s.inputErrors(initial)
	for {
		select {
		case values := <-ch:
			errs := try(values)
			if len(errs) == 0 {
				return nil
			}
			s.inputErrors(errs)
		case <-ctx.Done():
			return ctx.Err()
		case <-s.eof:
			return errors.New("stdin closed before the inputs arrived")
		}
	}
}

func (s *Std) inputErrors(errs []spec.InputError) {
	for _, e := range errs {
		s.emit(badInput(e.Field, e.Msg))
	}
}

// Changed sends a step event. It makes Std an engine.Observer. The first one
// with the run's steps comes with every other step of the file, in the
// file's order, so a reader knows them all before any runs. A step it sent
// early that way isn't sent again for that same state.
func (s *Std) Changed(ev engine.Event, steps []engine.StepState) {
	if ev.Status != engine.Running && ev.Status != engine.Pending {
		s.flushStep(ev.Step, ev.Item)
	}
	s.smu.Lock()
	defer s.smu.Unlock()
	s.changes = engine.Latest(s.changes, ev.Run)
	ev.Run = s.changes
	if s.listed || steps == nil {
		if early, ok := s.early[ev.Step]; ok && ev.Item == nil {
			delete(s.early, ev.Step)
			if sameState(early, ev) {
				return
			}
		}
		s.emit(ev)
		return
	}
	s.listed = true
	s.early = map[string]engine.Event{}
	for _, st := range steps {
		if st.Name == ev.Step {
			s.emit(ev)
			continue
		}
		if st.Status != engine.Pending {
			s.early[st.Name] = stateEvent(st)
		}
		s.emit(stateEvent(st))
	}
	if !slices.ContainsFunc(steps, func(st engine.StepState) bool { return st.Name == ev.Step }) {
		s.emit(ev)
	}
}

func stateEvent(st engine.StepState) engine.Event {
	return engine.Event{Step: st.Name, Kind: st.Kind, Status: st.Status, Loops: st.Loops, Accepted: st.Accepted, Error: st.Error,
		Outcome: st.Outcome, Started: st.Started, Finished: st.Finished, Model: st.Model, Brief: st.Brief, Input: st.Input,
		Output: st.Output, Tokens: st.Tokens, Changes: st.Changes, Files: st.Files, Waiting: st.Waiting, Retry: st.Retry, Feedback: st.Feedback, Session: st.Session}
}

// sameState says whether two events of one step tell a reader the same
// thing: status, loop, retry, what it waits for and its token counts. An
// event that carries changed files is never the same.
func sameState(a, b engine.Event) bool {
	return a.Status == b.Status && a.Loops == b.Loops && a.Retry == b.Retry &&
		a.Waiting == b.Waiting && tokensOf(a) == tokensOf(b) && b.Files == nil
}

func tokensOf(ev engine.Event) engine.Tokens {
	if ev.Tokens == nil {
		return engine.Tokens{}
	}
	return *ev.Tokens
}

// Done sends the last limits event, if the numbers changed since the one
// before, and then the done event, with the exit code and how the run
// ended.
func (s *Std) Done(exit int, end string) {
	s.flushLive()
	s.lmu.Lock()
	s.done = true
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	s.sendLimits()
	s.lmu.Unlock()
	s.smu.Lock()
	changes := s.changes
	s.smu.Unlock()
	s.emit(doneEvent{Event: "done", Exit: exit, End: end, Changes: changes})
}

// Limits takes the slots' usage after a change. It makes Std a
// flow.LimitsObserver. The limits event goes out at most once per
// limitsEvery, with the latest numbers, and only when they changed.
func (s *Std) Limits(usage map[string]engine.Usage) {
	s.lmu.Lock()
	defer s.lmu.Unlock()
	s.latest = usage
	if s.timer != nil || s.done {
		return
	}
	s.timer = time.AfterFunc(time.Until(s.sentAt.Add(s.limitsEvery)), func() {
		s.lmu.Lock()
		defer s.lmu.Unlock()
		if s.done {
			return
		}
		s.timer = nil
		s.sendLimits()
	})
}

type limit struct {
	Max     int  `json:"max,omitempty"`
	InUse   int  `json:"in_use"`
	Waiting *int `json:"waiting,omitempty"`
}

// sendLimits sends the latest usage when it differs from what was sent.
// It holds lmu while it writes, so no limits event follows done.
func (s *Std) sendLimits() {
	if s.latest == nil || maps.Equal(s.latest, s.sent) {
		return
	}
	limits := make(map[string]limit, len(s.latest))
	for key, u := range s.latest {
		l := limit{Max: u.Max, InUse: u.InUse}
		if u.Max > 0 {
			l.Waiting = &u.Waiting
		}
		limits[key] = l
	}
	s.emit(limitsEvent{Event: "limits", Limits: limits})
	s.sent = s.latest
	s.sentAt = time.Now()
}

func (s *Std) continueLine(raw json.RawMessage) {
	var cont bool
	if err := json.Unmarshal(raw, &cont); err != nil {
		s.emit(badInput("continue", "continue is true or false"))
		return
	}
	s.mu.Lock()
	ch := s.resume
	s.mu.Unlock()
	select {
	case ch <- cont:
	default:
		s.emit(errorEvent{Event: "error", Error: "not waiting", Message: "no checkpoint question is open"})
	}
}

// Resume sends the checkpoint event and waits for {"continue": true} or
// {"continue": false}.
func (s *Std) Resume(ctx context.Context, cp flow.CheckpointInfo) (bool, error) {
	ch := make(chan bool, 1)
	s.mu.Lock()
	s.resume = ch
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.resume = nil
		s.mu.Unlock()
	}()
	finished := cp.Finished
	if finished == nil {
		finished = []string{}
	}
	s.emit(checkpointEvent{Event: "checkpoint", Dir: cp.Dir, Saved: cp.Saved, Finished: finished})
	select {
	case cont := <-ch:
		return cont, nil
	case <-ctx.Done():
		return false, ctx.Err()
	case <-s.eof:
		return false, errClosed
	}
}

const liveLineMax = 300

// liveEvent is one line of an agent's thinking or one tool call of it.
type liveEvent struct {
	Event string `json:"event"`
	Step  string `json:"step"`
	Item  *int   `json:"item,omitempty"`
	Kind  string `json:"kind"`
	Text  string `json:"text"`
}

// Live sends the lines of an agent's thinking and its tool calls as live
// events. It makes Std an engine.LiveObserver. Thinking comes in raw chunks,
// so a line goes out once it is complete.
func (s *Std) Live(step string, item *int, kind engine.LiveKind, text string) {
	switch kind {
	case engine.LiveTool:
		s.sendLive(step, item, kind, text)
	case engine.LiveThought:
		key := step
		if item != nil {
			key += "[" + strconv.Itoa(*item) + "]"
		}
		s.vmu.Lock()
		if s.partial == nil {
			s.partial = map[string]thought{}
		}
		lines := strings.Split(s.partial[key].text+text, "\n")
		s.partial[key] = thought{step: step, item: item, text: lines[len(lines)-1]}
		s.vmu.Unlock()
		for _, l := range lines[:len(lines)-1] {
			s.sendLive(step, item, kind, l)
		}
	}
}

func (s *Std) sendLive(step string, item *int, kind engine.LiveKind, text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	if r := []rune(text); len(r) > liveLineMax {
		text = string(r[:liveLineMax]) + "…"
	}
	s.emit(liveEvent{Event: "live", Step: step, Item: item, Kind: string(kind), Text: text})
}

func (s *Std) flushLive() {
	s.vmu.Lock()
	rest := s.partial
	s.partial = nil
	s.vmu.Unlock()
	for _, th := range rest {
		s.sendLive(th.step, th.item, engine.LiveThought, th.text)
	}
}

func (s *Std) flushStep(step string, item *int) {
	key := step
	if item != nil {
		key += "[" + strconv.Itoa(*item) + "]"
	}
	s.vmu.Lock()
	th, ok := s.partial[key]
	delete(s.partial, key)
	s.vmu.Unlock()
	if ok {
		s.sendLive(th.step, th.item, engine.LiveThought, th.text)
	}
}
