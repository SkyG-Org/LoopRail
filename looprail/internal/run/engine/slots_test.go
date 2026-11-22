package engine

import (
	"context"
	"fmt"
	"maps"
	"sync"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

type usageLog struct {
	mu   sync.Mutex
	last map[string]Usage
	all  []map[string]Usage
}

func (l *usageLog) observe(u map[string]Usage) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.last = u
	l.all = append(l.all, u)
}

func (l *usageLog) is(want map[string]Usage) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return maps.Equal(l.last, want)
}

func waitUsage(t *testing.T, l *usageLog, want map[string]Usage) {
	t.Helper()
	waitfor.WaitFor(t, fmt.Sprintf("usage to be %v", want), func() bool { return l.is(want) })
}

func TestSlotsCount(t *testing.T) {
	s := NewSlots(map[string]int{"agent.a": 1})
	log := &usageLog{}
	s.Observe(log.observe)
	waitUsage(t, log, map[string]Usage{"agent.a": {Max: 1}})

	ctx := context.Background()
	first, err := s.Acquire(ctx, "agent.a")
	if err != nil {
		t.Fatal(err)
	}
	shell, _ := s.Acquire(ctx, "shell")
	human, _ := s.Acquire(ctx, "")
	waitUsage(t, log, map[string]Usage{"agent.a": {Max: 1, InUse: 1}, "shell": {InUse: 1}})

	second := make(chan func(), 1)
	go func() {
		release, _ := s.Acquire(ctx, "agent.a")
		second <- release
	}()
	cctx, cancel := context.WithCancel(ctx)
	third := make(chan error, 1)
	go func() {
		_, err := s.Acquire(cctx, "agent.a")
		third <- err
	}()
	waitUsage(t, log, map[string]Usage{"agent.a": {Max: 1, InUse: 1, Waiting: 2}, "shell": {InUse: 1}})
	snapshot := s.Usage()

	cancel()
	if err := <-third; err == nil {
		t.Error("a cancelled wait took a slot")
	}
	waitUsage(t, log, map[string]Usage{"agent.a": {Max: 1, InUse: 1, Waiting: 1}, "shell": {InUse: 1}})
	first()
	first()
	waitUsage(t, log, map[string]Usage{"agent.a": {Max: 1, InUse: 1}, "shell": {InUse: 1}})
	(<-second)()
	shell()
	human()
	waitUsage(t, log, map[string]Usage{"agent.a": {Max: 1}, "shell": {}})

	if snapshot["agent.a"].Waiting != 2 {
		t.Errorf("a later change reached an earlier copy: %v", snapshot)
	}
	log.mu.Lock()
	defer log.mu.Unlock()
	for _, u := range log.all {
		if u["agent.a"].InUse > 1 || u["agent.a"].InUse < 0 || u["shell"].InUse < 0 {
			t.Errorf("usage %v", u)
		}
	}
}
