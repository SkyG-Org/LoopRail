package runner

import (
	"context"
	"io"
	"os"
	"os/signal"
	"syscall"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
)

func TestKillAfterIsNotInheritedByTheSteps(t *testing.T) {
	t.Setenv(EnvKillAfter, "50ms")
	if got := KillAfter(); got != 50*time.Millisecond {
		t.Errorf("KillAfter() = %s, want 50ms", got)
	}
	if v, ok := os.LookupEnv(EnvKillAfter); ok {
		t.Errorf("%s is still %q for the run's steps", EnvKillAfter, v)
	}
	t.Setenv(EnvKillAfter, "")
	if got := KillAfter(); got != 0 {
		t.Errorf("KillAfter() with none set = %s, want 0", got)
	}
}

func TestSupervisedRunStopsWhenItsServerGoes(t *testing.T) {
	r, w := io.Pipe()
	killed := make(chan struct{}, 1)
	ctx, answers, stop := Supervised(context.Background(), 50*time.Millisecond, r, io.Discard, func() { killed <- struct{}{} })
	defer stop()
	go io.Copy(io.Discard, answers)
	w.Close()
	select {
	case <-ctx.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("the end of stdin did not interrupt the run")
	}
	select {
	case <-killed:
	case <-time.After(10 * time.Second):
		t.Fatal("a run that did not stop was not killed")
	}
}

func TestSupervisedRunThatStopsIsNotKilled(t *testing.T) {
	r, w := io.Pipe()
	defer w.Close()
	killed := false
	ctx, _, stop := Supervised(context.Background(), time.Hour, r, io.Discard, func() { killed = true })
	stop()
	if ctx.Err() == nil || killed {
		t.Errorf("after stop: ctx %v, killed %v", ctx.Err(), killed)
	}
}

func TestUnsupervisedRunIsLeftAlone(t *testing.T) {
	r, w := io.Pipe()
	ctx, answers, stop := Supervised(context.Background(), 0, r, io.Discard, func() {})
	defer stop()
	w.Close()
	io.Copy(io.Discard, answers)
	if ctx.Err() != nil || answers != io.Reader(r) {
		t.Error("an unsupervised run is watched")
	}
}

// TestSupervisedSIGTERMMarksTheServerGoneFirst checks SIGTERM reaches only
// the supervised run's handler, which marks the server gone before it
// cancels the run. The parent stands in for main's handler, and keeps the
// test binary alive should the signal reach it.
func TestSupervisedSIGTERMMarksTheServerGoneFirst(t *testing.T) {
	parent, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM)
	defer cancel()
	r, w := io.Pipe()
	defer w.Close()
	ctx, _, stop := Supervised(parent, time.Hour, r, io.Discard, func() {})
	defer stop()
	if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ctx.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("SIGTERM did not interrupt the run")
	}
	if !Gone(ctx) {
		t.Error("the run was cancelled before the server was marked gone")
	}
	if parent.Err() != nil {
		t.Error("main's handler heard SIGTERM too")
	}
}

func TestKillDoesNotWaitOnAStuckEnd(t *testing.T) {
	r := &runnerState{events: &rundir.EventsWriter{}}
	r.emu.Lock()
	if r.endWithin(50 * time.Millisecond) {
		t.Fatal("the run's end was written while its lock was held")
	}
	r.emu.Unlock()
	if !(&runnerState{events: &rundir.EventsWriter{}}).endWithin(10 * time.Second) {
		t.Error("the run's end was not written with its lock free")
	}
}
