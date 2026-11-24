package supervisor

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
)

// Request kinds: what a run waits for.
const (
	KindInputs     = "inputs"
	KindQuestion   = "question"
	KindCheckpoint = "checkpoint"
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
	// Choices and Failure are a question's, as its event carries them.
	Choices []string        `json:"choices,omitempty"`
	Failure *engine.Failure `json:"failure,omitempty"`
}

type InputError struct {
	Field   string `json:"field,omitempty"`
	Message string `json:"message"`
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
	In      int `json:"in"`
	Out     int `json:"out"`
	Context int `json:"context,omitempty"`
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
	// PID is the child's process id while it runs.
	PID     int              `json:"pid,omitempty"`
	Steps   []Step           `json:"steps"`
	Pending []Request        `json:"pending"`
	Limits  map[string]Limit `json:"limits,omitempty"`
	Limited []string         `json:"limited,omitempty"`
	Errors  []string         `json:"errors,omitempty"`
	// Changes is what the run's agents changed and read so far, as the
	// step events' run_changes and the done event carry it.
	Changes *engine.Changes `json:"changes,omitempty"`
	Output  []string        `json:"last_output,omitempty"`
	Events  int             `json:"events"`
	// Resumable says resume_looprail can continue the run from its
	// checkpoint.
	Resumable bool `json:"resumable"`
	// Operator is the run's operator, absent for a run with none.
	Operator *Operator `json:"operator,omitempty"`
}

// Operator is a run's operator as its events tell it: its state, why it
// failed, the run's title it set, and its latest note on the run.
type Operator struct {
	State string `json:"state"`
	Error string `json:"error,omitempty"`
	Title string `json:"title,omitempty"`
	Note  string `json:"note,omitempty"`
}

type proc struct {
	cmd       *exec.Cmd
	wmu       sync.Mutex
	stdin     io.WriteCloser
	lock      *os.File
	cancelled bool
	exited    chan struct{}

	// kmu and reaped keep a signal to the child's process group from
	// reaching another group that took its id after the child was reaped.
	kmu    sync.Mutex
	reaped bool

	// waitUnreaped waits for the child to exit without reaping it, and
	// says whether it could. Nil is waitExited.
	waitUnreaped func(pid int) bool
}

// signal sends sig to the child's process group while the child's id is
// still its own.
func (p *proc) signal(sig syscall.Signal) {
	p.kmu.Lock()
	defer p.kmu.Unlock()
	if !p.reaped {
		syscall.Kill(-p.cmd.Process.Pid, sig)
	}
}

// wait waits for the child to exit and kills what is left of its process
// group. Where it can wait without reaping (Linux), it kills the group
// while the unreaped child still holds the group's id, then reaps it.
// Elsewhere it reaps the child first and then kills the group, so what the
// child left in its group still dies, though the group's id is free again
// for that moment.
func (p *proc) wait() error {
	pid := p.cmd.Process.Pid
	waitUnreaped := p.waitUnreaped
	if waitUnreaped == nil {
		waitUnreaped = waitExited
	}
	if waitUnreaped(pid) {
		p.kmu.Lock()
		syscall.Kill(-pid, syscall.SIGKILL)
		p.reaped = true
		p.kmu.Unlock()
		return p.cmd.Wait()
	}
	err := p.cmd.Wait()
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

	proc      *proc
	state     State
	started   time.Time
	finished  *time.Time
	lastEvent *time.Time
	exit      *int
	// end is how the run ended, as its done event or its record says.
	end     string
	sawDone bool
	// version counts the changes worth waking a long poll for.
	version uint64
	// reported is the state the change log last has for the run, and
	// changed when it entered it.
	reported State
	changed  time.Time
	// given is the inputs the last child was started with, as JSON.
	given string

	steps   []*Step
	pending []Request
	limits  map[string]Limit
	limited []string
	errors  []string
	output  []string
	events  []json.RawMessage
	nEvents int
	changes *engine.Changes
	// asked holds the id of every question the child asked, so a question
	// sent again after its answer went out is not waited on again.
	asked    map[string]bool
	operator *Operator
}

func newRun(id, dir, file string) *run {
	return &run{id: id, dir: dir, file: file}
}

// reset clears what the last child said, before the run continues.
func (r *run) reset() {
	*r = run{id: r.id, dir: r.dir, file: r.file, project: r.project, looprail: r.looprail, version: r.version + 1, steps: r.steps, reported: r.reported, changed: r.changed}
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
// of that kind when id is empty.
func (r *run) request(kind, id string) (int, error) {
	var of []int
	for i, req := range r.pending {
		if req.Kind != kind {
			continue
		}
		if id != "" && req.ID == id {
			return i, nil
		}
		of = append(of, i)
	}
	switch {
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
}

func (r *run) status() Status {
	st := Status{
		ID: r.id, Looprail: r.looprail, File: r.file, Dir: r.dir, State: r.state, Note: r.note,
		Started: r.started, Finished: r.finished, LastEvent: r.lastEvent, Exit: r.exit,
		Steps: make([]Step, len(r.steps)), Pending: slices.Clone(r.pending), Limited: slices.Clone(r.limited),
		Errors: slices.Clone(r.errors), Output: slices.Clone(r.output), Events: r.nEvents, Changes: r.changes,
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
		st.PID = r.proc.cmd.Process.Pid
	}
	if r.operator != nil {
		op := *r.operator
		st.Operator = &op
	}
	st.Resumable = r.proc == nil && r.state != Passed && r.file != "" && rundir.HasCheckpoint(r.dir)
	return st
}

type event struct {
	Event    string           `json:"event"`
	ID       string           `json:"id"`
	Step     string           `json:"step"`
	Item     *int             `json:"item"`
	Ask      string           `json:"ask"`
	Choices  []string         `json:"choices"`
	Failure  *engine.Failure  `json:"failure"`
	Fields   json.RawMessage  `json:"fields"`
	Status   string           `json:"status"`
	Loops    int              `json:"loops"`
	Accepted *bool            `json:"accepted"`
	Error    string           `json:"error"`
	Outcome  string           `json:"outcome"`
	Field    string           `json:"field"`
	Message  string           `json:"message"`
	Limits   map[string]Limit `json:"limits"`
	Exit     *int             `json:"exit"`
	End      string           `json:"end"`
	Saved    time.Time        `json:"saved"`
	Finished []string         `json:"finished"`
	Why      string           `json:"why"`
	// The step event's own fields.
	StartedAt  *time.Time `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at"`
	Model      string     `json:"model"`
	Brief      string     `json:"brief"`
	Input      string     `json:"input"`
	Output     string     `json:"output"`
	Tokens     *Tokens    `json:"tokens"`
	// Changes is a step's on a step event, and the run's on done.
	Changes    *engine.Changes `json:"changes"`
	RunChanges *engine.Changes `json:"run_changes"`
	Files      *engine.Files   `json:"files"`
	Waiting    string          `json:"waiting"`
	Retry      int             `json:"retry"`
	Feedback   string          `json:"feedback"`
	// The operator event's own fields.
	Kind string `json:"kind"`
	Text string `json:"text"`
}

func (s *Supervisor) readEvents(r *run, out io.Reader) {
	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 64<<10), 16<<20)
	for sc.Scan() {
		line := slices.Clone(sc.Bytes())
		var ev event
		if err := json.Unmarshal(line, &ev); err != nil || ev.Event == "" {
			s.mu.Lock()
			r.addOutput(string(line))
			s.mu.Unlock()
			continue
		}
		s.mu.Lock()
		r.handle(ev, line)
		// The design comes before anything a run does, so it is no change
		// a caller waits for.
		if ev.Event != "limits" && ev.Event != "design" {
			r.version++
			s.notify()
		}
		s.mu.Unlock()
	}
	io.Copy(io.Discard, out)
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

func (r *run) handle(ev event, line []byte) {
	now := time.Now().UTC()
	r.lastEvent = &now
	r.nEvents++
	r.events = append(r.events, line)
	if len(r.events) > keepEvents {
		r.events = slices.Delete(r.events, 0, len(r.events)-keepEvents)
	}
	if ev.Event != "inputs" && ev.Event != "error" && ev.Event != "limits" && ev.Event != "design" {
		r.pending = slices.DeleteFunc(r.pending, func(q Request) bool { return q.Kind == KindInputs })
	}
	switch ev.Event {
	case "inputs":
		r.pending = slices.DeleteFunc(r.pending, func(q Request) bool { return q.Kind == KindInputs })
		r.pending = append(r.pending, Request{ID: KindInputs, Kind: KindInputs, Schema: ev.Fields})
	case "error":
		r.handleError(ev)
	case "question":
		r.handleQuestion(ev)
	case "checkpoint":
		finished := "nothing"
		if len(ev.Finished) > 0 {
			finished = strings.Join(ev.Finished, ", ")
		}
		ask := fmt.Sprintf("The run folder has a checkpoint saved %s, with %s finished. Continue from it (true), or start from the first step (false)?", ev.Saved.Format(time.RFC3339), finished)
		r.pending = append(r.pending, Request{ID: KindCheckpoint, Kind: KindCheckpoint, Ask: ask})
	case "proceed":
		ask := fmt.Sprintf("The checkpoint no longer matches: %s. Continue from it anyway (true), or stop (false)?", ev.Why)
		r.pending = append(r.pending, Request{ID: KindCheckpoint, Kind: KindCheckpoint, Ask: ask})
	case "closed":
		r.pending = slices.DeleteFunc(r.pending, func(q Request) bool { return q.Kind == KindQuestion && q.ID == ev.ID })
	case "step":
		r.handleStep(ev)
	case "limits":
		r.limits = ev.Limits
	case "operator":
		r.handleOperator(ev)
	case "done":
		if r.operator != nil && r.operator.State == rundir.OperatorRunning {
			r.operator.State = rundir.OperatorStopped
		}
		r.sawDone = true
		r.exit, r.end = ev.Exit, ev.End
		r.changes = engine.Latest(r.changes, ev.Changes)
	}
	r.settleState()
}

// handleQuestion waits on a new question, and puts a question sent again
// under the id of one still waiting in its place. A question sent again
// once it was answered waits on nothing.
func (r *run) handleQuestion(ev event) {
	req := Request{ID: ev.ID, Kind: KindQuestion, Step: ev.Step, Item: ev.Item, Ask: ev.Ask, Choices: ev.Choices, Failure: ev.Failure}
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
// title, and its latest note on the run and on each step.
func (r *run) handleOperator(ev event) {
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
	case engine.OperatorNote:
		if ev.Step == "" {
			r.operator.Note = ev.Text
			return
		}
		r.stepAt(ev.Step).OperatorNote = ev.Text
	}
}

func (r *run) handleError(ev event) {
	i := slices.IndexFunc(r.pending, func(q Request) bool { return q.Kind == KindInputs })
	if ev.Error == "bad input" && ev.Field != "" && i >= 0 {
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

func (r *run) handleStep(ev event) {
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
	if ev.Status != "running" {
		r.pending = slices.DeleteFunc(r.pending, func(q Request) bool {
			return q.Kind == KindQuestion && q.Step == ev.Step && (ev.Item == nil || q.Item != nil && *q.Item == *ev.Item)
		})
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
	step.Started, step.Finished = ev.StartedAt, ev.FinishedAt
	step.Model, step.Brief, step.Input, step.Output = ev.Model, ev.Brief, ev.Input, ev.Output
	step.Waiting = ev.Waiting
	switch {
	case ev.Retry == 0:
		step.Retries = nil
	case ev.Retry > len(step.Retries):
		step.Retries = append(step.Retries, ev.Feedback)
	}
	r.changes = engine.Latest(r.changes, ev.RunChanges)
	if ev.Changes != nil {
		step.Changes = ev.Changes
	}
	if ev.Files != nil {
		step.Files = ev.Files
	}
	if ev.Tokens != nil {
		step.Tokens = ev.Tokens
	}
}
