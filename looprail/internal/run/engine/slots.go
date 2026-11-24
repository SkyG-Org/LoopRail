package engine

import (
	"context"
	"maps"
	"sync"
)

// Slots caps how many units run at once per limit key, and counts the
// units that hold a slot and those waiting for one. A run and every
// looprail it runs share one Slots, so a key counts across the whole run.
type Slots struct {
	mu      sync.Mutex
	sems    map[string]chan struct{}
	usage   map[string]Usage
	observe func(map[string]Usage)
}

// Usage is one limit key's slots. Max is 0 for a key with no cap.
type Usage struct {
	Max     int `json:"max,omitempty"`
	InUse   int `json:"in_use"`
	Waiting int `json:"waiting,omitempty"`
}

// NewSlots makes the slots for limits, a limit key to its max_parallel. A
// key that is not there has no cap.
func NewSlots(limits map[string]int) *Slots {
	s := &Slots{sems: map[string]chan struct{}{}, usage: map[string]Usage{}}
	for key, n := range limits {
		s.sems[key] = make(chan struct{}, n)
		s.usage[key] = Usage{Max: n}
	}
	return s
}

// Observe calls fn with a copy of every key's usage after each change, and
// once now. fn is called with the slots locked, so it must not block or
// acquire a slot.
func (s *Slots) Observe(fn func(map[string]Usage)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.observe = fn
	s.changed()
}

// Usage returns a copy of every key's usage.
func (s *Slots) Usage() map[string]Usage {
	s.mu.Lock()
	defer s.mu.Unlock()
	return maps.Clone(s.usage)
}

func (s *Slots) add(key string, inUse, waiting int) {
	u := s.usage[key]
	u.InUse += inUse
	u.Waiting += waiting
	s.usage[key] = u
	s.changed()
}

func (s *Slots) changed() {
	if s.observe != nil {
		s.observe(maps.Clone(s.usage))
	}
}

// Acquire waits for a slot of key and returns the function that gives it
// back. A unit with no key, such as a human step, is not counted.
func (s *Slots) Acquire(ctx context.Context, key string) (func(), error) {
	if key == "" {
		return func() {}, nil
	}
	s.mu.Lock()
	sem := s.sems[key]
	if sem == nil {
		s.add(key, 1, 0)
		s.mu.Unlock()
		return s.releaser(key, nil), nil
	}
	select {
	case sem <- struct{}{}:
		s.add(key, 1, 0)
		s.mu.Unlock()
		return s.releaser(key, sem), nil
	default:
	}
	s.add(key, 0, 1)
	s.mu.Unlock()
	select {
	case sem <- struct{}{}:
		if err := ctx.Err(); err != nil {
			// Both cases were ready: a cancelled wait takes no slot.
			<-sem
			s.mu.Lock()
			s.add(key, 0, -1)
			s.mu.Unlock()
			return nil, err
		}
		s.mu.Lock()
		s.add(key, 1, -1)
		s.mu.Unlock()
		return s.releaser(key, sem), nil
	case <-ctx.Done():
		s.mu.Lock()
		s.add(key, 0, -1)
		s.mu.Unlock()
		return nil, ctx.Err()
	}
}

func (s *Slots) releaser(key string, sem chan struct{}) func() {
	var once sync.Once
	return func() {
		once.Do(func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			if sem != nil {
				<-sem
			}
			s.add(key, -1, 0)
		})
	}
}
