package mcpserver

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"sync"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/content"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/follow"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/web2"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/supervisor"
)

// Runs is what the server reads of the owner of the runs' processes, the
// supervisor, which cli/mcp.go wires in: it starts, resumes and
// interrupts a run's process, knows the runs of the runs folder, and says
// what only the owner of a process knows, the server facts. Everything
// else a tool answers comes from the run's events, which the server
// follows through front/follow into one model.Run per run.
type Runs interface {
	Discover()
	RunsDir() string
	Command() []string
	Start(ctx context.Context, file string, inputs map[string]any, mode supervisor.Mode, unattended bool) (supervisor.Run, error)
	Resume(ctx context.Context, id string, unattended bool) (supervisor.Run, error)
	Cancel(ctx context.Context, id string) (supervisor.Run, error)
	// Runs reads the runs folder again and reports the run id, or every
	// run when id is empty; Known reports every run it knows, and reads
	// nothing.
	Runs(id string) ([]supervisor.Run, error)
	Known() []supervisor.Run
	// Refresh reads the runs folder again, which a long poll of every run
	// does every PollEvery while Watching says a foreign run is known.
	Refresh()
	Watching() bool
	PollEvery() time.Duration
	// Changed closes at the next change of a run's server facts.
	Changed() <-chan struct{}
	Capacity() supervisor.Capacity
}

// followMode names the server to front/follow, and in the replies it
// appends.
const followMode = "mcp"

const (
	keepEvents  = 500
	keepDeltas  = 500
	keepChanges = 1000
	keepErrors  = 10
)

// tracker holds one model.Run per run the server reports, each fed by
// front/follow from the run's events, with what the server says of the
// run beside them: its version, which counts the model's changes, the
// changes a since cursor gives, and the run's last raw events.
type tracker struct {
	runs Runs

	mu      sync.Mutex
	byID    map[string]*followed
	changed chan struct{}
	// changes logs each state a run enters, oldest first, for the
	// notifications; seq numbers them.
	changes []stateChange
	seq     uint64
	// listed are the runs the server reported as of the last look at them,
	// nil before the first full one.
	listed map[string]bool
	// onEvent takes each event a run's model applied, with what it changed,
	// and onFacts each change of a run's facts or follow, which no event
	// brings, as its process ending or being interrupted, under mu; onList
	// each time a run joins or leaves the runs the server reports, outside
	// it. Any may be nil.
	onEvent func(id string, c model.Change, t touch)
	onFacts func(id string)
	onList  func()

	start sync.Once
	ctx   context.Context
	stop  context.CancelFunc
	wg    sync.WaitGroup
}

// stateChange is one run entering a state.
type stateChange struct {
	Seq   uint64
	Run   string
	State string
	At    time.Time
}

// followed is one run the tracker follows. Its fields are guarded by the
// tracker's mutex.
type followed struct {
	id string
	// m is the run's model, and shared says a view holds it, so the next
	// event changes a copy of it.
	m      *model.Run
	shared bool
	facts  supervisor.Run
	// version counts the model's changes and the changes of the run's
	// state, and log holds what each changed, back to the version logFrom;
	// seen is the run as of the last change logged.
	version uint64
	// moved counts the events a call that starts or answers the run waits
	// for: all but the design, the limits and the first run event.
	moved   uint64
	log     []Delta
	logFrom uint64
	seen    runMark
	// events are the run's last events, the last numbered seq, across the
	// run's processes; lastEvent is when the latest came.
	events    []json.RawMessage
	seq       int
	lastEvent *time.Time
	// posted is when the operator's latest status update came.
	posted time.Time
	// waits is what the server saw of the run's waits, which no event
	// times, for the words of the status bar.
	waits *web2.Waits
	// applied counts the lines of the run folder's events the model took,
	// across processes, so a follow of the run folder starts after them.
	applied int
	// following says a follow of the run's events runs, of the process
	// numbered gen; liveFollow that it began while a process ran the run;
	// read says one caught up at least once, and replayed that the last one
	// replayed a run folder with no events.
	following  bool
	liveFollow bool
	gen        uint64
	read       bool
	replayed   bool
	// attempt numbers the follows, so a reply function of an earlier one
	// is never taken for the current one's.
	attempt int
	reply   func([]byte) error
	// answers are the replies the server sent, by their id, until the run
	// takes or refuses them.
	answers map[string]*answerOutcome
	// reading says the first follow of a run no process the server started
	// runs has not caught up yet, and ready closes once it has.
	reading bool
	ready   chan struct{}
	// reported is the state the change log last has for the run, and
	// changed when it entered it.
	reported string
	changed  time.Time
	// notified is the facts and the follow as of the last time
	// changedFacts looked at them.
	notified factsMark
}

// answerOutcome is a reply the server sent, until the run takes it or
// refuses it: done closes then, and refused holds why the run refused it.
// took says an event is the outcome of the reply that took it, and keeps
// what it needs of it; closed is what a refusal of not waiting says, as
// when another front end answered the request first, and gone says the
// run refused it so.
type answerOutcome struct {
	done    chan struct{}
	refused string
	gone    bool
	took    func(ev any) bool
	closed  string
	// refusal is the error event that refused it.
	refusal *events.Error
}

func newTracker(runs Runs) *tracker {
	ctx, stop := context.WithCancel(context.Background())
	return &tracker{runs: runs, byID: map[string]*followed{}, changed: make(chan struct{}), ctx: ctx, stop: stop}
}

// watch follows the server facts from now on: each change of them brings
// the models up to date, and starts the follow of a run that needs one.
func (t *tracker) watch() {
	t.start.Do(func() {
		t.wg.Go(func() {
			for {
				ch := t.runs.Changed()
				known := t.runs.Known()
				t.sync(known)
				t.list(known, true)
				select {
				case <-ch:
				case <-t.ctx.Done():
					return
				}
			}
		})
	})
}

// close stops every follow and the watch.
func (t *tracker) close() {
	t.stop()
	t.wg.Wait()
}

// notify wakes every waiter. It must be called with t.mu held.
func (t *tracker) notify() {
	close(t.changed)
	t.changed = make(chan struct{})
}

// sync takes the server facts all, and starts the follow of each run that
// needs one: a run first seen, one whose process the server started since,
// and a live one no follow reads. A run first seen that no process runs is
// read to the end of what is written before sync returns, so its first
// status is whole.
func (t *tracker) sync(all []supervisor.Run) {
	var wait []chan struct{}
	t.mu.Lock()
	for _, f := range all {
		fr := t.byID[f.ID]
		if fr == nil {
			fr = &followed{id: f.ID, m: model.New(), facts: f, ready: make(chan struct{}), waits: web2.NewWaits(time.Now())}
			fr.seen = t.mark(fr)
			t.byID[f.ID] = fr
			if f.Live {
				// A run first seen live, as one the server just started, enters its
				// state now.
				t.logState(fr, fr.seen.state, time.Now().UTC())
			}
		}
		fr.facts = f
		switch {
		case fr.reading:
			wait = append(wait, fr.ready)
		case fr.following:
		case !fr.read && !spawned(f):
			fr.reading = true
			t.follow(fr, f)
			wait = append(wait, fr.ready)
		case !fr.read || f.Gen != fr.gen || f.Live:
			t.follow(fr, f)
		}
		t.changedFacts(fr)
	}
	t.mu.Unlock()
	// A run read for the first time is whole once its follow caught up; one
	// a process runs is followed as it goes, and never waited on.
	for _, ch := range wait {
		select {
		case <-ch:
		case <-t.ctx.Done():
		}
	}
}

// spawned says f is a run whose process the server just started, which it
// follows from the folder that process started in as it goes.
func spawned(f supervisor.Run) bool {
	return f.Live && f.Gen > 0 && f.Events != f.Dir
}

// caught is called once the follow front was handed every event of fr
// written so far. A replay made afresh becomes fr's model then, and a
// first read ends: fr takes its state then as the state it was first seen
// in.
func (t *tracker) caught(fr *followed, front *followFront) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if fr.attempt != front.attempt {
		return
	}
	if front.stage != nil {
		t.restage(fr, front.stage)
		front.stage = nil
	}
	if !fr.reading {
		return
	}
	fr.reading, fr.read = false, true
	if fr.reported == "" {
		fr.reported = t.stateOf(fr)
		fr.changed = fr.facts.Started
		if fr.facts.Finished != nil {
			fr.changed = *fr.facts.Finished
		}
		fr.seen = t.mark(fr)
	}
	fr.done()
	t.changedFacts(fr)
}

// restage makes stage, the model a replay built afresh, fr's model, and
// counts and notifies the change when it differs from the one it replaces.
// It must be called with t.mu held.
func (t *tracker) restage(fr *followed, stage *model.Run) {
	was := fr.m
	fr.m, fr.shared = stage, false
	if reflect.DeepEqual(was, stage) {
		return
	}
	now := time.Now().UTC()
	fr.waits.Observe(stage, now)
	if stage.Operator != nil && (was.Operator == nil || !reflect.DeepEqual(was.Operator.Status, stage.Operator.Status)) {
		fr.posted = now
	}
	if t.onEvent != nil {
		c, tc := replaced(was, stage)
		t.onEvent(fr.id, c, tc)
	}
	t.bump(fr)
}

// follow starts the follow of fr's events, as the facts f say where they
// begin: for a process the server started since the last follow, from the
// folder that process started in, after which the model takes the new
// session as it goes on; else from the run folder, after the lines the
// model took. It must be called with t.mu held.
func (t *tracker) follow(fr *followed, f supervisor.Run) {
	skip := 0
	var stage *model.Run
	var sent map[string]bool
	switch {
	case f.Gen != fr.gen && f.Events != f.Dir:
		if fr.replayed {
			fr.applied, fr.replayed = 0, false
		}
	case fr.replayed:
		// A replay makes its lines afresh from the record each time. As a
		// front end that attaches builds a model of its own, the replay builds
		// a new one, which becomes fr's once it caught up; the lines the last
		// replay sent as they are again are kept once.
		fr.applied, fr.replayed = 0, false
		stage = model.New()
		sent = map[string]bool{}
		for _, raw := range fr.events {
			sent[string(raw)] = true
		}
	default:
		skip = fr.applied
	}
	fr.following, fr.liveFollow, fr.gen = true, f.Live, f.Gen
	fr.attempt++
	front := &followFront{t: t, fr: fr, attempt: fr.attempt, skip: skip, stage: stage, sent: sent}
	dir := cmp.Or(f.Events, f.Dir)
	t.wg.Go(func() {
		follow.Attach(t.ctx, followMode, dir, front, nil, attach.Caught(func() { t.caught(fr, front) }))
		t.mu.Lock()
		defer t.mu.Unlock()
		if fr.attempt != front.attempt {
			return
		}
		fr.following, fr.read, fr.reply = false, true, nil
		// A process the server started meanwhile has events of its own.
		if fr.facts.Gen != fr.gen && t.ctx.Err() == nil {
			t.follow(fr, fr.facts)
		}
		t.changedFacts(fr)
	})
}

// followFront is the front end that feeds one follow of a run's events to
// its model.
type followFront struct {
	t       *tracker
	fr      *followed
	attempt int
	// skip is how many lines the model took already, and n how many this
	// follow read.
	skip, n int
	// stage is the model a replay builds afresh until it caught up, and
	// sent the lines the replay before it sent.
	stage *model.Run
	sent  map[string]bool
}

func (f *followFront) Mode() string { return followMode }

func (f *followFront) Replaying() {
	f.t.mu.Lock()
	defer f.t.mu.Unlock()
	// A follow an earlier one superseded says nothing of the current one.
	if f.fr.attempt == f.attempt {
		f.fr.replayed = true
	}
}

func (f *followFront) Attached(reply func([]byte) error, _ *content.Reader) {
	f.t.mu.Lock()
	defer f.t.mu.Unlock()
	if f.fr.attempt == f.attempt {
		f.fr.reply = reply
		f.t.notify()
	}
}

// Event applies one line of the run's events to its model, or to the
// model a replay builds afresh.
func (f *followFront) Event(raw []byte, line events.Line, err error) {
	f.n++
	if f.n <= f.skip {
		return
	}
	t, fr := f.t, f.fr
	t.mu.Lock()
	defer t.mu.Unlock()
	if fr.attempt != f.attempt {
		return
	}
	fr.applied++
	if err != nil || line.Direction != events.DirEvent {
		return
	}
	if f.stage != nil {
		f.stage.Apply(line.Value)
		if f.sent[string(raw)] {
			return
		}
	}
	now := time.Now().UTC()
	fr.lastEvent = &now
	fr.seq++
	fr.events = append(fr.events, slices.Clone(raw))
	if len(fr.events) > keepEvents {
		fr.events = slices.Delete(fr.events, 0, len(fr.events)-keepEvents)
	}
	var c model.Change
	if f.stage == nil {
		if fr.shared {
			// A view holds the model: it is copied before it changes.
			fr.m, fr.shared = fr.m.Clone(), false
		}
		var status *events.Operator
		if fr.m.Operator != nil {
			status = fr.m.Operator.Status
		}
		was := beforeOf(fr.m)
		c = fr.m.Apply(line.Value)
		fr.waits.Observe(fr.m, now)
		if t.onEvent != nil {
			t.onEvent(fr.id, c, touchOf(fr.m, was, c))
		}
		if fr.m.Operator != nil && fr.m.Operator.Status != status {
			fr.posted = now
		}
	} else if t.onEvent != nil {
		// The line joined the events; what it changed in the model is
		// notified once the replay caught up and its model became fr's.
		t.onEvent(fr.id, model.Change{}, touch{})
	}
	if v, ok := line.Value.(*events.Error); ok && v.Reply != "" {
		if w := fr.answers[v.Reply]; w != nil && !w.ended() {
			msg := cmp.Or(v.Message, v.Error)
			w.refusal = v
			if v.Error == events.NotWaiting {
				w.gone = true
				msg = cmp.Or(w.closed, msg)
			}
			fr.answered(v.Reply, msg)
		}
	} else {
		for id, w := range fr.answers {
			if !w.ended() && w.took != nil && w.took(line.Value) {
				fr.answered(id, "")
			}
		}
	}
	if waitedFor(line.Value) {
		fr.moved++
	}
	if !c.Empty() {
		t.bump(fr)
	}
}

// waitedFor says whether an event is a change a call that starts or
// answers a run waits for. The design and the first run event, starting
// with no folder, come before anything a run does or asks, and the limits
// come with every step.
func waitedFor(ev any) bool {
	switch v := ev.(type) {
	case *events.Limits, *events.Design:
		return false
	case *events.Run:
		return v.State != events.RunStarting || v.Dir != ""
	}
	return true
}

// answered ends the wait for the outcome of the reply named reply: taken
// when refused is empty, else refused for that reason. The first outcome
// stands. The reply stays in answers until its sender read its outcome.
func (fr *followed) answered(reply, refused string) {
	w := fr.answers[reply]
	if reply == "" || w == nil || w.ended() {
		return
	}
	w.refused = refused
	close(w.done)
}

// ended says the reply's outcome came.
func (w *answerOutcome) ended() bool {
	select {
	case <-w.done:
		return true
	default:
		return false
	}
}

// list notes the runs all, which are every run the server reports when
// full is set, and calls onList when one appeared or, when full, left.
// The first full look only notes them, since no run joined a list a client
// saw, and a look that is not full before it notes nothing.
func (t *tracker) list(all []supervisor.Run, full bool) {
	t.mu.Lock()
	first := t.listed == nil
	if first && !full {
		t.mu.Unlock()
		return
	}
	if first {
		t.listed = map[string]bool{}
	}
	changed := false
	now := map[string]bool{}
	for _, f := range all {
		now[f.ID] = true
		if !t.listed[f.ID] {
			t.listed[f.ID] = true
			changed = true
		}
	}
	if full {
		for id := range t.listed {
			if !now[id] {
				delete(t.listed, id)
				changed = true
			}
		}
	}
	on := t.onList
	t.mu.Unlock()
	if on != nil && changed && !first {
		on()
	}
}

// stateOf is fr's state now. A follow of the current process, or one that
// began while another process ran the run, holds it live until the follow
// read the last line: that process may let go of the folder before its
// done event is read. It must be called with t.mu held.
func (t *tracker) stateOf(fr *followed) string {
	return runState(fr.m, fr.facts, fr.following && fr.facts.Gen == fr.gen && (fr.gen > 0 || fr.liveFollow))
}

// changedFacts counts a change of fr's facts that changed what a status
// shows of its state, and wakes every waiter and calls onFacts when the
// facts or the follow changed at all. Facts that changed nothing wake no one: a waiter takes
// the wake channel before it reads the run, which syncs it, so a wake on
// every sync would end its wait at once. It must be called with t.mu held.
func (t *tracker) changedFacts(fr *followed) {
	now := factsMark{facts: fr.facts, following: fr.following, read: fr.read, reading: fr.reading, gen: fr.gen}
	same := reflect.DeepEqual(now, fr.notified)
	fr.notified = now
	cur := t.mark(fr)
	moved := !sameMark(cur, fr.seen)
	if (moved || !same) && t.onFacts != nil {
		t.onFacts(fr.id)
	}
	if moved {
		t.bump(fr)
		return
	}
	if !same {
		t.notify()
	}
}

// factsMark is what a waiter reads of a run besides its model: the server
// facts and the state of its follow.
type factsMark struct {
	facts                    supervisor.Run
	following, read, reading bool
	gen                      uint64
}

// bump counts a change of fr, logs what it changed since the last one and
// the state it entered, and wakes every waiter. It must be called with
// t.mu held.
func (t *tracker) bump(fr *followed) {
	fr.version++
	now := time.Now().UTC()
	cur := t.mark(fr)
	fr.log = append(fr.log, deltas(fr.seen, cur, now)...)
	fr.seen = cur
	if over := len(fr.log) - keepDeltas; over > 0 {
		fr.logFrom = fr.log[over-1].Version
		fr.log = slices.Delete(fr.log, 0, over)
	}
	if !fr.reading {
		t.logState(fr, cur.state, now)
	}
	t.notify()
}

// logState logs fr entering state at now, unless it is in it. It must be
// called with t.mu held.
func (t *tracker) logState(fr *followed, state string, now time.Time) {
	if state == fr.reported {
		return
	}
	fr.reported, fr.changed = state, now
	t.seq++
	t.changes = append(t.changes, stateChange{Seq: t.seq, Run: fr.id, State: state, At: now})
	if len(t.changes) > keepChanges {
		t.changes = slices.Delete(t.changes, 0, len(t.changes)-keepChanges)
	}
}

// done closes ready, once. It must be called with t.mu held.
func (fr *followed) done() {
	select {
	case <-fr.ready:
	default:
		close(fr.ready)
	}
}

// stateChanges returns the state changes numbered after since, the number
// of the latest one, and a channel closed at the next change.
func (t *tracker) stateChanges(since uint64) ([]stateChange, uint64, <-chan struct{}) {
	t.mu.Lock()
	defer t.mu.Unlock()
	i, _ := slices.BinarySearchFunc(t.changes, since+1, func(c stateChange, seq uint64) int { return cmp.Compare(c.Seq, seq) })
	return slices.Clone(t.changes[i:]), t.seq, t.changed
}

// wake returns a channel closed at the next change.
func (t *tracker) wake() <-chan struct{} {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.changed
}

// runView is one run as a status shows it: what its events said, as its
// model, which no one changes, and what the server says of it.
type runView struct {
	facts   supervisor.Run
	m       *model.Run
	state   string
	version uint64
	// waits is what the server saw of the run's waits, nil for a view no
	// tracker made.
	waits *web2.Waits
	// lastEvent is when the run's latest event came, posted when its
	// operator's latest status update did, and updated when the run entered
	// its state.
	lastEvent *time.Time
	posted    time.Time
	updated   time.Time
}

// view is fr as it is now. Its model is fr's, which the next event of fr
// changes a copy of in place of it. It must be called with t.mu held.
func (t *tracker) view(fr *followed) runView {
	fr.shared = true
	v := runView{facts: fr.facts, m: fr.m, waits: fr.waits.Clone(), state: t.stateOf(fr), version: fr.version, lastEvent: fr.lastEvent, posted: fr.posted, updated: fr.changed}
	if v.updated.IsZero() {
		v.updated = fr.facts.Started
	}
	return v
}

// views reports the run id, or every run when id is empty, in the order
// all, the server facts, has them.
func (t *tracker) views(all []supervisor.Run) []runView {
	t.mu.Lock()
	defer t.mu.Unlock()
	var out []runView
	for _, f := range all {
		if fr := t.byID[f.ID]; fr != nil {
			out = append(out, t.view(fr))
		}
	}
	return out
}

// viewsOf reports the run id, or every run when id is empty, as the
// server knows them, and reads nothing.
func (t *tracker) viewsOf(id string) []runView {
	all := t.runs.Known()
	if id != "" {
		all = slices.DeleteFunc(all, func(f supervisor.Run) bool { return f.ID != id })
	}
	return t.views(all)
}

// get reads the runs folder for the run id, or every run when id is empty,
// brings their models up to date and reports them.
func (t *tracker) get(id string) ([]runView, error) {
	t.watch()
	all, err := t.runs.Runs(id)
	if err != nil {
		return nil, err
	}
	t.sync(all)
	t.list(all, id == "")
	return t.views(all), nil
}

// one is the run id, as get reports it.
func (t *tracker) one(id string) (runView, error) {
	all, err := t.get(id)
	if err != nil {
		return runView{}, err
	}
	if len(all) != 1 {
		return runView{}, fmt.Errorf("%w %q", supervisor.ErrNoRun, id)
	}
	return all[0], nil
}

// movedOf counts the events of the run id that a call that starts or
// answers it waits for, 0 for one the tracker does not follow.
func (t *tracker) movedOf(id string) uint64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	if fr := t.byID[id]; fr != nil {
		return fr.moved
	}
	return 0
}

// settle waits until the run f has moved since since, as movedOf counts
// it, or no process runs it and its last event was read, or wait has
// passed, and reports it.
func (t *tracker) settle(ctx context.Context, f supervisor.Run, since uint64, wait time.Duration) runView {
	t.watch()
	t.sync([]supervisor.Run{f})
	timer := time.NewTimer(wait)
	defer timer.Stop()
	for {
		t.mu.Lock()
		fr := t.byID[f.ID]
		if fr.moved != since || !fr.facts.Live && !fr.following {
			v := t.view(fr)
			t.mu.Unlock()
			return v
		}
		ch := t.changed
		t.mu.Unlock()
		select {
		case <-ch:
		case <-timer.C:
			return t.current(f.ID)
		case <-ctx.Done():
			return t.current(f.ID)
		}
	}
}

// drained waits until no process runs the run id and its last event was
// read, or wait has passed, and reports it.
func (t *tracker) drained(ctx context.Context, f supervisor.Run, wait time.Duration) runView {
	t.sync([]supervisor.Run{f})
	timer := time.NewTimer(wait)
	defer timer.Stop()
	for {
		t.mu.Lock()
		fr := t.byID[f.ID]
		if !fr.facts.Live && !fr.following {
			v := t.view(fr)
			t.mu.Unlock()
			return v
		}
		ch := t.changed
		t.mu.Unlock()
		select {
		case <-ch:
		case <-timer.C:
			return t.current(f.ID)
		case <-ctx.Done():
			return t.current(f.ID)
		}
	}
}

// current is the run id as it is now.
func (t *tracker) current(id string) runView {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.view(t.byID[id])
}

// statusUntil reports the run id, or every run when id is empty. With
// wait, when nothing needs an answer, it waits up to wait for the change
// until names: of the run id alone, which no other run's change wakes, or
// of any run when id is empty. A run needs no wait when it asks for
// something, whoever runs it, or has ended, except an ended run another
// process runs; with no id, the wait ends early when any live run asks for
// something, or none is live.
func (t *tracker) statusUntil(ctx context.Context, id string, wait time.Duration, until WaitFor) ([]runView, error) {
	all, err := t.get(id)
	if err != nil {
		return nil, err
	}
	if id != "" && len(all) == 1 {
		// A wait follows the run by its id, not by the path of its folder.
		id = all[0].facts.ID
	}
	wait = min(wait, supervisor.MaxWait)
	if wait <= 0 || t.settled(id) {
		return all, nil
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	from := t.marks(id)
	poll := id == "" && t.runs.Watching()
	for {
		woke := t.waitChange(ctx, t.wake(), timer, poll)
		if !woke || t.woken(id, from, until) {
			break
		}
	}
	return t.viewsOf(id), nil
}

// waitChange waits until ch closes, timer fires or ctx ends, and says
// whether ch closed. When poll is set it reads the runs folder every
// PollEvery meanwhile, which closes ch if a run changed or another process
// started one.
func (t *tracker) waitChange(ctx context.Context, ch <-chan struct{}, timer *time.Timer, poll bool) bool {
	var tick <-chan time.Time
	if poll {
		tk := time.NewTicker(t.runs.PollEvery())
		defer tk.Stop()
		tick = tk.C
	}
	for {
		select {
		case <-ch:
			return true
		case <-timer.C:
			return false
		case <-ctx.Done():
			return false
		case <-tick:
			t.runs.Refresh()
			t.sync(t.runs.Known())
			select {
			case <-ch:
				return true
			default:
			}
		}
	}
}

// settled says a wait on the run id, every run when id is empty, ends at
// once.
func (t *tracker) settled(id string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if id != "" {
		fr := t.byID[id]
		if fr == nil {
			return true
		}
		return settledState(t.stateOf(fr), fr.facts.Foreign)
	}
	anyLive := false
	for _, fr := range t.byID {
		if !fr.facts.Live && !fr.facts.Foreign {
			continue
		}
		anyLive = true
		if settledState(t.stateOf(fr), fr.facts.Foreign) {
			return true
		}
	}
	return !anyLive
}

// settledState says a wait on a run in state ends at once: it asks for
// something, which the server answers whoever runs it, or it ended. A
// foreign run, which another process runs, that ended still waits, as that
// process may change its folder.
func settledState(state string, foreign bool) bool {
	return live(state) && !going(state) || !live(state) && !foreign
}

// marks are the runs in the scope of a wait on id as they are now.
func (t *tracker) marks(id string) map[string]runMark {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := map[string]runMark{}
	for rid, fr := range t.byID {
		if id == "" || rid == id {
			out[rid] = t.mark(fr)
		}
	}
	return out
}

// woken says whether the runs in the scope of a wait on id, every run
// when id is empty, changed since the marks from as until asks.
func (t *tracker) woken(id string, from map[string]runMark, until WaitFor) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	for rid, fr := range t.byID {
		if id != "" && rid != id {
			continue
		}
		m, known := from[rid]
		if !known {
			return true
		}
		if fr.version == m.version {
			continue
		}
		if wakes(deltas(m, t.mark(fr), time.Time{}), until) {
			return true
		}
	}
	return false
}

// wakes says the changes ds end a wait for until.
func wakes(ds []Delta, until WaitFor) bool {
	for _, d := range ds {
		switch until {
		case WaitState:
			if d.What == DeltaState {
				return true
			}
		case WaitInput:
			if d.What == DeltaRequest && d.To == RequestOpen || d.What == DeltaState && !live(d.To) {
				return true
			}
		case WaitStep:
			if d.What == DeltaStep || d.What == DeltaState {
				return true
			}
		default:
			return true
		}
	}
	return false
}

// since reports the run id with its changes after the cursor since, a
// version an earlier status of it gave. ok is false when the run no longer
// keeps the changes since then, or since is not one of its versions.
func (t *tracker) since(id string, since uint64) (runView, []Delta, bool, error) {
	all, err := t.get(id)
	if err != nil {
		return runView{}, nil, false, err
	}
	if len(all) != 1 {
		return runView{}, nil, false, fmt.Errorf("%w %q", supervisor.ErrNoRun, id)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	fr := t.byID[all[0].facts.ID]
	v := t.view(fr)
	if since < fr.logFrom || since > fr.version {
		return v, nil, false, nil
	}
	i := slices.IndexFunc(fr.log, func(d Delta) bool { return d.Version > since })
	if i < 0 {
		return v, []Delta{}, true, nil
	}
	return v, slices.Clone(fr.log[i:]), true, nil
}

// sinceUntil is since, which waits up to wait, while nothing changed since
// the cursor and the run goes on, for a change that ends a wait for until.
// It waits on the changes the cursor counts, so a change that comes
// between two reads of them is never missed.
func (t *tracker) sinceUntil(ctx context.Context, id string, cursor uint64, wait time.Duration, until WaitFor) (runView, []Delta, bool, error) {
	v, ds, ok, err := t.since(id, cursor)
	if err != nil || !ok || len(ds) > 0 || wait <= 0 || t.settled(v.facts.ID) {
		return v, ds, ok, err
	}
	timer := time.NewTimer(min(wait, supervisor.MaxWait))
	defer timer.Stop()
	for {
		ch := t.wake()
		v, ds, ok, err = t.since(id, cursor)
		if err != nil || !ok || wakes(ds, until) {
			return v, ds, ok, err
		}
		select {
		case <-ch:
		case <-timer.C:
			return t.since(id, cursor)
		case <-ctx.Done():
			return t.since(id, cursor)
		}
	}
}

// events reports the run id with its events: with after, the first n
// numbered after it, else the last n. Events are numbered from 1 as the
// server saw them, across the run's processes.
func (t *tracker) events(id string, after *int, n int) (runView, eventsPage, error) {
	v, err := t.one(id)
	if err != nil {
		return runView{}, eventsPage{}, err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	fr := t.byID[v.facts.ID]
	var p eventsPage
	// first is the number of the oldest event kept.
	first := fr.seq - len(fr.events) + 1
	from := max(len(fr.events)-n, 0)
	to := len(fr.events)
	if after != nil {
		next := max(*after+1, 1)
		p.Dropped = max(first-next, 0)
		from = min(max(next-first, 0), len(fr.events))
		to = min(from+n, len(fr.events))
		p.Cursor = min(max(*after, 0), fr.seq)
	}
	p.Earlier, p.Limit = from, n
	p.Events = slices.Clone(fr.events[from:to])
	if p.Events == nil {
		p.Events = []json.RawMessage{}
	}
	if to > from || after == nil {
		p.Cursor = first + to - 1
	}
	return v, p, nil
}

// eventsPage is a page of a run's events.
type eventsPage struct {
	Events  []json.RawMessage
	Cursor  int
	Dropped int
	// Earlier counts the events the server keeps before the page, and
	// Limit is the most events a page holds.
	Earlier int
	Limit   int
}
