package localagent

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeModel answers with generate and records each conversation it is
// given. Close ends a Generate that waits on release, as Model promises.
type fakeModel struct {
	generate func(ctx context.Context, turns []Turn, release <-chan struct{}) (Reply, error)
	release  chan struct{}
	once     sync.Once
	closes   atomic.Int32

	mu    sync.Mutex
	asked [][]Turn
}

func newFake(generate func(ctx context.Context, turns []Turn, release <-chan struct{}) (Reply, error)) *fakeModel {
	return &fakeModel{generate: generate, release: make(chan struct{})}
}

func (m *fakeModel) Generate(ctx context.Context, turns []Turn, _ []byte) (Reply, error) {
	m.mu.Lock()
	m.asked = append(m.asked, turns)
	m.mu.Unlock()
	return m.generate(ctx, turns, m.release)
}

func (m *fakeModel) Close() error {
	m.closes.Add(1)
	m.once.Do(func() { close(m.release) })
	return nil
}

func (m *fakeModel) calls() [][]Turn {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([][]Turn(nil), m.asked...)
}

// echo answers each user turn with "re: " and its text.
func echo(_ context.Context, turns []Turn, _ <-chan struct{}) (Reply, error) {
	return Reply{Text: "re: " + turns[len(turns)-1].Content, In: 3, Out: 2}, nil
}

func user(text string) Turn      { return Turn{Role: "user", Content: text} }
func assistant(text string) Turn { return Turn{Role: "assistant", Content: text} }

func sameTurns(got, want []Turn) bool {
	return fmt.Sprint(got) == fmt.Sprint(want)
}

func TestAKeptTurnIsTheWholeHistory(t *testing.T) {
	m := newFake(echo)
	s := New(m)
	ctx := context.Background()
	for _, text := range []string{"one", "two", "three"} {
		if _, err := s.Prompt(ctx, text, nil); err != nil {
			t.Fatal(err)
		}
	}
	calls := m.calls()
	want := []Turn{user("one"), assistant("re: one"), user("two"), assistant("re: two"), user("three")}
	if len(calls) != 3 || !sameTurns(calls[2], want) {
		t.Fatalf("the third prompt sent %v, want %v", calls, want)
	}
	// The model gets a copy: what it does to the slice is not the history.
	calls[1][0].Content = "changed"
	if _, err := s.Prompt(ctx, "four", nil); err != nil {
		t.Fatal(err)
	}
	if got := m.calls()[3][0]; got != user("one") {
		t.Errorf("the model's edit reached the history: %v", got)
	}
}

func TestAFailedTurnIsNotKept(t *testing.T) {
	failed := errors.New("out of memory")
	n := 0
	m := newFake(func(ctx context.Context, turns []Turn, release <-chan struct{}) (Reply, error) {
		if n++; n == 1 {
			return Reply{Text: "half", In: 7, Out: 1}, failed
		}
		return echo(ctx, turns, release)
	})
	s := New(m)
	r, err := s.Prompt(context.Background(), "one", nil)
	if !errors.Is(err, failed) || r != (Reply{Text: "half", In: 7, Out: 1}) {
		t.Fatalf("the failed turn gave %+v, %v; want its reply and error passed through", r, err)
	}
	if _, err := s.Prompt(context.Background(), "two", nil); err != nil {
		t.Fatal(err)
	}
	if got := m.calls()[1]; !sameTurns(got, []Turn{user("two")}) {
		t.Errorf("the turn after a failure sent %v, want only its own", got)
	}
	if s.Exited() {
		t.Error("a failed turn closed the session")
	}
}

func TestHistoryIsUnchangedAfterACancelledGenerate(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	m := newFake(func(ctx context.Context, turns []Turn, release <-chan struct{}) (Reply, error) {
		if turns[len(turns)-1].Content == "cancel" {
			cancel()
			return Reply{}, ctx.Err()
		}
		return echo(ctx, turns, release)
	})
	s := New(m)
	if _, err := s.Prompt(context.Background(), "one", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Prompt(ctx, "cancel", nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("err %v, want context.Canceled", err)
	}
	if _, err := s.Prompt(context.Background(), "two", nil); err != nil {
		t.Fatal(err)
	}
	want := []Turn{user("one"), assistant("re: one"), user("two")}
	if got := m.calls()[2]; !sameTurns(got, want) {
		t.Errorf("after a cancelled turn the prompt sent %v, want %v", got, want)
	}
}

func TestPromptAfterCloseIsErrClosed(t *testing.T) {
	m := newFake(echo)
	s := New(m)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Prompt(context.Background(), "one", nil); !errors.Is(err, ErrClosed) {
		t.Errorf("err %v, want ErrClosed", err)
	}
	if n := len(m.calls()); n != 0 {
		t.Errorf("a closed session asked the model %d times", n)
	}
}

func TestCloseIsIdempotent(t *testing.T) {
	m := newFake(echo)
	s := New(m)
	for i := range 2 {
		if err := s.Close(); err != nil {
			t.Fatalf("close %d: %v", i+1, err)
		}
	}
	if n := m.closes.Load(); n != 1 {
		t.Errorf("the model closed %d times, want once", n)
	}
	if !s.Exited() {
		t.Error("a closed session has not exited")
	}
}

// TestCloseDuringGenerateEndsThePrompt proves Close takes no lock a running
// Prompt holds. A Generate that succeeds just as Close lands still keeps its
// turn on the closed session, which nothing reads.
func TestCloseDuringGenerateEndsThePrompt(t *testing.T) {
	ended := errors.New("the model was unloaded")
	started := make(chan struct{})
	m := newFake(func(_ context.Context, _ []Turn, release <-chan struct{}) (Reply, error) {
		close(started)
		<-release
		return Reply{}, ended
	})
	s := New(m)
	done := make(chan error, 1)
	go func() {
		_, err := s.Prompt(context.Background(), "one", nil)
		done <- err
	}()
	<-started
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if !errors.Is(err, ended) {
			t.Errorf("err %v, want the model's", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Close did not end the running prompt")
	}
	if !s.Exited() {
		t.Error("a closed session has not exited")
	}
}
