package engine

import (
	"context"
	"errors"
	"sync"
)

// The pause states a Gate reports: Pausing while units that started before
// the pause still run, Paused once none do, and "" while the run goes.
const (
	Pausing = "pausing"
	Paused  = "paused"
)

// ErrKilled is the cause a run's context is cancelled with when a person
// kills it: its units end at once, harness sessions with no grace.
var ErrKilled = errors.New("a person killed the run")

// Killed reports that ctx was cancelled because a person killed the run.
func Killed(ctx context.Context) bool {
	return errors.Is(context.Cause(ctx), ErrKilled)
}

// Gate holds a run's new units while the run is paused. A run and every
// looprail it runs share one Gate, so a pause holds the whole tree: each
// step, for_each item, retry, failover and looprail step waits at it before
// it takes a slot. A unit that already runs goes on to its end. The zero
// Gate, and a nil one, never pause.
type Gate struct {
	mu      sync.Mutex
	paused  bool
	resumed chan struct{}
	running int
	// omu orders the calls to observe, so the last one says the latest
	// state.
	omu     sync.Mutex
	said    string
	observe func(string)
}

// Observe calls fn with the pause state each time it changes, and once now.
func (g *Gate) Observe(fn func(string)) {
	g.omu.Lock()
	defer g.omu.Unlock()
	g.observe, g.said = fn, g.State()
	fn(g.said)
}

// State is Pausing, Paused, or "" while the run goes.
func (g *Gate) State() string {
	if g == nil {
		return ""
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.state()
}

func (g *Gate) state() string {
	switch {
	case !g.paused:
		return ""
	case g.running > 0:
		return Pausing
	}
	return Paused
}

// Pause holds every unit that has not started yet. It reports false when
// the run was already paused.
func (g *Gate) Pause() bool {
	g.mu.Lock()
	was := g.paused
	if !was {
		g.paused, g.resumed = true, make(chan struct{})
	}
	g.mu.Unlock()
	g.changed()
	return !was
}

// Resume lets the units the pause held start. It reports false when the run
// was not paused.
func (g *Gate) Resume() bool {
	g.mu.Lock()
	was := g.paused
	if was {
		g.paused = false
		close(g.resumed)
	}
	g.mu.Unlock()
	g.changed()
	return was
}

// Wait returns once the run is not paused, or with ctx's error.
func (g *Gate) Wait(ctx context.Context) error {
	if g == nil {
		return ctx.Err()
	}
	for {
		g.mu.Lock()
		paused, resumed := g.paused, g.resumed
		g.mu.Unlock()
		if !paused {
			return ctx.Err()
		}
		select {
		case <-resumed:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// enter counts a unit that is about to start as running, and returns the
// function that counts it out. It reports false, counting nothing, when the
// run was paused since the unit last waited, so the unit gives back its
// slots and waits again. A unit that counts not is let through uncounted:
// a looprail step, whose own units wait at the gate.
func (g *Gate) enter(counts bool) (func(), bool) {
	if g == nil {
		return func() {}, true
	}
	g.mu.Lock()
	if g.paused {
		g.mu.Unlock()
		return nil, false
	}
	if !counts {
		g.mu.Unlock()
		return func() {}, true
	}
	g.running++
	g.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			g.mu.Lock()
			g.running--
			g.mu.Unlock()
			g.changed()
		})
	}, true
}

func (g *Gate) changed() {
	g.omu.Lock()
	defer g.omu.Unlock()
	if g.observe == nil {
		return
	}
	if now := g.State(); now != g.said {
		g.said = now
		g.observe(now)
	}
}
