package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/tmpl"
)

type node struct {
	step  *spec.Step
	st    StepState
	needs []*node
	// running is set while a worker or a failover for the node is out.
	running bool
	// stale marks a running node that on_fail reset; its result is dropped.
	stale  bool
	cancel context.CancelFunc
	// spent holds each unit's tokens: those of its ended turn, or the
	// context of the one running.
	spent map[string]*unitSpent
	// edited and read hold the files the step's agents edited and read.
	edited, read map[string]bool
	// dir is the folder of the step's latest run, and log and outputLog
	// where it keeps its records and its output, as Event says.
	dir            string
	log, outputLog string
	// startState is the StartStateFile of the step's latest run, as Event
	// says.
	startState string
	// filesDirty says st.Files changed since the step's last event.
	filesDirty bool
	// fc is the failure a person is asked about, from the step failing
	// until the run moves on from it.
	fc *failureCase
	// fixOf is the failed step a fix step runs for. A fix step is of this
	// run only: it is outside the needs and the checkpoint.
	fixOf *node
}

type unitSpent struct {
	Tokens
	ended bool
}

type msgKind int

const (
	msgStarted msgKind = iota
	msgItem
	msgDone
	msgFailover
	msgSpent
	msgWaiting
	msgChanged
	msgSession
	msgState
	msgModel
	msgHold
)

type msg struct {
	kind  msgKind
	n     *node
	item  ItemState
	out   outcome
	note  string
	unit  string
	spend Spend
	// change is what a msgChanged says a tool call did, and cwd the
	// absolute working directory of its step.
	change Change
	cwd    string
	// waiting is what a msgWaiting says the unit waits for.
	waiting string
	// retry is set on a msgFailover a person answered with retry, and fix
	// on one they answered with fix.
	retry *Retry
	fix   *fixRequest
	// state is the change a msgState asks for, which the run answers on
	// its reply.
	state *stateChange
	// hold is the hold on the state a msgHold asks for, which the run
	// answers on its reply.
	hold *holdRequest
	// ack is closed once a started message is handled, so the running
	// event goes out before anything the step itself sends.
	ack chan struct{}
}

type outcome struct {
	res     Result
	entries []any
	skipped bool
	// items are the outputs of each for_each item that ran, in item order,
	// nil for a step with no for_each.
	items []unitOutputs
}

// units are the outputs each of the step's units ended with.
func (o outcome) units() []unitOutputs {
	if o.items != nil {
		return o.items
	}
	return []unitOutputs{{outputs: o.res.Outputs}}
}

type run struct {
	e        *Engine
	ctx      context.Context
	cancel   context.CancelFunc
	nodes    []*node
	byName   map[string]*node
	msgs     chan msg
	slots    *Slots
	tally    *Tally
	output   io.Writer
	active   int
	stopping bool
	ck       *checkpoints
	pool     *Pool
	log      *logs.Log
	// state is the run's state, which only the loop reads and changes.
	state map[string]any
}

// StoppedExit is the exit code Run returns for a run that was stopped, or
// one of whose steps failed and nothing sent it elsewhere.
const StoppedExit = 1

// Run runs the looprail to the end and returns the exit code: 0 when every
// step passed or was skipped, StoppedExit when the run was stopped or a
// step failed and nothing sent it elsewhere.
func (e *Engine) Run(ctx context.Context) int {
	r := &run{e: e, byName: map[string]*node{}, msgs: make(chan msg), slots: e.Slots}
	r.ctx, r.cancel = context.WithCancel(ctx)
	defer r.cancel()
	r.pool = e.Pool
	if r.pool == nil {
		r.pool = NewPool()
	}
	defer r.endSessions()
	out := e.Output
	if out == nil {
		out = io.Discard
	}
	r.output = &lockedWriter{w: out}
	if r.slots == nil {
		r.slots = NewSlots(e.Limits)
	}
	r.tally = e.Tally
	if r.tally == nil {
		r.tally = NewTally(nil)
	}
	r.log = e.Log
	if r.log == nil {
		log, err := logs.Open(e.RunDir, nil)
		if err != nil {
			fmt.Fprintf(r.output, "looprail: %v\n", err)
		}
		r.log = log
		defer func() {
			if err := log.Close(); err != nil {
				fmt.Fprintf(r.output, "looprail: %v\n", err)
			}
		}()
	}
	for _, s := range e.File.Steps {
		n := &node{step: s, st: StepState{Name: s.Name, Kind: s.Kind, Status: Pending, Runtime: runtimeOf(s)}}
		n.st.Model, n.st.Brief, n.st.Input = describe(e.File, s)
		n.st = restore(n.st, e.Resume)
		r.nodes = append(r.nodes, n)
		r.byName[s.Name] = n
	}
	for _, n := range r.nodes {
		for _, need := range n.step.Needs {
			n.needs = append(n.needs, r.byName[need])
		}
	}
	resume := e.Resume.of(e.File)
	r.state = initialState(e.File, resume)
	r.ck = newCheckpoints(resume, e.Checkpoints, func(err error) { fmt.Fprintf(r.output, "looprail: %v\n", err) })
	r.ck.setState(maps.Clone(r.state), nil)
	r.stateChanged(nil)
	for _, n := range r.nodes {
		if n.st.Status != Pending {
			r.emit(n, nil)
		}
	}
	// A run that stopped after a step settled and before the run returned to
	// a gate returns now.
	for _, n := range r.nodes {
		if n.st.Status == Passed || n.st.Status == Skipped {
			r.loopBack(n)
		}
	}
	return r.loop()
}

func (r *run) loop() int {
	for {
		if r.ctx.Err() != nil {
			r.stopping = true
		}
		if !r.stopping {
			r.launchReady()
		}
		if r.active == 0 {
			break
		}
		r.handle(<-r.msgs)
		r.closeSessions()
	}
	for _, n := range r.nodes {
		if n.fixOf == nil && (r.stopping || n.st.Status != Passed && n.st.Status != Skipped) {
			return StoppedExit
		}
	}
	return 0
}

func (r *run) launchReady() {
	for changed := true; changed && !r.stopping; {
		changed = false
		for _, n := range r.nodes {
			if n.st.Status == Pending && !n.running && n.fixOf == nil && r.needsMet(n) {
				r.start(n)
				changed = true
			}
		}
	}
}

func (r *run) needsMet(n *node) bool {
	for _, need := range n.needs {
		if need.st.Status != Passed && need.st.Status != Skipped {
			return false
		}
	}
	return true
}

func (r *run) start(n *node) {
	sc := r.scope()
	if n.step.ForEachRef == nil && n.step.WhenExpr != nil {
		ok, err := tmpl.Eval(n.step.WhenExpr, sc)
		if err != nil {
			r.fail(n, Result{Err: fmt.Errorf("when: %w", err), Stop: true})
			return
		}
		if !ok {
			n.st.Status = Skipped
			n.log, n.outputLog, n.startState = "", "", ""
			r.emit(n, nil)
			r.loopBack(n)
			return
		}
	}
	n.st.Loops++
	// A loop the checkpoint left active runs again in the retry it was in.
	if !r.ck.resumes(n.step.Name, n.st.Loops) {
		n.st.Retry = 0
	}
	n.st.Feedback = ""
	r.launch(n, sc, nil)
}

// launch runs the step's current loop: anew, again for a person's retry,
// whose units get a folder of their own under the loop's, or again in the
// loop and retry the checkpoint a run continues left active, whose units
// resume what they did there.
func (r *run) launch(n *node, sc *scope, retry *Retry) {
	n.st.Started, n.st.Finished, n.st.Output, n.st.Session = nil, nil, "", ""
	resume := retry == nil && r.ck.resumes(n.step.Name, n.st.Loops)
	if n.fixOf == nil {
		r.ck.begin(n.st)
	}
	n.st.Items, n.st.Each = nil, nil
	if n.step.ForEachRef != nil {
		n.st.Each, _ = forEachList(n.step, sc)
	}
	n.running = true
	r.active++
	ctx, cancel := context.WithCancel(r.ctx)
	n.cancel = cancel
	dir := r.unitDir(n, n.st.Loops)
	if n.st.Retry > 0 {
		dir = filepath.Join(dir, "retry-"+strconv.Itoa(n.st.Retry))
	}
	n.dir = dir
	n.log, n.outputLog, n.startState = "", "", ""
	if n.step.ForEachRef == nil {
		n.log, n.outputLog = r.unitLogs(n.step, n.st.Loops, nil, dir)
		n.startState = r.startStateOf(dir)
	}
	go r.work(ctx, n, sc, n.st.Loops, dir, retry, resume, r.summaryWait(n))
}

func (r *run) work(ctx context.Context, n *node, sc *scope, loop int, dir string, retry *Retry, resume bool, wait time.Duration) {
	var once sync.Once
	started := func() {
		once.Do(func() {
			ack := make(chan struct{})
			r.msgs <- msg{kind: msgStarted, n: n, ack: ack}
			<-ack
		})
	}
	var out outcome
	if n.step.ForEachRef != nil {
		out = r.each(ctx, n, sc, loop, dir, retry, resume, wait, started)
	} else if t, err := r.task(n, sc, loop, dir); err != nil {
		out.res = Result{Err: err}
	} else {
		t.Retry, t.Resume, t.SummaryWait = retry, resume, wait
		out.res = r.unit(ctx, n, t, started)
		t.Log.Close()
	}
	r.msgs <- msg{kind: msgDone, n: n, out: out}
}

func (r *run) unitDir(n *node, loop int, sub ...string) string {
	parts := append([]string{r.e.RunDir, "steps", url.PathEscape(n.step.Name), strconv.Itoa(loop)}, sub...)
	return filepath.Join(parts...)
}

// unitLogs are where the run of step s's loop, or of its item, keeps its
// log records and, for a shell or shell-gate step, its output, relative to
// the run folder as Event says. dir is the run's folder.
func (r *run) unitLogs(s *spec.Step, loop int, item *int, dir string) (log, output string) {
	log = InRunDir(r.e.RunDir, r.log.StepDir(s.Name, loop, item))
	if WritesOutputLog(s) {
		output = InRunDir(r.e.RunDir, filepath.Join(dir, OutputLog))
	}
	return log, output
}

// InRunDir is path relative to the run folder runDir, with forward
// slashes, as the paths of an Event are. It is empty for an empty path.
func InRunDir(runDir, path string) string {
	if path == "" {
		return ""
	}
	root, errRoot := filepath.Abs(runDir)
	abs, errPath := filepath.Abs(path)
	if errRoot != nil || errPath != nil {
		return filepath.ToSlash(path)
	}
	rel, err := filepath.Rel(root, abs)
	if err != nil {
		return filepath.ToSlash(abs)
	}
	return filepath.ToSlash(rel)
}

// RelTo is p relative to dir when p is an absolute path inside dir, or dir
// itself, and p as it is otherwise: for a relative p, an empty dir, or a
// path outside dir. Unlike InRunDir, it never gives a path with "..".
func RelTo(dir, p string) string {
	if dir == "" || !filepath.IsAbs(p) {
		return p
	}
	rel, err := filepath.Rel(dir, p)
	if err != nil || !filepath.IsLocal(rel) {
		return p
	}
	return rel
}

func (r *run) task(n *node, sc *scope, loop int, dir string) (*Task, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	cwd, err := n.step.CwdT.Plain(sc)
	if err != nil {
		return nil, fmt.Errorf("cwd: %w", err)
	}
	key, name := unitKey(sc.index, sc.hasEach), n.step.Name
	log := r.log.Step(name, loop, itemOf(sc), nil)
	state := r.stateFor(n, sc, loop, log)
	if err := r.writeStartState(dir, state); err != nil {
		log.Close()
		return nil, fmt.Errorf("writing %s: %w", StartStateFile, err)
	}
	t := &Task{
		Step: n.step, File: r.e.File, Scope: sc.withState(state), State: state, Dir: dir, RunDir: r.e.RunDir,
		Cwd: cwd, Output: r.output, Attention: r.unitAttention(), Pool: r.pool, Within: r.e.Within, Log: log, Loop: loop, Tmpdirs: r.e.Tmpdirs,
		Signals: r.e.Signals, MCPAuth: r.e.MCPAuth, HarnessAuth: r.e.HarnessAuth,
	}
	if sc.hasEach {
		t.Item, t.Index, t.HasItem = sc.each, sc.index, true
	}
	if u := r.ck.unit(name, loop, key); u != nil {
		t.Done, t.Prefill = u.Commands, u.Outputs
	}
	t.CommandDone = func(i int, outputs string) {
		r.ck.command(commandRecord{name: name, loop: loop, key: key, i: i, outputs: outputs})
	}
	t.CommandsReset = func() { r.ck.resetUnit(name, loop, key) }
	t.Slot = r.slots.Acquire
	r.liveHooks(t, name, itemOf(sc))
	t.Spent = func(s Spend) {
		select {
		case r.msgs <- msg{kind: msgSpent, n: n, unit: dir, spend: s}:
		case <-r.ctx.Done():
		}
	}
	absCwd, _ := filepath.Abs(cwd)
	t.Changed = func(c Change) {
		select {
		case r.msgs <- msg{kind: msgChanged, n: n, change: c, cwd: absCwd}:
		case <-r.ctx.Done():
		}
	}
	t.Waiting = func(w string) {
		select {
		case r.msgs <- msg{kind: msgWaiting, n: n, waiting: w}:
		case <-r.ctx.Done():
		}
	}
	t.LiveModel = func(model string) {
		select {
		case r.msgs <- msg{kind: msgModel, n: n, note: model}:
		case <-r.ctx.Done():
		}
	}
	t.Log = r.log.Step(name, loop, itemOf(sc), nil)
	return t, nil
}

// liveHooks send what t's session writes, thinks and does to the live feed
// of step name, when the observer keeps one.
func (r *run) liveHooks(t *Task, name string, item *int) {
	live, ok := r.e.Observer.(LiveObserver)
	if !ok {
		return
	}
	t.Output = &liveWriter{w: r.output, line: func(l string) { live.Live(name, item, LiveLog, l) }}
	t.Thought = func(c string) { live.Live(name, item, LiveThought, c) }
	t.Message = func(c string) { live.Live(name, item, LiveMessage, c) }
	t.Command = func(c string) { live.Live(name, item, LiveCommand, c) }
	t.Tool = func(c string) { live.Live(name, item, LiveTool, c) }
	t.FileText = func(c string) { live.Live(name, item, LiveFile, c) }
}

// itemOf is the index of sc's for_each item, nil outside one.
func itemOf(sc *scope) *int {
	if !sc.hasEach {
		return nil
	}
	i := sc.index
	return &i
}

func (r *run) unit(ctx context.Context, n *node, t *Task, started func()) Result {
	l, release, err := r.lease(ctx, n, t)
	if err != nil {
		return Result{Err: err}
	}
	t.Session = l
	return r.do(ctx, n, t, started, release)
}

// do runs a unit that holds its slot, and gives the slot back.
func (r *run) do(ctx context.Context, n *node, t *Task, started, release func()) Result {
	defer release()
	started()
	runner := r.e.Runners[n.step.Kind]
	if runner == nil {
		return Result{Err: fmt.Errorf("nothing runs %s steps", n.step.Kind)}
	}
	res := r.checkTmpdirs(n.step, runner.Run(ctx, t))
	res.Err = withLog(res.Err, t.Log.Dir())
	return res
}

// acquire waits while the run is paused, takes the step's slot of the run's
// limit key, then its slot of the home's kind limit, and returns the
// function that gives both back. A pause that came while it waited for a
// slot sends it back to wait, its slots given back, so a paused run holds
// none of the home's.
func (r *run) acquire(ctx context.Context, s *spec.Step, key string) (func(), error) {
	for {
		if err := r.e.Gate.Wait(ctx); err != nil {
			return nil, err
		}
		release, err := r.slots.Acquire(ctx, key)
		if err != nil {
			return nil, err
		}
		kind := s.KindLimit()
		releaseKind, err := r.e.KindSlots.Acquire(ctx, kind, func(max int) {
			fmt.Fprintf(r.output, "looprail: step %s waits for a free %s slot: %d %s steps already run in this home\n", s.Name, kind, max, kind)
		})
		if err != nil {
			release()
			return nil, err
		}
		leave, ok := r.e.Gate.enter(s.Kind != spec.KindLooprail)
		if ok {
			return func() {
				leave()
				releaseKind()
				release()
			}, nil
		}
		releaseKind()
		release()
	}
}

// each runs a for_each step: every item whose when holds runs as its own
// unit, taking its own slot. Slots are taken in item order, so a capped key
// runs the items in order.
func (r *run) each(ctx context.Context, n *node, sc *scope, loop int, dir string, retry *Retry, resume bool, wait time.Duration, started func()) outcome {
	list, err := forEachList(n.step, sc)
	if err != nil {
		return outcome{res: Result{Err: err}}
	}
	ictx, icancel := context.WithCancel(ctx)
	defer icancel()
	results := make([]*Result, len(list))
	var mu sync.Mutex
	var first error
	var summary string
	firstAt := -1
	failed := func(i int, err error, said string) {
		mu.Lock()
		defer mu.Unlock()
		if first == nil {
			first, summary, firstAt = fmt.Errorf("item %d: %w", i, err), said, i
		}
		icancel()
	}
	var wg sync.WaitGroup
	for i, item := range list {
		isc := sc.withEach(item, i)
		if n.step.WhenExpr != nil {
			ok, err := tmpl.Eval(n.step.WhenExpr, isc)
			if err != nil {
				err = fmt.Errorf("when: %w", err)
				results[i] = &Result{Err: err, Stop: true}
				failed(i, err, "")
				r.msgs <- msg{kind: msgItem, n: n, item: ItemState{Index: i, Status: Failed, Error: err.Error()}}
				break
			}
			if !ok {
				r.msgs <- msg{kind: msgItem, n: n, item: ItemState{Index: i, Status: Skipped}}
				continue
			}
		}
		if done, ok := r.ck.item(n.step.Name, loop, i); ok {
			started()
			gate := n.step.Kind == spec.KindShellGate || n.step.Kind == spec.KindAgentGate
			results[i] = &Result{Outputs: done.Outputs, Accepted: gate}
			r.msgs <- msg{kind: msgItem, n: n, item: done}
			continue
		}
		idir := filepath.Join(dir, "items", strconv.Itoa(i))
		t, err := r.task(n, isc, loop, idir)
		if err != nil {
			results[i] = &Result{Err: err}
			failed(i, err, "")
			break
		}
		t.Retry, t.Resume, t.SummaryWait = retry, resume, wait
		l, release, err := r.lease(ictx, n, t)
		if err != nil {
			t.Log.Close()
			break
		}
		t.Session = l
		ilog, iout := r.unitLogs(n.step, loop, &i, idir)
		istart := r.startStateOf(idir)
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			res := r.do(ictx, n, t, started, release)
			t.Log.Close()
			if err := r.pool.CloseItem(ItemPath(r.e.Within, n.step.Name, &i)); err != nil {
				fmt.Fprintf(r.output, "looprail: step %s item %d: closing its sessions: %v\n", n.step.Name, i, err)
			}
			results[i] = &res
			st := ItemState{Index: i, Status: Passed, Outputs: res.Outputs, Log: ilog, OutputLog: iout, StartState: istart}
			if res.Err != nil {
				failed(i, res.Err, res.Summary)
				st.Status, st.Error = Failed, res.Err.Error()
				if res.Limited || res.TimedOut {
					st.Outcome = outcomeOf(res)
				}
			} else {
				r.ck.itemDone(n.step.Name, loop, st)
			}
			r.msgs <- msg{kind: msgItem, n: n, item: st}
		}(i)
	}
	wg.Wait()
	out := collect(list, results, first, firstAt)
	out.res.Summary = summary
	return out
}

func forEachList(s *spec.Step, sc *scope) ([]any, error) {
	v, ok, err := sc.Resolve(*s.ForEachRef)
	if err != nil || !ok {
		return nil, err
	}
	list, ok := v.([]any)
	if !ok {
		return nil, fmt.Errorf("for_each: %s is not a list", s.ForEachRef)
	}
	return list, nil
}

// collect builds a for_each step's entries: each item's fields plus the
// outputs the step added for it. The step is rejected when the item that
// failed first, at firstAt, was: the others it stopped did not crash.
func collect(list []any, results []*Result, first error, firstAt int) outcome {
	out := outcome{entries: make([]any, len(list)), skipped: true, res: Result{Accepted: true, Err: first}, items: []unitOutputs{}}
	if firstAt >= 0 && results[firstAt] != nil {
		out.res.Rejected = results[firstAt].Rejected
	}
	for i, item := range list {
		entry := map[string]any{}
		if m, ok := item.(map[string]any); ok {
			for k, v := range m {
				entry[k] = v
			}
		} else {
			entry["item"] = item
		}
		if res := results[i]; res != nil {
			out.skipped = false
			out.res.Accepted = out.res.Accepted && res.Accepted
			out.res.Stop = out.res.Stop || res.Stop
			out.res.Limited = out.res.Limited || res.Limited && res.Err != nil
			for k, v := range res.Outputs {
				entry[k] = v
			}
			out.items = append(out.items, unitOutputs{item: &i, outputs: res.Outputs})
		}
		out.entries[i] = entry
	}
	if out.skipped {
		out.res.Accepted = false
	}
	return out
}

func (r *run) handle(m msg) {
	n := m.n
	switch m.kind {
	case msgStarted:
		defer close(m.ack)
		if n.running && !n.stale {
			n.st.Status = Running
			r.emit(n, nil)
		}
		return
	case msgSpent:
		r.spend(n, m.unit, m.spend)
		return
	case msgState:
		m.state.reply <- r.changeState(n, m.state)
		return
	case msgHold:
		m.hold.reply <- r.hold(n, m.hold)
		return
	case msgChanged:
		r.change(n, m.change, m.cwd)
		return
	case msgSession:
		if n.running && !n.stale {
			n.st.Session = m.note
			r.notify(n, nil)
		}
		return
	case msgModel:
		if n.running && !n.stale && m.note != "" && n.st.Model != m.note {
			n.st.Model = m.note
			r.notify(n, nil)
		}
		return
	case msgWaiting:
		if n.running && !n.stale && n.st.Waiting != m.waiting {
			n.st.Waiting = m.waiting
			r.notify(n, nil)
		}
		return
	case msgItem:
		if !n.stale {
			for len(n.st.Items) <= m.item.Index {
				n.st.Items = append(n.st.Items, ItemState{Index: len(n.st.Items), Status: Pending})
			}
			n.st.Items[m.item.Index] = m.item
			r.emit(n, &m.item)
		}
		return
	}
	r.active--
	n.running = false
	n.cancel()
	if n.stale {
		n.stale = false
		return
	}
	switch {
	case m.kind == msgFailover:
		r.afterFailover(n, m.out.res, m.note, m.retry, m.fix)
	case n.fixOf != nil:
		r.fixDone(n, m.out)
	default:
		r.finish(n, m.out)
	}
}

func (r *run) finish(n *node, out outcome) {
	res := out.res
	n.st.Outputs, n.st.Entries, n.st.Accepted, n.st.Usage = res.Outputs, out.entries, res.Accepted, res.Usage
	if r.endsWithOutputs(n, out) {
		if err := r.update(n, out.units()); err != nil {
			res = updateFailed(res, err)
		}
	}
	switch {
	case res.Err != nil && res.Rejected && n.step.Ahead && !r.stopping:
		n.st.Status, n.st.Error, n.st.Outcome = Passed, res.Err.Error(), Rejected
		n.st.Rejections++
		r.emit(n, nil)
	case res.Err != nil:
		r.fail(n, res)
	case out.skipped:
		n.st.Status = Skipped
		r.emit(n, nil)
		r.loopBack(n)
	default:
		n.st.Status = Passed
		r.emit(n, nil)
		r.loopBack(n)
	}
}

// loopBack returns the run to each gate whose rejection went ahead to the
// step that just settled, while the gate's max_loops allows. Past the cap
// the run goes on with the gate still rejected.
func (r *run) loopBack(target *node) {
	for _, g := range r.nodes {
		if !g.step.Ahead || g.step.OnFail != target.step.Name || g.st.Status != Passed || g.st.Outcome != Rejected {
			continue
		}
		if g.step.MaxLoops == nil || g.st.Returns < int(*g.step.MaxLoops) {
			g.st.Returns++
			r.reset(g)
		}
	}
}

func (r *run) fail(n *node, res Result) {
	if r.ctx.Err() != nil {
		r.stopping = true
	}
	n.st.Status, n.st.Error, n.st.Accepted = Failed, res.Err.Error(), false
	n.st.Outcome = outcomeOf(res)
	if n.st.Outcome == Rejected {
		n.st.Rejections++
	}
	if res.Outputs != nil {
		n.st.Outputs = res.Outputs
	}
	if res.Usage != nil {
		n.st.Usage = res.Usage
	}
	r.emit(n, nil)
	switch {
	case r.stopping:
	case res.Stop:
		r.stop()
	case !res.Limited && n.step.OnFail != "" && !n.step.Ahead && (n.step.MaxLoops == nil || n.st.Returns < int(*n.step.MaxLoops)):
		n.st.Returns++
		r.reset(r.byName[n.step.OnFail])
	default:
		n.fc = &failureCase{failed: res, at: time.Now()}
		r.failover(n)
	}
}

func outcomeOf(res Result) string {
	switch {
	case res.Limited:
		return Limited
	case res.Rejected:
		return Rejected
	case res.TimedOut:
		return TimedOut
	}
	return ""
}

func (r *run) stop() {
	r.stopping = true
	r.cancel()
}

// reset sends the run back to target: it and every step downstream of it
// return to pending, keeping their loop counts.
func (r *run) reset(target *node) {
	down := r.downstream(target)
	for _, n := range r.nodes {
		if !down[n] {
			continue
		}
		if n.running {
			n.stale = true
			n.cancel()
		}
		n.st = StepState{Name: n.st.Name, Kind: n.st.Kind, Status: Pending, Loops: n.st.Loops, Returns: n.st.Returns, Rejections: n.st.Rejections,
			Model: n.st.Model, Brief: n.st.Brief, Input: n.st.Input, Runtime: n.st.Runtime, Changes: n.st.Changes, Files: n.st.Files}
		n.fc = nil
		r.emit(n, nil)
	}
}

// downstream is target and every step that needs it, directly or not.
func (r *run) downstream(target *node) map[*node]bool {
	down := map[*node]bool{target: true}
	for changed := true; changed; {
		changed = false
		for _, n := range r.nodes {
			if !down[n] && slices.ContainsFunc(n.needs, func(m *node) bool { return down[m] }) {
				down[n], changed = true, true
			}
		}
	}
	return down
}

// failover asks about n's failure, n.fc, or hands it to an agent.
func (r *run) failover(n *node) {
	fc, failed := n.fc, n.fc.failed
	n.running = true
	r.active++
	ctx, cancel := context.WithCancel(r.ctx)
	n.cancel = cancel
	sc, loop := r.scope(), n.st.Loops
	canRetry := n.st.Retry < n.step.Retries()
	summary, _ := n.st.Outputs["summary"].(string)
	summarise := r.failureSummary(n, failed)
	var h *helper
	if n.step.Failover != "agent" && r.e.Attention != nil {
		h = r.helper(n, sc)
	}
	talk := r.talkKeys(n, sc)
	go func() {
		res, note, retry, fix := r.takeOver(ctx, n, fc, sc, loop, failed.Err, canRetry, summarise, h, talk)
		if n.step.Failover != "agent" && res.Err != nil {
			res.Limited, res.Rejected, res.TimedOut = failed.Limited, failed.Rejected, failed.TimedOut
		}
		if retry != nil {
			retry.Summary = cmp.Or(retry.Summary, summary)
		}
		r.msgs <- msg{kind: msgFailover, n: n, out: outcome{res: res}, note: note, retry: retry, fix: fix}
	}()
}

// FailedAsk is the text of the question a failed step asks: the step, why it
// failed, and what to do. A looprail step's question also says that a stop
// keeps where its child got to. It ends in "Continue, or stop?", which a
// client that reads neither the question's failure nor its choices goes by.
func FailedAsk(step, kind string, failure error) string {
	resume := ""
	if kind == spec.KindLooprail {
		resume = " If you stop, the looprail it runs keeps its checkpoint, and --continue (or runs resume) resumes it where it stopped."
	}
	return fmt.Sprintf("Step %s failed: %v.%s Continue, or stop?", step, failure, resume)
}

// takeOver handles a failure on_fail did not: an agent takes the step over,
// or a person skips it, stops the run or, while canRetry, runs it again. A
// retry with feedback of a step that is not an agent step first has h's
// agent fix it in its live session. While one of talk's sessions is live,
// the person may also ask it about the failure, as often as they like, or,
// while canRetry, give it feedback and run the step again. An answer that
// names no offered action is refused, and the person asked again.
//
// With an operator, the first ask of fc starts its investigation, which
// goes on while the person is asked, and over the asks that follow, until
// they answer in a way that moves the run. Once its response proposes a fix
// step the question offers fix, which returns the fix to run. The first ask
// after a fix step failed starts one more investigation, while fewer than
// MaxFixSteps were tried.
func (r *run) takeOver(ctx context.Context, n *node, fc *failureCase, sc *scope, loop int, failure error, canRetry bool, summarise func(context.Context, error) string, h *helper, talk []talkKey) (Result, string, *Retry, *fixRequest) {
	if n.step.Failover == "agent" {
		res, note := r.handOver(ctx, n, sc, loop, failure)
		return res, note, nil, nil
	}
	if r.e.Attention == nil {
		return Result{Err: failure}, "", nil, nil
	}
	if fc.failure == nil {
		fc.failure = FailureOf(failure)
		fc.failure.Summary = summarise(ctx, failure)
	}
	f := fc.failure
	v := r.investigation(n, fc)
	defer v.stop()
	for {
		key := r.pool.liveKey(talk)
		failed := *f
		q := v.ask(Question{Step: n.step.Name, Ask: FailedAsk(n.step.Name, n.step.Kind, failure),
			Choices: failureChoices(canRetry, key.key != ""), Failure: &failed, FixFailed: fc.failedFix})
		if fc.asked.IsZero() {
			fc.asked = time.Now()
		}
		v.begin(r.ctx, q)
		answer, err := r.e.Attention.Ask(ctx, q)
		shown := v.answered()
		choices := shown.Choices
		text := strings.TrimSpace(answer.Text)
		var nobody *NobodyError
		switch {
		case errors.As(err, &nobody):
			return Result{Err: fmt.Errorf("it needs a person to decide what happens next, and nobody can be asked, after: %w", failure)}, "", nil, nil
		case err != nil:
			return Result{Err: fmt.Errorf("%w (and no answer came: %v)", failure, err)}, "", nil, nil
		case answer.Stops():
			fc.moved(ActionStop, shown)
			return Result{Err: fmt.Errorf("a person stopped the run after: %w", failure)}, "", nil, nil
		case !slices.Contains(choices, answer.Action):
			r.refuse(n, answer, choices)
		case answer.Action == ActionFix:
			return Result{}, "", nil, &fixRequest{proposal: *v.response().Fix, text: text}
		case answer.Action == ActionSkip:
			fc.moved(ActionSkip, shown)
			note := "a person skipped the failure"
			if text != "" {
				note += fmt.Sprintf(", saying %q", text)
			}
			return Result{}, note, nil, nil
		case answer.Action == ActionAsk:
			reply, err := r.talk(ctx, key, "ask", askPrompt(n.step.Name, failure, text))
			f.SessionError = ""
			if err != nil {
				f.SessionError = fmt.Sprintf("the agent's session did not answer: %v", err)
				fmt.Fprintf(r.output, "looprail: step %s: %s\n", n.step.Name, f.SessionError)
			} else {
				f.Reply = reply
			}
		case answer.Action == ActionFeedback:
			if text == "" {
				fmt.Fprintf(r.output, "looprail: step %s: feedback needs text for the agent; asking again\n", n.step.Name)
				continue
			}
			if _, err := r.talk(ctx, key, "feedback", feedbackPrompt(n.step.Name, failure, text)); err != nil {
				f.SessionError = fmt.Sprintf("the agent's session did not take the feedback, so the step did not run again: %v", err)
				fmt.Fprintf(r.output, "looprail: step %s: %s\n", n.step.Name, f.SessionError)
				continue
			}
			fc.moved(ActionFeedback, shown)
			return Result{}, "", &Retry{Error: failure.Error(), Summary: f.Summary, Feedback: text}, nil
		default:
			if h != nil && text != "" {
				if err := r.fix(ctx, n, h, f, text); err != nil {
					f.SessionError = fmt.Sprintf("the fix before the retry failed, so the step did not run again: %v", err)
					fmt.Fprintf(r.output, "looprail: step %s: %s\n", n.step.Name, f.SessionError)
					continue
				}
			}
			fc.moved(ActionRetry, shown)
			return Result{}, "", &Retry{Error: failure.Error(), Summary: f.Summary, Feedback: text, Limited: fc.failed.Limited}, nil
		}
	}
}

// failureChoices are the actions a failure offers: retry and feedback only
// while canRetry, and feedback and ask only while live.
func failureChoices(canRetry, live bool) []string {
	choices := FinalChoices
	if canRetry {
		choices = FailureChoices
	}
	if !live {
		return choices
	}
	choices = slices.Clone(choices)
	if canRetry {
		choices = append(choices, ActionFeedback)
	}
	return append(choices, ActionAsk)
}

func (r *run) refuse(n *node, answer Answer, choices []string) {
	what := "the answer names no action"
	if answer.Action != "" {
		what = fmt.Sprintf("%q is not an action offered", answer.Action)
	}
	fmt.Fprintf(r.output, "looprail: step %s: %s; choose %s. Asking again.\n", n.step.Name, what, strings.Join(choices, ", "))
}

// talk prompts the live session of k, waiting no longer than a fix session
// may take, slot waits included. The turn is a unit of k's agent step, in a
// <kind>-<i> folder of its last unit, or of k's item in it: it takes the step's slots and its
// tokens, changes and live feed are the step's. It holds the run's state as
// the turn starts, once it has the session and the slots: a feedback turn
// may change it, as the step's unit, and an ask turn only reads it.
func (r *run) talk(ctx context.Context, k talkKey, kind, text string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, cmp.Or(r.e.FixWait, DefaultFixWait))
	defer cancel()
	dir, err := sessionDir(k.dir, kind)
	if err != nil {
		return "", err
	}
	t := r.talkTask(k, dir)
	defer t.Log.Close()
	reply, err := r.pool.talk(ctx, k.key, t, text, func(ctx context.Context) (func(), error) {
		release, err := r.acquire(ctx, k.node.step, r.e.File.AgentLimitKey(k.agent))
		if err != nil {
			return nil, err
		}
		if t.State, err = r.turnState(ctx, k.node, k.loop, k.item, t.Log, kind == "feedback"); err != nil {
			release()
			return nil, err
		}
		return release, nil
	})
	if err != nil && ctx.Err() == context.DeadlineExceeded {
		err = fmt.Errorf("it timed out: %w", err)
	}
	return strings.TrimSpace(reply), err
}

func (r *run) talkTask(k talkKey, dir string) *Task {
	n := k.node
	t := r.failureTask(n, k.loop, k.item, dir)
	t.Output, t.Cwd = r.output, k.cwd
	if k.item != nil {
		t.Index, t.HasItem = *k.item, true
	}
	r.liveHooks(t, n.step.Name, k.item)
	if k.cwd != "" {
		absCwd, _ := filepath.Abs(k.cwd)
		t.Changed = func(c Change) {
			select {
			case r.msgs <- msg{kind: msgChanged, n: n, change: c, cwd: absCwd}:
			case <-r.ctx.Done():
			}
		}
	}
	return t
}

func askPrompt(step string, failure error, question string) string {
	if question == "" {
		question = "Why did it fail?"
	}
	return fmt.Sprintf("Step %s failed: %v\n\nA person deciding what happens next asks: %s\n\n"+
		"Answer in a few sentences of plain text, with no JSON. Do not try to fix it, and change nothing: edit, write and delete no file, and run no command that changes one.\n",
		step, failure, question)
}

func feedbackPrompt(step string, failure error, feedback string) string {
	return fmt.Sprintf("Step %s failed: %v\n\nA person reviewed the failure and says: %s\n\n"+
		"Change what step %s needs to pass. It runs again as soon as you finish. End with a few sentences of plain text, with no JSON, saying what you changed.\n",
		step, failure, feedback, step)
}

// handOver gives a failed step with failover = "agent" to a new session of
// its agent.
func (r *run) handOver(ctx context.Context, n *node, sc *scope, loop int, failure error) (Result, string) {
	fr, ok := r.e.Runners[n.step.Kind].(FailoverRunner)
	if !ok {
		return Result{Err: fmt.Errorf("failover to an agent is not available yet; the step failed: %w", failure)}, ""
	}
	t, err := r.task(n, sc, loop, r.unitDir(n, loop, "failover"))
	if err != nil {
		return Result{Err: err}, ""
	}
	defer t.Log.Close()
	release, err := r.acquire(ctx, n.step, n.step.LimitKey())
	if err != nil {
		return Result{Err: err}, ""
	}
	defer release()
	return r.checkTmpdirs(n.step, fr.Failover(ctx, t, failure)), "taken over by an agent"
}

// IsStop reports whether a person's answer stops the run.
func IsStop(answer string) bool {
	return strings.EqualFold(strings.TrimSpace(answer), "stop")
}

// afterFailover moves the run on as the failover of n's failure says: a
// retry, a fix step, a stop, or past the failure. Each but the fix step
// resolves the failure.
func (r *run) afterFailover(n *node, res Result, note string, retry *Retry, fix *fixRequest) {
	if fix != nil {
		r.runFix(n, fix)
		return
	}
	if retry != nil {
		if r.stopping {
			return
		}
		n.st.Retry++
		n.st.Feedback = retry.Feedback
		n.st.Status, n.st.Error, n.st.Outcome = Pending, "", ""
		n.st.Started, n.st.Finished = nil, nil
		r.emit(n, nil)
		r.launch(n, r.scope(), retry)
		r.resolved(n)
		return
	}
	// The updates of a failure that kept its outputs were applied as it
	// failed: a person who continues past it applies none, and an agent
	// that takes over applies them only when it did not.
	if res.Err == nil && n.step.Failover == "agent" && (n.fc == nil || !keepsOutputs(n, n.fc.failed)) {
		if err := r.update(n, []unitOutputs{{outputs: res.Outputs}}); err != nil {
			res = updateFailed(res, err)
		}
	}
	if res.Err != nil {
		n.st.Status, n.st.Error, n.st.Outcome = Failed, res.Err.Error(), outcomeOf(res)
		r.emit(n, nil)
		r.stop()
		r.resolved(n)
		return
	}
	n.st.Status, n.st.Failover = Passed, note
	// A person who continues past a failure keeps what the step left, such
	// as a rejected gate's findings. An agent that takes over replaces it.
	if n.step.Failover == "agent" {
		n.st.Outputs, n.st.Accepted = res.Outputs, res.Accepted
	}
	if res.Usage != nil {
		n.st.Usage = res.Usage
	}
	r.emit(n, nil)
	r.resolved(n)
	r.loopBack(n)
}

// spend adds what a unit's agent reports to the step's tokens. They count
// even on a stale node: what was spent is spent.
func (r *run) spend(n *node, unit string, s Spend) {
	if n.spent == nil {
		n.spent = map[string]*unitSpent{}
	}
	u := n.spent[unit]
	if u == nil {
		u = &unitSpent{}
		n.spent[unit] = u
	}
	switch {
	case s.Ended:
		u.In, u.Out, u.Context, u.ended = u.In+s.In, u.Out+s.Out, 0, true
		u.Unknown = u.Unknown || s.Unknown
	case u.ended:
		// A context the harness reports after its turn ended is stale.
		return
	default:
		u.Context = s.Context
	}
	var sum Tokens
	for _, t := range n.spent {
		sum = sum.Add(t.Tokens)
	}
	n.st.Tokens = &sum
	r.notify(n, nil)
}

// change counts what a tool call or command did into the step's changes and
// the run's, and lists its files and commands in the step's Files, relative
// to cwd. Like tokens, they count even on a stale node.
func (r *run) change(n *node, c Change, cwd string) {
	if n.read == nil {
		n.read, n.edited = map[string]bool{}, map[string]bool{}
	}
	var sum Changes
	if n.st.Changes != nil {
		sum = *n.st.Changes
	}
	var files Files
	if n.st.Files != nil {
		files = *n.st.Files
	}
	sum.Added += c.Added
	sum.Removed += c.Removed
	listed := len(c.Commands) > 0
	for _, p := range c.Edited {
		if p = filepath.Clean(p); !n.edited[p] {
			n.edited[p] = true
			sum.FilesEdited++
			files.Edited = capList(files.Edited, &files.EditedDropped, RelTo(cwd, p))
			listed = true
		}
	}
	for _, p := range c.Read {
		if p = filepath.Clean(p); !n.read[p] {
			n.read[p] = true
			sum.FilesRead++
			files.Read = capList(files.Read, &files.ReadDropped, RelTo(cwd, p))
			listed = true
		}
	}
	for _, cmd := range c.Commands {
		files.Commands = capList(files.Commands, &files.CommandsDropped, cmd)
	}
	r.tally.Add(c)
	if listed {
		n.st.Files, n.filesDirty = &files, true
	}
	if !listed && (n.st.Changes != nil && sum == *n.st.Changes || sum == (Changes{})) {
		return
	}
	if sum != (Changes{}) {
		n.st.Changes = &sum
	}
	r.notify(n, nil)
}

func (r *run) emit(n *node, item *ItemState) {
	if item == nil {
		now := time.Now().UTC()
		switch n.st.Status {
		case Running:
			if n.st.Started == nil {
				n.st.Started = &now
			}
		case Passed, Failed, Skipped:
			if n.st.Started != nil && n.st.Finished == nil {
				n.st.Finished = &now
			}
		}
		if n.st.Status != Running {
			n.st.Waiting = ""
		}
		n.st.Output = summarize(n.st)
		n.filesDirty = n.st.Files != nil
	}
	// A step that fails because the run is stopping keeps what it finished,
	// as a crash would.
	if item == nil && n.fixOf == nil && n.st.Status != Running && (n.st.Status != Failed || !r.stopping) {
		r.ck.settle(n.st)
	}
	r.notify(n, item)
}

func (r *run) notify(n *node, item *ItemState) {
	if r.e.Observer == nil {
		return
	}
	ev := Event{Step: n.st.Name, Kind: n.st.Kind, Status: n.st.Status, Loops: n.st.Loops, Accepted: n.st.Accepted, Error: n.st.Error, Outcome: n.st.Outcome,
		Started: n.st.Started, Finished: n.st.Finished, Model: n.st.Model, Brief: n.st.Brief, Input: n.st.Input, Output: n.st.Output, Tokens: n.st.Tokens,
		Changes: n.st.Changes, Run: r.tally.Total(), Waiting: n.st.Waiting, Retry: n.st.Retry, Feedback: n.st.Feedback, Session: n.st.Session,
		Log: n.log, OutputLog: n.outputLog, StartState: n.startState}
	if n.filesDirty && item == nil {
		ev.Files, n.filesDirty = n.st.Files, false
	}
	if item != nil {
		i := item.Index
		ev.Item, ev.Status, ev.Error, ev.Outcome = &i, item.Status, item.Error, item.Outcome
		ev.Log, ev.OutputLog, ev.StartState = item.Log, item.OutputLog, item.StartState
	}
	r.e.Observer.Changed(ev, r.snapshot())
}

func (r *run) snapshot() []StepState {
	out := make([]StepState, len(r.nodes))
	for i, n := range r.nodes {
		out[i] = n.st
		out[i].Items = slices.Clone(n.st.Items)
	}
	return out
}

func (r *run) scope() *scope {
	sc := &scope{inputs: r.e.Inputs, steps: make(map[string]StepState, len(r.nodes)), state: maps.Clone(r.state)}
	for _, n := range r.nodes {
		sc.steps[n.st.Name] = n.st
	}
	return sc
}

// scope resolves references against a copy of the state taken when a unit
// starts, so workers never read the engine's own state.
type scope struct {
	inputs map[string]any
	steps  map[string]StepState
	// state is the run's state as it was when the scope was taken, and
	// unit the hold of the unit it was made for, which adds the unit's own
	// changes.
	state   map[string]any
	unit    *State
	each    any
	index   int
	hasEach bool
}

func (s *scope) withEach(item any, i int) *scope {
	c := *s
	c.each, c.index, c.hasEach = item, i, true
	return &c
}

// withState is the scope of a unit that holds st.
func (s *scope) withState(st *State) *scope {
	c := *s
	c.unit = st
	return &c
}

func (s *scope) Resolve(ref tmpl.Ref) (any, bool, error) {
	p := ref.Parts
	switch {
	case p[0] == "inputs" && len(p) == 2:
		v, ok := s.inputs[p[1]]
		return v, ok, nil
	case p[0] == spec.StateNamespace && len(p) == 2:
		if s.unit != nil {
			v, ok := s.unit.Get(p[1])
			return v, ok, nil
		}
		v, ok := s.state[p[1]]
		return v, ok, nil
	case p[0] == "steps" && len(p) >= 3:
		return s.stepValue(p)
	case p[0] == "each" && s.hasEach:
		cur := s.each
		for _, f := range p[1:] {
			m, ok := cur.(map[string]any)
			if !ok {
				return nil, false, nil
			}
			if cur, ok = m[f]; !ok {
				return nil, false, nil
			}
		}
		return cur, true, nil
	}
	return nil, false, fmt.Errorf("%s does not resolve", ref)
}

func (s *scope) stepValue(p []string) (any, bool, error) {
	st, ok := s.steps[p[1]]
	if !ok {
		return nil, false, fmt.Errorf("no step is named %q", p[1])
	}
	switch {
	case len(p) == 3 && p[2] == "status":
		return st.Status, true, nil
	case len(p) == 3 && p[2] == "loops":
		return int64(st.Loops), true, nil
	case len(p) == 3 && p[2] == "accepted":
		return st.Accepted, true, nil
	case len(p) == 3 && p[2] == "outputs":
		return st.Entries, st.Entries != nil, nil
	case len(p) == 4 && p[2] == "outputs":
		v, ok := st.Outputs[p[3]]
		return v, ok, nil
	}
	return nil, false, errors.New("steps." + strings.Join(p[1:], ".") + " does not resolve")
}

// checkTmpdirs keeps the run's temp folders under their limits as a step
// that sees them ends. A step that passed fails when a folder with
// on_full = "fail" is over its limit.
func (r *run) checkTmpdirs(s *spec.Step, res Result) Result {
	if !s.StartsProcess() {
		return res
	}
	if err := r.e.Tmpdirs.Check(); err != nil && res.Err == nil {
		res.Err, res.Accepted = err, false
	}
	return res
}
