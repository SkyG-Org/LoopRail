package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/url"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/web"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/runner"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// watchPoll is how often status --web reads the run folder again.
const watchPoll = time.Second

// statusWeb follows the run in dir using its record and its nested runs' logs.
// Questions are answered where the run started. While a process holds the run
// folder, the page can pause, resume or kill the run through rundir.Control.
func statusWeb(ctx context.Context, dir, project, addr string, stderr io.Writer, h webHooks, poll time.Duration) int {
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
	return serveWeb(ctx, addr, "follow the run", stderr, h, func(w *web.Web) int {
		// What the run wrote so far goes in before the page is up, so its
		// first snapshot holds it.
		w.Located(dir)
		fd := newFeed(w, dir)
		fd.poll(dir)
		w.SetChanges(st.Changes)
		w.SetOperatorState(st.Operator)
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
			w.SetOperatorState(st.Operator)
			offerControl(w, dir, st)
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
					w.Stopped(runner.ResumeCommand(runner.Folder{Dir: dir, Path: st.File, Static: cp.Inputs}))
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

// feed hands each record of a run folder and of its looprail steps' runs
// to the page, in order and once: to its trail, a step record as the step's
// event, a question and its answer as a request the page shows but cannot
// answer, what the operator did as
// its event, and any other as the live line engine.LiveOf maps it to. A
// revised question replaces the one of the same id, so the page shows the
// operator's response.
type feed struct {
	w        *web.Web
	follower *logs.Follower
	// lists are the for_each lists the page was given, by step, so a list
	// read again from the record is the same list until its loop changes.
	lists  map[string]list
	limits map[string]engine.Usage
	// ended are the operator's turns handed on as ended, current the one
	// the page shows as running, and lines how many of its lines it has.
	ended   map[int]bool
	current string
	lines   int
}

type list struct {
	loops int
	each  []any
}

func newFeed(w *web.Web, dir string) *feed {
	return &feed{w: w, follower: logs.NewFollower(dir), lists: map[string]list{}, ended: map[int]bool{}}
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
		if r.Kind == logs.KindOperator {
			fd.operator(r)
			continue
		}
		if r.Step == "" {
			continue
		}
		switch r.Kind {
		case logs.KindStep:
			fd.step(r, states[r.Step])
		case logs.KindQuestion:
			fd.question(r)
		case logs.KindAnswer:
			var d logs.AnswerData
			if json.Unmarshal(r.Data, &d) == nil {
				fd.w.Answered(r.Step + " " + d.ID)
			}
		case logs.KindOutput:
			// The run page hears a command's output a line at a time, as
			// it comes, and a record holds a piece of it.
			for line := range strings.Lines(r.Text) {
				fd.w.Live(r.Step, r.Item, engine.LiveLog, strings.TrimRight(line, "\r\n"))
			}
		default:
			if kind, text, ok := engine.LiveOf(r); ok {
				fd.w.Live(r.Step, r.Item, kind, text)
			}
		}
	}
	fd.turns(dir)
}

// turns hands the page the operator's turns as operator/turns/ holds them:
// each that ended once, and the newest, while it has not ended, as the
// turn it takes, with the lines its transcript holds so far. A transcript
// is written a block at a time, so the block it is on shows once it ends.
func (fd *feed) turns(dir string) {
	f, err := operator.Open(dir)
	if err != nil {
		return
	}
	turns, err := f.Turns()
	if err != nil || len(turns) == 0 {
		return
	}
	for _, r := range turns {
		if r.Ended != nil && !fd.ended[r.N] {
			fd.ended[r.N] = true
			fd.w.OperatorTurn(r)
		}
	}
	last := turns[len(turns)-1]
	if last.Ended != nil {
		if fd.current != "" {
			fd.current = ""
			fd.w.OperatorWork(operator.Work{})
		}
		return
	}
	last.ID = "turn-" + strconv.Itoa(last.N)
	if fd.current != last.ID {
		fd.current, fd.lines = last.ID, 0
		fd.w.OperatorWork(operator.Work{Current: &last})
	}
	text, err := f.Transcript(last.N)
	if err != nil {
		return
	}
	lines := operator.ParseTranscript(text)
	for i := max(fd.lines-1, 0); i < len(lines); i++ {
		fd.w.OperatorLine(last.ID, i, lines[i].Kind, lines[i].Text)
	}
	fd.lines = len(lines)
}

// question shows what r asks as the run page shows it, with the id its
// answer names. Each run folder numbers its own questions, so the step
// keeps one looprail step's apart from another's.
func (fd *feed) question(r logs.Record) {
	var d logs.QuestionData
	if json.Unmarshal(r.Data, &d) != nil {
		return
	}
	q := engine.Question{Step: r.Step, Item: r.Item, Ask: r.Text, Choices: d.Choices}
	f := engine.Failure{Error: d.Failure, Output: d.Output, Log: d.Log, Summary: d.Summary,
		Reply: d.Reply, SessionError: d.SessionError}
	if len(d.Operator) > 0 {
		var op engine.OperatorResponse
		if json.Unmarshal(d.Operator, &op) == nil {
			f.Operator = &op
		}
	}
	if f != (engine.Failure{}) {
		q.Failure = &f
	}
	fd.w.Asked(r.Step+" "+d.ID, q)
}

// operator hands what the run's operator did, as r records it, to the
// page: its notes and its state.
func (fd *feed) operator(r logs.Record) {
	var d logs.OperatorData
	if json.Unmarshal(r.Data, &d) != nil {
		return
	}
	fd.w.Operator(engine.OperatorEvent{Kind: d.Event, Step: r.Step, Item: r.Item, Text: r.Text, Verdict: d.Verdict, Edited: d.Edited})
}

// states adds the steps of the run folder dir, under prefix, and of its
// looprail steps' runs to into, and gives the page each run's inputs and
// the run's limits.
func (fd *feed) states(dir, prefix string, into map[string]*engine.StepState) {
	if cur, err := rundir.Read(dir); err == nil {
		fd.w.RunInputs(prefix, cur.Inputs)
		if prefix == "" && cur.Limits != nil && !maps.Equal(cur.Limits, fd.limits) {
			fd.limits = cur.Limits
			fd.w.Limits(cur.Limits)
		}
		for i := range cur.Steps {
			st := &cur.Steps[i]
			st.Each = fd.list(prefix+st.Name, st.Loops, cur.Each[st.Name])
			into[prefix+st.Name] = st
		}
	}
	for _, child := range childRuns(dir) {
		fd.states(child.dir, prefix+child.prefix, into)
	}
}

// list is the for_each list of step's loop, the one the page was given
// while it is the same loop and list: the page labels a step's items again
// only for a new list, as it does for a new loop of the run.
func (fd *feed) list(step string, loops int, each []any) []any {
	if len(each) == 0 {
		return nil
	}
	if had, ok := fd.lists[step]; ok && had.loops == loops && reflect.DeepEqual(had.each, each) {
		return had.each
	}
	fd.lists[step] = list{loops: loops, each: each}
	return each
}

func (fd *feed) step(r logs.Record, st *engine.StepState) {
	var d logs.StepData
	if json.Unmarshal(r.Data, &d) != nil {
		return
	}
	ev := engine.Event{
		Step: r.Step, Status: d.Status, Loops: d.Loops, Accepted: d.Accepted != nil && *d.Accepted,
		Error: d.Error, Outcome: d.Outcome, Item: r.Item, Started: d.Started, Finished: d.Finished,
		Model: d.Model, Brief: d.Brief, Input: d.Input, Output: d.Output, Tokens: tokensOf(d.Tokens), Waiting: d.Waiting,
		Changes: changesOf(d.Changes), Run: changesOf(d.RunChanges),
		Retry: d.Retry, Feedback: d.Feedback,
	}
	if st != nil {
		ev.Kind, ev.Files = st.Kind, st.Files
	}
	fd.w.ChildChanged(ev, st)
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
