package supervisor

import (
	"context"
	"fmt"
	"runtime"
	"testing"
	"time"
)

// watched is a supervisor with the running runs ids, which find no other
// run in its folder.
func watched(t *testing.T, ids ...string) (*Supervisor, []*run) {
	t.Helper()
	s := New(Config{Scope: t.TempDir()})
	s.discover.Do(func() {})
	var runs []*run
	for _, id := range ids {
		r := newRun(id, t.TempDir(), "/wf.toml")
		r.proc = &proc{pid: 1, exited: make(chan struct{})}
		r.state = Running
		s.add(r)
		runs = append(runs, r)
	}
	return s, runs
}

// change feeds r the events and counts the change, as the follower does.
func change(t *testing.T, s *Supervisor, r *run, lines ...string) {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	feed(t, r, lines...)
	r.bump()
	s.notify()
}

func TestAWaitWakesForItsOwnRunAsWaitForSays(t *testing.T) {
	s, runs := watched(t, "a-1", "b-1")
	a, b := runs[0], runs[1]
	change(t, s, a, `{"event":"step","step":"code","status":"running"}`, `{"event":"step","step":"ship","status":"pending"}`)
	for _, c := range []struct {
		name   string
		change func()
		woken  map[WaitFor]bool
	}{
		{"another run's step", func() { change(t, s, b, `{"event":"step","step":"x","status":"passed"}`) }, nil},
		{"its own tokens", func() { change(t, s, a, `{"event":"step","step":"code","status":"running","tokens":{"in":5,"out":1}}`) },
			map[WaitFor]bool{WaitAny: true}},
		{"a step finishing", func() { change(t, s, a, `{"event":"step","step":"code","status":"passed"}`) },
			map[WaitFor]bool{WaitAny: true, WaitStep: true}},
		{"a question", func() { change(t, s, a, `{"event":"question","id":"q1","step":"ship","ask":"Ship?"}`) },
			map[WaitFor]bool{WaitAny: true, WaitStep: true, WaitState: true, WaitInput: true}},
	} {
		s.mu.Lock()
		from := s.marks("a-1")
		s.mu.Unlock()
		c.change()
		s.mu.Lock()
		for _, w := range WaitFors() {
			if got := s.woken("a-1", from, w); got != c.woken[w] {
				t.Errorf("%s: wait_for %s woken %v, want %v", c.name, w, got, c.woken[w])
			}
		}
		s.mu.Unlock()
	}
	s.mu.Lock()
	from := s.marks("a-1")
	s.mu.Unlock()
	change(t, s, a, `{"event":"closed","id":"q1"}`, `{"event":"done","exit":0}`)
	s.mu.Lock()
	a.proc, a.state = nil, Passed
	if !s.woken("a-1", from, WaitInput) {
		t.Error("wait_for input is not woken by the run ending")
	}
	s.mu.Unlock()
}

// A wait on one run sits out every change of another, however many.
func TestAWaitOnOneRunSitsOutAnothersChanges(t *testing.T) {
	s, runs := watched(t, "a-1", "b-1")
	const wait = 300 * time.Millisecond
	done := make(chan time.Duration, 1)
	go func() {
		begin := time.Now()
		s.Status(context.Background(), "a-1", wait)
		done <- time.Since(begin)
	}()
	for i := 0; ; i++ {
		select {
		case waited := <-done:
			if waited < wait {
				t.Errorf("the wait on a-1 ended after %s, while only b-1 changed", waited)
			}
			return
		default:
		}
		change(t, s, runs[1], fmt.Sprintf(`{"event":"step","step":"s%d","status":"running"}`, i))
		runtime.Gosched()
	}
}

func TestSinceGivesTheChangesAfterACursor(t *testing.T) {
	s, runs := watched(t, "a-1")
	r := runs[0]
	change(t, s, r, `{"event":"step","step":"code","status":"pending"}`, `{"event":"step","step":"ship","status":"pending"}`)
	st, _, _, _ := s.Since("a-1", 0)
	cursor := st.Version
	change(t, s, r, `{"event":"step","step":"code","status":"running"}`)
	change(t, s, r, `{"event":"step","step":"code","status":"passed"}`, `{"event":"question","id":"q1","step":"ship","ask":"Ship?"}`)
	st, got, ok, err := s.Since("a-1", cursor)
	if err != nil || !ok {
		t.Fatalf("since %d: %v %v", cursor, ok, err)
	}
	want := []Delta{
		{What: DeltaStep, Name: "code", From: "pending", To: "running"},
		{What: DeltaStep, Name: "code", From: "running", To: "passed"},
		{What: DeltaRequest, Name: "q1", Kind: KindQuestion, Step: "ship", To: RequestOpen},
		{What: DeltaState, From: string(Running), To: string(NeedsInput)},
	}
	if len(got) != len(want) {
		t.Fatalf("changes %+v", got)
	}
	for i := range want {
		g := got[i]
		g.Version, g.At = 0, time.Time{}
		if g != want[i] {
			t.Errorf("change %d is %+v, want %+v", i, g, want[i])
		}
	}
	if got[0].Version != cursor+1 || got[3].Version != st.Version {
		t.Errorf("versions %d..%d, cursor %d, now %d", got[0].Version, got[3].Version, cursor, st.Version)
	}
	if _, none, ok, _ := s.Since("a-1", st.Version); !ok || len(none) != 0 {
		t.Errorf("since now: %v %+v", ok, none)
	}
	if _, _, ok, _ := s.Since("a-1", st.Version+1); ok {
		t.Error("a cursor the run never gave is taken")
	}
	for i := range keepDeltas {
		change(t, s, r, fmt.Sprintf(`{"event":"step","step":"code","status":"%s"}`, []string{"running", "passed"}[i%2]))
	}
	if _, _, ok, _ := s.Since("a-1", cursor); ok {
		t.Error("a cursor older than the changes kept is taken")
	}
}

func TestEventsAreNumberedAcrossResumes(t *testing.T) {
	s, runs := watched(t, "a-1")
	r := runs[0]
	line := func(i int) string { return fmt.Sprintf(`{"event":"step","step":"s%d","status":"running"}`, i) }
	for i := 1; i <= 3; i++ {
		feed(t, r, line(i))
	}
	d, err := s.Events("a-1", nil, 2)
	if err != nil || len(d.Events) != 2 || string(d.Events[1]) != line(3) || d.Cursor != 3 {
		t.Fatalf("last 2: %d events, cursor %d, %v", len(d.Events), d.Cursor, err)
	}
	after := 1
	if d, _ = s.Events("a-1", &after, 1); len(d.Events) != 1 || string(d.Events[0]) != line(2) || d.Cursor != 2 {
		t.Errorf("after 1: %d events, cursor %d", len(d.Events), d.Cursor)
	}
	s.mu.Lock()
	r.reset()
	s.mu.Unlock()
	feed(t, r, line(4))
	after = 3
	if d, _ = s.Events("a-1", &after, 10); len(d.Events) != 1 || string(d.Events[0]) != line(4) || d.Cursor != 4 {
		t.Errorf("after a resume: %d events, cursor %d", len(d.Events), d.Cursor)
	}
	for i := 5; i < 5+keepEvents; i++ {
		feed(t, r, line(i))
	}
	if d, _ = s.Events("a-1", &after, 10); d.Dropped != 1 || string(d.Events[0]) != line(5) || d.Cursor != 14 {
		t.Errorf("after events no longer kept: dropped %d, cursor %d", d.Dropped, d.Cursor)
	}
	after = d.Cursor + keepEvents
	if d, _ = s.Events("a-1", &after, 10); len(d.Events) != 0 || d.Cursor != 4+keepEvents {
		t.Errorf("after the last event: %d events, cursor %d", len(d.Events), d.Cursor)
	}
}
