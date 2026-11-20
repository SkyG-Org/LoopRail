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
	"strings"
	"time"

	"github.com/SkyG-Org/LoopRail/looprail/internal/front/render"
	"github.com/SkyG-Org/LoopRail/looprail/internal/front/web"
	"github.com/SkyG-Org/LoopRail/looprail/internal/run/engine"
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

// feed reads the new lines of each events.jsonl into the page, a run
// block's under its name, as the run shows them.
type feed struct {
	w       *web.Web
	offsets map[string]int64
}

// recordedEvent is a line of events.jsonl: a step event as engine.Event
// writes it, or a question or its answer.
type recordedEvent struct {
	Event    string          `json:"event"`
	Step     string          `json:"step"`
	Item     *int            `json:"item"`
	Status   string          `json:"status"`
	Loops    int             `json:"loops"`
	Accepted bool            `json:"accepted"`
	Error    string          `json:"error"`
	Outcome  string          `json:"outcome"`
	Started  *time.Time      `json:"started_at"`
	Finished *time.Time      `json:"finished_at"`
	Model    string          `json:"model"`
	Brief    string          `json:"brief"`
	Input    string          `json:"input"`
	Output   string          `json:"output"`
	Tokens   *engine.Tokens  `json:"tokens"`
	Changes  *engine.Changes `json:"changes"`
	Waiting  string          `json:"waiting"`
	Retry    int             `json:"retry"`
	Feedback string          `json:"feedback"`
	Ask      string          `json:"ask"`
	Text     string          `json:"text"`
}

// folder feeds the run folder dir, whose steps show under prefix, and then
// the folders of its looprail steps' runs. Each step event carries the
// step's state from the folder's record, so the page gets its outputs.
func (fd *feed) folder(dir, prefix string) {
	events := fd.read(filepath.Join(dir, rundir.EventsFile))
	// Record writes the state before each event line, so the state read after
	// the events holds at least the steps they brought.
	var steps []engine.StepState
	if cur, err := rundir.Read(dir); err == nil {
		steps = cur.Steps
		fd.w.RunInputs(prefix, cur.Inputs)
	}
	byName := map[string]*engine.StepState{}
	for i := range steps {
		byName[steps[i].Name] = &steps[i]
	}
	for _, ev := range events {
		name := prefix + ev.Step
		switch ev.Event {
		case "step":
			var kind string
			if st := byName[ev.Step]; st != nil {
				kind = st.Kind
			}
			fd.w.ChildChanged(engine.Event{
				Step: name, Kind: kind, Status: ev.Status, Loops: ev.Loops, Accepted: ev.Accepted,
				Error: ev.Error, Outcome: ev.Outcome, Item: ev.Item, Started: ev.Started, Finished: ev.Finished,
				Model: ev.Model, Brief: ev.Brief, Input: ev.Input, Output: ev.Output, Tokens: ev.Tokens, Waiting: ev.Waiting,
				Changes: ev.Changes,
				Retry:   ev.Retry, Feedback: ev.Feedback,
			}, byName[ev.Step])
		case "question":
			fd.w.Live(name, ev.Item, engine.LiveLog, "asks: "+ev.Ask+" (answer it where the run was started)")
		case "answer":
			fd.w.Live(name, ev.Item, engine.LiveLog, "answered: "+ev.Text)
		}
	}
	for _, child := range childRuns(dir) {
		fd.folder(child.dir, prefix+child.prefix)
	}
}

// read returns the whole lines added to path since the last read.
func (fd *feed) read(path string) []recordedEvent {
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
	var out []recordedEvent
	for _, line := range bytes.Split(data[:end], []byte("\n")) {
		var ev recordedEvent
		if json.Unmarshal(line, &ev) == nil && ev.Step != "" {
			out = append(out, ev)
		}
	}
	return out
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
