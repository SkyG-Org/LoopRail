// Package std is the --std front end: events go to stdout and answers come
// from stdin, one JSON object per line. The lines are the types of
// front/events; this package turns the engine's types into them.
package std

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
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

var errClosed = errors.New("stdin is closed")

// Std is the --std front end. Each concern keeps its state in its own
// struct, declared beside the code that uses it.
type Std struct {
	out io.Writer
	wmu sync.Mutex
	eof chan struct{}

	ask        askState
	inputs     inputsState
	checkpoint checkpointState
	limits     limitsState
	steps      stepsState
	live       liveState
}

// New starts reading answers from in.
func New(in io.Reader, out io.Writer) *Std {
	s := &Std{out: out, eof: make(chan struct{})}
	s.limits.every = limitsEvery
	go s.read(in)
	return s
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

// refuse sends the error event of a reply, or an input, that is refused.
// Every refusal goes through it.
func (s *Std) refuse(e events.Error) {
	e.Event = "error"
	s.emit(e)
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
	{"inputs", (*Std).inputsReply},
	{"continue", (*Std).continueReply},
	{"answer", (*Std).answerReply},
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
		s.refuse(badInput("", "not a JSON object"))
		return
	}
	keys := make([]string, len(replies))
	for i, r := range replies {
		if msg[r.key] != nil {
			r.handle(s, msg[r.key], line)
			return
		}
		keys[i] = r.key
	}
	s.refuse(badInput("", "expected "+strings.Join(keys[:len(keys)-1], ", ")+" or "+keys[len(keys)-1]))
}
