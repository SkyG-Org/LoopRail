package cli

import (
	"context"
	"io"
	"os"
	"testing"
	"time"

	"github.com/SkyG-Org/LoopRail/looprail/internal/run/supervisor"
)

func TestSupervisedRunStopsWhenItsServerGoes(t *testing.T) {
	t.Setenv(supervisor.EnvKillAfter, "50ms")
	r, w := io.Pipe()
	killed := make(chan struct{}, 1)
	ctx, answers, stop := supervised(context.Background(), r, io.Discard, func() { killed <- struct{}{} })
	defer stop()
	if v, ok := os.LookupEnv(supervisor.EnvKillAfter); ok {
		t.Errorf("%s is still %q for the run's steps", supervisor.EnvKillAfter, v)
	}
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
	t.Setenv(supervisor.EnvKillAfter, "1h")
	r, w := io.Pipe()
	defer w.Close()
	killed := false
	ctx, _, stop := supervised(context.Background(), r, io.Discard, func() { killed = true })
	stop()
	if ctx.Err() == nil || killed {
		t.Errorf("after stop: ctx %v, killed %v", ctx.Err(), killed)
	}
}

func TestUnsupervisedRunIsLeftAlone(t *testing.T) {
	t.Setenv(supervisor.EnvKillAfter, "")
	r, w := io.Pipe()
	ctx, answers, stop := supervised(context.Background(), r, io.Discard, func() {})
	defer stop()
	w.Close()
	io.Copy(io.Discard, answers)
	if ctx.Err() != nil || answers != io.Reader(r) {
		t.Error("an unsupervised run is watched")
	}
}
