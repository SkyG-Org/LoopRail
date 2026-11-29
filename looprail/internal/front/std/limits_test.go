package std

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

func TestLimitsEventIsThrottled(t *testing.T) {
	out := &lineLog{}
	s := New(strings.NewReader(""), out)
	s.limits.every = time.Hour
	busy := func(waiting int) map[string]engine.Usage {
		return map[string]engine.Usage{"agent.x": {Max: 2, InUse: 2, Waiting: waiting}, "shell": {InUse: 1}}
	}
	for i := range 20 {
		s.Limits(busy(i))
	}
	waitfor.WaitFor(t, "the first limits event", func() bool { return out.count() > 0 })
	s.Limits(busy(20))
	s.limits.mu.Lock()
	timer := s.limits.timer
	s.limits.mu.Unlock()
	if timer == nil {
		t.Fatal("no limits timer is armed after a change within the interval")
	}
	if n := out.count(); n != 1 {
		t.Errorf("%d limits events within the interval, want 1", n)
	}
	s.Limits(map[string]engine.Usage{"agent.x": {Max: 2}, "shell": {}})
	s.Done(0, "passed", nil)
	if timer.Stop() {
		t.Error("Done left the limits timer running")
	}
	s.Limits(busy(1))

	out.mu.Lock()
	defer out.mu.Unlock()
	if len(out.lines) == 0 || !strings.HasPrefix(out.lines[0], `{"event":"limits"`) {
		t.Fatalf("lines %q", out.lines)
	}
	want := []string{
		`{"event":"limits","limits":{"agent.x":{"max":2,"in_use":0,"waiting":0},"shell":{"in_use":0}}}`,
		`{"event":"done","exit":0,"end":"passed"}`,
	}
	if tail := out.lines[1:]; !slices.Equal(tail, want) {
		t.Errorf("after the first event:\n%s\nwant\n%s", strings.Join(tail, "\n"), strings.Join(want, "\n"))
	}
}
