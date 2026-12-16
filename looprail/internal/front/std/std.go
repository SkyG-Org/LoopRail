// Package std is the --std front end: events go to stdout and answers come
// from stdin, one JSON object per line. The lines are the types of
// protocol/events; this package builds them from the engine's events.
package std

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// Message is one line of the --std protocol, as events defines it.
type Message = events.Message

// Field is one static input as the inputs event shows it.
type Field = events.Field

// Protocol is the --std protocol as the code speaks it.
func Protocol() ([]Message, error) { return events.Protocol() }

// Fields is how the inputs event shows the inputs.
func Fields(inputs []spec.Input) []Field { return events.Fields(inputs) }

// confirmKey names the confirm reply, which only a run a person confirms
// takes.
const confirmKey = "confirm"

var errClosed = errors.New("stdin is closed")

// Std is the --std front end. Each concern keeps its state in its own
// struct, declared beside the code that uses it.
type Std struct {
	out io.Writer
	// waitMs is how long the waits shown waited, summed, for the done
	// event.
	waitMs atomic.Int64
	wmu    sync.Mutex
	// done is set, under wmu, once the done event went: s writes nothing
	// after it.
	done bool
	eof  chan struct{}
	// ctx ends once the replies end, and with it what a reply started.
	ctx  context.Context
	stop context.CancelFunc
	// runEvents says s sends the run, operator_work and operator_turn
	// events.
	runEvents bool

	ask        askState
	inputs     inputsState
	migrate    migrateState
	confirm    confirmState
	checkpoint checkpointState
	authorize  authorizeState
	limits     limitsState
	steps      stepsState
	live       liveState
	run        runState
	control    controlState
	op         opState
	title      titleState
	signals    signalState
}

// Option changes what a Std sends.
type Option func(*Std)

// WithRunEvents has the Std send the run, operator_work and operator_turn
// events, by which a front end attached to the run follows its state and
// its operator. Without it the Std sends the lines it always has.
func WithRunEvents() Option {
	return func(s *Std) { s.runEvents = true }
}

// New starts reading answers from in.
func New(in io.Reader, out io.Writer, opts ...Option) *Std {
	s := &Std{out: out, eof: make(chan struct{})}
	s.ctx, s.stop = context.WithCancel(context.Background())
	s.limits.every = limitsEvery
	s.run.ev = events.Run{Event: "run", State: events.RunStarting}
	for _, o := range opts {
		o(s)
	}
	go s.read(in)
	return s
}

func (s *Std) emit(v any) { s.write(v, false) }

// write sends v unless the done event went. With last, v is the done
// event, so no event follows it, not even a step's that ends after the
// runner killed its run.
func (s *Std) write(v any, last bool) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	s.wmu.Lock()
	defer s.wmu.Unlock()
	if s.done {
		return
	}
	s.out.Write(append(b, '\n'))
	s.done = last
}

// refuse sends the error event of a reply, or an input, that is refused.
// Every refusal goes through it.
func (s *Std) refuse(e events.Error) {
	e.Event = "error"
	s.emit(e)
}

// refuseReply refuses the reply line, naming its id.
func (s *Std) refuseReply(line []byte, e events.Error) {
	e.Reply = replyID(line)
	s.refuse(e)
}

// replyID is the id the reply line carries, empty when it has none or it
// is not a string.
func replyID(line []byte) string {
	var r struct {
		ID any `json:"id"`
	}
	json.Unmarshal(line, &r)
	id, _ := r.ID.(string)
	return id
}

func refused(msg string) events.Error {
	return events.Error{Error: events.Refused, Message: msg}
}

func badInput(field, msg string) events.Error {
	return events.Error{Error: events.BadInput, Field: field, Message: msg}
}

func notWaiting(msg string) events.Error {
	return events.Error{Error: events.NotWaiting, Message: msg}
}

// replies are the handlers of the replies, by the key that names each, in
// the order a line with more than one of the keys is tried. raw is the
// key's value and line the whole line.
var replies = []struct {
	key    string
	handle func(s *Std, raw json.RawMessage, line []byte)
}{
	{migrateKey, (*Std).migrateReply},
	{confirmKey, (*Std).confirmReply},
	{"inputs", (*Std).inputsReply},
	{"continue", (*Std).continueReply},
	{"authorize", (*Std).authorizeReply},
	{"answer", (*Std).answerReply},
	{"control", (*Std).controlReply},
	{"operator", (*Std).operatorReply},
	{"title", (*Std).titleReply},
	{"signal", (*Std).signalReply},
}

func (s *Std) read(in io.Reader) {
	defer s.stop()
	defer close(s.eof)
	sc := events.NewScanner(in)
	for sc.Scan() {
		if line := bytes.TrimSpace(sc.Bytes()); len(line) > 0 {
			s.dispatch(line)
		}
	}
}

func (s *Std) dispatch(line []byte) {
	var msg map[string]json.RawMessage
	if err := json.Unmarshal(line, &msg); err != nil || msg == nil {
		s.refuse(badInput("", "not a JSON object"))
		return
	}
	var keys []string
	for _, r := range replies {
		if msg[r.key] != nil {
			r.handle(s, msg[r.key], line)
			return
		}
		// A run no one confirms takes no confirm reply, and one whose front
		// end asked for no offer no migrate reply, so --std names neither.
		if r.key != confirmKey && r.key != migrateKey {
			keys = append(keys, r.key)
		}
	}
	s.refuseReply(line, badInput("", "expected "+strings.Join(keys[:len(keys)-1], ", ")+" or "+keys[len(keys)-1]))
}
