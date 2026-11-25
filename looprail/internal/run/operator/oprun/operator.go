// Package oprun runs a run's operator, as LRP-0025 and docs/operator.md describe it: one agent
// session beside the run that starts with it, hears every event, takes one
// turn at a time, and records what its tools journal as the run's operator
// events. It investigates failures for the engine, hears the run as an
// observer, and answers a person's questions and reflections as the handle
// a front end holds.
package oprun

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/kinds"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// LimitKey is the limit key whose slot a turn of the operator holds. A run
// caps it at one.
const LimitKey = "operator"

// noteTurn caps a note turn, one short turn, below max_turn_seconds.
const noteTurn = 2 * time.Minute

// Config is what an operator runs with.
type Config struct {
	// Dir is the run folder, and File the looprail, whose operator table
	// is enabled.
	Dir  string
	File *spec.File
	// Emit records each thing the operator does.
	Emit func(engine.OperatorEvent)
	// Watch, when set, hears the operator at work: its turns, their lines
	// and the queue behind them. New hands it the turns the folder holds.
	Watch operator.Watcher
	// Slots holds a slot of LimitKey while a turn runs. Nil holds none.
	Slots *engine.Slots
	// Self is the command that starts looprail, for the tool server.
	Self []string
	// Cwd is the working folder. Empty is the current folder.
	Cwd string
	// StuckAfter, TurnLimit and TokenCap replace the file's stuck_after,
	// max_turn_seconds and max_tokens_per_investigation when set.
	StuckAfter time.Duration
	TurnLimit  time.Duration
	TokenCap   int
}

type state int

const (
	live state = iota
	ended
	failed
)

// Operator is a run's operator. It is an engine.Operator, an
// engine.Observer and an operator.Handle.
type Operator struct {
	cfg      Config
	dir, cwd string
	folder   *operator.Folder
	// hide hides the run's secrets, as the session's Hide does, also once
	// the session is closed.
	hide       func(string) string
	stuckAfter time.Duration
	turnLimit  time.Duration
	noteLimit  time.Duration
	tokenCap   int

	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}
	wake   chan struct{}

	// turnMu holds one turn, and the session, at a time. offline holds
	// the session a turn starts once the run ended.
	turnMu  sync.Mutex
	sess    *kinds.Outside
	stderr  *os.File
	offline sync.Mutex

	mu    sync.Mutex
	state state
	queue []*job
	// loops is each step's latest loop, retries its latest retry of that
	// loop, and status its latest status, by stepKey.
	loops        map[string]int
	retries      map[string]int
	status       map[string]string
	investigated map[string]bool
	timers       map[string]*time.Timer
	cur          *turnState
	// starting is the job taken from the queue whose turn has not started:
	// it waits for the operator's slot, or its turn folder is being made.
	// The watcher hears it as the current turn, with no start.
	starting *job
	// seq numbers the jobs, for their ids.
	seq int
}

// New makes the operator of a live run and starts it: its session starts
// in the background, and its first turn sets the run's title and writes
// the "run started" note. A resumed run's title, kept in its folder, is
// emitted at once, so it shows until the operator sets a new one.
func New(cfg Config) (*Operator, error) {
	o, err := newOperator(cfg)
	if err != nil {
		return nil, err
	}
	if title, err := o.folder.Title(); err == nil && title != "" {
		o.emit(engine.OperatorEvent{Kind: engine.OperatorTitle, Text: title})
	}
	o.ctx, o.cancel = context.WithCancel(context.Background())
	o.done, o.wake = make(chan struct{}), make(chan struct{}, 1)
	if cfg.Watch != nil {
		if turns, err := o.folder.Turns(); err == nil {
			for _, r := range turns {
				cfg.Watch.OperatorTurn(r)
			}
		}
	}
	o.enqueue(&job{kind: operator.TurnNote, prompt: runStartedPrompt(), limit: o.noteLimit})
	go o.work()
	return o, nil
}

// Open opens the operator of the run in cfg.Dir, which no live run holds,
// for a person's question or a reflection. Each of its turns starts its own
// session, and records through rundir.AppendOperator when cfg.Emit is nil.
func Open(cfg Config) (*Operator, error) {
	if cfg.Emit == nil {
		dir := cfg.Dir
		cfg.Emit = func(ev engine.OperatorEvent) { rundir.AppendOperator(dir, ev) }
	}
	o, err := newOperator(cfg)
	if err != nil {
		return nil, err
	}
	o.state = ended
	return o, nil
}

func newOperator(cfg Config) (*Operator, error) {
	op := cfg.File.Operator
	if op == nil || op.Agent == nil {
		return nil, errors.New("the looprail has no operator")
	}
	dir, err := filepath.Abs(cfg.Dir)
	if err != nil {
		return nil, err
	}
	cwd, err := filepath.Abs(cfg.Cwd)
	if err != nil {
		return nil, err
	}
	folder, err := operator.Open(dir)
	if err != nil {
		return nil, err
	}
	if len(cfg.Self) == 0 {
		self, err := os.Executable()
		if err != nil {
			return nil, err
		}
		cfg.Self = []string{self}
	}
	hide := kinds.HideEnv(slices.Collect(maps.Keys(kinds.SecretEnv(cfg.File))))
	folder.HideWith(hide)
	o := &Operator{cfg: cfg, dir: dir, cwd: cwd, folder: folder, hide: hide,
		stuckAfter: cfg.StuckAfter, turnLimit: cfg.TurnLimit, tokenCap: cfg.TokenCap,
		loops: map[string]int{}, retries: map[string]int{}, status: map[string]string{}, investigated: map[string]bool{}, timers: map[string]*time.Timer{}}
	if o.stuckAfter <= 0 {
		o.stuckAfter = op.StuckWait()
	}
	if o.turnLimit <= 0 {
		o.turnLimit = time.Duration(op.TurnSeconds()) * time.Second
	}
	if o.tokenCap <= 0 {
		o.tokenCap = op.TokensPerInvestigation()
	}
	o.noteLimit = min(o.turnLimit, noteTurn)
	return o, nil
}

// job is one turn waiting to be taken. done, when set, hears its result.
type job struct {
	// id names the job while it waits and runs, queued says since when.
	id     string
	queued time.Time
	kind   operator.TurnKind
	prompt string
	step   string
	item   *int
	// ask is a person's question, for an answer.
	ask string
	// reply is the id of the --std reply that asked for the turn.
	reply  string
	limit  time.Duration
	tokens int
	// ctx, when set, is the caller's: the turn ends when it does.
	ctx context.Context
	q   *engine.Question
	// stuck names the running unit a stuck check is for.
	stuck string
	done  chan turnResult
	// halt ends the job once it left the queue, as halted says, until its
	// turn is current and the turn's own cancel takes over.
	halt   context.CancelFunc
	halted context.Context
}

// start marks j, just taken, as starting, stoppable by its id. o.mu must
// be held.
func (o *Operator) start(j *job) {
	j.halted, j.halt = context.WithCancel(context.Background())
	o.starting = j
	o.publish()
}

// stopped says a person stopped j before its turn was current.
func (j *job) stopped() bool { return j.halted != nil && j.halted.Err() != nil }

func (j *job) finish(r turnResult) {
	if j.done != nil {
		j.done <- r
	}
}

// record is what j is for, as a front end shows it before it starts.
func (j *job) record() operator.TurnRecord {
	return operator.TurnRecord{ID: j.id, Kind: j.kind, Step: j.step, Item: j.item, Ask: j.ask, Queued: j.queued, Reply: j.reply}
}

var (
	// errStopped is what a job hears once the operator stopped without
	// taking it.
	errStopped = errors.New("the operator stopped")
	// errStoppedByYou ends a turn a person stopped.
	errStoppedByYou = errors.New("stopped by you")
)

func (o *Operator) work() {
	defer close(o.done)
	if err := o.open(o.ctx); err != nil {
		o.fail(err)
		return
	}
	o.emit(engine.OperatorEvent{Kind: engine.OperatorStarted, Text: "the operator started"})
	for {
		j := o.next()
		if j == nil {
			return
		}
		res := o.take(o.ctx, j)
		if res.err != nil && o.ctx.Err() == nil {
			o.closeTurn(j, res)
			j.finish(res)
			o.fail(res.err)
			return
		}
		res = o.settle(j, res)
		o.closeTurn(j, res)
		j.finish(res)
	}
}

// next waits for the next job: the newest investigation, else the oldest
// job. It is nil once the operator is stopped.
func (o *Operator) next() *job {
	for {
		o.mu.Lock()
		j := o.pop()
		o.mu.Unlock()
		if j != nil {
			if j.ctx != nil && j.ctx.Err() != nil {
				o.mu.Lock()
				o.unstart(j)
				o.mu.Unlock()
				o.dropped(j, operator.OutcomeCancelled)
				j.finish(turnResult{cancelled: true})
				continue
			}
			return j
		}
		select {
		case <-o.wake:
		case <-o.ctx.Done():
			return nil
		}
	}
}

func (o *Operator) pop() *job {
	if len(o.queue) == 0 {
		return nil
	}
	i := 0
	for k := len(o.queue) - 1; k >= 0; k-- {
		if o.queue[k].kind == operator.TurnInvestigation {
			i = k
			break
		}
	}
	j := o.queue[i]
	o.queue = append(o.queue[:i], o.queue[i+1:]...)
	o.start(j)
	return j
}

// enqueue queues j, and is false when the operator takes no more turns.
func (o *Operator) enqueue(j *job) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.state != live {
		return false
	}
	o.push(j)
	return true
}

// push gives j its id, queues it and wakes the worker. o.mu must be held.
func (o *Operator) push(j *job) {
	o.name(j)
	o.queue = append(o.queue, j)
	o.publish()
	select {
	case o.wake <- struct{}{}:
	default:
	}
}

// name gives j its id and the time it was queued. o.mu must be held.
func (o *Operator) name(j *job) {
	o.seq++
	j.id, j.queued = "t"+strconv.Itoa(o.seq), time.Now().UTC()
}

// publish hands the watcher the current turn and the queue. o.mu must be
// held, so it hears each change in order.
func (o *Operator) publish() {
	if o.cfg.Watch == nil {
		return
	}
	var w operator.Work
	switch {
	case o.cur != nil:
		r := o.cur.rec
		w.Current = &r
	case o.starting != nil:
		r := o.starting.record()
		w.Current = &r
	}
	for _, j := range o.queue {
		w.Queue = append(w.Queue, j.record())
	}
	o.cfg.Watch.OperatorWork(w)
}

// Stop ends the turn id while it runs, or drops it from the queue. The
// operator goes on with its next turn.
func (o *Operator) Stop(id string) error {
	o.mu.Lock()
	if t := o.cur; t != nil && t.rec.ID == id {
		o.mu.Unlock()
		t.cancel(errStoppedByYou)
		return nil
	}
	if j := o.starting; j != nil && j.id == id {
		o.mu.Unlock()
		j.halt()
		return nil
	}
	i := slices.IndexFunc(o.queue, func(j *job) bool { return j.id == id })
	if i < 0 {
		o.mu.Unlock()
		return operator.ErrNoSuchTurn
	}
	j := o.queue[i]
	o.queue = slices.Delete(o.queue, i, i+1)
	o.publish()
	o.mu.Unlock()
	o.dropped(j, operator.OutcomeStopped)
	j.finish(turnResult{stopped: true})
	return nil
}

// dropped tells the watcher of a job that left the queue without a turn.
func (o *Operator) dropped(j *job, outcome string) {
	if o.cfg.Watch == nil {
		return
	}
	r := j.record()
	now := time.Now().UTC()
	r.Ended, r.Outcome = &now, outcome
	if j.kind == operator.TurnInvestigation && outcome == operator.OutcomeStopped {
		r.Verdict = engine.VerdictStopped
	}
	o.cfg.Watch.OperatorTurn(r)
}

// submit queues j and waits for its result, or for ctx.
func (o *Operator) submit(ctx context.Context, j *job) (turnResult, error) {
	j.ctx, j.done = ctx, make(chan turnResult, 1)
	if !o.enqueue(j) {
		return turnResult{}, errStopped
	}
	select {
	case r := <-j.done:
		return r, r.err
	case <-ctx.Done():
		return turnResult{}, ctx.Err()
	}
}

// fail records the operator's failure once and stops it. The jobs it
// leaves hear errStopped.
func (o *Operator) fail(err error) {
	o.mu.Lock()
	if o.state == failed {
		o.mu.Unlock()
		return
	}
	o.state = failed
	left := o.queue
	o.queue = nil
	o.stopTimers()
	o.publish()
	o.mu.Unlock()
	o.emit(engine.OperatorEvent{Kind: engine.OperatorFailed, Text: err.Error()})
	for _, j := range left {
		j.finish(turnResult{err: errStopped})
	}
	o.cancel()
	o.closeSession()
}

func (o *Operator) emit(ev engine.OperatorEvent) {
	if o.cfg.Emit != nil {
		o.cfg.Emit(ev)
	}
}

// End stops the operator as its run ends: once its final note is written,
// or one note turn later, whichever comes first. A run killed or cancelled
// gets no final note.
func (o *Operator) End(ctx context.Context, code int) {
	if o.done == nil {
		return
	}
	o.mu.Lock()
	o.stopTimers()
	o.mu.Unlock()
	final := &job{kind: operator.TurnNote, prompt: runEndedPrompt(code), limit: o.noteLimit, done: make(chan turnResult, 1)}
	if ctx.Err() == nil && o.enqueue(final) {
		wait := time.NewTimer(o.noteLimit)
		select {
		case <-final.done:
		case <-wait.C:
		case <-o.done:
		}
		wait.Stop()
	}
	o.mu.Lock()
	if o.state == live {
		o.state = ended
	}
	o.stopTimers()
	left := o.queue
	o.queue = nil
	o.publish()
	o.mu.Unlock()
	for _, j := range left {
		j.finish(turnResult{err: errStopped})
	}
	o.cancel()
	<-o.done
	o.closeSession()
}

// Investigate runs one investigation of the failure q asks about, at most
// one per failure of a step's loop or of a person's retry of it, and none
// for a fix step's, and returns
// the response built from what its tools journalled. It returns nothing
// when it did not investigate or the operator failed.
func (o *Operator) Investigate(ctx context.Context, q engine.Question) (*engine.OperatorResponse, error) {
	if q.Failure == nil || isFixStep(q.Step) {
		return nil, nil
	}
	o.mu.Lock()
	unit := stepKey(q.Step, q.Item)
	key := unit + "~" + strconv.Itoa(o.loops[unit]) + "~" + strconv.Itoa(o.retries[unit])
	again := o.investigated[key]
	o.investigated[key] = true
	o.mu.Unlock()
	if again {
		return nil, nil
	}
	res, err := o.submit(ctx, &job{kind: operator.TurnInvestigation, prompt: investigationPrompt(q, o.tokenCap),
		step: q.Step, item: q.Item, limit: o.turnLimit, tokens: o.tokenCap, q: &q})
	if res.stopped {
		o.emit(engine.OperatorEvent{Kind: engine.OperatorInvestigation, Step: q.Step, Item: q.Item, Verdict: engine.VerdictStopped,
			Text: "stopped by a person", Tokens: &res.tokens, Seconds: res.seconds})
		return &engine.OperatorResponse{Verdict: engine.VerdictStopped, WhatHappened: "A person stopped the operator before it answered."}, nil
	}
	if err != nil || res.cancelled {
		return nil, nil
	}
	return res.response, nil
}

// isFixStep says the step is a fix step the operator proposed, fix-<n>,
// within a looprail step's run or not.
func isFixStep(step string) bool {
	name := step[strings.LastIndex(step, "/")+1:]
	n, ok := strings.CutPrefix(name, "fix-")
	if !ok || n == "" {
		return false
	}
	_, err := strconv.Atoi(n)
	return err == nil
}

func stepKey(step string, item *int) string {
	if item == nil {
		return step
	}
	return step + "[" + strconv.Itoa(*item) + "]"
}

// Changed hears each step event: it queues a note on each step that ended,
// and keeps each running step's stuck timer.
func (o *Operator) Changed(ev engine.Event, _ []engine.StepState) {
	key := stepKey(ev.Step, ev.Item)
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.state != live {
		return
	}
	o.loops[key], o.retries[key] = ev.Loops, ev.Retry
	prev := o.status[key]
	o.status[key] = ev.Status
	if ev.Status == engine.Running {
		o.arm(key, ev.Step)
	} else if t := o.timers[key]; t != nil {
		t.Stop()
		delete(o.timers, key)
	}
	if ev.Item != nil || prev == ev.Status || ev.Started == nil {
		return
	}
	var prompt string
	switch {
	case ev.Outcome == engine.Limited:
		prompt = stepLimitedPrompt(ev)
	case ev.Status == engine.Passed || ev.Status == engine.Failed || ev.Status == engine.Skipped:
		prompt = stepEndedPrompt(ev)
	default:
		return
	}
	o.push(&job{kind: operator.TurnNote, prompt: prompt, step: ev.Step, limit: o.noteLimit})
}

// Live hears what a running unit does, which resets its stuck timer.
func (o *Operator) Live(step string, item *int, _ engine.LiveKind, _ string) {
	key := stepKey(step, item)
	o.mu.Lock()
	defer o.mu.Unlock()
	if t := o.timers[key]; t != nil {
		t.Reset(o.stuckAfter)
	}
}

// arm starts or resets the stuck timer of the running unit key. o.mu must
// be held.
func (o *Operator) arm(key, step string) {
	if t := o.timers[key]; t != nil {
		t.Reset(o.stuckAfter)
		return
	}
	o.timers[key] = time.AfterFunc(o.stuckAfter, func() { o.stuck(key, step) })
}

// stuck queues a stuck check of the unit key, unless one is queued or it no
// longer runs.
func (o *Operator) stuck(key, step string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.state != live || o.status[key] != engine.Running {
		return
	}
	for _, j := range o.queue {
		if j.stuck == key {
			return
		}
	}
	o.push(&job{kind: operator.TurnStuckCheck, prompt: stuckPrompt(key, o.stuckAfter), step: step, limit: o.noteLimit, stuck: key})
}

// stopTimers stops every stuck timer. o.mu must be held.
func (o *Operator) stopTimers() {
	for k, t := range o.timers {
		t.Stop()
		delete(o.timers, k)
	}
}

var errLive = errors.New("the run is still going: a reflection is made once it ended")

// Ask puts a person's question to the operator, and writes the answer to
// the next answers/<n>.md.
func (o *Operator) Ask(ctx context.Context, question string) (string, string, error) {
	res, err := o.handleTurn(ctx, &job{kind: operator.TurnAnswer, prompt: questionPrompt(question), limit: o.turnLimit, ask: question, reply: operator.ReplyOf(ctx)})
	if err != nil {
		return "", "", err
	}
	answer := answerText(res)
	if strings.TrimSpace(answer) == "" {
		return "", "", errors.New("the operator gave no answer")
	}
	_, path, err := o.folder.WriteAnswer(answer)
	return answer, path, err
}

// Reflect has the operator of a run that ended look back at it, writes
// reflection.md and records operator.reflect.
func (o *Operator) Reflect(ctx context.Context) (string, string, error) {
	o.mu.Lock()
	st := o.state
	o.mu.Unlock()
	if st == live {
		return "", "", errLive
	}
	if s, err := rundir.Read(o.dir); err == nil && s.Finished == nil && !rundir.Dead(o.dir, s) {
		return "", "", errLive
	}
	res, err := o.handleTurn(ctx, &job{kind: operator.TurnReflection, prompt: reflectionPrompt(), limit: o.turnLimit, reply: operator.ReplyOf(ctx)})
	if err != nil {
		return "", "", err
	}
	text := reflectionText(res)
	if strings.TrimSpace(text) == "" {
		return "", "", errors.New("the operator wrote no reflection")
	}
	path, err := o.folder.WriteReflection(text)
	if err != nil {
		return "", "", err
	}
	o.emit(engine.OperatorEvent{Kind: engine.OperatorReflect, Text: "wrote " + filepath.Join(operator.Dir, filepath.Base(path)), Tokens: &res.tokens, Seconds: res.seconds})
	return text, path, nil
}

// handleTurn takes a turn for the handle: queued behind the others while
// the run goes, and in a session of its own once the run ended.
func (o *Operator) handleTurn(ctx context.Context, j *job) (turnResult, error) {
	o.mu.Lock()
	st := o.state
	o.mu.Unlock()
	switch st {
	case live:
		res, err := o.submit(ctx, j)
		switch {
		case err != nil:
			return res, err
		case res.stopped:
			return res, errStoppedByYou
		case res.cancelled:
			return res, ctx.Err()
		}
		return res, nil
	case failed:
		return turnResult{}, errors.New("the operator failed")
	}
	o.offline.Lock()
	defer o.offline.Unlock()
	unlock, err := o.holdTurn(ctx)
	if err != nil {
		return turnResult{}, err
	}
	defer unlock()
	if err := o.open(ctx); err != nil {
		return turnResult{}, fmt.Errorf("starting the operator: %w", err)
	}
	defer o.closeSession()
	o.mu.Lock()
	o.name(j)
	o.start(j)
	o.mu.Unlock()
	res := o.take(ctx, j)
	if res.err != nil {
		o.closeTurn(j, res)
		return res, res.err
	}
	res = o.settle(j, res)
	o.closeTurn(j, res)
	if res.stopped {
		return res, errStoppedByYou
	}
	return res, nil
}

// turnLock is the file of the operator folder an offline turn holds, so the
// run's operator takes one turn at a time across processes, as its slot
// holds it to one in a run.
const turnLock = ".turn.lock"

// turnLockPoll is how often holdTurn tries the lock again while another
// process holds it.
const turnLockPoll = 100 * time.Millisecond

// holdTurn waits for the operator folder's turn lock, or for ctx, and
// returns its release.
func (o *Operator) holdTurn(ctx context.Context) (func(), error) {
	if err := os.MkdirAll(o.folder.Root(), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(o.folder.Root(), turnLock), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	tick := time.NewTicker(turnLockPoll)
	defer tick.Stop()
	for syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		select {
		case <-ctx.Done():
			f.Close()
			return nil, fmt.Errorf("waiting for the operator's turn: %w", ctx.Err())
		case <-tick.C:
		}
	}
	return func() { f.Close() }, nil
}
