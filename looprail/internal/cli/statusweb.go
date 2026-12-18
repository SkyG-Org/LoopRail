package cli

import (
	"context"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/ui"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/web"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/runner"
	"github.com/SkyG-Org/Looprail/looprail/internal/userconfig"
)

// statusWeb serves the page of the run in dir and attaches to it, as run
// --web does: while a runner runs the run, the page answers its questions
// and offers its controls through the run's replies. A run that ended with
// an operator stays up while its page is open, for a Self-reflect or a
// question to the operator. A run folder an older looprail wrote, with no
// events.jsonl, is refused. Leaving
// detaches, and the run goes on. The page draws the looprail from the
// run's design event, so a looprail file changed or gone since the run
// started changes nothing it shows. The page's address serves first, the
// Simple or the Expert page, as web.first_page says. gen offers the Gen
// view, as the flag features.gen says in this process, whichever process
// runs the run.
func statusWeb(ctx context.Context, dir, addr, first string, gen bool, settings userconfig.Gen, errs *ui.Out, h webHooks) int {
	if _, err := webAddr(addr); err != nil {
		errs.Error(err.Error())
		return 2
	}
	st, err := rundir.Read(dir)
	if err != nil {
		errs.Error(err.Error())
		return 2
	}
	command := followStatusWeb
	return serveWeb(ctx, addr, "follow the run and answer it", errs.W, h, func(w *web.Web) int {
		w.SetAfterEnd(afterEnd)
		follow, stop := context.WithCancel(ctx)
		defer stop()
		attached := make(chan struct{})
		// attachErr is what the follow failed with, read only once attached
		// is closed.
		var attachErr error
		go func() {
			defer close(attached)
			if err := attachFront(follow, command, dir, w, h.front); err != nil && follow.Err() == nil {
				attachErr = err
				errs.Error("reading the run's events: " + err.Error())
			}
		}()
		// What a run that is over wrote goes in before the page is up, so
		// its first snapshot holds it. A run folder that cannot be followed
		// gets no page.
		if !rundir.Running(dir) {
			select {
			case <-attached:
			case <-ctx.Done():
				stop()
				<-attached
			}
			if attachErr != nil {
				return 2
			}
			w.Sync()
		}
		if err := w.Begin(web.Page{UpdateURL: updateURL(), ExpertFirst: first == userconfig.FirstPageExpert, Gen: gen, GenBatch: settings.Batch, GenQuietOK: settings.QuietOK, GenRedraw: settings.RedrawEvery, Themes: webThemes(processEnviron())}); err != nil {
			errs.Error(err.Error())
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
			errs.Line("looprail: stopped watching; the run goes on")
			return 130
		}
		if attachErr != nil {
			w.Left(attachErr.Error())
			return 2
		}
		exit, ok := w.Exit()
		if !ok {
			why := "The run's process died before it finished"
			if cp, err := rundir.ReadCheckpoint(dir); err == nil {
				w.Stopped(runner.ResumeCommand(runner.Folder{Dir: dir, Path: st.File, Static: cp.Inputs}))
			}
			w.Left(why)
			errs.Error(why)
			return 1
		}
		w.Done(exit)
		if exit == 0 {
			return 0
		}
		return 1
	})
}
