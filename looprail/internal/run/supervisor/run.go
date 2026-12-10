package supervisor

import (
	"bufio"
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/runner"
)

// Request kinds: what a run waits for.
const (
	KindInputs     = "inputs"
	KindQuestion   = "question"
	KindCheckpoint = "checkpoint"
)

// The ids of the two checkpoint requests: whether to continue from the
// checkpoint, and whether to continue from one that no longer matches. A
// continue answer names the proceed request by its id, so a late or
// repeated answer to the checkpoint request never answers it.
const (
	CheckpointID = events.QuestionCheckpoint
	ProceedID    = events.QuestionProceed
)

const (
	keepEvents = 500
	keepOutput = 40
	keepErrors = 10
	lineMax    = 500
)

// Request is something a run waits for. An inputs request carries the
// input form's schema and what was wrong with the last inputs; a question
// and a checkpoint carry what they ask.
type Request struct {
	ID     string          `json:"id"`
	Kind   string          `json:"kind"`
	Step   string          `json:"step,omitempty"`
	Item   *int            `json:"item,omitempty"`
	Ask    string          `json:"ask,omitempty"`
	Schema json.RawMessage `json:"schema,omitempty"`
	Errors []InputError    `json:"errors,omitempty"`
	// Choices, Failure and About are a question's, as its event carries
	// them.
	Choices []string        `json:"choices,omitempty"`
	Failure *engine.Failure `json:"failure,omitempty"`
	About   string          `json:"about,omitempty"`
	// Source is agent for a question a step's agent asks. QuestionKind is
	// the shape of the answer a typed question wants, an agent's or a human
	// step's with input, with its Options, the form's
	// schema in Schema, its Default and the Attachments it shows, by path
	// and never by content, and Proposal the answer the run's operator
	// proposes, which only a person decides to give.
	Source       string              `json:"source,omitempty"`
	QuestionKind string              `json:"question_kind,omitempty"`
	Options      []engine.Option     `json:"options,omitempty"`
	Default      any                 `json:"default,omitempty"`
	Attachments  []engine.Attachment `json:"attachments,omitempty"`
	Proposal     *engine.Proposal    `json:"proposal,omitempty"`
}

// Agent says the request is a question a step's agent asks.
func (q Request) Agent() bool {
	return q.Kind == KindQuestion && q.Source == engine.SourceAgent
}

// Typed says the request is a question of a kind, which takes values: an
// agent's, or a human step's with input.
func (q Request) Typed() bool {
	return q.Kind == KindQuestion && (q.Source == engine.SourceAgent || q.QuestionKind != "")
}

// KindName is the kind of a typed question, text when it names none.
func (q Request) KindName() string {
	return cmp.Or(q.QuestionKind, engine.QuestionText)
}

type InputError struct {
	Field   string `json:"field,omitempty"`
	Message string `json:"message"`
}

// Wait is a wait step waiting on its condition (LRP-0041): its step and
// for_each item, its description, the condition, as file or signal, when it
// began to wait, and what it met so far, as engine.Wait has it. It asks
// nobody and takes no answer, so it is never a pending Request: its closed
// event, or the run's end, ends it.
type Wait struct {
	ID          string          `json:"id"`
	Step        string          `json:"step"`
	Item        *int            `json:"item,omitempty"`
	Description string          `json:"description"`
	Until       string          `json:"until"`
	Since       *time.Time      `json:"since,omitempty"`
	Attempt     int             `json:"attempt,omitempty"`
	Attempts    int             `json:"attempts,omitempty"`
	Timeout     string          `json:"timeout,omitempty"`
	TimeoutAt   *time.Time      `json:"timeout_at,omitempty"`
	RetryAt     *time.Time      `json:"retry_at,omitempty"`
	TakesSignal bool            `json:"takes_signal,omitempty"`
	Runs        string          `json:"runs,omitempty"`
	API         *engine.WaitAPI `json:"api,omitempty"`
}

type Step struct {
	Name     string         `json:"name"`
	Kind     string         `json:"kind,omitempty"`
	Status   string         `json:"status"`
	Loops    int            `json:"loops,omitempty"`
	Accepted *bool          `json:"accepted,omitempty"`
	Error    string         `json:"error,omitempty"`
	Outcome  string         `json:"outcome,omitempty"`
	Items    map[string]int `json:"items,omitempty"`
	// Started and Finished bracket the step's run; the elapsed time of a
	// running step is until now. Model, Brief, Input and Output are as the
	// step event carries them.
	Started  *time.Time `json:"started,omitempty"`
	Finished *time.Time `json:"finished,omitempty"`
	Model    string     `json:"model,omitempty"`
	Brief    string     `json:"brief,omitempty"`
	Input    string     `json:"input,omitempty"`
	Output   string     `json:"output,omitempty"`
	// Tokens is what the step's agents spent, as the step event carries it.
	Tokens *Tokens `json:"tokens,omitempty"`
	// Changes is what the step's agents changed and read, as the step
	// event carries it.
	Changes *engine.Changes `json:"changes,omitempty"`
	// Files lists what the step read, edited and ran, as the step event
	// carries it. Only a status for a named step reports it.
	Files *engine.Files `json:"files,omitempty"`
	// Waiting is what a running agent step waits for, as the step event
	// carries it.
	Waiting string `json:"waiting,omitempty"`
	// Retries holds what each person who answered a failure of the step's
	// current loop with retry said, in order, "" for one who said nothing.
	Retries []string `json:"retries,omitempty"`
	// OperatorNote is the latest note the run's operator wrote on the step.
	OperatorNote string `json:"operator_note,omitempty"`

	items map[int]string
}

// Tokens is a step's tokens: In and Out of its ended turns, and the
// Context of the one running.
type Tokens struct {
	In      int  `json:"in"`
	Out     int  `json:"out"`
	Context int  `json:"context,omitempty"`
	Unknown bool `json:"unknown,omitempty"`
}

// Limit is one limit key's slots in one run. Max is 0 for a key with no
// cap.
type Limit struct {
	Max     int `json:"max,omitempty"`
	InUse   int `json:"in_use"`
	Waiting int `json:"waiting"`
}

// Status is what get_looprail_status reports about one run.
type Status struct {
	ID        string     `json:"run_id"`
	Looprail  string     `json:"loop,omitempty"`
	File      string     `json:"file,omitempty"`
	Dir       string     `json:"dir"`
	State     State      `json:"state"`
	Note      string     `json:"note,omitempty"`
	Started   time.Time  `json:"started"`
	Finished  *time.Time `json:"finished,omitempty"`
	LastEvent *time.Time `json:"last_event,omitempty"`
	Exit      *int       `json:"exit,omitempty"`
	// PID is the process id of the child while it runs, or of the foreign
	// process that runs it.
	PID int `json:"pid,omitempty"`
	// Foreign says a process this server did not start, such as looprail run
	// --detach, runs the run: the server reports it from its run folder and
	// cannot cancel, resume or answer it.
	Foreign bool      `json:"foreign,omitempty"`
	Steps   []Step    `json:"steps"`
	Pending []Request `json:"pending"`
	// Waiting is the wait steps waiting on their condition, apart from
	// Pending, as nothing answers them.
	Waiting []Wait           `json:"waiting,omitempty"`
	Limits  map[string]Limit `json:"limits,omitempty"`
	Limited []string         `json:"limited,omitempty"`
	Errors  []string         `json:"errors,omitempty"`
	// Changes is what the run's agents changed and read so far, as the
	// step events' run_changes and the done event carry it.
	Changes *engine.Changes `json:"changes,omitempty"`
	Output  []string        `json:"last_output,omitempty"`
	// Outputs are the looprail's outputs, by name, as the done event or the
	// run's record has them: absent until the run ended, and when the looprail
	// declares none or none has a value.
	Outputs map[string]any `json:"outputs,omitempty"`
	Events  int            `json:"events"`
	// Resumable says resume_looprail can continue the run from its
	// checkpoint.
	Resumable bool `json:"resumable"`
	// Title is the run's title, as its run events last said, and TitleBy
	// who set it: operator or person, whose title wins.
	Title   string `json:"title,omitempty"`
	TitleBy string `json:"title_by,omitempty"`
	// Operator is the run's operator, absent for a run with none.
	Operator *Operator `json:"operator,omitempty"`
	// Version counts the run's changes: a status gives it as its cursor,
	// which Supervisor.Since takes.
	Version uint64 `json:"-"`
}

// Operator is a run's operator as its events tell it: its state, why it
// failed, the run's title it set last, which Status.Title shows unless a
// person's stands, its latest note on the run, and its latest status
// update, nil before the first.
type Operator struct {
	State  string               `json:"state"`
	Error  string               `json:"error,omitempty"`
	Title  string               `json:"title,omitempty"`
	Note   string               `json:"note,omitempty"`
	Status *engine.StatusUpdate `json:"status,omitempty"`
}

// proc is a run's runner, which the supervisor started and follows
// through the run folder's events.
type proc struct {
	runner *runner.Process
	pid    int
	lock   *os.File
	// reply appends a reply to the run's replies, once the supervisor
	// attached to the run.
	reply     func([]byte) error
	cancelled bool
	// kill is the id of the control reply that kills the run, once
	// cancel_looprail sent it.
	kill   string
	exited chan struct{}
	// state is how the runner exited, once it was reaped.
	state *os.ProcessState

	// kmu and reaped keep a signal to the runner's process group from
	// reaching another group that took its id after the runner was reaped.
	kmu    sync.Mutex
	reaped bool

	// waitUnreaped waits for the runner to exit without reaping it, and
	// says whether it could. Nil is waitExited.
	waitUnreaped func(pid int) bool
}

// signal sends sig to the runner's process group while the runner's id is
// still its own.
func (p *proc) signal(sig syscall.Signal) {
	p.kmu.Lock()
	defer p.kmu.Unlock()
	if !p.reaped {
		syscall.Kill(-p.pid, sig)
	}
}

// wait waits for the runner cmd to exit and kills what is left of its
// process group. Where it can wait without reaping (Linux), it kills the
// group while the unreaped runner still holds the group's id, then reaps
// it. Elsewhere it reaps the runner first and then kills the group, so
// what the runner left in its group still dies, though the group's id is
// free again for that moment.
func (p *proc) wait(cmd *exec.Cmd) error {
	pid := cmd.Process.Pid
	waitUnreaped := p.waitUnreaped
	if waitUnreaped == nil {
		waitUnreaped = waitExited
	}
	defer func() { p.state = cmd.ProcessState }()
	if waitUnreaped(pid) {
		p.kmu.Lock()
		syscall.Kill(-pid, syscall.SIGKILL)
		p.reaped = true
		p.kmu.Unlock()
		return cmd.Wait()
	}
	err := cmd.Wait()
	p.kmu.Lock()
	p.reaped = true
	syscall.Kill(-pid, syscall.SIGKILL)
	p.kmu.Unlock()
	return err
}

// run is one run the supervisor owns. Its fields are guarded by the
// supervisor's mutex.
type run struct {
	id, dir, file string
	// project is where the child runs: the folder the run started in.
	project    string
	looprail   string
	note       string
	discovered bool
	// foreign says a process this server did not start runs the run, whose
	// folder the server only reads, and pid is that process, 0 when unknown.
	foreign bool
	pid     int

	proc      *proc
	state     State
	started   time.Time
	finished  *time.Time
	lastEvent *time.Time
	exit      *int
	// end is how the run ended, as its done event or its record says.
	end     string
	sawDone bool
	// version counts the changes worth waking a long poll for, and log
	// holds what each changed, back to the version logFrom; seen is the
	// run as of the last change logged.
	version uint64
	log     []Delta
	logFrom uint64
	seen    mark
	// eventSeq numbers the events the server saw of the run, across
	// resumes: the last of events is number eventSeq.
	eventSeq int
	// reported is the state the change log last has for the run, and
	// changed when it entered it.
	reported State
	changed  time.Time
	// given is the inputs the last child was started with, as JSON.
	given string

	steps   []*Step
	pending []Request
	waits   []Wait
	limits  map[string]Limit
	limited []string
	errors  []string
	output  []string
	events  []json.RawMessage
	nEvents int
	changes *engine.Changes
	outputs map[string]any
	// asked holds the id of every question the child asked, so a question
	// sent again after its answer went out is not waited on again.
	asked map[string]bool
	// answers are the answers to questions Provide sent, by the id of their
	// reply, until the run closes the question or refuses the answer.
	answers  map[string]*answerOutcome
	operator *Operator
	// title is the run's title, and titleBy who set it, as the run event
	// last said.
	title, titleBy string
}

func newRun(id, dir, file string) *run {
	return &run{id: id, dir: dir, file: file}
}

// reset clears what the last child said, before the run continues. It
// keeps the run's changes, which the caller bumps once the child started.
func (r *run) reset() {
	*r = run{id: r.id, dir: r.dir, file: r.file, project: r.project, looprail: r.looprail, version: r.version, log: r.log, logFrom: r.logFrom, seen: r.seen,
		eventSeq: r.eventSeq, steps: r.steps, reported: r.reported, changed: r.changed}
}

// restore puts back a request Provide took at index i when its answer did
// not reach the child, unless the child has replaced it meanwhile.
func (r *run) restore(i int, req Request) {
	if j := slices.IndexFunc(r.pending, func(q Request) bool { return q.Kind == req.Kind && q.ID == req.ID }); j >= 0 {
		if req.Kind == KindInputs && r.pending[j].Errors == nil {
			r.pending[j].Errors = req.Errors
		}
		return
	}
	if req.Kind == KindInputs {
		return
	}
	r.pending = slices.Insert(r.pending, min(i, len(r.pending)), req)
	r.settleState()
}

func (r *run) stepAt(name string) *Step {
	for _, s := range r.steps {
		if s.Name == name {
			return s
		}
	}
	s := &Step{Name: name}
	r.steps = append(r.steps, s)
	return s
}

// request finds the open request of kind named id, or the only open one
// of that kind when id is empty. The proceed request is found only by its
// id.
func (r *run) request(kind, id string) (int, error) {
	var of []int
	for i, req := range r.pending {
		if req.Kind != kind {
			continue
		}
		if id != "" && req.ID == id {
			return i, nil
		}
		if id == "" && req.Kind == KindCheckpoint && req.ID == ProceedID {
			return 0, fmt.Errorf("run %s asks whether to continue from a checkpoint that no longer matches; answer it with the id %q%s", r.id, ProceedID, r.openText())
		}
		of = append(of, i)
	}
	w := slices.IndexFunc(r.waits, func(w Wait) bool { return w.ID == id })
	switch {
	case id != "" && w >= 0:
		return 0, fmt.Errorf("run %s: %s is step %s waiting for: %s, which no answer ends%s", r.id, id, r.waits[w].Step, r.waits[w].Description, r.openText())
	case id != "":
		return 0, fmt.Errorf("run %s has no open %s request with the id %q%s", r.id, kind, id, r.openText())
	case len(of) == 0:
		return 0, fmt.Errorf("run %s is not waiting for an answer of that kind%s", r.id, r.openText())
	case len(of) > 1:
		return 0, fmt.Errorf("run %s has %d open %ss; name one with id%s", r.id, len(of), kind, r.openText())
	}
	return of[0], nil
}

func (r *run) openText() string {
	if len(r.pending) == 0 {
		return ""
	}
	var parts []string
	for _, req := range r.pending {
		parts = append(parts, req.ID+" ("+req.Kind+")")
	}
	return "; it waits for " + strings.Join(parts, ", ")
}

func (r *run) settleState() {
	if r.proc == nil {
		return
	}
	r.state = Running
	for _, req := range r.pending {
		if req.Kind == KindInputs {
			r.state = AwaitingInputs
			return
		}
		r.state = NeedsInput
	}
	if r.state == Running && onlyWaits(r.atWork(), r.waits) {
		r.state = Waiting
	}
}

// place is a step, or one for_each item of it, at work.
type place struct {
	step string
	item *int
}

// atWork is the running steps and items, as the step events said.
func (r *run) atWork() []place {
	var out []place
	for _, s := range r.steps {
		if s.Status != engine.Running {
			continue
		}
		out = append(out, place{step: s.Name})
		for i, status := range s.items {
			if status == engine.Running {
				out = append(out, place{step: s.Name, item: &i})
			}
		}
	}
	return out
}

// onlyWaits says every place at work has a wait open, so the run waits on
// its wait steps' conditions alone. A wait of a step of a looprail step's
// child run, which shows under the looprail step's name, as run[0]/poll,
// covers the looprail step.
func onlyWaits(at []place, waits []Wait) bool {
	if len(waits) == 0 {
		return false
	}
	for _, p := range at {
		if !slices.ContainsFunc(waits, func(w Wait) bool { return covers(p, w) }) {
			return false
		}
	}
	return true
}

func covers(p place, w Wait) bool {
	if w.Step == p.step {
		return p.item == nil || w.Item != nil && *w.Item == *p.item
	}
	if p.item != nil {
		return strings.HasPrefix(w.Step, fmt.Sprintf("%s[%d]/", p.step, *p.item))
	}
	return strings.HasPrefix(w.Step, p.step+"/") || strings.HasPrefix(w.Step, p.step+"[")
}

func (r *run) status() Status {
	st := Status{
		ID: r.id, Looprail: r.looprail, File: r.file, Dir: r.dir, State: r.state, Note: r.note,
		Started: r.started, Finished: r.finished, LastEvent: r.lastEvent, Exit: r.exit,
		Steps: make([]Step, len(r.steps)), Pending: slices.Clone(r.pending), Waiting: slices.Clone(r.waits), Limited: slices.Clone(r.limited),
		Errors: slices.Clone(r.errors), Output: slices.Clone(r.output), Events: r.nEvents, Changes: r.changes, Outputs: maps.Clone(r.outputs),
		Title: r.title, TitleBy: r.titleBy, Version: r.version,
	}
	if st.Pending == nil {
		st.Pending = []Request{}
	}
	for i, s := range r.steps {
		st.Steps[i] = *s
		if len(s.items) > 0 {
			st.Steps[i].Items = map[string]int{}
			for _, status := range s.items {
				st.Steps[i].Items[status]++
			}
		}
	}
	if r.proc != nil && len(r.limits) > 0 {
		st.Limits = r.limits
	}
	if r.proc != nil {
		st.PID = r.proc.pid
	} else if r.foreign {
		st.PID = r.pid
	}
	st.Foreign = r.foreign
	if r.operator != nil {
		op := *r.operator
		st.Operator = &op
	}
	st.Resumable = r.proc == nil && !r.foreign && r.state != Passed && r.file != "" && rundir.HasCheckpoint(r.dir)
	return st
}

func (s *Supervisor) readOutput(r *run, errOut io.Reader) {
	sc := bufio.NewScanner(errOut)
	sc.Buffer(make([]byte, 64<<10), 16<<20)
	for sc.Scan() {
		s.mu.Lock()
		r.addOutput(sc.Text())
		s.mu.Unlock()
	}
	io.Copy(io.Discard, errOut)
}

func (r *run) addOutput(line string) {
	if len(line) > lineMax {
		line = line[:lineMax] + "…"
	}
	r.output = append(r.output, line)
	if len(r.output) > keepOutput {
		r.output = slices.Delete(r.output, 0, len(r.output)-keepOutput)
	}
}

func (r *run) addError(msg string) {
	r.errors = append(r.errors, msg)
	if len(r.errors) > keepErrors {
		r.errors = slices.Delete(r.errors, 0, len(r.errors)-keepErrors)
	}
}

// handle applies one event of the run, the line it was decoded from.
func (r *run) handle(ev any, line []byte) {
	now := time.Now().UTC()
	r.lastEvent = &now
	r.nEvents++
	r.eventSeq++
	r.events = append(r.events, line)
	if len(r.events) > keepEvents {
		r.events = slices.Delete(r.events, 0, len(r.events)-keepEvents)
	}
	switch ev.(type) {
	case *events.Inputs, *events.Error, *events.Limits, *events.Design, *events.Run:
	default:
		// A run that sends no run event says its inputs are in by going on.
		r.dropInputs()
	}
	switch v := ev.(type) {
	case *events.Run:
		r.handleRun(v)
	case *events.Design:
		if v.Looprail != "" {
			r.looprail = v.Looprail
		}
	case *events.Inputs:
		r.dropInputs()
		schema, _ := json.Marshal(v.Fields)
		r.pending = append(r.pending, Request{ID: KindInputs, Kind: KindInputs, Schema: schema})
	case *events.Error:
		r.handleError(v)
	case *events.Question:
		r.handleQuestion(v)
	case *events.Checkpoint:
		finished := "nothing"
		if len(v.Finished) > 0 {
			finished = strings.Join(v.Finished, ", ")
		}
		ask := fmt.Sprintf("The run folder has a checkpoint saved %s, with %s finished. Continue from it (true), or start from the first step (false)?", v.Saved.Format(time.RFC3339), finished)
		r.askCheckpoint(Request{ID: CheckpointID, Kind: KindCheckpoint, Ask: ask})
	case *events.Proceed:
		ask := fmt.Sprintf("The checkpoint no longer matches: %s. Continue from it anyway (true), or stop (false)?", v.Why)
		r.askCheckpoint(Request{ID: ProceedID, Kind: KindCheckpoint, Ask: ask})
	case *events.Closed:
		r.pending = slices.DeleteFunc(r.pending, func(q Request) bool { return q.Kind == KindQuestion && q.ID == v.ID })
		r.waits = slices.DeleteFunc(r.waits, func(w Wait) bool { return w.ID == v.ID })
		r.answered(v.Reply, "")
	case *events.Step:
		r.handleStep(v)
	case *events.Limits:
		r.limits = map[string]Limit{}
		for key, l := range v.Limits {
			r.limits[key] = Limit{Max: l.Max, InUse: l.InUse}
			if l.Waiting != nil {
				r.limits[key] = Limit{Max: l.Max, InUse: l.InUse, Waiting: *l.Waiting}
			}
		}
	case *events.Operator:
		r.handleOperator(v)
	case *events.Done:
		if r.operator != nil && r.operator.State == rundir.OperatorRunning {
			r.operator.State = rundir.OperatorStopped
		}
		exit := v.Exit
		r.sawDone = true
		r.exit, r.end = &exit, v.End
		r.changes = engine.Latest(r.changes, changes(v.Changes))
		r.outputs = v.Outputs
	}
	r.settleState()
}

// askCheckpoint opens q, the checkpoint or proceed question. The run asks
// it once the inputs and any checkpoint question before it were answered,
// so those close.
func (r *run) askCheckpoint(q Request) {
	r.pending = slices.DeleteFunc(r.pending, func(o Request) bool { return o.Kind == KindCheckpoint || o.Kind == KindInputs })
	r.pending = append(r.pending, q)
}

func (r *run) dropInputs() {
	r.pending = slices.DeleteFunc(r.pending, func(q Request) bool { return q.Kind == KindInputs })
}

// handleRun takes the run's own state: its title, and once it has its
// folder its inputs are in, and once it runs it asks no more whether to continue from its
// checkpoint.
func (r *run) handleRun(ev *events.Run) {
	r.title, r.titleBy = ev.Title, ev.TitleBy
	if ev.Dir != "" || ev.State != events.RunStarting {
		r.dropInputs()
	}
	if ev.State != events.RunStarting {
		r.pending = slices.DeleteFunc(r.pending, func(q Request) bool { return q.Kind == KindCheckpoint })
	}
}

// handleQuestion waits on a new question, and puts a question sent again
// under the id of one still waiting in its place. A question sent again
// once it was answered waits on nothing. A wait step's wait is kept apart
// from the questions, as nothing answers it.
func (r *run) handleQuestion(ev *events.Question) {
	if ev.WaitingOn == events.WaitingOnWait {
		w := Wait{ID: ev.ID, Step: ev.Step, Item: ev.Item, Description: ev.Description, Until: ev.Until, Since: ev.Since,
			Attempt: ev.Attempt, Attempts: ev.Attempts, Timeout: ev.Timeout, TimeoutAt: ev.TimeoutAt, RetryAt: ev.RetryAt,
			TakesSignal: ev.TakesSignal, Runs: ev.Runs}
		if ev.API != nil {
			api := engine.WaitAPI(*ev.API)
			w.API = &api
		}
		if i := slices.IndexFunc(r.waits, func(o Wait) bool { return o.ID == ev.ID }); i >= 0 {
			r.waits[i] = w
		} else {
			r.waits = append(r.waits, w)
		}
		return
	}
	req := Request{ID: ev.ID, Kind: KindQuestion, Step: ev.Step, Item: ev.Item, Ask: ev.Ask, Choices: ev.Choices, Failure: failure(ev.Failure), About: ev.About,
		Source: ev.Source, QuestionKind: ev.Kind, Schema: ev.Schema, Default: ev.Default}
	for _, o := range ev.Options {
		req.Options = append(req.Options, engine.Option(o))
	}
	for _, a := range ev.Attachments {
		req.Attachments = append(req.Attachments, engine.Attachment{Path: a.Path, Label: a.Label, Size: a.Size, Type: a.Type})
	}
	if p := ev.Proposal; p != nil {
		req.Proposal = &engine.Proposal{Value: p.Value, Text: p.Text, Evidence: p.Evidence}
	}
	if i := slices.IndexFunc(r.pending, func(q Request) bool { return q.Kind == KindQuestion && q.ID == ev.ID }); i >= 0 {
		r.pending[i] = req
		return
	}
	if r.asked[ev.ID] {
		return
	}
	if r.asked == nil {
		r.asked = map[string]bool{}
	}
	r.asked[ev.ID] = true
	r.pending = append(r.pending, req)
}

// handleOperator keeps the operator's state, why it failed, the run's
// title, its latest note on the run and on each step, and its latest
// status update, posted when its event came.
func (r *run) handleOperator(ev *events.Operator) {
	if r.operator == nil {
		r.operator = &Operator{State: rundir.OperatorRunning}
	}
	switch ev.Kind {
	case engine.OperatorStarted:
		r.operator.State, r.operator.Error = rundir.OperatorRunning, ""
	case engine.OperatorFailed:
		r.operator.State, r.operator.Error = rundir.OperatorFailed, ev.Text
	case engine.OperatorReflect:
		r.operator.State = rundir.OperatorReflected
	case engine.OperatorTitle:
		r.operator.Title = ev.Text
	case engine.OperatorStatus:
		r.operator.Status = statusUpdate(ev, r.lastEvent)
	case engine.OperatorNote:
		if ev.Step == "" {
			r.operator.Note = ev.Text
			return
		}
		r.stepAt(ev.Step).OperatorNote = ev.Text
	}
}

// statusUpdate is the update a status event carries, posted at posted, when
// the event came.
func statusUpdate(ev *events.Operator, posted *time.Time) *engine.StatusUpdate {
	u := &engine.StatusUpdate{Headline: ev.Headline, Detail: ev.Detail, Worries: slices.Clone(ev.Worries), Confidence: ev.Confidence}
	if posted != nil {
		u.Posted = *posted
	}
	if ev.ETA != nil {
		eta := engine.ETA(*ev.ETA)
		u.ETA = &eta
	}
	return u
}

func (r *run) handleError(ev *events.Error) {
	if p := r.proc; p != nil && p.kill != "" && ev.Reply == p.kill {
		// The run takes no control yet, so it is interrupted instead.
		p.signal(syscall.SIGINT)
		return
	}
	if ev.Reply != "" && r.answers[ev.Reply] != nil {
		msg := cmp.Or(ev.Message, ev.Error)
		if ev.Error == events.NotWaiting {
			msg = "the question is not open"
		}
		r.answered(ev.Reply, msg)
		return
	}
	i := slices.IndexFunc(r.pending, func(q Request) bool { return q.Kind == KindInputs })
	if ev.Error == events.BadInput && ev.Field != "" && i >= 0 {
		r.pending[i].Errors = append(r.pending[i].Errors, InputError{Field: ev.Field, Message: ev.Message})
		return
	}
	msg := ev.Error
	for _, part := range []string{ev.Field, ev.ID, ev.Step, ev.Message} {
		if part != "" {
			msg += ": " + part
		}
	}
	r.addError(msg)
}

// answerOutcome is an answer Provide sent, until the run takes it or refuses
// it: done closes then, and refused holds why the run refused it.
type answerOutcome struct {
	done    chan struct{}
	refused string
}

// answered ends the wait for the answer the reply named reply carried:
// taken when refused is empty, else refused for that reason.
func (r *run) answered(reply, refused string) {
	w := r.answers[reply]
	if reply == "" || w == nil {
		return
	}
	delete(r.answers, reply)
	w.refused = refused
	close(w.done)
}

func (r *run) handleStep(ev *events.Step) {
	if len(r.steps) == 0 {
		if st, err := rundir.Read(r.dir); err == nil {
			if r.looprail == "" {
				r.looprail = st.Looprail
			}
			for _, s := range st.Steps {
				step := r.stepAt(s.Name)
				step.Kind, step.Status = s.Kind, s.Status
			}
		}
	}
	if ev.Outcome == "limited" && !slices.Contains(r.limited, ev.Step) {
		r.limited = append(r.limited, ev.Step)
	}
	step := r.stepAt(ev.Step)
	if ev.Item != nil {
		if step.items == nil {
			step.items = map[int]string{}
		}
		step.items[*ev.Item] = ev.Status
		return
	}
	step.Status, step.Loops, step.Accepted, step.Error, step.Outcome = ev.Status, ev.Loops, ev.Accepted, ev.Error, ev.Outcome
	step.Started, step.Finished = ev.Started, ev.Finished
	step.Model, step.Brief, step.Input, step.Output = ev.Model, ev.Brief, ev.Input, ev.Output
	step.Waiting = ev.Waiting
	switch {
	case ev.Retry == 0:
		step.Retries = nil
	case ev.Retry > len(step.Retries):
		step.Retries = append(step.Retries, ev.Feedback)
	}
	r.changes = engine.Latest(r.changes, changes(ev.Run))
	if ev.Changes != nil {
		step.Changes = changes(ev.Changes)
	}
	if f := ev.Files; f != nil {
		step.Files = &engine.Files{Read: f.Read, ReadDropped: f.ReadDropped, Edited: f.Edited, EditedDropped: f.EditedDropped, Commands: f.Commands, CommandsDropped: f.CommandsDropped}
	}
	if t := ev.Tokens; t != nil {
		step.Tokens = &Tokens{In: t.In, Out: t.Out, Context: t.Context, Unknown: t.Unknown}
	}
}

func changes(c *events.Changes) *engine.Changes {
	if c == nil {
		return nil
	}
	return &engine.Changes{Added: c.Added, Removed: c.Removed, FilesEdited: c.FilesEdited, FilesRead: c.FilesRead}
}

// failure is a question's failure as the status reports it, which has the
// event's fields.
func failure(f *events.Failure) *engine.Failure {
	if f == nil {
		return nil
	}
	b, err := json.Marshal(f)
	if err != nil {
		return nil
	}
	var out engine.Failure
	if json.Unmarshal(b, &out) != nil {
		return nil
	}
	return &out
}
