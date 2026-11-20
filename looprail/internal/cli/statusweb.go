package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/SkyG-Org/LoopRail/looprail/internal/front/render"
	"github.com/SkyG-Org/LoopRail/looprail/internal/front/web"
	"github.com/SkyG-Org/LoopRail/looprail/internal/run/engine"
	"github.com/SkyG-Org/LoopRail/looprail/internal/run/logs"
	"github.com/SkyG-Org/LoopRail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/LoopRail/looprail/internal/spec"
)

// statusWeb serves run --web's page, drawn in design, for the run in dir,
// fed from its record and the logs of it and its looprail steps' runs, until
// the run ends. It never answers what the run asks: the page shows a question as
// a line under its step.
func statusWeb(ctx context.Context, dir, project, addr string, design render.Design, stderr io.Writer, h webHooks, poll time.Duration) int {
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
	return serveWeb(design, addr, "follow the run", stderr, h, func(w *web.Web) int {
		// What the run wrote so far goes in before the page is up, so its
		// first snapshot holds it.
		w.Located(dir)
		fd := &feed{w: w, follower: logs.NewFollower(dir)}
		fd.poll(dir)
		w.SetChanges(st.Changes)
		if err := w.Begin(f, base); err != nil {
			fmt.Fprintf(stderr, "looprail: %v\n", err)
			return 2
		}
		for {
			if next, err := rundir.Read(dir); err == nil {
				st = next
			}
			dead := st.Exit == nil && rundir.Dead(dir, st)
			if dead {
				if again, err := rundir.Read(dir); err == nil && again.Exit != nil {
					st, dead = again, false
				}
			}
			fd.poll(dir)
			w.SetChanges(st.Changes)
			switch {
			case st.Exit != nil:
				w.Done(*st.Exit)
				if *st.Exit == 0 {
					return 0
				}
				return 1
			case dead:
				why := "The run's process died before it finished"
				if cp, err := rundir.ReadCheckpoint(dir); err == nil {
					w.Stopped(resumeCommand(runFolder{dir: dir, path: st.File, static: cp.Inputs}))
				}
				w.Left(why)
				fmt.Fprintf(stderr, "looprail: %s\n", why)
				return 1
			}
			select {
			case <-ctx.Done():
				w.Left("looprail stopped following the run; the run goes on")
				fmt.Fprintln(stderr, "looprail: stopped watching; the run goes on")
				return 130
			case <-time.After(poll):
			}
		}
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
	data, src, err := readLooprail(path, nil)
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

// feed hands each record of a run folder and of its looprail steps' runs
// to the page, in order and once: to its trail, a step record as the step's
// event, and any other as a live line of its step.
type feed struct {
	w        *web.Web
	follower *logs.Follower
}

// poll feeds the records written since the last poll of the run folder
// dir. Each step event carries the step's state from its folder's record,
// so the page gets its outputs. A folder it could not read is read again
// at the next poll.
func (fd *feed) poll(dir string) {
	recs, _ := fd.follower.Read()
	// Record writes the state before each step record, so the states read
	// after the records hold at least the steps they brought.
	states := map[string]*engine.StepState{}
	fd.states(dir, "", states)
	for _, r := range recs {
		fd.w.Record(r)
		if r.Step == "" {
			continue
		}
		if r.Kind == logs.KindStep {
			fd.step(r, states[r.Step])
		} else if kind, text, ok := liveOf(r); ok {
			fd.w.Live(r.Step, r.Item, kind, text)
		}
	}
}

// states adds the steps of the run folder dir, under prefix, and of its
// looprail steps' runs to into, and gives the page each run's inputs.
func (fd *feed) states(dir, prefix string, into map[string]*engine.StepState) {
	if cur, err := rundir.Read(dir); err == nil {
		fd.w.RunInputs(prefix, cur.Inputs)
		for i := range cur.Steps {
			into[prefix+cur.Steps[i].Name] = &cur.Steps[i]
		}
	}
	for _, child := range childRuns(dir) {
		fd.states(child.dir, prefix+child.prefix, into)
	}
}

func (fd *feed) step(r logs.Record, st *engine.StepState) {
	var d logs.StepData
	if json.Unmarshal(r.Data, &d) != nil {
		return
	}
	var kind string
	if st != nil {
		kind = st.Kind
	}
	fd.w.ChildChanged(engine.Event{
		Step: r.Step, Kind: kind, Status: d.Status, Loops: d.Loops, Accepted: d.Accepted != nil && *d.Accepted,
		Error: d.Error, Outcome: d.Outcome, Item: r.Item, Started: d.Started, Finished: d.Finished,
		Model: d.Model, Brief: d.Brief, Input: d.Input, Output: d.Output, Tokens: tokensOf(d.Tokens), Waiting: d.Waiting,
		Changes: changesOf(d.Changes),
		Retry:   d.Retry, Feedback: d.Feedback,
	}, st)
}

// liveOf is the live line run --web shows for r under its step, false for a
// record it shows none for.
func liveOf(r logs.Record) (engine.LiveKind, string, bool) {
	switch r.Kind {
	case logs.KindThought:
		return engine.LiveThought, r.Text, true
	case logs.KindMessage:
		return engine.LiveMessage, r.Text, true
	case logs.KindCall:
		if r.Source == logs.SourceAgent {
			return engine.LiveTool, "call: " + r.Text, true
		}
		return engine.LiveCommand, r.Text, true
	case logs.KindResult:
		if r.Source == logs.SourceAgent {
			return engine.LiveTool, r.Text, true
		}
	case logs.KindOutput, logs.KindStderr:
		return engine.LiveLog, r.Text, true
	case logs.KindFile:
		return engine.LiveFile, r.Text, true
	case logs.KindQuestion:
		return engine.LiveLog, "asks: " + r.Text + " (answer it where the run was started)", true
	case logs.KindAnswer:
		return engine.LiveLog, "answered: " + r.Text, true
	}
	return "", "", false
}

func tokensOf(t *logs.Tokens) *engine.Tokens {
	if t == nil {
		return nil
	}
	return &engine.Tokens{In: t.In, Out: t.Out, Context: t.Context}
}

func changesOf(c *logs.Changes) *engine.Changes {
	if c == nil {
		return nil
	}
	return &engine.Changes{Added: c.Added, Removed: c.Removed, FilesEdited: c.FilesEdited, FilesRead: c.FilesRead}
}

type childRun struct {
	dir    string
	prefix string
}

// childRuns are the run folders of dir's looprail steps, each loop's in turn:
// steps/<step>/<loop>/run, or steps/<step>/<loop>/items/<i>/run for each
// for_each item.
func childRuns(dir string) []childRun {
	var out []childRun
	for _, pattern := range []string{"steps/*/*/run", "steps/*/*/items/*/run"} {
		matches, _ := filepath.Glob(filepath.Join(dir, filepath.FromSlash(pattern)))
		for _, m := range matches {
			rel, err := filepath.Rel(dir, m)
			if err != nil {
				continue
			}
			parts := strings.Split(filepath.ToSlash(rel), "/")
			name, err := url.PathUnescape(parts[1])
			if err != nil {
				continue
			}
			prefix := name + "/"
			if len(parts) == 6 {
				prefix = name + "[" + parts[4] + "]/"
			}
			out = append(out, childRun{dir: m, prefix: prefix})
		}
	}
	return out
}
