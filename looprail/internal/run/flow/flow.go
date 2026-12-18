// Package flow runs one looprail with its record and checkpoint: it decides
// whether the run continues from a checkpoint, opens the run folder, runs
// the engine and settles the checkpoint. A looprail step runs its looprail
// through the same code, in a folder of its own.
package flow

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/harnessauth"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/kinds"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator/oprun"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/tmpdirs"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/userconfig"
)

// Mode says what to do with a checkpoint in the run folder.
type Mode int

const (
	// Ask asks the front end, when there is a checkpoint.
	Ask Mode = iota
	// Continue skips what the checkpoint marks finished.
	Continue
	// Fresh starts from the first step and keeps the old checkpoint in
	// previous/.
	Fresh
)

// CheckpointInfo is what the front end is shown when it is asked whether
// to continue.
type CheckpointInfo struct {
	Dir      string
	Saved    time.Time
	Finished []string
}

// Front is how a run reaches a person and shows itself.
type Front interface {
	engine.Attention
	engine.Observer
	// Resume asks whether to continue from the checkpoint in the run folder.
	Resume(context.Context, CheckpointInfo) (bool, error)
}

// Cautious is a Front that can be asked whether to continue from a
// checkpoint although the looprail, a brief or the inputs changed since it
// was saved.
type Cautious interface {
	Proceed(ctx context.Context, dir, why string) (bool, error)
}

// LimitsObserver is a Front that hears how many units hold or wait for
// each limit key's slots, after every change. Limits must not block.
type LimitsObserver interface {
	Limits(map[string]engine.Usage)
}

// PauseObserver is a Front that hears the run's pause state, as
// engine.Gate.State says it, each time it changes. Paused must not block.
type PauseObserver interface {
	Paused(state string)
}

// ChildObserver is a Front that takes, with a child run's step event, the
// step's own state, such as its outputs, which Changed leaves out for a
// child run. st is nil when the run did not pass it.
type ChildObserver interface {
	ChildChanged(ev engine.Event, st *engine.StepState)
}

// InputsObserver is a Front that shows each run's input values, the
// derived ones included. prefix names the looprail step a child run's steps
// show under, as checks[1]/, and is empty for the run itself.
type InputsObserver interface {
	RunInputs(prefix string, inputs map[string]any)
}

// StateObserver is a Front that hears each run's state, as
// engine.StateObserver does: the run's own, with prefix and loopPath empty,
// and that of each looprail step's run, with prefix as RunInputs has it, as
// checks[1]/, and loopPath as the prefix of its step events' LoopPath, as
// ticket@1[1]/checks@2/. by is the change that made the state, its Step
// prefixed as a step event's is, and nil as the run starts. It hears them
// in the order each run applies them. RunState must not block.
type StateObserver interface {
	RunState(prefix, loopPath string, state map[string]any, by *engine.StateChange)
}

var (
	_ engine.StateObserver = runState{}
	_ engine.StateObserver = (*last)(nil)
	_ engine.StateObserver = observers{}
	_ StateObserver        = prefixed{}
)

// runState hands a run's state to the front's StateObserver as the run's
// own.
type runState struct{ f StateObserver }

func (s runState) Changed(engine.Event, []engine.StepState) {}

func (s runState) StateChanged(st map[string]any, by *engine.StateChange) {
	s.f.RunState("", "", st, by)
}

// RecordObserver is a Front that hears every record of the run's log as it
// is written, and those of its looprail steps' runs with their steps
// prefixed, as the logs readers prefix them. Record must not block.
type RecordObserver interface {
	Record(logs.Record)
}

type Config struct {
	File *spec.File
	// Static holds the static inputs, already checked.
	Static map[string]any
	// Sets are the --set sets File already has applied. The run's record
	// keeps their @<agent> sets alone, for ask and reflect once it ended. A
	// continue records its own, the ones it ran with, and none of the
	// previous record's.
	Sets spec.Sets
	Dir  string
	Mode Mode
	// Force continues from a checkpoint even when the looprail, a brief or
	// the inputs changed since it was saved.
	Force bool
	// Redo names steps a continued run runs again, with every step
	// downstream of them, though the checkpoint marks them finished.
	Redo []string
	// Limits are the resolved limits, with the caller's overrides.
	Limits map[string]int
	Front  Front
	// Output receives what commands and harnesses write.
	Output io.Writer
	// Slots are shared with a parent run. Nil makes them from Limits.
	Slots *engine.Slots
	// KindSlots cap the steps of each kind running in the home, shared with
	// every run there. Nil caps nothing.
	KindSlots *engine.KindSlots
	// Gate holds the run's new units while a person has it paused, shared
	// with the looprails it runs. Nil never pauses.
	Gate *engine.Gate
	// Tally is the parent run's, which the run's own tally adds to. Nil
	// for a run no looprail step runs.
	Tally *engine.Tally
	// Pool and Within are a parent run's sessions and where in it this run
	// sits. A nil Pool makes one, which the run closes at its end.
	Pool   *engine.Pool
	Within []engine.Place
	// Report, when not nil, is filled in as the run ends.
	Report *Report
	// Gone says whether the server that started the run went away, so the
	// run ended interrupted. Nil never says so.
	Gone func() bool
	// Opened, when set, is called once the run's record is open, with the
	// record, before the run writes anything to Output.
	Opened func(*rundir.Record)
	// Unattended has the run ask nobody: each question goes in the run's
	// log, the first also in its record's NeedsPerson, and no front end is
	// asked it. engine.NobodyError answers it. A looprail step's run
	// inherits it.
	Unattended bool
	// NoSignIn has the sign-in before the first step ask nobody, as an
	// unattended run's does, in a run that is not unattended otherwise. A
	// looprail step's run inherits it, so its sign-in asks nobody either.
	NoSignIn bool
	// Resume is the command that continues the run, attended, which an
	// unattended run records with the question it stopped at.
	Resume string
	// Reports has the run's operator take the report turns of the Gen
	// view, as the flag features.gen says when the run starts. Off, it
	// writes no report.
	Reports bool
	// GenSettings are the settings gen.* the run read as it started, nil
	// for their defaults.
	GenSettings *userconfig.Gen
	// Signals is the entry point by which a signal from outside the run
	// reaches its wait steps on until.signal (LRP-0044), which the caller
	// hands its front ends. Nil makes one. A looprail step's run takes none,
	// so its signal waits wait until their timeout or a stop.
	Signals *engine.Signals

	// AuthDir is where the grants of the servers with auth are kept
	// (LRP-0046), shared with the looprails the run runs. Empty is the auth
	// folder beside the runs folder.
	AuthDir string

	// harnesses are the parent run's checks and sign-ins of agent
	// harnesses, which a looprail step's run shares. Nil makes them.
	harnesses *harnessauth.Session
	// redirect is the address the browser comes back to after a sign-in,
	// mcpauth.DefaultRedirect when empty. Only tests set it.
	redirect string
	// runners replace the runners of the kinds they name, in this run and
	// the looprails it runs. Only tests set them.
	runners map[string]engine.Runner
	// track counts the questions of the run and of the looprails it runs.
	track *tracker
	// operator makes the run's operator once its record is open, and may
	// return nil for none. Nil makes one when the file enables it and the
	// run is no child. A looprail step's run gets its parent's, with the
	// child's steps prefixed, and never makes one of its own. Tests set it
	// to make their own.
	operator func(OperatorSeat) Operator
	// tmpdirs are the temp folders of the run that runs this one, which
	// it shares. Nil for a run no looprail step runs.
	tmpdirs *tmpdirs.Set
	// child is a looprail step's run.
	child bool
	// nobody is the parent's, under the looprail step, for an unattended
	// looprail step's run.
	nobody *nobody
}

// Report is what a run tells its caller about itself once it ends: whether
// it got as far as running its steps, whether it continued a checkpoint, its
// steps' last states, and the questions it put to a person. The looprails
// its looprail steps ran add their questions, not their steps.
type Report struct {
	// Ran is set once the run got past its setup to its steps.
	Ran bool
	// Continued is set when the run continued from a checkpoint.
	Continued bool
	// Steps are the steps' states when the run ended.
	Steps []engine.StepState
	// Questions counts the questions put to a person.
	Questions int
	// WaitMs is how long wait steps waited on their condition, summed, in
	// milliseconds: neither time a person was waited on nor time a step worked.
	WaitMs int64
	// Stopped is set when a person answered a question with stop.
	Stopped bool
	// Before holds, by step name, the returns the checkpoint a continued run
	// started from had counted, so this invocation's own are Returns less it.
	Before map[string]int
	// End is how the run ended, as its record says, one of the rundir End
	// values. It is empty when the run never got to its steps.
	End string
	// State is the run's state as it ended, nil for a file with no [state].
	State map[string]any
	// Outputs are the values of the file's [outputs] that have one, as the run
	// ended: those of its passed steps, even when the run failed. Nil when it
	// declares none or none has a value.
	Outputs map[string]any
}

// End is how a run that returned code ended: interrupted when its server
// went away, cancelled when ctx ended, as a signal or the client ends it,
// and failed otherwise, a person's stop after a failure included.
func End(ctx context.Context, code int, gone bool) string {
	switch {
	case code == 0:
		return rundir.EndPassed
	case gone:
		return rundir.EndInterrupted
	case ctx.Err() != nil:
		return rundir.EndCancelled
	}
	return rundir.EndFailed
}

type tracker struct {
	asked   atomic.Int64
	stopped atomic.Bool
	// waited is how long wait steps waited on their condition, summed, in
	// milliseconds.
	waited atomic.Int64
}

// answered notes an answer that stops the run, to a failure or to a human
// step alike. Nothing an agent's question is answered with stops the run.
func (t *tracker) answered(q engine.Question, a engine.Answer) {
	if q.Source != engine.SourceAgent && a.Stops() {
		t.stopped.Store(true)
	}
}

// last keeps the steps of the latest change, and the latest state.
type last struct {
	mu    sync.Mutex
	steps []engine.StepState
	state map[string]any
}

func (l *last) StateChanged(st map[string]any, _ *engine.StateChange) {
	l.mu.Lock()
	l.state = st
	l.mu.Unlock()
}

func (l *last) getState() map[string]any {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.state
}

func (l *last) Changed(_ engine.Event, steps []engine.StepState) {
	l.mu.Lock()
	l.steps = steps
	l.mu.Unlock()
}

func (l *last) get() []engine.StepState {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.steps
}

// SetupError is a run that could not start: exit 2, before any step.
type SetupError struct {
	Err error
}

func (e *SetupError) Error() string { return e.Err.Error() }
func (e *SetupError) Unwrap() error { return e.Err }

func setup(format string, args ...any) (int, error) {
	return 2, &SetupError{Err: fmt.Errorf(format, args...)}
}

// Run runs the looprail to the end and returns its exit code. An error is
// a SetupError, or a failure to write the record.
func Run(ctx context.Context, cfg Config) (int, error) {
	f := cfg.File
	track := cfg.track
	if track == nil {
		track = &tracker{}
	}
	if rp := cfg.Report; rp != nil {
		defer func() {
			rp.Questions, rp.Stopped, rp.WaitMs = int(track.asked.Load()), track.stopped.Load(), track.waited.Load()
		}()
	}
	inputs, err := f.Derive(cfg.Static)
	if err != nil {
		return setup("%w", err)
	}
	// Registered before the pool's close, so the folders go once the sessions that use them have ended.
	tmp, err := tmpdirs.Open(cfg.tmpdirs, f.Config.Tmpdirs)
	if err != nil {
		return setup("temp folders: %w", err)
	}
	defer func() {
		if err := tmp.Close(); err != nil {
			fmt.Fprintf(cfg.Output, "looprail: removing the temp folders: %v\n", err)
		}
	}()
	pool := cfg.Pool
	if pool == nil {
		pool = engine.NewPool()
		defer func() {
			end := pool.Close
			if engine.Killed(ctx) {
				end = pool.Kill
			}
			if err := end(); err != nil {
				fmt.Fprintf(cfg.Output, "looprail: closing the agent sessions: %v\n", err)
			}
		}()
	}
	if err := pool.Define(f.NamedAgents); err != nil {
		return setup("%s: %w", f.Path, err)
	}
	resume, err := decide(ctx, cfg)
	if err != nil {
		return 2, err
	}
	if resume != nil {
		// A continued run runs the script files as it first loaded them
		// (LRP-0047).
		f.UseScripts(resume.Scripts)
	}
	// A script file the file could not read as it loaded to continue the
	// run fails it now, unless the checkpoint holds its text, as does a
	// builtin runtime's problem with the text the run keeps.
	if err := f.ContinuedScripts(); err != nil {
		return setup("%s is not valid:\n%w", f.Path, err)
	}
	grants, err := signIn(ctx, cfg, inputs)
	if err != nil {
		return 2, err
	}
	harnesses, err := harnessSignIn(ctx, cfg)
	if err != nil {
		return 2, err
	}
	if io, ok := cfg.Front.(InputsObserver); ok {
		io.RunInputs("", inputs)
	}
	project, _ := filepath.Abs(".")
	rec, err := rundir.Open(cfg.Dir, rundir.State{
		Looprail: f.Name, File: f.Path, Project: project, Hash: f.Hash, Inputs: inputs,
		Sets: cfg.Sets.Agents(), Started: time.Now().UTC(), Steps: pendingSteps(f),
	}, resume != nil)
	if err != nil {
		return setup("run folder %s: %w", cfg.Dir, err)
	}
	if ro, ok := cfg.Front.(RecordObserver); ok {
		rec.Log().Observe(ro.Record)
	}
	if cfg.Opened != nil {
		cfg.Opened(rec)
	}
	fmt.Fprintf(cfg.Output, "looprail: run folder %s\n", cfg.Dir)
	if cfg.Pool == nil {
		var earlier map[string]engine.SessionRecord
		if resume != nil {
			if earlier, err = rundir.ReadSessions(cfg.Dir); err != nil {
				fmt.Fprintf(cfg.Output, "looprail: reading the agent sessions of the run before: %v\n", err)
			}
		}
		pool.Persist(rundir.Sessions{Dir: cfg.Dir}, earlier, resume != nil)
	}
	if !cfg.child {
		defer keepTitles(cfg.Dir, f, rec, cfg.Front)()
	}
	makeOperator := cfg.operator
	if makeOperator == nil && !cfg.child && f.OperatorEnabled() {
		makeOperator = newOperator
	}
	slots := cfg.Slots
	if slots == nil {
		limits := cfg.Limits
		if makeOperator != nil {
			limits = maps.Clone(limits)
			if limits == nil {
				limits = map[string]int{}
			}
			limits[oprun.LimitKey] = oprun.Workers
		}
		slots = engine.NewSlots(limits)
		lo, _ := cfg.Front.(LimitsObserver)
		slots.Observe(func(usage map[string]engine.Usage) {
			rec.Limits(usage)
			if lo != nil {
				lo.Limits(usage)
			}
		})
		if cfg.Gate != nil {
			po, _ := cfg.Front.(PauseObserver)
			cfg.Gate.Observe(func(state string) {
				rec.Pause(state)
				if po != nil {
					po.Paused(state)
				}
			})
		}
	}
	var op Operator
	if makeOperator != nil {
		watch, _ := cfg.Front.(operator.Watcher)
		// The operator's question is in the run's record, as a step's is, so
		// looprail runs answer finds it, but not among the run's questions.
		var ask engine.Attention
		if cfg.Front != nil && !cfg.Unattended {
			ask = &recorded{a: cfg.Front, rec: rec, track: &tracker{}}
		}
		op = makeOperator(OperatorSeat{Dir: cfg.Dir, File: f, Slots: slots, Emit: operatorSink(cfg.Dir, rec, cfg.Front), Watch: watch, Ask: ask, Reports: cfg.Reports, GenSettings: cfg.GenSettings})
	}
	if h, ok := op.(operator.Handle); ok {
		if of, ok := cfg.Front.(OperatorFront); ok {
			of.SetOperator(h)
		}
	}
	attention := &recorded{a: cfg.Front, rec: rec, track: track}
	none := cfg.nobody
	if cfg.Unattended {
		if none == nil {
			none = &nobody{rec: rec, resume: cfg.Resume}
		}
		attention = &recorded{a: none, rec: rec, track: &tracker{}}
	}
	runners := kinds.Runners()
	maps.Copy(runners, cfg.runners)
	tally := engine.NewTally(cfg.Tally)
	runners[spec.KindLooprail] = &runBlock{
		slots: slots, kinds: cfg.KindSlots, gate: cfg.Gate, tally: tally, runners: cfg.runners,
		rec: rec, cont: resume != nil, front: cfg.Front, output: cfg.Output, track: track, operator: op,
		gone: cfg.Gone, nobody: none, noSignIn: cfg.NoSignIn, authDir: cfg.AuthDir, redirect: cfg.redirect, harnesses: harnesses,
	}
	ended := &last{}
	obs := observers{rec, cfg.Front, ended}
	if so, ok := cfg.Front.(StateObserver); ok {
		obs = append(obs, runState{f: so})
	}
	if op != nil {
		obs = append(obs, op)
	}
	e := &engine.Engine{
		File:      f,
		Inputs:    inputs,
		Runners:   runners,
		Slots:     slots,
		KindSlots: cfg.KindSlots,
		Gate:      cfg.Gate,
		Tally:     tally,
		Pool:      pool,
		Within:    cfg.Within,
		Attention: attention,
		Limits:    cfg.Limits,
		Observer:  titled{observers: obs, dir: cfg.Dir},
		RunDir:    cfg.Dir,
		Log:       rec.Log(),
		Tmpdirs:   tmp,
		Output:    cfg.Output,
		Checkpoints: &rundir.CheckpointWriter{
			Dir:  cfg.Dir,
			Head: rundir.Head(f, cfg.Static),
		},
		Resolved: rec.Resolution,
	}
	e.Signals = openSignals(cfg, resume != nil)
	if grants != nil {
		e.MCPAuth = grants
	}
	e.HarnessAuth = harnessAuth{s: harnesses}
	if op != nil {
		e.Operator = op
	}
	if resume != nil {
		e.Resume = &resume.Checkpoint
	}
	code := e.Run(ctx)
	end := End(ctx, code, cfg.Gone != nil && cfg.Gone())
	e.Signals.End(end == rundir.EndCancelled || end == rundir.EndInterrupted)
	outputs := declaredOutputs(f, ended.get(), ended.getState())
	if rp := cfg.Report; rp != nil {
		rp.Ran, rp.Continued, rp.Steps, rp.End, rp.State = true, resume != nil, ended.get(), end, ended.getState()
		rp.Outputs = outputs
		if resume != nil {
			rp.Before = map[string]int{}
			for name, c := range resume.Checkpoint.Steps {
				if c != nil && c.Returns > 0 {
					rp.Before[name] = c.Returns
				}
			}
		}
	}
	if code == 0 {
		if err := rundir.RemoveCheckpoint(cfg.Dir); err != nil {
			fmt.Fprintf(cfg.Output, "looprail: removing the checkpoint: %v\n", err)
		}
	}
	rec.SetChanges(tally.Total())
	rec.SetOutputs(outputs)
	// The run's result is recorded before its operator ends, which may ask
	// a person whether to finish the turns it has queued: only the record's
	// close waits for it.
	if en, ok := op.(ender); ok {
		rec.Ended(code, end)
		en.End(ctx, code)
	}
	if err := rec.Finish(code, end); err != nil {
		return max(code, 1), fmt.Errorf("writing the run record: %w", err)
	}
	return code, nil
}

// decide returns the checkpoint the run continues from, or nil to start
// from the first step.
func decide(ctx context.Context, cfg Config) (*rundir.Checkpoint, error) {
	cp, err := rundir.ReadCheckpoint(cfg.Dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		// A looprail a continued run runs may have saved none before it
		// stopped, and starts over.
		if cfg.Mode == Continue && !cfg.child {
			return nil, &SetupError{Err: fmt.Errorf("%s has no checkpoint to continue from: drop --continue, or use --fresh to start over", cfg.Dir)}
		}
		return nil, nil
	case err != nil:
		return nil, &SetupError{Err: err}
	}
	cont := cfg.Mode == Continue
	if cfg.Mode == Ask && cfg.Unattended {
		return nil, &SetupError{Err: fmt.Errorf("%s has a checkpoint, and the run is unattended, so nobody can say whether to continue from it: pass --continue or --fresh", cfg.Dir)}
	}
	if cfg.Mode == Ask {
		cont, err = cfg.Front.Resume(ctx, CheckpointInfo{Dir: cfg.Dir, Saved: cp.Saved, Finished: cp.Finished()})
		if err != nil {
			return nil, &SetupError{Err: fmt.Errorf("no answer came on whether to continue from the checkpoint: %w", err)}
		}
	}
	if !cont {
		return nil, nil
	}
	if why := cp.Mismatch(rundir.Head(cfg.File, cfg.Static)); why != "" {
		refused := &SetupError{Err: fmt.Errorf("cannot continue from the checkpoint in %s: %s", cfg.Dir, why)}
		if cfg.Force {
			fmt.Fprintf(cfg.Output, "looprail: continuing anyway (--force): %s\n", why)
		} else {
			c, ok := cfg.Front.(Cautious)
			if !ok || cfg.Unattended {
				return nil, refused
			}
			yes, err := c.Proceed(ctx, cfg.Dir, why)
			if err != nil || !yes {
				return nil, refused
			}
		}
	}
	again, err := Downstream(cfg.File, cfg.Redo)
	if err != nil {
		return nil, &SetupError{Err: err}
	}
	if len(again) > 0 {
		for _, name := range again {
			delete(cp.Steps, name)
		}
		fmt.Fprintf(cfg.Output, "looprail: running again (--redo): %s\n", strings.Join(again, ", "))
	}
	return cp, nil
}

// Downstream returns the named steps and every step that needs one of them,
// directly or through others, in the looprail's order.
func Downstream(f *spec.File, names []string) ([]string, error) {
	again := map[string]bool{}
	for _, name := range names {
		if !slices.ContainsFunc(f.Steps, func(s *spec.Step) bool { return s.Name == name }) {
			return nil, fmt.Errorf("--redo %s: the looprail has no step %q", name, name)
		}
		again[name] = true
	}
	for grew := len(again) > 0; grew; {
		grew = false
		for _, s := range f.Steps {
			if !again[s.Name] && slices.ContainsFunc(s.Needs, func(n string) bool { return again[n] }) {
				again[s.Name], grew = true, true
			}
		}
	}
	var out []string
	for _, s := range f.Steps {
		if again[s.Name] {
			out = append(out, s.Name)
		}
	}
	return out, nil
}

func pendingSteps(f *spec.File) []engine.StepState {
	out := make([]engine.StepState, len(f.Steps))
	for i, s := range f.Steps {
		out[i] = engine.StepState{Name: s.Name, Kind: s.Kind, Status: engine.Pending}
	}
	return out
}

type observers []engine.Observer

func (o observers) Changed(ev engine.Event, steps []engine.StepState) {
	for _, obs := range o {
		obs.Changed(ev, steps)
	}
}

func (o observers) StateChanged(st map[string]any, by *engine.StateChange) {
	for _, obs := range o {
		if so, ok := obs.(engine.StateObserver); ok {
			so.StateChanged(st, by)
		}
	}
}

func (o observers) Live(step string, item *int, kind engine.LiveKind, text string) {
	for _, obs := range o {
		if l, ok := obs.(engine.LiveObserver); ok {
			l.Live(step, item, kind, text)
		}
	}
}

// recorded writes each question, its revisions and its answer into the run
// record, or that it closed with no answer, and takes the answer from the
// front end. The engine reports how
// each failure was resolved, to the record's Resolution.
type recorded struct {
	a     engine.Attention
	rec   *rundir.Record
	track *tracker

	mu sync.Mutex
	// revised holds the latest revision of each open question, by id.
	revised map[string]engine.Question
}

func (r *recorded) Ask(ctx context.Context, q engine.Question) (engine.Answer, error) {
	id := r.rec.Question(q)
	r.track.asked.Add(1)
	answer, err := r.a.Ask(ctx, q)
	r.mu.Lock()
	if rq, ok := r.revised[id]; ok {
		q = rq
		delete(r.revised, id)
	}
	r.mu.Unlock()
	if err != nil {
		r.rec.Closed(id, q, err)
		return answer, err
	}
	r.rec.Answer(id, q, answer)
	r.track.answered(q, answer)
	return answer, nil
}

// Revise records q as the revision of the open question of its step and
// item, and hands it to the front end. It makes recorded an
// engine.Reviser.
func (r *recorded) Revise(q engine.Question) {
	id, ok := r.rec.Revise(q)
	if !ok {
		return
	}
	r.mu.Lock()
	if r.revised == nil {
		r.revised = map[string]engine.Question{}
	}
	r.revised[id] = q
	r.mu.Unlock()
	if rv, ok := r.a.(engine.Reviser); ok {
		rv.Revise(q)
	}
}

// nobody is the Attention of an unattended run: it asks no one, keeps the
// first question in the record of the run nobody watches, the one a
// looprail step's run's question shows under its looprail step in, and
// answers each with engine.NobodyError.
type nobody struct {
	rec    *rundir.Record
	resume string
	// prefix is the looprail steps a child run's steps show under, as
	// checks[1]/, and empty for the run itself.
	prefix string
}

func (n *nobody) Ask(_ context.Context, q engine.Question) (engine.Answer, error) {
	q.Step = n.prefix + q.Step
	n.rec.NeededPerson(q, n.resume)
	return engine.Answer{}, &engine.NobodyError{Step: q.Step, Item: q.Item, Ask: q.Ask}
}

// under is n for the run of the looprail step prefix names.
func (n *nobody) under(prefix string) *nobody {
	if n == nil {
		return nil
	}
	return &nobody{rec: n.rec, resume: n.resume, prefix: n.prefix + prefix}
}

// ShowWait records w in the run record, where looprail runs status finds
// it, and has the front end show it, anew on each Update of what it
// returns that the record takes, until its End: an Update of counts and
// times alone, which until.api makes on each poll, reaches the front end
// no more often than WaitUpdated records it, so a long wait floods
// neither, and a replay of the run folder shows what the live stream did.
// A wait asks nobody, so it counts as no question, and its time counts
// apart. It makes recorded an engine.WaitShower.
func (r *recorded) ShowWait(w engine.Wait) engine.WaitShown {
	id := r.rec.Wait(w)
	shown := engine.ShowWait(r.a, w)
	began := time.Now()
	return engine.WaitShown{
		Update: func(nw engine.Wait) {
			w = nw
			if r.rec.WaitUpdated(id, nw) {
				shown.Update(nw)
			}
		},
		End: func() {
			shown.End()
			waited := time.Since(began)
			r.track.waited.Add(waited.Milliseconds())
			r.rec.WaitEnded(id, w, waited)
		},
	}
}

// openSignals opens the run's Signals on its steps: a signal to a step that
// was waiting when the run stopped is kept in the run folder. A run that
// starts over forgets the waits and signals an earlier one left there.
func openSignals(cfg Config, cont bool) *engine.Signals {
	if !cont {
		if err := rundir.ClearSignals(cfg.Dir); err != nil {
			fmt.Fprintf(cfg.Output, "looprail: forgetting the signals of an earlier run: %v\n", err)
		}
	}
	signals := cfg.Signals
	if signals == nil && !cfg.child {
		signals = engine.NewSignals()
	}
	signals.Open(cfg.File, func(sig engine.Signal) engine.SignalAnswer { return rundir.KeepSignal(cfg.Dir, sig) })
	return signals
}

// titled gives each item's event of a looprail step the title of the
// item's run, which its run folder under dir, the run's folder, keeps,
// before the observers hear it: the fronts name the item by it in place of
// its index. The run's operator sets it, and a person's wins.
type titled struct {
	observers
	dir string
}

func (t titled) Changed(ev engine.Event, steps []engine.StepState) {
	if ev.Item != nil && ev.Kind == spec.KindLooprail && ev.Loops > 0 {
		ev.Title = rundir.RunTitle(rundir.ItemRunDir(t.dir, ev.Step, ev.Loops, *ev.Item))
	}
	t.observers.Changed(ev, steps)
}
