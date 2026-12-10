package engine

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// Signal is a signal sent to a run from outside it (LRP-0044): the step it
// names, and the for_each item, a release or a failure, and one line of
// text.
type Signal struct {
	Step    string `json:"step"`
	Item    *int   `json:"item,omitempty"`
	Fail    bool   `json:"fail,omitempty"`
	Message string `json:"message,omitempty"`
}

// Place is the step the signal names, as <step>[<index>] for an item.
func (s Signal) Place() string {
	return SignalPlace(s.Step, s.Item)
}

// SignalPlace names a step, or an item of it, as a signal names it.
func SignalPlace(step string, item *int) string {
	if item == nil {
		return step
	}
	return fmt.Sprintf("%s[%d]", step, *item)
}

var signalTarget = regexp.MustCompile(`^([^\[\]/]+)(?:\[(\d+)\])?$`)

// ParseSignal reads a signal to target, a step's name or <step>[<index>],
// and checks its text is one line.
func ParseSignal(target string, fail bool, message string) (Signal, error) {
	m := signalTarget.FindStringSubmatch(strings.TrimSpace(target))
	if m == nil {
		return Signal{}, fmt.Errorf("%q names no step: a signal names a step, or <step>[<index>] for an item of a for_each step", target)
	}
	sig := Signal{Step: m[1], Fail: fail, Message: message}
	if m[2] != "" {
		i, err := strconv.Atoi(m[2])
		if err != nil {
			return Signal{}, fmt.Errorf("%q names no item: %w", target, err)
		}
		sig.Item = &i
	}
	if strings.ContainsAny(message, "\r\n") {
		return Signal{}, fmt.Errorf("the text of a signal is one line")
	}
	return sig, nil
}

// SignalOutcome says what became of a signal.
type SignalOutcome string

const (
	// SignalTaken settled the waiting step.
	SignalTaken SignalOutcome = "taken"
	// SignalKept is kept with a stopped run, and applied once it resumes.
	SignalKept SignalOutcome = "kept"
	// SignalReplaced is kept with a stopped run in place of one kept before.
	SignalReplaced SignalOutcome = "replaced"
	// SignalRefused changed nothing.
	SignalRefused SignalOutcome = "refused"
)

// SignalAnswer is what the sender of a signal is told: its outcome, and
// why when it is refused, or for a signal kept what went wrong as it was
// kept, such as events that do not show it. Early marks a refused signal that came before
// the step waits for it, which the same signal sent again may settle.
type SignalAnswer struct {
	Outcome SignalOutcome `json:"outcome"`
	Reason  string        `json:"reason,omitempty"`
	Early   bool          `json:"early,omitempty"`
}

// RefuseSignal is the answer to a signal refused for the reason format
// says.
func RefuseSignal(format string, args ...any) SignalAnswer {
	return SignalAnswer{Outcome: SignalRefused, Reason: fmt.Sprintf(format, args...)}
}

// EarlySignal is the answer to a signal refused as it came before the step
// waits for it, for the reason format says: a sender that may be early
// sends it again until it is taken.
func EarlySignal(format string, args ...any) SignalAnswer {
	a := RefuseSignal(format, args...)
	a.Early = true
	return a
}

// SignalState is where a wait on until.signal is, as Signals.Mark sets it.
type SignalState int

const (
	// SignalWaiting takes the first signal.
	SignalWaiting SignalState = iota + 1
	// SignalRetrying is in its retry_delay, and takes no signal.
	SignalRetrying
	// SignalSettled has passed or failed, and takes no signal.
	SignalSettled
	// SignalStopped was waiting when the run wound its steps down: once
	// End says the run stopped, a signal is kept, and until then it is
	// refused, as the run may yet end failed.
	SignalStopped
)

// Signals takes the signals sent to a run while its process lives: the one
// entry point by which a signal reaches a wait step on until.signal. It
// knows what each such step does: Await and Mark are its wait step's.
// The zero value takes no signal until Open, and a nil Signals none ever.
type Signals struct {
	mu   sync.Mutex
	file *spec.File
	// keep keeps a signal for a step that was waiting when the run
	// stopped, in the run folder, nil to refuse it.
	keep func(Signal) SignalAnswer
	// ended refuses every signal, as the run ended, and stopped keeps one
	// for a step that was waiting, as the run stopped. End sets one of
	// them, and neither is set while the run winds its steps down.
	ended, stopped bool
	places         map[string]*signalPlace
}

type signalPlace struct {
	state SignalState
	ch    chan Signal
}

// NewSignals is a Signals that takes nothing until Open.
func NewSignals() *Signals { return &Signals{} }

// Open has s take signals to the steps of f. keep keeps a signal for a step
// that was waiting when the run stopped.
func (s *Signals) Open(f *spec.File, keep func(Signal) SignalAnswer) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.file, s.keep, s.ended, s.stopped, s.places = f, keep, false, false, map[string]*signalPlace{}
}

// End refuses every signal from now on, as the run has ended. A run that
// stopped, stopped, still keeps a signal for a step that was waiting.
func (s *Signals) End(stopped bool) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ended, s.stopped = !stopped, stopped
	for _, p := range s.places {
		if p.state == SignalWaiting {
			p.state = SignalStopped
		}
	}
}

// Send sends a signal to target, a step's name or <step>[<index>]: a
// release, or with fail a failure, with message, one line or none. A
// waiting step takes it, a step that was waiting when the run stopped
// keeps it, and anything else refuses it and changes nothing.
func (s *Signals) Send(target string, fail bool, message string) SignalAnswer {
	sig, err := ParseSignal(target, fail, message)
	if err != nil {
		return RefuseSignal("%s", err)
	}
	if s == nil {
		return RefuseSignal("the run takes no signal")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.ended:
		return RefuseSignal("the run has ended")
	case s.file == nil:
		return EarlySignal("the run has not started its steps")
	}
	if a, ok := SignalTarget(s.file, sig); !ok {
		return a
	}
	name := sig.Place()
	p := s.places[name]
	switch {
	case p == nil:
		return EarlySignal("step %s has not started to wait: a signal sent early is not kept, so send it again once the step waits", name)
	case p.state == SignalRetrying:
		return EarlySignal("step %s is in its retry_delay, and takes a signal once it waits again", name)
	case p.state == SignalSettled:
		return RefuseSignal("step %s is not waiting: it has settled", name)
	case p.state == SignalStopped && !s.stopped:
		// The run is winding its steps down, after a stop or a failure, and
		// may yet end, so nothing is kept before End says it stopped.
		return EarlySignal("step %s is not waiting: the run is ending its steps; once it has stopped, a signal to the step is kept", name)
	case p.state == SignalStopped:
		if s.keep == nil {
			return RefuseSignal("the run stopped, and keeps no signal")
		}
		return s.keep(sig)
	}
	p.ch <- sig
	p.state = SignalSettled
	return SignalAnswer{Outcome: SignalTaken}
}

// SignalTarget checks sig names a step of f that waits on until.signal,
// by its item when it has for_each, and answers why not when it does not.
func SignalTarget(f *spec.File, sig Signal) (SignalAnswer, bool) {
	st := f.Step(sig.Step)
	switch {
	case st == nil:
		return RefuseSignal("the run has no step %s", sig.Step), false
	case st.Kind != spec.KindWait:
		return RefuseSignal("step %s is a %s step: only a wait step on until.signal takes a signal", sig.Step, st.Kind), false
	case st.Until.Condition() != spec.UntilSignal:
		return RefuseSignal("step %s waits on until.%s, not until.signal", sig.Step, st.Until.Condition()), false
	case st.ForEach != "" && sig.Item == nil:
		return RefuseSignal("step %s has for_each: name one item, as %s[<index>]", sig.Step, sig.Step), false
	case st.ForEach == "" && sig.Item != nil:
		return RefuseSignal("step %s has no for_each, so it has no item %d", sig.Step, *sig.Item), false
	}
	return SignalAnswer{}, true
}

// Await has the step, or its item, wait for a signal: the wait it returns
// receives the one signal the step takes. With a nil s nothing reaches it.
func (s *Signals) Await(step string, item *int) *SignalWait {
	w := &SignalWait{s: s, place: SignalPlace(step, item)}
	if s == nil {
		return w
	}
	ch := make(chan Signal, 1)
	w.C = ch
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.places != nil {
		s.places[w.place] = &signalPlace{state: SignalWaiting, ch: ch}
	}
	return w
}

// Mark sets where the step's, or its item's, wait is.
func (s *Signals) Mark(step string, item *int, state SignalState) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.places != nil {
		s.places[SignalPlace(step, item)] = &signalPlace{state: state}
	}
}

// SignalWait is one wait for a signal: C receives the signal the step
// takes, and is nil when nothing can reach it.
type SignalWait struct {
	C     <-chan Signal
	s     *Signals
	place string
}

// Close stops the wait taking a signal, and returns the one it took that
// C has not handed on yet, or nil.
func (w *SignalWait) Close() *Signal {
	if w.s != nil {
		w.s.mu.Lock()
		if p := w.s.places[w.place]; p != nil && p.state == SignalWaiting && p.ch != nil && w.C == p.ch {
			p.state = SignalSettled
		}
		w.s.mu.Unlock()
	}
	select {
	case sig := <-w.C:
		return &sig
	default:
		return nil
	}
}
