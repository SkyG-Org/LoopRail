package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/web"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/runner"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// statusWeb serves the page of the run in dir and attaches to it, as run
// --web does: while a runner runs the run, the page answers its questions
// and offers its controls through the run's replies. A run that ended, or
// a run folder with no events.jsonl, is replayed read-only. Leaving
// detaches, and the run goes on.
func statusWeb(ctx context.Context, dir, project, addr string, stderr io.Writer, h webHooks) int {
	if _, err := webAddr(addr); err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	st, err := rundir.Read(dir)
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	base := projectOf(st, dir, project)
	f, err := loadRecorded(st, base)
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	return serveWeb(ctx, addr, "follow the run and answer it", stderr, h, func(w *web.Web) int {
		w.SetAfterEnd(afterEnd)
		follow, stop := context.WithCancel(ctx)
		defer stop()
		attached := make(chan struct{})
		go func() {
			defer close(attached)
			if err := attach.Attach(follow, dir, w); err != nil && follow.Err() == nil {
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
		if err := w.Begin(web.Page{File: f, Base: base}); err != nil {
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
		w.Done(exit)
		if exit == 0 {
			return 0
		}
		return 1
	})
}

// projectOf is the folder the run ran in, which its looprail steps' paths are
// relative to: the one its record names, else the project whose
// .looprail/runs holds dir, else project.
func projectOf(st rundir.State, dir, project string) string {
	if st.Project != "" {
		return st.Project
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return project
	}
	runs := filepath.Dir(abs)
	if filepath.Base(runs) == "runs" && rundir.IsBase(filepath.Base(filepath.Dir(runs))) {
		return filepath.Dir(filepath.Dir(runs))
	}
	return project
}

// loadRecorded loads the looprail file the record names, with its run
// blocks, as the run loaded it from base.
func loadRecorded(st rundir.State, base string) (*spec.File, error) {
	if st.File == "" {
		return nil, errors.New("the run read its looprail from stdin, so there is no file to draw the page from")
	}
	path := st.File
	if !filepath.IsAbs(path) {
		path = filepath.Join(base, path)
	}
	data, src, err := runner.ReadLooprail(path, nil)
	if err != nil {
		return nil, err
	}
	f, err := spec.Parse(data, src)
	if err != nil {
		return nil, fmt.Errorf("%s is not valid:\n%v", path, err)
	}
	if err := f.LoadRuns(base); err != nil {
		return nil, fmt.Errorf("%s is not valid:\n%v", path, err)
	}
	return f, nil
}
