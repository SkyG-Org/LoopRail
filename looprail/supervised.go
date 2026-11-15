package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"syscall"
	"time"

	"github.com/SkyG-Org/LoopRail/looprail/internal/looprail"
	"github.com/SkyG-Org/LoopRail/looprail/internal/supervisor"
)

// supervised is for a run an MCP server started, which sets
// supervisor.EnvKillAfter. Its server may die without stopping it, killed
// or on a system with no parent-death signal, so the run treats the end of
// its stdin as an interrupt, and once interrupted kills its own process
// group if it has not stopped within the grace period. stop ends the watch
// when the run is done. It unsets supervisor.EnvKillAfter, so the run's
// steps, and runs they start, never inherit it.
func supervised(ctx context.Context, answers io.Reader, stderr io.Writer, kill func()) (context.Context, io.Reader, func()) {
	grace, err := time.ParseDuration(looprail.Getenv(supervisor.EnvKillAfter))
	os.Unsetenv(supervisor.EnvKillAfter)
	os.Unsetenv(looprail.LegacyEnvName(supervisor.EnvKillAfter))
	if err != nil || grace <= 0 {
		return ctx, answers, func() {}
	}
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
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
	return ctx, &cancelOnEnd{r: answers, cancel: cancel}, func() {
		close(done)
		cancel()
	}
}

// killOwnGroup kills the process group this process leads, or only this
// process when it leads none.
func killOwnGroup() {
	if syscall.Getpgrp() == os.Getpid() {
		syscall.Kill(0, syscall.SIGKILL)
	}
	os.Exit(1)
}

type cancelOnEnd struct {
	r      io.Reader
	cancel context.CancelFunc
}

func (c *cancelOnEnd) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if err != nil {
		c.cancel()
	}
	return n, err
}
