// Package oprun runs a run's operator, as LRP-0025 and site/mds/operator.md describe it: short
// agent sessions beside the run, each seeded from what the operator keeps
// in the run folder, that take its turns in lanes of their own, a person's
// questions, investigations and notes, and record what their tools journal
// as the run's operator events. It investigates failures for the engine,
// hears the run as an observer, and answers a person's questions and
// reflections as the handle a front end holds.
package oprun

import (
	"cmp"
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

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/harness"
	"github.com/SkyG-Org/Looprail/looprail/internal/askhuman"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/kinds"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator/optools"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/userconfig"
)

// LimitKey is the limit key whose slot a turn of the operator holds. A run
// caps it at Workers.
const LimitKey = "operator"

// The workers of each lane: the most turns of its kind the operator takes
// at once, each in a session of its own.
const (
	questionWorkers      = 1
	investigationWorkers = 2
	noteWorkers          = 2
)

// Workers is the most turns the operator takes at once, the cap a run puts
// on LimitKey.
const Workers = questionWorkers + investigationWorkers + noteWorkers

// noteTurn caps a note turn, one short turn, below max_turn_seconds.
const noteTurn = 2 * time.Minute

// batchSteps is the most ended steps one note turn writes the notes of.
const batchSteps = 10

// A status turn's cap, its own and apart from [operator.budget]: the time
// it may take and the tokens it may spend.
const (
	statusTurn   = 60 * time.Second
	statusTokens = 50000
)

// longStep is how long a step runs for its end to queue a status turn,
// which revises the estimate without waiting for status_every.
const longStep = 2 * time.Minute

// statusGap is the least time from the start of a status turn to the one
// a unit's end queues: a later end waits for it, and the status turn
// queued then names both.
const statusGap = 5 * time.Minute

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
	// StatusEvery replaces the file's status_every when set, and
	// StatusLimit a status turn's statusTurn. A status_every of "off"
	// still posts no status update.
	StatusEvery time.Duration
	StatusLimit time.Duration
	// StatusGap replaces statusGap when set.
	StatusGap time.Duration
	// Reports takes the report turns of the Gen view, which a run does only
	// with the flag features.gen on. Off, the zero value, the operator takes
	// its other turns alone. GenSettings are the settings gen.* the run
	// read as it started, nil for their defaults. ReportFirst, ReportGap and
	// ReportLimit replace reportFirst, reportGap and reportTurn when set.
	Reports     bool
	GenSettings *userconfig.Gen
	ReportFirst time.Duration
	ReportGap   time.Duration
	ReportLimit time.Duration
	// Ask asks a person whether to finish the turns still queued once the
	// run ended, or close the run. Nil asks no one, and closes.
	Ask engine.Attention
	// EndWait is how long that question waits for an answer before the
	// operator closes. Zero is endWait.
	EndWait time.Duration
	// StartBackoff is how long a worker waits to start a session again
	// after one failed to start, doubled by each failure in a row. Zero is
	// startBackoff.
	StartBackoff time.Duration
	// backoff waits that long, and is false when ctx ended first. Nil is
	// wait.
	backoff func(ctx context.Context, d time.Duration) bool
}

// endWait is how long the question of the turns queued at a run's end
// waits for an answer, as long as the question of leaving a run does.
const endWait = 30 * time.Second

type state int

const (
	live state = iota
	ended
	failed
)

// laneID names one of the operator's lanes.
type laneID int

const (
	laneQuestions laneID = iota
	laneInvestigations
	laneNotes
)

// lane is the queue of one kind of turn and the workers that take it. Its
// fields are o.mu's.
type lane struct {
	workers int
	// fresh lanes take each job in a new session.
	fresh bool
	queue []*job
	// started counts the workers started, idle those that wait for a job,
	// and signaled those of them a job woke that have not taken it yet;
	// wake wakes them.
	started, idle, signaled int
	wake                    *sync.Cond
	// hold keeps the notes lane to its first job, the run's start, until
	// that turn ended.
	hold bool
}

// laneOf is the lane that takes turns of kind.
func laneOf(kind operator.TurnKind) laneID {
	switch kind {
	case operator.TurnInvestigation, operator.TurnProposal:
		return laneInvestigations
	case operator.TurnNote, operator.TurnStuckCheck, operator.TurnStatus, operator.TurnReport:
		return laneNotes
	}
	return laneQuestions
}

// Operator is a run's operator. It is an engine.Operator, an
// engine.Observer and an operator.Handle.
type Operator struct {
	cfg      Config
	dir, cwd string
	folder   *operator.Folder
	// hide hides the run's secrets, as a session's Hide does, also once
	// its sessions are closed.
	hide         func(string) string
	stuckAfter   time.Duration
	turnLimit    time.Duration
	noteLimit    time.Duration
	tokenCap     int
	startBackoff time.Duration
	// statusEvery is how often a status turn is queued, zero for never,
	// and statusLimit the time one may take.
	statusEvery time.Duration
	statusLimit time.Duration

	ctx    context.Context
	cancel context.CancelFunc
	// wg counts the workers and the plain notes' writer.
	wg sync.WaitGroup
	// offline holds the turn of a run that ended to one at a time in this
	// process.
	offline sync.Mutex

	mu    sync.Mutex
	state state
	lanes [3]*lane
	// held keeps every lane's queue back while a person is asked whether
	// to finish the turns queued at the run's end.
	held bool
	// running are the jobs taken from a lane, oldest first: each runs its
	// turn, or waits for the operator's slot or its turn folder.
	running []*job
	// plain are the notes written with no turn, waiting for plainNotes.
	plain     []operator.Note
	plainWake chan struct{}
	// changed is closed and replaced each time a job ends, for End.
	changed chan struct{}
	// loops is each step's latest loop, retries its latest retry of that
	// loop, and status its latest status, by stepKey.
	loops        map[string]int
	retries      map[string]int
	status       map[string]string
	investigated map[string]bool
	timers       map[string]*time.Timer
	// asking counts the questions of each unit, by stepKey, that wait for a
	// person: no stuck check is queued for it while one waits.
	asking map[string]int
	// waits holds the units of wait steps, which are never stuck.
	waits map[string]bool
	// statusTimer queues the next status turn, nil once stopped. changes
	// counts the steps that started or ended and the questions that opened,
	// and posted is what changes was as the status turn that posted the
	// last update started.
	statusTimer     *time.Timer
	changes, posted int
	// revise are the ends of units a status turn is wanted for that no
	// status turn started since took, lastStatus when the latest status
	// turn started, and reviseTimer queues the one revise waits for once
	// statusGap passed since then. passed says a unit of the run passed in
	// this process.
	revise      []string
	lastStatus  time.Time
	reviseTimer *time.Timer
	statusGap   time.Duration
	passed      bool
	// waited is how long each unit, by stepKey, waited for a person since
	// it started, a question of a unit under it included, as waitUnits
	// says; openWaits counts its questions open now, and waitFrom is when
	// the first of them opened.
	waited    map[string]time.Duration
	openWaits map[string]int
	waitFrom  map[string]time.Time
	// The report turns: reports says when they are due, reportStart is
	// when the operator started, reportLast when the latest report turn
	// started and reportTurns how many started, the end's left out;
	// reportWhys are the latest updates since, of reportUpdates in all, which
	// make the next due, redrawEvery is how soon a report may change the
	// picture after the last that did, and
	// reportTimer queues it once it may start. reportedNotes is how many
	// of notes.md's notes the latest report posted was written after.
	noReports     bool
	reports       reportPlan
	reportLimit   time.Duration
	reportStart   time.Time
	reportLast    time.Time
	reportTurns   int
	reportWhys    []string
	reportUpdates int
	redrawEvery   time.Duration
	reportTimer   *time.Timer
	reportedNotes int
	// reportsOver says the run ended: no report turn is scheduled but the
	// end's own.
	reportsOver bool
	// leaves are the steps that run no looprail live now, as the Gen page
	// counts them (liveStatus), by their names in the events, and
	// liveItems the live items of such steps, each to its step's name: a
	// step with a live item is live. report is the operator's last report
	// on this run, nil for none; offDue says a report turn is due at once,
	// as more than half of the live steps are neither in its picture nor
	// its agent step.
	leaves    map[string]bool
	liveItems map[string]string
	report    *optools.Report
	offDue    bool
	// agents are the live agent steps, by stepKey, each with when it last
	// wrote a record, from its start while it wrote none, and agentFrom
	// when each started; calls counts the
	// calls of each with no result yet, beside one another or not; mayStall
	// are those that may go quiet, as a call of theirs has no result or they
	// wrote none; quiet are the timers of their silence and stalled those
	// quiet past their quiet_ok.
	// said is when one last wrote a thought or a message, and quietDue says
	// a silence passed its quiet_ok, or ended, since the last report turn
	// started: either makes a report turn due. quietOK is the setting
	// gen.quiet_ok_minutes.
	agents    map[string]time.Time
	agentFrom map[string]time.Time
	calls     map[string]int
	mayStall  map[string]bool
	quiet     map[string]*time.Timer
	stalled   map[string]bool
	said      time.Time
	quietDue  bool
	quietOK   time.Duration
	// seq numbers the jobs, for their ids, and sessions the sessions.
	seq, sessions int
	// startFails counts the sessions that failed to start in a row, the
	// failures while a wait was pending counted as one; startRetry is when
	// that wait ends, and the workers try again. started says one did
	// start.
	startFails int
	startRetry time.Time
	started    bool
	// results are the lines on the commands a person ran, or did not, for
	// the operator's next turn. asks is what the questions of those
	// commands wait under, which endAsks ends as the run ends.
	results []string
	asks    context.Context
	endAsks context.CancelFunc
}

// New makes the operator of a live run and starts it: its first turn, in
// the notes lane, sets the run's title, unless a person's stands, and
// writes the "run started" note. A resumed run's title, kept in its
// folder, is emitted at once, so it shows until the operator sets a new
// one, and is in force again when a person clears theirs, as are the titles
// of its looprail steps' runs. A lane's sessions start with its first job.
func New(cfg Config) (*Operator, error) {
	o, err := newOperator(cfg)
	if err != nil {
		return nil, err
	}
	if title, err := o.folder.Title(); err == nil && title != "" {
		o.emit(engine.OperatorEvent{Kind: engine.OperatorTitle, Text: title})
	}
	for _, r := range rundir.TitledRuns(o.dir) {
		o.emit(titleEvent(r.Name, r.Title))
	}
	o.ctx, o.cancel = context.WithCancel(context.Background())
	o.asks, o.endAsks = context.WithCancel(o.ctx)
	context.AfterFunc(o.ctx, func() {
		o.mu.Lock()
		defer o.mu.Unlock()
		for _, l := range o.lanes {
			l.wake.Broadcast()
		}
	})
	if cfg.Watch != nil {
		if turns, err := o.folder.Turns(); err == nil {
			for _, r := range turns {
				cfg.Watch.OperatorTurn(r)
			}
		}
	}
	o.lanes[laneNotes].hold = true
	person, _ := rundir.PersonTitle(o.dir)
	o.enqueue(&job{kind: operator.TurnNote, prompt: runStartedPrompt(person != ""), limit: o.noteLimit, first: true})
	if o.statusEvery > 0 {
		o.mu.Lock()
		o.statusTimer = time.AfterFunc(o.statusEvery, o.statusTick)
		o.mu.Unlock()
	}
	o.loadReport()
	o.mu.Lock()
	o.reportStart = time.Now()
	o.scheduleReport()
	o.mu.Unlock()
	o.wg.Add(1)
	go o.plainNotes()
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
	if cfg.Self, err = harness.Self(cfg.Self); err != nil {
		return nil, err
	}
	hide := kinds.HideEnv(slices.Collect(maps.Keys(kinds.SecretEnv(cfg.File))))
	folder.HideWith(hide)
	o := blank(cfg)
	o.dir, o.cwd, o.folder, o.hide = dir, cwd, folder, hide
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
	if every, on := op.StatusWait(); on {
		o.statusEvery = cmp.Or(cfg.StatusEvery, every)
	}
	o.statusLimit = cmp.Or(cfg.StatusLimit, statusTurn)
	o.statusGap = cmp.Or(cfg.StatusGap, statusGap)
	o.noReports = !cfg.Reports
	settings := userconfig.DefaultGen()
	if cfg.GenSettings != nil {
		settings = *cfg.GenSettings
	}
	o.reports = reportPlan{first: cmp.Or(cfg.ReportFirst, reportFirst), gap: cmp.Or(cfg.ReportGap, reportGap),
		every: settings.ReportEvery, after: settings.ReportAfterUpdates, agent: settings.AgentReport, most: settings.MaxReports}
	o.redrawEvery = settings.RedrawEvery
	o.quietOK = cmp.Or(settings.QuietOK, optools.DefaultQuietOK)
	o.reportLimit = cmp.Or(cfg.ReportLimit, reportTurn)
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
	// ended is the step a note waits to be written on, until a notes
	// worker takes it with the others waiting, as one turn of ends.
	ended *engine.Event
	ends  []engine.Event
	// first is the run's start, which the notes lane takes first.
	first bool
	// ask is a person's question, for an answer.
	ask string
	// reply is the id of the --std reply that asked for the turn.
	reply  string
	limit  time.Duration
	tokens int
	// ctx, when set, is the caller's: the turn ends when it does.
	ctx context.Context
	q   *engine.Question
	// request is the agent's question a proposal turn proposes an answer to.
	request *askhuman.Request
	// stuck names the running unit a stuck check is for.
	stuck string
	// seen is what o.changes was as a status turn started, and whys the
	// ends of units it was wanted for, which it took as it started, or
	// what a report turn is due for.
	seen int
	whys []string
	// final is the report turn of the run's end, and counted says a report
	// turn was counted against the most a run takes, as a retry of it is
	// not; notesFrom and notesTo are the notes of notes.md a report turn's
	// prompt gives it, and since is when the report turn before it
	// started, from which it gives the agents' lines.
	final, counted     bool
	notesFrom, notesTo int
	since              time.Time
	// updates counts the updates a report turn carries, of which whys
	// names the latest.
	updates int
	done    chan turnResult
	// halt ends the job once it left the queue, as halted says: a person's
	// stop, until its turn is current and the turn's own cancel takes over,
	// or errRunEnded, which ends a status or report turn, running or not, as
	// the run ends.
	halt   context.CancelCauseFunc
	halted context.Context
	// turn is the job's turn once it is current. o.mu holds it.
	turn *turnState
}

// stopped says a person stopped j before its turn was current.
func (j *job) stopped() bool {
	return j.halted != nil && j.halted.Err() != nil && !j.runEnded()
}

// runEnded says End ended j, a status or report turn, as the run ended.
func (j *job) runEnded() bool {
	return j.halted != nil && errors.Is(context.Cause(j.halted), errRunEnded)
}

func (j *job) finish(r turnResult) {
	if j.done != nil {
		j.done <- r
	}
}

// steps are the steps j writes a note on each of, when it takes several.
func (j *job) steps() []string {
	if len(j.ends) < 2 {
		return nil
	}
	out := make([]string, len(j.ends))
	for i, ev := range j.ends {
		out[i] = ev.Step
	}
	return out
}

// record is what j is for, as a front end shows it before it starts.
func (j *job) record() operator.TurnRecord {
	return operator.TurnRecord{ID: j.id, Kind: j.kind, Step: j.step, Item: j.item, Steps: j.steps(), Ask: j.ask, Queued: j.queued, Reply: j.reply}
}

var (
	// errStopped is what a job hears once the operator stopped without
	// taking it.
	errStopped = errors.New("the operator stopped")
	// errStoppedByYou ends a turn a person stopped.
	errStoppedByYou = errors.New("stopped by you")
	// errRunEnded ends a status or report turn as the run ends.
	errRunEnded = errors.New("the run ended")
)

// next waits for the next job of lane id, which it marks running. It is nil
// once the operator is stopped.
func (o *Operator) next(id laneID) *job {
	l := o.lanes[id]
	o.mu.Lock()
	defer o.mu.Unlock()
	for {
		if o.ctx.Err() != nil || o.state != live {
			return nil
		}
		if j := o.pop(id); j != nil {
			if j.ctx != nil && j.ctx.Err() != nil {
				o.unrun(j)
				o.mu.Unlock()
				o.dropped(j, operator.OutcomeCancelled)
				j.finish(turnResult{cancelled: true})
				o.mu.Lock()
				continue
			}
			return j
		}
		l.idle++
		l.wake.Wait()
		l.idle--
		l.signaled = max(l.signaled-1, 0)
	}
}

// pop takes the next job of lane id and marks it running: a person's
// questions oldest first, the newest investigation, and in the notes lane
// a stuck check, else the oldest job. A note on a step that ended is taken
// with the others waiting, up to batchSteps, as one turn. o.mu must be
// held.
func (o *Operator) pop(id laneID) *job {
	l := o.lanes[id]
	if len(l.queue) == 0 || o.held {
		return nil
	}
	i := 0
	switch id {
	case laneInvestigations:
		i = len(l.queue) - 1
	case laneNotes:
		if l.hold {
			i = slices.IndexFunc(l.queue, func(j *job) bool { return j.first })
			if i < 0 {
				return nil
			}
			break
		}
		if k := slices.IndexFunc(l.queue, func(j *job) bool { return j.kind == operator.TurnStuckCheck }); k >= 0 {
			i = k
		}
	}
	j := l.queue[i]
	l.queue = slices.Delete(l.queue, i, i+1)
	if j.ended != nil {
		j = o.batch(l, j)
	}
	j.halted, j.halt = context.WithCancelCause(context.Background())
	o.running = append(o.running, j)
	o.publish()
	return j
}

// batch is the note turn of first, a step that ended, and the steps after
// it in l that wait for theirs, up to batchSteps, which it takes from l. It
// keeps first's id. o.mu must be held.
func (o *Operator) batch(l *lane, first *job) *job {
	b := &job{id: first.id, queued: first.queued, kind: operator.TurnNote, step: first.step, limit: o.noteLimit, ends: []engine.Event{*first.ended}}
	l.queue = slices.DeleteFunc(l.queue, func(j *job) bool {
		if j.ended == nil || len(b.ends) >= batchSteps {
			return false
		}
		b.ends = append(b.ends, *j.ended)
		return true
	})
	return b
}

// unrun clears j from the running jobs, and tells End a job ended. o.mu
// must be held.
func (o *Operator) unrun(j *job) {
	if i := slices.Index(o.running, j); i >= 0 {
		o.running = slices.Delete(o.running, i, i+1)
		o.publish()
	}
	if j.first {
		if l := o.lanes[laneNotes]; l.hold {
			l.hold = false
			l.wake.Broadcast()
		}
	}
	close(o.changed)
	o.changed = make(chan struct{})
}

// enqueue queues j, and is false when the operator takes no more turns.
func (o *Operator) enqueue(j *job) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.state != live {
		return false
	}
	o.push(j, false)
	return true
}

// push gives j its id and queues it in its lane, at the front when first
// is set, and wakes a worker of the lane, starting one when none waits and
// the lane has room for it. o.mu must be held.
func (o *Operator) push(j *job, front bool) {
	o.name(j)
	id := laneOf(j.kind)
	l := o.lanes[id]
	if front {
		l.queue = slices.Insert(l.queue, 0, j)
	} else {
		l.queue = append(l.queue, j)
	}
	o.publish()
	if l.idle > l.signaled {
		l.signaled++
		l.wake.Signal()
		return
	}
	if l.started < l.workers && o.ctx != nil {
		l.started++
		o.wg.Add(1)
		go o.worker(id)
	}
}

// name gives j its id and the time it was queued. o.mu must be held.
func (o *Operator) name(j *job) {
	o.seq++
	j.id, j.queued = "t"+strconv.Itoa(o.seq), time.Now().UTC()
}

// queued are the jobs of every lane, oldest first. o.mu must be held.
func (o *Operator) queued() []*job {
	var out []*job
	for _, l := range o.lanes {
		out = append(out, l.queue...)
	}
	slices.SortStableFunc(out, func(a, b *job) int { return a.queued.Compare(b.queued) })
	return out
}

// publish hands the watcher the running turns and the queue. o.mu must be
// held, so it hears each change in order.
func (o *Operator) publish() {
	if o.cfg.Watch == nil {
		return
	}
	var w operator.Work
	for _, j := range o.running {
		if j.turn != nil {
			w.Running = append(w.Running, j.turn.rec)
		} else {
			w.Running = append(w.Running, j.record())
		}
	}
	for _, j := range o.queued() {
		w.Queue = append(w.Queue, j.record())
	}
	o.cfg.Watch.OperatorWork(w)
}

// Stop ends the turn id while it runs, or drops it from its queue. The
// operator goes on with its other turns.
func (o *Operator) Stop(id string) error {
	o.mu.Lock()
	if i := slices.IndexFunc(o.running, func(j *job) bool { return j.id == id }); i >= 0 {
		j := o.running[i]
		t := j.turn
		o.mu.Unlock()
		if t != nil {
			t.cancel(errStoppedByYou)
		} else {
			j.halt(nil)
		}
		return nil
	}
	for _, l := range o.lanes {
		i := slices.IndexFunc(l.queue, func(j *job) bool { return j.id == id })
		if i < 0 {
			continue
		}
		j := l.queue[i]
		l.queue = slices.Delete(l.queue, i, i+1)
		o.publish()
		o.mu.Unlock()
		o.dropped(j, operator.OutcomeStopped)
		j.finish(turnResult{stopped: true})
		return nil
	}
	o.mu.Unlock()
	return operator.ErrNoSuchTurn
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

// drain empties every lane. o.mu must be held; the caller finishes what it
// returns once it let go of it.
func (o *Operator) drain() []*job {
	left := o.queued()
	for _, l := range o.lanes {
		l.queue = nil
		l.wake.Broadcast()
	}
	o.publish()
	return left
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
	o.stopTimers()
	left := o.drain()
	o.mu.Unlock()
	o.emit(engine.OperatorEvent{Kind: engine.OperatorFailed, Text: err.Error()})
	for _, j := range left {
		j.finish(turnResult{err: errStopped})
	}
	o.cancel()
}

func (o *Operator) emit(ev engine.OperatorEvent) {
	if o.cfg.Emit != nil {
		o.cfg.Emit(ev)
	}
}

// End stops the operator as its run ends. Its stuck checks and a status
// turn queued are dropped, a status turn running is cancelled and posts
// nothing more, and no more status turn is queued.
// When the run ended on its own and turns are still queued, every lane is
// held, the turns running go on, and a person is asked once whether to
// finish the queued turns or close the run; no answer in EndWait, or no
// one to ask, closes it. Finish runs the whole queue, and then the final
// note. Close, as a run with an empty queue, writes the final note first in
// the notes lane, beside one turn of the notes still waiting, and stops
// once they are written, or one note turn later, whichever comes first:
// the notes beyond that one turn are dropped, and the final note's prompt
// names their steps. A run killed or cancelled is asked nothing and gets no
// final note. The questions of the commands the operator asked a person to
// run close first.
func (o *Operator) End(ctx context.Context, code int) {
	if o.ctx == nil {
		return
	}
	o.endAsks()
	o.mu.Lock()
	o.stopTimers()
	o.reportsOver = true
	notes := o.lanes[laneNotes]
	var stuck []*job
	notes.queue = slices.DeleteFunc(notes.queue, func(j *job) bool {
		if j.kind == operator.TurnStuckCheck || j.kind == operator.TurnStatus || j.kind == operator.TurnReport {
			stuck = append(stuck, j)
			return true
		}
		return false
	})
	for _, j := range o.running {
		if j.kind == operator.TurnStatus || j.kind == operator.TurnReport {
			j.halt(errRunEnded)
		}
	}
	waiting := o.queued()
	asking := ctx.Err() == nil && o.state == live && len(waiting) > 0
	o.held = asking
	o.publish()
	o.mu.Unlock()
	for _, j := range stuck {
		o.dropped(j, operator.OutcomeCancelled)
	}
	all := asking && o.askEnd(ctx, code, waiting)
	if all {
		o.finishQueue(ctx)
	}
	o.close(ctx, code, all)
}

// close writes the run's final note and stops the operator. Unless all is
// set, the notes queued beyond one note turn are dropped first, and the
// final note's prompt names their steps.
func (o *Operator) close(ctx context.Context, code int, all bool) {
	o.mu.Lock()
	o.release()
	var dropped []*job
	var names []string
	if !all {
		kept := 0
		notes := o.lanes[laneNotes]
		notes.queue = slices.DeleteFunc(notes.queue, func(j *job) bool {
			switch {
			case j.ended == nil:
				return false
			case kept < batchSteps:
				kept++
				return false
			}
			names = append(names, j.step)
			dropped = append(dropped, j)
			return true
		})
		o.publish()
	}
	o.mu.Unlock()
	for _, j := range dropped {
		o.dropped(j, operator.OutcomeCancelled)
	}
	final := &job{kind: operator.TurnNote, prompt: runEndedPrompt(code, names), limit: o.noteLimit, done: make(chan turnResult, 1)}
	last := &job{kind: operator.TurnReport, final: true, limit: o.reportLimit, tokens: reportTokens, done: make(chan turnResult, 1)}
	o.mu.Lock()
	queued := ctx.Err() == nil && o.state == live
	reports := queued && !o.noReports
	if queued {
		o.push(final, true)
	}
	if reports {
		o.push(last, false)
	}
	o.mu.Unlock()
	// The end's report runs after the final note in the notes lane, and has
	// a wait of its own, one report turn, so a final note that takes its
	// whole turn leaves it all the same: the exit is at most one note turn
	// and one report turn later.
	if queued {
		o.awaitNotes(final, time.Now().Add(o.noteLimit))
	}
	if reports {
		o.awaitReport(last)
	}
	o.mu.Lock()
	if o.state == live {
		o.state = ended
	}
	o.stopTimers()
	left := o.drain()
	o.mu.Unlock()
	for _, j := range left {
		j.finish(turnResult{err: errStopped})
	}
	o.cancel()
	o.wg.Wait()
}

// release lets the lanes take their queues again. o.mu must be held.
func (o *Operator) release() {
	if !o.held {
		return
	}
	o.held = false
	for _, l := range o.lanes {
		l.wake.Broadcast()
	}
}

// askEnd asks a person whether to finish the turns waiting, queued as the
// run ended with code, and records the question and its answer as operator
// events. It is true for finish. No answer in EndWait, an answer that is
// not finish, and no one to ask are close.
func (o *Operator) askEnd(ctx context.Context, code int, waiting []*job) bool {
	text := endQuestion(code, waiting)
	o.emit(engine.OperatorEvent{Kind: engine.OperatorQueued, Text: text})
	wait := cmp.Or(o.cfg.EndWait, endWait)
	choice, by := engine.OperatorClose, "no front end can ask"
	if o.cfg.Ask != nil {
		actx, cancel := context.WithTimeout(ctx, wait)
		a, err := o.cfg.Ask.Ask(actx, engine.Question{About: engine.AboutOperatorQueue, Ask: text,
			Choices: []string{engine.OperatorFinish, engine.OperatorClose}})
		timedOut := errors.Is(actx.Err(), context.DeadlineExceeded) && ctx.Err() == nil
		cancel()
		switch {
		case err == nil:
			by = "a person answered"
			if strings.EqualFold(strings.TrimSpace(a.Value()), engine.OperatorFinish) {
				choice = engine.OperatorFinish
			}
		case ctx.Err() != nil:
			by = "the run was killed"
		case timedOut:
			by = "no answer in " + wait.String()
		}
	}
	o.emit(engine.OperatorEvent{Kind: engine.OperatorQueueAnswer, Text: choice + ": " + by})
	return choice == engine.OperatorFinish && ctx.Err() == nil
}

// endQuestion is the question of the turns waiting as the run ended with
// code: how many wait, and of which kind.
func endQuestion(code int, waiting []*job) string {
	var notes, investigations, proposals, questions int
	for _, j := range waiting {
		switch j.kind {
		case operator.TurnInvestigation:
			investigations++
		case operator.TurnProposal:
			proposals++
		case operator.TurnAnswer, operator.TurnReflection:
			questions++
		default:
			notes++
		}
	}
	var kinds []string
	for _, k := range []struct {
		n          int
		one, other string
	}{{notes, "note", "notes"}, {investigations, "investigation", "investigations"}, {proposals, "proposal", "proposals"}, {questions, "question", "questions"}} {
		switch k.n {
		case 0:
		case 1:
			kinds = append(kinds, "1 "+k.one)
		default:
			kinds = append(kinds, strconv.Itoa(k.n)+" "+k.other)
		}
	}
	list := strings.Join(kinds, " and ")
	if len(kinds) > 2 {
		list = strings.Join(kinds[:len(kinds)-1], ", ") + " and " + kinds[len(kinds)-1]
	}
	turns := "turns"
	if len(waiting) == 1 {
		turns = "turn"
	}
	return fmt.Sprintf("The run ended with exit code %d. The operator still has %d %s queued: %s. "+
		"finish runs them all, then writes the final note; close keeps at most one turn of notes and drops the rest.",
		code, len(waiting), turns, list)
}

// finishQueue runs every turn the lanes hold to its end, and returns once
// none is queued or running, the operator stopped, or ctx, the run's, ended,
// as when a person kills it. The investigations waiting no longer hear
// their failure's question, which was answered, and run all the same.
func (o *Operator) finishQueue(ctx context.Context) {
	o.mu.Lock()
	for _, l := range o.lanes {
		for _, j := range l.queue {
			if j.kind == operator.TurnInvestigation {
				j.ctx = nil
			}
		}
	}
	o.release()
	o.mu.Unlock()
	for {
		o.mu.Lock()
		changed := o.changed
		idle := len(o.queued()) == 0 && len(o.running) == 0
		o.mu.Unlock()
		if idle {
			return
		}
		select {
		case <-changed:
		case <-ctx.Done():
			return
		case <-o.ctx.Done():
			return
		}
	}
}

// awaitNotes waits for final, and then for the notes lane to run and hold
// no job, until deadline, one note turn after the end's wait began, or the
// operator stops.
func (o *Operator) awaitNotes(final *job, deadline time.Time) {
	wait := time.NewTimer(time.Until(deadline))
	defer wait.Stop()
	got := false
	for {
		o.mu.Lock()
		changed := o.changed
		idle := len(o.lanes[laneNotes].queue) == 0 && !slices.ContainsFunc(o.running, func(j *job) bool { return laneOf(j.kind) == laneNotes })
		o.mu.Unlock()
		if got && idle {
			return
		}
		select {
		case <-final.done:
			got = true
		case <-changed:
		case <-wait.C:
			return
		case <-o.ctx.Done():
			return
		}
	}
}

// Investigate runs one investigation of the failure q asks about, at most
// one per failure of a step's loop or of a person's retry of it, and one
// more once a fix step for it failed, and none for a fix step's own
// failure, and returns the response built from what its tools journalled.
// It returns nothing when it did not investigate or the operator failed.
func (o *Operator) Investigate(ctx context.Context, q engine.Question) (*engine.OperatorResponse, error) {
	if q.Failure == nil || isFixStep(q.Step) {
		return nil, nil
	}
	o.mu.Lock()
	unit := stepKey(q.Step, q.Item)
	key := unit + "~" + strconv.Itoa(o.loops[unit]) + "~" + strconv.Itoa(o.retries[unit])
	if ff := q.FixFailed; ff != nil {
		key += "~fix" + strconv.Itoa(ff.Tried)
	}
	again := o.investigated[key]
	o.investigated[key] = true
	o.mu.Unlock()
	if again {
		return nil, nil
	}
	res, err := o.submit(ctx, &job{kind: operator.TurnInvestigation, prompt: investigationPrompt(q, int(o.turnLimit.Seconds()), o.tokenCap),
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

// Propose runs one proposal turn on q, the question a step's agent asks a
// person, and returns the answer it proposes, checked against q's kind, or
// nil when it proposes none. The operator never answers: a person does.
func (o *Operator) Propose(ctx context.Context, q engine.Question) (*engine.Proposal, error) {
	if q.Source != engine.SourceAgent {
		return nil, nil
	}
	req := request(q)
	if req.Check() != nil {
		return nil, nil
	}
	res, err := o.submit(ctx, &job{kind: operator.TurnProposal, prompt: proposalPrompt(q, req, int(o.turnLimit.Seconds()), o.tokenCap),
		step: q.Step, item: q.Item, limit: o.turnLimit, tokens: o.tokenCap, request: &req})
	if err != nil || res.cancelled || res.stopped {
		return nil, nil
	}
	return res.proposal, nil
}

// Waits takes the unit that asks q, whatever asks it, as waiting for a
// person, and so not stuck, until ctx ends.
func (o *Operator) Waits(ctx context.Context, q engine.Question) {
	o.waitsForPerson(ctx, q.Step, q.Item)
}

// waitsForPerson marks the unit of step and item as waiting for a person
// until ctx ends, and then arms its stuck timer again while it runs.
func (o *Operator) waitsForPerson(ctx context.Context, step string, item *int) {
	key := stepKey(step, item)
	units := waitUnits(key)
	o.mu.Lock()
	o.asking[key]++
	o.changes++
	o.waitOpens(units, time.Now())
	o.wantReport("A request opened on " + key + ".")
	o.mu.Unlock()
	context.AfterFunc(ctx, func() {
		o.mu.Lock()
		defer o.mu.Unlock()
		if o.asking[key]--; o.asking[key] <= 0 {
			delete(o.asking, key)
		}
		o.waitCloses(units, time.Now())
		o.queueRevision()
		o.wantReport("A request on " + key + " closed.")
		if o.state == live && o.status[key] == engine.Running {
			o.arm(key, step)
		}
	})
}

// request is q as the ask_human tool's request, which a proposed value is
// checked against.
func request(q engine.Question) askhuman.Request {
	r := askhuman.Request{Prompt: q.Ask, Kind: askhuman.Kind(q.Kind), Schema: q.Schema, Default: q.Default}
	for _, opt := range q.Options {
		r.Options = append(r.Options, askhuman.Option{ID: opt.ID, Label: opt.Label, Description: opt.Description})
	}
	return r
}

// proposed is the answer a proposal turn proposed, when it proposed one
// whose value fits req.
func proposed(req *askhuman.Request, entries []operator.Entry) *engine.Proposal {
	for _, e := range slices.Backward(entries) {
		if e.Kind != operator.EntryProposedAnswer {
			continue
		}
		if req == nil || e.Proposed.Value == nil {
			return nil
		}
		v, err := req.Value(askhuman.Answer{Values: e.Proposed.Value})
		if err != nil {
			return nil
		}
		return &engine.Proposal{Value: v, Text: e.Proposed.Text, Evidence: e.Proposed.Evidence}
	}
	return nil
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

// Changed hears each step event: it notes each step that ended, and keeps
// each running step's stuck timer. A step that passed on its first loop,
// with no retry and no error, gets a plain note with no turn, as does one
// skipped by its when before it started; one limited by its provider a turn
// of its own; any other waits for a notes worker to take it with the others
// that ended. A step or item that passed may want a status turn, as
// unitEnded says.
func (o *Operator) Changed(ev engine.Event, _ []engine.StepState) {
	key := stepKey(ev.Step, ev.Item)
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.state != live {
		return
	}
	prev := o.status[key]
	moved := prev != ev.Status || o.loops[key] != ev.Loops || o.retries[key] != ev.Retry
	if moved {
		o.changes++
	}
	if moved && update(ev) {
		o.wantReport(updateWhy(ev))
	}
	o.loops[key], o.retries[key] = ev.Loops, ev.Retry
	// A wait step is quiet by design while it waits on its condition, for
	// hours if need be (LRP-0041), so it is never stuck.
	if ev.Kind == spec.KindWait {
		o.waits[key] = true
	}
	o.status[key] = ev.Status
	if ev.Kind != spec.KindLooprail {
		switch {
		case ev.Item != nil && liveStatus(ev):
			o.liveItems[key] = ev.Step
		case ev.Item != nil:
			delete(o.liveItems, key)
		case liveStatus(ev):
			o.leaves[key] = true
		default:
			delete(o.leaves, key)
		}
		if ev.Kind == spec.KindAgent || ev.Kind == spec.KindAgentGate {
			o.agentChanged(key, ev)
		}
		if moved {
			o.checkPicture()
		}
	}
	if ev.Status == engine.Running {
		o.arm(key, ev.Step)
		if prev != engine.Running {
			o.startedWork(key)
		}
	} else if t := o.timers[key]; t != nil {
		t.Stop()
		delete(o.timers, key)
	}
	if prev == ev.Status {
		return
	}
	if ev.Item != nil {
		o.unitEnded(ev, key)
		return
	}
	if ev.Started == nil {
		if ev.Status == engine.Skipped {
			o.notePlain(operator.Note{Step: ev.Step, Text: ev.Step + " was skipped: its when was false."})
		}
		return
	}
	switch {
	case ev.Outcome == engine.Limited:
		o.push(&job{kind: operator.TurnNote, prompt: stepLimitedPrompt(ev), step: ev.Step, limit: o.noteLimit}, false)
	case clean(ev):
		o.notePlain(plainNote(ev))
	case ev.Status == engine.Passed || ev.Status == engine.Failed || ev.Status == engine.Skipped:
		ended := ev
		o.push(&job{kind: operator.TurnNote, step: ev.Step, ended: &ended}, false)
	}
	o.unitEnded(ev, key)
}

// liveStatus says the step or item of ev is live as the Gen page counts it
// (gen.Live): it runs, asks or waits, or it failed other than by a gate's
// rejection, which sends the run back.
func liveStatus(ev engine.Event) bool {
	return ev.Status == engine.Running || ev.Status == engine.Failed && ev.Outcome != engine.Rejected
}

// clean says ev is a step that passed on its first loop, with no retry and
// no error: its note needs no turn.
func clean(ev engine.Event) bool {
	return ev.Status == engine.Passed && ev.Loops <= 1 && ev.Retry == 0 && ev.Error == "" && ev.Outcome == ""
}

// notePlain queues n for plainNotes. o.mu must be held.
func (o *Operator) notePlain(n operator.Note) {
	o.plain = append(o.plain, n)
	select {
	case o.plainWake <- struct{}{}:
	default:
	}
}

// plainNote is the note of a clean step.
func plainNote(ev engine.Event) operator.Note {
	text := fmt.Sprintf("%s passed on its first loop, with no retry and no error.", ev.Step)
	if ev.Started != nil && ev.Finished != nil {
		text = fmt.Sprintf("%s passed on its first loop in %s, with no retry and no error.", ev.Step, ev.Finished.Sub(*ev.Started).Round(time.Second))
	}
	return operator.Note{Step: ev.Step, Text: text}
}

// plainNotes writes each plain note to notes.md, in the order the steps
// ended, and records it as a note the operator wrote, until the operator
// stops.
func (o *Operator) plainNotes() {
	defer o.wg.Done()
	for {
		o.mu.Lock()
		notes := o.plain
		o.plain = nil
		o.mu.Unlock()
		for _, n := range notes {
			if err := o.folder.AppendNote(n); err != nil {
				continue
			}
			o.emit(engine.OperatorEvent{Kind: engine.OperatorNote, Step: n.Step, Text: o.hide(n.Text), Plain: true})
		}
		select {
		case <-o.plainWake:
		case <-o.ctx.Done():
			o.mu.Lock()
			left := len(o.plain) > 0
			o.mu.Unlock()
			if !left {
				return
			}
		}
	}
}

// Live hears what a running unit does, which resets its stuck timer and,
// for an agent step, ends its silence (heard).
func (o *Operator) Live(step string, item *int, kind engine.LiveKind, text string) {
	key := stepKey(step, item)
	o.mu.Lock()
	defer o.mu.Unlock()
	o.heard(key, kind, text)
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

// stuck queues a stuck check of the unit key, unless one is queued, it no
// longer runs or its question waits for a person.
func (o *Operator) stuck(key, step string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.state != live || o.status[key] != engine.Running || o.asking[key] > 0 || o.waits[key] {
		return
	}
	if slices.ContainsFunc(o.lanes[laneNotes].queue, func(j *job) bool { return j.stuck == key }) {
		return
	}
	o.push(&job{kind: operator.TurnStuckCheck, prompt: stuckPrompt(key, o.stuckAfter), step: step, limit: o.noteLimit, stuck: key}, false)
}

// stopTimers stops every stuck timer, the status timer and the revision
// timer. o.mu must be held.
func (o *Operator) stopTimers() {
	for k, t := range o.timers {
		t.Stop()
		delete(o.timers, k)
	}
	if o.statusTimer != nil {
		o.statusTimer.Stop()
		o.statusTimer = nil
	}
	if o.reviseTimer != nil {
		o.reviseTimer.Stop()
		o.reviseTimer = nil
	}
	for k, t := range o.quiet {
		t.Stop()
		delete(o.quiet, k)
	}
	if o.reportTimer != nil {
		o.reportTimer.Stop()
		o.reportTimer = nil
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

// handleTurn takes a turn for the handle: in the questions lane while the
// run goes, and in a session of its own once the run ended, one at a time.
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
	s, err := o.open(ctx)
	if err != nil {
		return turnResult{}, fmt.Errorf("starting the operator: %w", err)
	}
	defer s.close()
	o.mu.Lock()
	o.name(j)
	j.halted, j.halt = context.WithCancelCause(context.Background())
	o.running = append(o.running, j)
	o.publish()
	o.mu.Unlock()
	res := o.take(ctx, s, j)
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
// operator of a run that ended takes one turn at a time across processes.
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

// blank is an operator of cfg with its lanes and maps made, and nothing
// else: no folder and no context, so no worker starts.
func blank(cfg Config) *Operator {
	o := &Operator{cfg: cfg, hide: func(s string) string { return s },
		stuckAfter: cfg.StuckAfter, turnLimit: cfg.TurnLimit, tokenCap: cfg.TokenCap, startBackoff: cmp.Or(cfg.StartBackoff, startBackoff),
		plainWake: make(chan struct{}, 1), changed: make(chan struct{}),
		loops: map[string]int{}, retries: map[string]int{}, status: map[string]string{}, investigated: map[string]bool{}, timers: map[string]*time.Timer{}, asking: map[string]int{}, waits: map[string]bool{},
		waited: map[string]time.Duration{}, openWaits: map[string]int{}, waitFrom: map[string]time.Time{}, leaves: map[string]bool{}, liveItems: map[string]string{},
		agents: map[string]time.Time{}, agentFrom: map[string]time.Time{}, calls: map[string]int{}, mayStall: map[string]bool{}, quiet: map[string]*time.Timer{}, stalled: map[string]bool{}}
	o.lanes = [3]*lane{
		laneQuestions:      {workers: questionWorkers, fresh: true},
		laneInvestigations: {workers: investigationWorkers, fresh: true},
		laneNotes:          {workers: noteWorkers},
	}
	for _, l := range o.lanes {
		l.wake = sync.NewCond(&o.mu)
	}
	return o
}

// titleEvent is the event of a title the operator set: the run's, with run
// empty, else that of the for_each item's run run names, as
// run-waves[0]/single-ticket[2], on its step and item.
func titleEvent(run, title string) engine.OperatorEvent {
	ev := engine.OperatorEvent{Kind: engine.OperatorTitle, Text: title}
	if step, item, ok := events.ItemRun(run); ok {
		ev.Step, ev.Item = step, &item
	}
	return ev
}
