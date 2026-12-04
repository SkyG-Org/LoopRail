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
// Options.KillAfter tells a runner run --std started with --stop-with-parent
// the same.
const EnvKillAfter = "LOOPRAIL_KILL_AFTER"

// KillAfter is the grace period EnvKillAfter gives, 0 when it gives none.
// It unsets EnvKillAfter, so the run's steps, and runs they start, never
// inherit it.
func KillAfter() time.Duration {
	grace, err := time.ParseDuration(os.Getenv(EnvKillAfter))
	os.Unsetenv(EnvKillAfter)
	if err != nil || grace <= 0 {
		return 0
	}
	return grace
}

// Supervised is for a run whose starter may die without stopping it: one an
// MCP server started, or one run --std --stop-with-parent started. The
// starter may be killed, or be on a system with no parent-death signal, so
// the run treats the end of answers as an interrupt, and once interrupted,
// by that, SIGTERM or the end of ctx, calls kill if it has not stopped
// within grace. A nil answers is not watched, and the reader it returns is
// then nil; a grace of 0 watches nothing. stop ends the watch when the run
// is done. The context it returns tells Gone when the end of answers or
// SIGTERM said the starter went, with the flag ctx already holds, if any.
// While the run goes it is the only SIGTERM handler, taking it from main's,
// so it marks the starter gone before it cancels the run; once stop is
// called, SIGTERM has its default action again.
func Supervised(ctx context.Context, grace time.Duration, answers io.Reader, stderr io.Writer, kill func()) (context.Context, io.Reader, func()) {
	if grace <= 0 {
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
	if answers != nil {
		answers = &cancelOnEnd{r: answers, cancel: cancel, gone: gone}
	}
	return ctx, answers, func() {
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
