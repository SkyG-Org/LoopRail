package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"slices"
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
// fed from its record and the records of its looprail steps' runs, until the
// run ends. It never answers what the run asks: the page shows a question as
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
		if err := w.Begin(f, base); err != nil {
			fmt.Fprintf(stderr, "looprail: %v\n", err)
			return 2
		}
		w.Located(dir)
		fd := &feed{w: w, offsets: map[string]int64{}}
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
			fd.folder(dir, "")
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

// feed reads the new step, question and answer records of each run
// folder's own log into the page, a run block's under its name, as the run
// shows them.
type feed struct {
	w       *web.Web
	offsets map[string]int64
}

// folder feeds the run folder dir, whose steps show under prefix, and then
// the folders of its looprail steps' runs. Each step event carries the
// step's state from the folder's record, so the page gets its outputs.
func (fd *feed) folder(dir, prefix string) {
	recs := fd.read(dir)
	// Record writes the state before each step record, so the state read
	// after the records holds at least the steps they brought.
	var steps []engine.StepState
	if cur, err := rundir.Read(dir); err == nil {
		steps = cur.Steps
		fd.w.RunInputs(prefix, cur.Inputs)
	}
	byName := map[string]*engine.StepState{}
	for i := range steps {
		byName[steps[i].Name] = &steps[i]
	}
	for _, r := range recs {
		name := prefix + r.Step
		switch r.Kind {
		case logs.KindStep:
			var d logs.StepData
			if json.Unmarshal(r.Data, &d) != nil {
				continue
			}
			var kind string
			if st := byName[r.Step]; st != nil {
				kind = st.Kind
			}
			fd.w.ChildChanged(engine.Event{
				Step: name, Kind: kind, Status: d.Status, Loops: d.Loops, Accepted: d.Accepted != nil && *d.Accepted,
				Error: d.Error, Outcome: d.Outcome, Item: r.Item, Started: d.Started, Finished: d.Finished,
				Model: d.Model, Brief: d.Brief, Input: d.Input, Output: d.Output, Tokens: tokensOf(d.Tokens), Waiting: d.Waiting,
				Changes: changesOf(d.Changes),
				Retry:   d.Retry, Feedback: d.Feedback,
			}, byName[r.Step])
		case logs.KindQuestion:
			fd.w.Live(name, r.Item, engine.LiveLog, "asks: "+r.Text+" (answer it where the run was started)")
		case logs.KindAnswer:
			fd.w.Live(name, r.Item, engine.LiveLog, "answered: "+r.Text)
		}
	}
	for _, child := range childRuns(dir) {
		fd.folder(child.dir, prefix+child.prefix)
	}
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

// read returns the records of the run folder dir's own log, its looprail
// producer in every session, written since the last read and with a step.
func (fd *feed) read(dir string) []logs.Record {
	files, _ := filepath.Glob(filepath.Join(dir, "logs", "*", logs.RunProducer, "*.jsonl"))
	slices.Sort(files)
	var out []logs.Record
	for _, path := range files {
		for _, line := range fd.lines(path) {
			var r logs.Record
			if json.Unmarshal(line, &r) == nil && r.V != 0 && r.Step != "" {
				out = append(out, r)
			}
		}
	}
	return out
}

// lines returns the whole lines added to path since the last read.
func (fd *feed) lines(path string) [][]byte {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	off := fd.offsets[path]
	if fi, err := f.Stat(); err == nil && fi.Size() < off {
		off = 0
	}
	data, err := io.ReadAll(io.NewSectionReader(f, off, 1<<62))
	if err != nil {
		return nil
	}
	end := bytes.LastIndexByte(data, '\n')
	if end < 0 {
		return nil
	}
	fd.offsets[path] = off + int64(end) + 1
	return bytes.Split(data[:end], []byte("\n"))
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
