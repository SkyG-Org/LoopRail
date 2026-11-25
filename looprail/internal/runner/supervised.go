package runner

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"
	"time"
)

// EnvKillAfter tells a run an MCP server started how long after its server
// goes away, when it gets SIGTERM or the server is no longer its parent, it
// kills its own process group if it has not stopped by then.
const EnvKillAfter = "LOOPRAIL_KILL_AFTER"

// Supervised is for a run an MCP server started, which sets EnvKillAfter.
// Its server may die without stopping it, killed or on a system with no
// parent-death signal, so the run treats the end of its replies as an
// interrupt, and once interrupted, by that, SIGTERM or the end of ctx, kills
// its own process group if it has not stopped within the grace period. stop
// ends the watch when the run is done. It unsets EnvKillAfter, so the run's
// steps, and runs they start, never inherit it. The context it returns
// tells Gone when the end of the replies or SIGTERM said the server went,
// with the flag ctx already holds, if any.
// While the run goes it is the only SIGTERM handler, taking it from main's,
// so it marks the server gone before it cancels the run; once stop is called,
// SIGTERM has its default action again.
func Supervised(ctx context.Context, answers io.Reader, stderr io.Writer, kill func()) (context.Context, io.Reader, func()) {
	grace, err := time.ParseDuration(os.Getenv(EnvKillAfter))
	os.Unsetenv(EnvKillAfter)
	if err != nil || grace <= 0 {
		return ctx, answers, func() {}
	}
	ctx, gone := withGone(ctx)
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	term := make(chan os.Signal, 1)
	signal.Reset(syscall.SIGTERM)
	signal.Notify(term, syscall.SIGTERM)
	go func() {
		select {
		case <-term:
			gone.Store(true)
			cancel()
		case <-done:
		}
	}()
	go func() {
		select {
		case <-ctx.Done():
		case <-done:
			return
		}
		t := time.NewTimer(grace)
		defer t.Stop()
		select {
		case <-t.C:
			fmt.Fprintf(stderr, "looprail: the run did not stop %s after it was interrupted; killing it\n", grace)
			kill()
		case <-done:
		}
	}()
	return ctx, &cancelOnEnd{r: answers, cancel: cancel, gone: gone}, func() {
		signal.Stop(term)
		close(done)
		cancel()
	}
}

type goneKey struct{}

// withGone is ctx with the flag Gone reads: the one ctx already holds, or a
// new one.
func withGone(ctx context.Context) (context.Context, *atomic.Bool) {
	if gone, ok := ctx.Value(goneKey{}).(*atomic.Bool); ok {
		return ctx, gone
	}
	gone := &atomic.Bool{}
	return context.WithValue(ctx, goneKey{}, gone), gone
}

// Gone says whether ctx is a run's whose server, or the process that
// started its runner, went away.
func Gone(ctx context.Context) bool {
	gone, ok := ctx.Value(goneKey{}).(*atomic.Bool)
	return ok && gone.Load()
}

// KillOwnGroup kills the process group this process leads, or only this
// process when it leads none.
func KillOwnGroup() {
	if syscall.Getpgrp() == os.Getpid() {
		syscall.Kill(0, syscall.SIGKILL)
	}
	os.Exit(1)
}

type cancelOnEnd struct {
	r      io.Reader
	cancel context.CancelFunc
	gone   *atomic.Bool
}

func (c *cancelOnEnd) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if err != nil {
		c.gone.Store(true)
		c.cancel()
	}
	return n, err
}
