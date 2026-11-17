package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"sync"

	"github.com/SkyG-Org/LoopRail/looprail/internal/looprail"
)

// Pool holds the sessions of the named agents whose lifetime outlives a
// step. A run shares its pool with the looprails its looprail steps run, so
// a child's step that names a parent's agent uses the parent's session.
type Pool struct {
	mu       sync.Mutex
	agents   map[string]*looprail.NamedAgent
	sessions map[string]*pooled
}

type pooled struct {
	// lock is held by the one unit using the session.
	lock    chan struct{}
	session io.Closer
}

func NewPool() *Pool {
	return &Pool{agents: map[string]*looprail.NamedAgent{}, sessions: map[string]*pooled{}}
}

// Define adds a run's named agents. A name the pool already holds must keep
// its llm and lifetime.
func (p *Pool) Define(agents map[string]*looprail.NamedAgent) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	for name, a := range agents {
		have, ok := p.agents[name]
		if !ok {
			p.agents[name] = a
			continue
		}
		if have.Lifetime != a.Lifetime || !reflect.DeepEqual(have.LLM, a.LLM) {
			return fmt.Errorf("agent %q has a different llm or lifetime than the looprail that runs this one", name)
		}
	}
	return nil
}

// Key is the pool key of the session agent name uses in the for_each item
// at path. ok is false for a nil pool, an agent the pool does not hold, or whose
// lifetime is step: its every step starts a session of its own.
func (p *Pool) Key(name, path string) (key string, ok bool) {
	if p == nil {
		return "", false
	}
	p.mu.Lock()
	a := p.agents[name]
	p.mu.Unlock()
	switch {
	case a == nil:
		return "", false
	case a.Lifetime == looprail.LifetimeRun:
		return name, true
	case a.Lifetime == looprail.LifetimeItem:
		return name + "\x00" + path, true
	}
	return "", false
}

// Acquire returns the session under key, started with start when the pool
// has none yet, and holds it for the caller until release: units sharing a
// session take turns.
func (p *Pool) Acquire(ctx context.Context, key string, start func() (io.Closer, error)) (session io.Closer, release func(), err error) {
	p.mu.Lock()
	e := p.sessions[key]
	if e == nil {
		e = &pooled{lock: make(chan struct{}, 1)}
		p.sessions[key] = e
	}
	p.mu.Unlock()
	select {
	case e.lock <- struct{}{}:
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	}
	release = func() { <-e.lock }
	if e.session == nil {
		s, err := start()
		if err != nil {
			release()
			return nil, nil, err
		}
		e.session = s
	}
	return e.session, release, nil
}

// CloseItem closes the sessions of the for_each item at path and of the
// items nested in it.
func (p *Pool) CloseItem(path string) error {
	return p.close(func(key string) bool {
		_, at, ok := strings.Cut(key, "\x00")
		return ok && (at == path || strings.HasPrefix(at, path+"/"))
	})
}

// Close closes every session in the pool.
func (p *Pool) Close() error {
	return p.close(func(string) bool { return true })
}

func (p *Pool) close(match func(string) bool) error {
	p.mu.Lock()
	var closing []*pooled
	for key, e := range p.sessions {
		if match(key) {
			closing = append(closing, e)
			delete(p.sessions, key)
		}
	}
	p.mu.Unlock()
	var errs []error
	for _, e := range closing {
		e.lock <- struct{}{}
		if e.session != nil {
			errs = append(errs, e.session.Close())
		}
		<-e.lock
	}
	return errors.Join(errs...)
}

// ItemPath is the path of the for_each item a step's unit runs in: the
// path of the run's own item, then the step and index when the step has
// for_each.
func ItemPath(base, step string, index int, hasItem bool) string {
	if !hasItem {
		return base
	}
	item := fmt.Sprintf("%s[%d]", step, index)
	if base == "" {
		return item
	}
	return base + "/" + item
}
