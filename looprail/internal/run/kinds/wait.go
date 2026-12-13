package kinds

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/fsx"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/text"
)

// Wait waits until the step's condition holds (LRP-0041): one attempt after
// another, each under the step's timeout, as a shell step's are, until one
// passes or the retries run out. While an attempt waits the run shows the
// step as waiting for its description, through the task's Attention, and
// not as a question. The step takes no slot of any limit, and no idle limit
// applies to it.
//
// A run stopped while the step waits resumes it: the attempt under way
// waits again on the same condition, with what is left of its timeout, and
// the attempts already made still count. The progress file in the unit's
// folder keeps both across the stop.
type Wait struct {
	// within makes an attempt's context end once its time is up; nil is
	// withTimeLimit.
	within timeLimit
	// pause waits d between two requests of until.api, or until ctx ends;
	// nil waits on a timer.
	pause func(ctx context.Context, d time.Duration) error
	// transport sends the requests of until.api; nil is Go's default.
	transport http.RoundTripper
	// grace is how long a timed-out command of until.command has between
	// SIGTERM and SIGKILL. Zero is termGrace.
	grace time.Duration
}

// condition is what one attempt of a wait step waits on. hold returns nil
// once the condition holds, its failure when it reports one, or ctx's
// error; a failure wrapped in finalError is one no later attempt mends.
// begin prepares an attempt before it first looks, later is set for any
// attempt but the step's first pass, and resumed for the attempt a resume
// carries on. passed is what the step does once it holds, before it
// passes, and returns the step's outputs. close ends what the condition
// holds once the step is through.
type condition interface {
	until() string
	begin(t *engine.Task, later, resumed bool) error
	hold(ctx context.Context, t *engine.Task, a attempt) error
	passed(t *engine.Task) (map[string]any, error)
	timedOut(timeout string) error
	close()
}

// settler is a condition that hears how each attempt ended: SignalRetrying
// when another attempt follows it, SignalStopped when the run stopped, and
// SignalSettled when the step passed or failed.
type settler interface {
	settle(t *engine.Task, state engine.SignalState)
}

// finalError is an attempt's failure that a later attempt would meet too,
// such as outputs that do not check out, so the step fails with no retry.
type finalError struct{ err error }

func (e *finalError) Error() string { return e.err.Error() }
func (e *finalError) Unwrap() error { return e.err }

// progressFile is the file in a wait step's unit folder that keeps the
// attempt under way and how long it waited, so a resume carries both on.
const progressFile = "wait.json"

// progressEvery is how often an attempt writes how long it waited, so a run
// killed with no time to write it loses no more.
const progressEvery = 30 * time.Second

// progress is what progressFile holds: the attempt under way, from 1, and
// how long it waited before the run stopped.
type progress struct {
	Attempt int           `json:"attempt"`
	Waited  time.Duration `json:"waited_ns"`
}

func (w Wait) Run(ctx context.Context, t *engine.Task) engine.Result {
	s := t.Step
	sec, err := lookupSecrets(s.EnvRefs)
	if err != nil {
		return engine.Result{Err: err}
	}
	t.Log.Hide(sec.Hide)
	return sec.result(w.run(ctx, t, sec))
}

func (w Wait) run(ctx context.Context, t *engine.Task, sec *secrets) engine.Result {
	s := t.Step
	cond, err := w.conditionOf(t, sec)
	if err != nil {
		return engine.Result{Err: err}
	}
	defer cond.close()
	within := w.within
	if within == nil {
		within = withTimeLimit
	}
	file := filepath.Join(t.Dir, progressFile)
	start := progress{Attempt: 1}
	if t.Resume {
		start = readProgress(file)
	}
	limit, pause, of := s.TimeLimit(), s.RetryPause(), s.Attempts()
	// delay is the next attempt's wait, shown from its retry_delay on.
	var delay *shown
	for n := start.Attempt; ; n++ {
		resumed := t.Resume && n == start.Attempt
		var before time.Duration
		if resumed {
			before = start.Waited
		}
		res := w.attempt(ctx, t, cond, attemptOf{n: n, of: of, limit: limit, before: before, resumed: resumed, file: file, shown: delay, hide: sec.Hide}, within)
		if ctx.Err() != nil {
			settle(t, cond, engine.SignalStopped)
			return res
		}
		var final *finalError
		if errors.As(res.Err, &final) {
			res.Err = final.err
		}
		if res.Err == nil || final != nil || n >= of {
			settle(t, cond, engine.SignalSettled)
			os.Remove(file)
			return res
		}
		settle(t, cond, engine.SignalRetrying)
		wait := ""
		if pause > 0 {
			wait = " in " + s.RetryDelay
		}
		fmt.Fprintf(t.Output, "looprail: %s attempt %d of %d failed; trying again%s\n", s.Name, n, of, wait)
		writeProgress(file, progress{Attempt: n + 1})
		delay = nil
		if pause > 0 {
			now := time.Now()
			at := now.Add(pause).UTC().Round(0)
			wt := waitOf(t, cond, n+1, of, now)
			// In its retry_delay the step waits on nothing, and takes no signal.
			wt.RetryAt, wt.Signal = &at, false
			delay = show(t, wt)
			timer := time.NewTimer(pause)
			select {
			case <-ctx.Done():
				timer.Stop()
				delay.end()
				return engine.Result{Err: ctx.Err()}
			case <-timer.C:
			}
		}
	}
}

func settle(t *engine.Task, cond condition, state engine.SignalState) {
	if s, ok := cond.(settler); ok {
		s.settle(t, state)
	}
}

// addsToWait is a condition that adds what it alone knows to the wait the run
// shows of an attempt, as it begins.
type addsToWait interface {
	show(t *engine.Task, w *engine.Wait)
}

// shown is a wait the run shows while an attempt waits: what it shows now,
// which change updates, and the front end's WaitShown. It is safe for
// concurrent use.
type shown struct {
	mu    sync.Mutex
	w     engine.Wait
	front engine.WaitShown
	ended bool
}

func show(t *engine.Task, w engine.Wait) *shown {
	return &shown{w: w, front: engine.ShowWait(t.Attention, w.Clone())}
}

// change has edit change what the wait shows, and shows it anew. A nil s,
// or one that ended, changes nothing.
func (s *shown) change(edit func(w *engine.Wait)) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ended {
		return
	}
	edit(&s.w)
	s.front.Update(s.w.Clone())
}

func (s *shown) end() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.ended {
		s.ended = true
		s.front.End()
	}
}

// waitOf is the wait the run shows of attempt n of the step's of, which
// began at since, with what cond adds.
func waitOf(t *engine.Task, cond condition, n, of int, since time.Time) engine.Wait {
	s := t.Step
	var item *int
	if t.HasItem {
		i := t.Index
		item = &i
	}
	w := engine.Wait{Step: s.Name, Item: item, Description: s.Description, Until: cond.until(), Since: since.UTC().Round(0),
		Attempt: n, Attempts: of, Timeout: s.Timeout}
	if sh, ok := cond.(addsToWait); ok {
		sh.show(t, &w)
	}
	return w
}

// attemptOf is one attempt of a wait step: its number from 1 of how many
// the step may make, the step's timeout, zero for none, how long it waited
// before a resume, and whether a resume carries it on. shown is its wait,
// shown from the retry_delay before it, nil when none was, and hide hides
// the step's secret values in what the wait shows.
type attemptOf struct {
	n, of   int
	limit   time.Duration
	before  time.Duration
	resumed bool
	file    string
	shown   *shown
	hide    func(string) string
}

func (w Wait) attempt(ctx context.Context, t *engine.Task, cond condition, a attemptOf, within timeLimit) engine.Result {
	s := t.Step
	writeProgress(a.file, progress{Attempt: a.n, Waited: a.before})
	later := t.Loop > 1 || t.Retry != nil || a.n > 1
	if err := cond.begin(t, later, a.resumed); err != nil {
		a.shown.end()
		return engine.Result{Err: err}
	}
	started := time.Now()
	waited := func() time.Duration { return a.before + time.Since(started) }
	wt := waitOf(t, cond, a.n, a.of, started.Add(-a.before))
	if a.limit > 0 {
		at := started.Add(a.limit - a.before).UTC().Round(0)
		wt.TimeoutAt = &at
	}
	sh := a.shown
	if sh == nil {
		sh = show(t, wt)
	} else {
		sh.change(func(w *engine.Wait) { *w = wt })
	}
	waiting := "waiting for: " + s.Description
	if a.of > 1 {
		waiting += fmt.Sprintf(" (attempt %d of %d)", a.n, a.of)
	}
	block := t.Log.Start(logs.Entry{Source: logs.SourceLooprail, Kind: logs.KindCall, Text: waiting})
	fmt.Fprintf(t.Output, "looprail: %s %s\n", s.Name, waiting)

	actx, cancel := ctx, context.CancelFunc(func() {})
	if a.limit > 0 {
		actx, cancel = within(ctx, max(a.limit-a.before, 0))
	}
	stop := keepProgress(a.file, a.n, waited)
	hide := a.hide
	if hide == nil {
		hide = func(s string) string { return s }
	}
	update := func(edit func(w *engine.Wait)) {
		sh.change(func(w *engine.Wait) {
			edit(w)
			w.Command = hide(w.Command)
		})
	}
	err := cond.hold(actx, t, attempt{n: a.n, of: a.of, timeout: s.Timeout, stopped: ctx.Done(), show: update})
	// Only the attempt's own context ending is a timeout: a failure the
	// condition reports as the time ran out, such as a failure signal it
	// took then, stays its failure. A command the timeout stopped reports
	// the failure its timedOut would, so it ends the same either way.
	timedOutNow := err != nil && ctx.Err() == nil && timedOut(actx) && errors.Is(err, actx.Err())
	cancel()
	stop()
	sh.end()
	writeProgress(a.file, progress{Attempt: a.n, Waited: waited()})
	var outputs map[string]any
	switch {
	case ctx.Err() != nil:
		t.Log.Write(logs.Entry{Source: logs.SourceLooprail, Kind: logs.KindResult, Block: block, Text: "stopped"})
		return engine.Result{Err: ctx.Err()}
	case timedOutNow:
		err = cond.timedOut(s.Timeout)
	case err == nil:
		outputs, err = cond.passed(t)
	}
	if err != nil {
		t.Log.Write(logs.Entry{Source: logs.SourceLooprail, Kind: logs.KindResult, Block: block, Text: err.Error()})
		return engine.Result{Err: err, TimedOut: timedOutNow}
	}
	t.Log.Write(logs.Entry{Source: logs.SourceLooprail, Kind: logs.KindResult, Block: block, Text: "done"})
	fmt.Fprintf(t.Output, "looprail: %s: the wait ended after %s\n", s.Name, text.Elapsed(&started, nil, time.Now().Add(a.before)))
	return engine.Result{Outputs: outputs}
}

// keepProgress writes how long attempt n waited every progressEvery, until
// the function it returns is called. That function returns once the last
// write is done, so none lands after the step removes file.
func keepProgress(file string, n int, waited func() time.Duration) func() {
	done, exited := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(exited)
		tick := time.NewTicker(progressEvery)
		defer tick.Stop()
		for {
			select {
			case <-done:
				return
			case <-tick.C:
				writeProgress(file, progress{Attempt: n, Waited: waited()})
			}
		}
	}()
	return func() {
		close(done)
		<-exited
	}
}

// readProgress is what file holds, or a first attempt that waited nothing
// when it holds nothing.
func readProgress(file string) progress {
	p := progress{Attempt: 1}
	data, err := os.ReadFile(file)
	if err != nil || json.Unmarshal(data, &p) != nil || p.Attempt < 1 {
		return progress{Attempt: 1}
	}
	return p
}

func writeProgress(file string, p progress) {
	data, err := json.Marshal(p)
	if err != nil {
		return
	}
	fsx.Replace(file, data, fsx.Options{Mode: 0o644})
}

// conditionOf is the condition the step's until holds, its templates
// rendered once, as the step starts, env resolved from sec. A command
// wait's timed-out command has w.grace between SIGTERM and SIGKILL.
func (w Wait) conditionOf(t *engine.Task, sec *secrets) (condition, error) {
	u := t.Step.Until
	switch {
	case u != nil && u.Command != nil:
		lines := make([]string, len(u.Commands))
		for i, tpl := range u.Commands {
			line, err := tpl.Shell(t.Scope)
			if err != nil {
				return nil, fmt.Errorf("until.command[%d]: %w", i, err)
			}
			lines[i] = line
		}
		list := commandList{field: "until.command", texts: u.Command, render: func(i int) (string, error) { return lines[i], nil }}
		r, err := newShellRun(t, list, w.grace, false, false)
		if err != nil {
			return nil, err
		}
		return &commandWait{r: r}, nil
	case u != nil && u.File != nil:
		path, err := u.File.PathT.Plain(t.Scope)
		if err != nil {
			return nil, fmt.Errorf("until.file: %w", err)
		}
		if !filepath.IsAbs(path) {
			path = filepath.Join(t.Cwd, path)
		}
		return &fileWait{file: u.File, path: path}, nil
	case u != nil && u.Signal != nil:
		return &signalWait{}, nil
	case u != nil && u.API != nil:
		return w.apiWait(t, u.API, sec)
	}
	return nil, errors.New("until holds no condition this looprail knows")
}

// fileWait is until.file (LRP-0042): the step passes once a file or a
// folder is at path, and removes the file when delete_file says.
type fileWait struct {
	file *spec.WaitFile
	path string
}

func (f *fileWait) until() string { return spec.UntilFile }

// begin removes the file when the attempt starts to wait, as delete_file
// says. A resume is not a start, and removes nothing.
func (f *fileWait) begin(_ *engine.Task, later, resumed bool) error {
	if resumed {
		return nil
	}
	if f.file.Deletes(spec.DeleteOnWaitStart) || later && f.file.Deletes(spec.DeleteOnRetry) {
		return f.remove()
	}
	return nil
}

func (f *fileWait) close() {}

func (f *fileWait) hold(ctx context.Context, _ *engine.Task, _ attempt) error {
	if ctx.Err() != nil {
		if exists(f.path) {
			return nil
		}
		return ctx.Err()
	}
	return awaitPath(ctx, f.path)
}

func (f *fileWait) passed(*engine.Task) (map[string]any, error) {
	if f.file.Deletes(spec.DeleteOnSuccess) {
		return nil, f.remove()
	}
	return nil, nil
}

func (f *fileWait) timedOut(timeout string) error {
	return fmt.Errorf("until.file: nothing came to be at %s; timed out after %s", f.path, timeout)
}

// remove removes the file at path. One already gone is no error, and a
// folder is left there and fails the step.
func (f *fileWait) remove() error {
	fi, err := os.Lstat(f.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err == nil && fi.IsDir() {
		return fmt.Errorf("until.file: %s is a folder, and delete_file removes only a file", f.path)
	}
	if err == nil {
		err = os.Remove(f.path)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("until.file: removing %s: %w", f.path, err)
	}
	return nil
}
