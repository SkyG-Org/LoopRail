// Package localagent runs a named agent's conversation in looprail's own
// process, on a model it loads itself.
package localagent

import (
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
)

// Turn is one message of a conversation: Role is "user" or "assistant".
type Turn struct {
	Role    string
	Content string
}

// Reply is what the model said, and the tokens it read and wrote.
type Reply struct {
	Text string
	In   int
	Out  int
}

// Model is a loaded model. Generate answers the conversation's last turn;
// with a schema, the answer is one JSON document that the schema allows.
// Close may be called while Generate runs, and ends it.
type Model interface {
	Generate(ctx context.Context, turns []Turn, schema []byte) (Reply, error)
	Close() error
}

// Session is one conversation on a model, which every prompt adds to.
type Session struct {
	mu     sync.Mutex
	model  Model
	turns  []Turn
	closed atomic.Bool
}

func New(m Model) *Session {
	return &Session{model: m}
}

var ErrClosed = errors.New("the session is closed")

// AnyJSON is the schema of a reply that is a JSON object of any shape, for
// outputs a schema cannot describe.
var AnyJSON = []byte(`{"type":"object"}`)

// Prompt sends text as the next user turn. A turn that fails is not kept.
func (s *Session) Prompt(ctx context.Context, text string, schema []byte) (Reply, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed.Load() {
		return Reply{}, ErrClosed
	}
	turns := append(slices.Clone(s.turns), Turn{Role: "user", Content: text})
	r, err := s.model.Generate(ctx, turns, schema)
	if err != nil {
		return r, err
	}
	s.turns = append(turns, Turn{Role: "assistant", Content: r.Text})
	return r, nil
}

func (s *Session) Exited() bool {
	return s.closed.Load()
}

// Close ends the conversation and unloads its model, which ends a prompt
// that still runs.
func (s *Session) Close() error {
	if s.closed.Swap(true) {
		return nil
	}
	return s.model.Close()
}
