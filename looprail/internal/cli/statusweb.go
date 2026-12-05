package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/web"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/runner"
)

// statusWeb serves the page of the run in dir and attaches to it, as run
// --web does: while a runner runs the run, the page answers its questions
// and offers its controls through the run's replies. A run that ended, or
// a run folder with no events.jsonl, is replayed read-only; a run that
// ended with events.jsonl and an operator stays up while its page is open,
// for a Self-reflect or a question to the operator. Leaving
// detaches, and the run goes on. The page draws the looprail from the
// run's design event, so a looprail file changed or gone since the run
// started changes nothing it shows. With simple, as status --web2, the
// page's address serves the simple page, and the page beside it.
func statusWeb(ctx context.Context, dir, addr string, simple bool, stderr io.Writer, poll time.Duration, h webHooks) int {
	if _, err := webAddr(addr); err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	st, err := rundir.Read(dir)
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	// A run folder with no events.jsonl is only replayed: once it ended,
	// the page offers no Self-reflect or question on it, so the server
	// does not stay up for one.
	replayed := func() bool {
		_, err := os.Stat(filepath.Join(dir, rundir.EventsFile))
		return err != nil
	}
	command := followStatusWeb
	if simple {
		command = followStatusWeb2
	}
	return serveWeb(ctx, addr, "follow the run and answer it", stderr, h, func(w *web.Web) int {
		if !replayed() || rundir.Running(dir) {
			w.SetAfterEnd(afterEnd)
		}
		follow, stop := context.WithCancel(ctx)
		defer stop()
		attached := make(chan struct{})
		go func() {
			defer close(attached)
			if err := attachFront(follow, command, dir, w, h.front, attach.ReplayPoll(poll)); err != nil && follow.Err() == nil {
				fmt.Fprintf(stderr, "looprail: reading the run's events: %v\n", err)
			}
		}()
		// What a run that is over wrote goes in before the page is up, so
		// its first snapshot holds it.
		if !rundir.Running(dir) {
			select {
			case <-attached:
			case <-ctx.Done():
			}
			w.Sync()
		}
		if err := w.Begin(web.Page{UpdateURL: updateURL(), Simple: simple}); err != nil {
			fmt.Fprintf(stderr, "looprail: %v\n", err)
			return 2
		}
		select {
		case <-attached:
		case <-ctx.Done():
		}
		if ctx.Err() != nil {
			stop()
			<-attached
			w.Left("looprail stopped following the run; the run goes on")
			fmt.Fprintln(stderr, "looprail: stopped watching; the run goes on")
			return 130
		}
		exit, ok := w.Exit()
		if !ok {
			why := "The run's process died before it finished"
			if cp, err := rundir.ReadCheckpoint(dir); err == nil {
				w.Stopped(runner.ResumeCommand(runner.Folder{Dir: dir, Path: st.File, Static: cp.Inputs}))
			}
			w.Left(why)
			fmt.Fprintf(stderr, "looprail: %s\n", why)
			return 1
		}
		if replayed() {
			w.SetAfterEnd(web.AfterEnd{})
		}
		w.Done(exit)
		if exit == 0 {
			return 0
		}
		return 1
	})
}
