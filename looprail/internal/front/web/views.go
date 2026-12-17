package web

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/askhuman"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/confirm"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/content"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/live"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/schema"
)

// runState is what the page's run message is built from, as the model
// last stood.
type runState struct {
	run runView
	// state, exit, end, ask, operator and pause are the model's.
	state string
	exit  *int
	end   string
	ask   bool
	// idle is the model's Idle: the run waits only on wait steps.
	idle bool
	// operated says the run had an operator, which a Self-reflect after
	// its end opens again.
	operated bool
	op       *model.Operator
	controls bool
	session  int
	// offered and migrated are the model's offer to update the files and
	// what the update wrote.
	offered  *events.Migrate
	migrated *events.Migrated
}

type runView struct {
	Looprail string `json:"loop,omitempty"`
	// Title is the run's title a person or its operator set, a person's
	// winning, shown above Looprail; empty until one is set. Retitle says
	// the page may set it.
	Title   string `json:"title,omitempty"`
	Retitle bool   `json:"retitle,omitempty"`
	// Dir is the run folder and Checkpoint the checkpoint in it, both
	// absolute.
	Dir        string `json:"dir,omitempty"`
	Checkpoint string `json:"checkpoint,omitempty"`
	// Root is the absolute folder the run started in, which the page
	// shows the looprail file, the run folder and the checkpoint relative
	// to; empty when the page was not told it.
	Root string `json:"root,omitempty"`
	// State is running until the page ends, then done.
	State string `json:"state"`
	// Idle says a running run waits only on wait steps, so the page shows
	// it as waiting, not as running or asking (LRP-0041).
	Idle bool `json:"idle,omitempty"`
	Exit *int `json:"exit,omitempty"`
	// End is how a run that is done with an exit ended: passed, failed,
	// cancelled or interrupted, as its done event says, else from the
	// exit, for a producer that sends none. Verdict says why.
	End     string `json:"end,omitempty"`
	Verdict string `json:"verdict,omitempty"`
	Resume  string `json:"resume,omitempty"`
	// Kept says which steps of a stopped run keep a signal sent now, as
	// model.Run.KeptSignalsText says it.
	Kept string `json:"kept,omitempty"`
	// Changes is what the run's agents changed and read.
	Changes *events.Changes `json:"changes,omitempty"`
	// Outputs are the looprail's outputs, by name, once the run is over.
	Outputs map[string]any `json:"outputs,omitempty"`
	// Inputs holds each run's input values, by the prefix its steps show
	// under: empty for the run itself, as checks[1]/ for a looprail step's.
	Inputs map[string]map[string]any `json:"inputs,omitempty"`
	// Pause is pausing or paused while a person has the run paused.
	Pause string `json:"pause,omitempty"`
	// Controls says the page may pause, resume and kill the run, and
	// ControlNote what the page says about them.
	Controls    bool   `json:"controls,omitempty"`
	ControlNote string `json:"control_note,omitempty"`
	// Operator is the run's operator, nil while the page heard of none.
	Operator *operatorView `json:"operator,omitempty"`
	// Migrate is the offer to update the files the run ended at, once the
	// page ended with no design, nil otherwise.
	Migrate *migrateEndView `json:"migrate,omitempty"`
}

// operatorView is the run's operator as the page shows it.
type operatorView struct {
	// State is running, failed or reflected, and Error why it failed.
	State string `json:"state,omitempty"`
	Error string `json:"error,omitempty"`
	// Note is its latest note on the run itself, cut as a step's.
	Note string `json:"note,omitempty"`
	// Ask says the page may ask the operator, and have it reflect once the
	// run ended.
	Ask bool `json:"ask,omitempty"`
	// Reflecting says a reflection runs.
	Reflecting bool `json:"reflecting,omitempty"`
	// Stop says the page may stop the operator's turns.
	Stop bool `json:"stop,omitempty"`
	// Status is its latest status update, nil before the first, and
	// Statuses the earlier ones, oldest first.
	Status   *statusView  `json:"status,omitempty"`
	Statuses []statusView `json:"statuses,omitempty"`
}

// statusView is a status update of the operator, as its status event says
// it. The page says the time left from the estimate's times, as of now.
type statusView struct {
	Headline   string      `json:"headline"`
	Detail     string      `json:"detail,omitempty"`
	Worries    []string    `json:"worries,omitempty"`
	ETA        *events.ETA `json:"eta,omitempty"`
	Confidence string      `json:"confidence,omitempty"`
}

func statusOf(ev events.Operator) statusView {
	return statusView{Headline: ev.Headline, Detail: ev.Detail, Worries: ev.Worries, ETA: ev.ETA, Confidence: ev.Confidence}
}

type attemptView struct {
	Kind string `json:"kind"`
	// Loop is the engine's run of the step the attempt was, as the step's
	// Loops counts them; an item's attempts have none.
	Loop int `json:"loop,omitempty"`
	// Retry and Feedback say which retry of a person's the attempt was, and
	// what they said.
	Retry    int            `json:"retry,omitempty"`
	Feedback string         `json:"feedback,omitempty"`
	Items    []*itemView    `json:"items,omitempty"`
	Status   string         `json:"status"`
	Started  *time.Time     `json:"started,omitempty"`
	Finished *time.Time     `json:"finished,omitempty"`
	Output   string         `json:"output,omitempty"`
	Error    string         `json:"error,omitempty"`
	Outputs  map[string]any `json:"outputs,omitempty"`
	Recent   []liveLine     `json:"recent,omitempty"`
	// Outcome is a gate's, as rejected for one whose on_fail goes ahead.
	Outcome string `json:"outcome,omitempty"`
	// Labels and Lines are a for_each step's, as on stepView.
	Labels []string           `json:"labels,omitempty"`
	Lines  map[int][]liveLine `json:"lines,omitempty"`
	Begun  map[int]time.Time  `json:"begun,omitempty"`
	// StartState is the start-state.json the attempt's step event named,
	// which the page reads from content.
	StartState string `json:"start_state,omitempty"`
}

type stepView struct {
	Attempts []attemptView `json:"attempts,omitempty"`
	// Dropped is how many attempts after the first are no longer kept.
	Dropped int `json:"dropped,omitempty"`
	// Cut are the runs of the step, as Loops counts them, that started and
	// that a send-back cut short, which no attempt keeps.
	Cut  []int  `json:"cut,omitempty"`
	Name string `json:"name"`
	// Shown is Name with each looprail step's item in it named by its
	// run's title, as run-waves[wave 3]/single-ticket[#1563]/code; absent
	// when no such item has a title. The page shows it, and keys on Name.
	Shown string `json:"shown,omitempty"`
	Path  string `json:"path"`
	// LoopPath is the name with the loop of each looprail step above it,
	// and Earlier marks a step of an earlier loop of one of them, named by
	// its loop path, which no page path draws.
	LoopPath string `json:"loop_path,omitempty"`
	Earlier  bool   `json:"earlier,omitempty"`
	Kind     string `json:"kind,omitempty"`
	Status   string `json:"status"`
	Loops    int    `json:"loops"`
	// Rounds are a looprail step's loops, oldest first.
	Rounds   []roundView     `json:"rounds,omitempty"`
	Accepted bool            `json:"accepted,omitempty"`
	Error    string          `json:"error,omitempty"`
	Outcome  string          `json:"outcome,omitempty"`
	Started  *time.Time      `json:"started,omitempty"`
	Finished *time.Time      `json:"finished,omitempty"`
	Model    string          `json:"model,omitempty"`
	Input    string          `json:"input,omitempty"`
	Output   string          `json:"output,omitempty"`
	Tokens   *events.Tokens  `json:"tokens,omitempty"`
	Changes  *events.Changes `json:"changes,omitempty"`
	Files    *events.Files   `json:"files,omitempty"`
	Waiting  string          `json:"waiting,omitempty"`
	// Wait is what a wait step waits on while it waits, nil otherwise.
	Wait     *waitView      `json:"wait,omitempty"`
	Outputs  map[string]any `json:"outputs,omitempty"`
	Retry    int            `json:"retry,omitempty"`
	Feedback string         `json:"feedback,omitempty"`
	Items    []*itemView    `json:"items,omitempty"`
	Recent   []liveLine     `json:"recent,omitempty"`
	// Labels name the items of a for_each step's current loop by the values
	// of each, as JSON: whole from the list once it is known, else as the
	// item's event holds it, which may be cut short. Lines are each item's own last lines, by index, so
	// a long list keeps every item's stream where Recent keeps the step's
	// last lines only.
	Labels []string           `json:"labels,omitempty"`
	Lines  map[int][]liveLine `json:"lines,omitempty"`
	// Begun is when the logs say each item wrote its first line: no event
	// says when an item starts, so an item that wrote nothing has none.
	Begun map[int]time.Time `json:"begun,omitempty"`
	// Tools counts the tool calls the step's agents started.
	Tools int `json:"tools,omitempty"`
	// OutputLog is the output.log of a shell step's run, relative to the
	// run folder, which the page reads whole from content.
	OutputLog string `json:"output_log,omitempty"`
	// Note is the operator's latest note on the step, cut.
	Note string `json:"note,omitempty"`
	// StartState is the start-state.json of the step's run, relative to
	// the run folder, which the page reads from content.
	StartState string `json:"start_state,omitempty"`
}

// roundView is one loop of a looprail step: what front ends call it, how
// it ended, when it ran and how many for_each items it ran.
type roundView struct {
	N        int        `json:"n"`
	Name     string     `json:"name"`
	Status   string     `json:"status"`
	Started  *time.Time `json:"started,omitempty"`
	Finished *time.Time `json:"finished,omitempty"`
	Items    int        `json:"items,omitempty"`
}

type itemView struct {
	Attempts []attemptView `json:"attempts,omitempty"`
	Dropped  int           `json:"dropped,omitempty"`
	Index    int           `json:"index"`
	Label    string        `json:"label,omitempty"`
	// Title is the title the operator gave the run of a looprail step's
	// item, which names it in place of its label.
	Title    string         `json:"title,omitempty"`
	Status   string         `json:"status"`
	Error    string         `json:"error,omitempty"`
	Outcome  string         `json:"outcome,omitempty"`
	Started  *time.Time     `json:"started,omitempty"`
	Finished *time.Time     `json:"finished,omitempty"`
	Model    string         `json:"model,omitempty"`
	Output   string         `json:"output,omitempty"`
	Tokens   *events.Tokens `json:"tokens,omitempty"`
	// Outputs are what the item wrote; for a looprail step's item, what
	// its run gave back.
	Outputs map[string]any `json:"outputs,omitempty"`
	// Ended is when the item settled, set only for an item whose first
	// line the page heard, so the two time the item.
	Ended *time.Time `json:"ended,omitempty"`
	// StartState is the start-state.json of the item's run.
	StartState string `json:"start_state,omitempty"`
	// Wait is what the item of a wait step waits on while it waits.
	Wait *waitView `json:"wait,omitempty"`
}

// waitView is what a wait step, or its item, waits on: the step's
// description, the condition, as file or signal, and when it began to
// wait. No person answers it (LRP-0041). Waited, Left and Facts are the
// model's words for it at the time the view was last timed: how long it
// waited, the time left of its timeout, and what else every front end says
// of it. Signal is the step a release or a failure names, set only while
// the wait takes one (model.Wait.Signalled).
type waitView struct {
	Description string     `json:"description"`
	Until       string     `json:"until,omitempty"`
	Since       *time.Time `json:"since,omitempty"`
	Attempt     int        `json:"attempt,omitempty"`
	Attempts    int        `json:"attempts,omitempty"`
	Waited      string     `json:"waited,omitempty"`
	Left        string     `json:"left,omitempty"`
	Facts       []string   `json:"facts,omitempty"`
	Signal      string     `json:"signal,omitempty"`

	wait model.Wait
}

func waitOf(w *model.Wait, now time.Time) *waitView {
	if w == nil {
		return nil
	}
	v := &waitView{Description: w.Description, Until: w.Until, Since: w.Since, Attempt: w.Attempt, Attempts: w.Attempts, wait: *w}
	if w.Signalled() {
		v.Signal = attach.SignalPlace(w.Step, w.Item)
	}
	v.retime(now)
	return v
}

// retime words the wait's times as of now, and says whether they changed.
func (v *waitView) retime(now time.Time) bool {
	waited, left, facts := "", "", v.wait.Facts(now)
	if v.wait.Since != nil {
		waited = model.WaitTime(v.wait.Waited(now))
	}
	if d, ok := v.wait.Left(now); ok {
		left = model.WaitTime(d)
	}
	if waited == v.Waited && left == v.Left && slices.Equal(facts, v.Facts) {
		return false
	}
	v.Waited, v.Left, v.Facts = waited, left, facts
	return true
}

// retimeWaits sends again each step whose wait's words changed with the
// time, as its time left of its timeout. w.mu must be held.
func (w *Web) retimeWaits(now time.Time) {
	for _, name := range w.order {
		v := w.steps[name]
		if v == nil {
			continue
		}
		changed := v.Wait != nil && v.Wait.retime(now)
		for _, it := range v.Items {
			if it.Wait != nil && it.Wait.retime(now) {
				changed = true
			}
		}
		if changed {
			w.sendOnce("step "+name, message{Type: "step", Step: w.stepNow(name)})
		}
	}
}

type liveLine struct {
	Item *int   `json:"item,omitempty"`
	Kind string `json:"kind"`
	Text string `json:"text"`
}

type trailLine struct {
	Step string `json:"step"`
	liveLine
	// at is when the line was written, and output says it came from an
	// output.log.
	at               time.Time
	output, recorded bool
}

type limitView struct {
	Max     int `json:"max,omitempty"`
	InUse   int `json:"in_use"`
	Waiting int `json:"waiting,omitempty"`
}

// request is something the run waits for a person to answer: the offer to
// update the files, the confirmation, the inputs form, a question, or
// whether to continue from a checkpoint. Its id is
// the model's: a question's, or the kind of any other.
type request struct {
	ID       string       `json:"id"`
	Kind     string       `json:"kind"`
	Step     string       `json:"step,omitempty"`
	Path     string       `json:"path,omitempty"`
	Item     *int         `json:"item,omitempty"`
	Ask      string       `json:"ask,omitempty"`
	Fields   []field      `json:"fields,omitempty"`
	Confirm  *confirmView `json:"confirm,omitempty"`
	Migrate  *migrateView `json:"migrate,omitempty"`
	Errors   []fieldErr   `json:"errors,omitempty"`
	Dir      string       `json:"dir,omitempty"`
	Saved    *time.Time   `json:"saved,omitempty"`
	Finished []string     `json:"finished,omitempty"`
	Why      string       `json:"why,omitempty"`
	// Authorize is the sign-in form's (LRP-0046): the servers to sign in
	// to, where each stands, and the link of the one open.
	Authorize *events.Authorize `json:"authorize,omitempty"`
	// Choices and Failure are a question's.
	Choices []string        `json:"choices,omitempty"`
	Failure *events.Failure `json:"failure,omitempty"`
	// About is a question's about no step, as operator_queue, and Command
	// the command an operator_command question asks a person to run.
	About   string             `json:"about,omitempty"`
	Command *events.CommandAsk `json:"command,omitempty"`
	// Source is agent for a question a step's agent asks. The rest of these
	// describe a typed question, an agent's or a human step's with input:
	// Prompt is its ask without the text that tells a client that reads
	// only ask how to answer, QuestionKind the shape of its answer, with
	// Options, Form and Default, Attachments the files it shows, and, for
	// an agent's alone, Proposal the answer the run's operator proposes and
	// Uploads the names of the files a person sent with the answer so far.
	Source       string           `json:"source,omitempty"`
	Prompt       string           `json:"prompt,omitempty"`
	QuestionKind string           `json:"question_kind,omitempty"`
	Options      []events.Option  `json:"options,omitempty"`
	Form         []formField      `json:"form,omitempty"`
	Default      any              `json:"default,omitempty"`
	Attachments  []attachmentView `json:"attachments,omitempty"`
	Proposal     *events.Proposal `json:"proposal,omitempty"`
	Uploads      []string         `json:"uploads,omitempty"`

	// question is a typed question as askhuman checks an answer to it,
	// and attached the paths of the files it shows.
	question *askhuman.Request
	attached []string

	// errorsOf are the ids of the replies Errors answer, and inputs the
	// inputs form's fields, each with the schema the text a person types is
	// read by.
	errorsOf []string
	inputs   []formInput
	// confirmed is the confirm event the confirmation shows.
	confirmed *events.Confirm
}

// field is an input as the page draws it: its schema, which the page picks
// the control from, and the one line that says what to enter.
type field struct {
	Name        string         `json:"name"`
	Schema      map[string]any `json:"schema,omitempty"`
	Describe    string         `json:"describe"`
	Description string         `json:"description,omitempty"`
	Required    bool           `json:"required"`
	Default     string         `json:"default,omitempty"`
	Given       string         `json:"given,omitempty"`
}

// formInput is an input of the inputs form, with the schema its text is read
// by.
type formInput struct {
	name   string
	schema *schema.Schema
}

type fieldErr struct {
	Field string `json:"field"`
	Msg   string `json:"msg"`
}

// Changed takes what an event changed in the model, and sends the pages
// each message that changed with it. It makes Web an attach.Viewer.
func (w *Web) Changed(run *model.Run, c model.Change) {
	w.mu.Lock()
	defer w.mu.Unlock()
	names := c.Steps
	if c.Design || c.Session {
		names = make([]string, 0, len(run.Steps))
		for _, s := range run.Steps {
			names = append(names, s.Name)
		}
	}
	w.loops = run.Loops()
	for _, mv := range c.Moved {
		w.moved(mv)
	}
	if c.Design || c.Session {
		for _, s := range run.Earlier {
			names = append(names, s.Name)
		}
	}
	for _, name := range append(slices.Clone(names), c.Earlier...) {
		if s := run.Step(name); s != nil {
			w.changedStep(s, run)
		}
	}
	if c.Requests || c.Session {
		w.changedRequests(run)
	}
	if c.Limits {
		w.limits = limitsOf(run.Limits)
		w.broadcast(message{Type: "limits", Limits: w.limits})
	}
	if c.Operator && run.Operator != nil {
		w.changedOperator(run.Operator)
	}
	for _, key := range c.States {
		if s := run.RunState(key); s != nil {
			w.changedState(s)
		}
	}
	if len(c.States) > 0 {
		w.keepStates(run)
	}
	st := &w.view
	st.state, st.exit, st.end, st.ask, st.controls, st.session = run.State, run.Exit, run.End, run.Ask, run.Controls, run.Session
	st.idle = run.Idle()
	st.operated = st.operated || run.Ask || run.Operator != nil
	st.offered, st.migrated = run.Offered, run.Migrated
	if run.Operator != nil {
		op := *run.Operator
		// The model trims its earlier updates in place, so the page
		// keeps its own.
		op.Statuses = slices.Clone(op.Statuses)
		st.op = &op
	}
	st.run.Title, st.run.Dir, st.run.Resume, st.run.Changes, st.run.Inputs, st.run.Pause, st.run.Outputs =
		run.Title, run.Dir, run.Resume, run.Changes, run.Inputs, run.Pause, run.Outputs
	st.run.Kept = run.KeptSignalsText()
	st.run.Checkpoint = ""
	if run.Dir != "" && run.Checkpoint != "" {
		st.run.Checkpoint = filepath.Join(run.Dir, filepath.FromSlash(run.Checkpoint))
	}
	w.readRoot()
	w.waits.Observe(run, time.Now())
	if run.Design != nil && (c.Design || w.design == nil) {
		w.looprail, w.design = run.Design.Looprail, run.Design
		w.broadcast(message{Type: "design", Design: w.design})
	}
	w.refreshRun()
	w.wake(nil)
}

// readRoot reads the folder the run started in from the run's record: once
// for each run folder the reader reads, and again while the record is not
// written yet. A record that names no project leaves the page with no root,
// and it shows its paths short.
// w.mu must be held.
func (w *Web) readRoot() {
	if w.reader == nil {
		return
	}
	dir := w.reader.Dir()
	if dir == w.recordedIn {
		return
	}
	project, err := w.reader.Project()
	if errors.Is(err, content.ErrGone) {
		return
	}
	w.recorded, w.recordedIn = project, dir
}

// refreshRun builds the run's view and sends it when it changed. w.mu must
// be held.
func (w *Web) refreshRun() {
	st := &w.view
	r := st.run
	r.Looprail, r.Root = w.looprail, w.recorded
	// A run says starting until it runs, as before its design while it
	// offers to update its files, and running after, until it is over: the
	// page takes done for the end, which waits for the done event.
	r.State, r.Exit, r.End, r.Verdict = events.RunRunning, nil, "", ""
	if st.state == "" || st.state == events.RunStarting {
		r.State = events.RunStarting
	}
	r.Idle = r.State == events.RunRunning && st.idle && !w.over
	r.Controls = st.controls && !w.over
	r.ControlNote = ""
	if w.resume != "" {
		r.Resume = w.resume
	}
	if w.over {
		r.State, r.Exit, r.Verdict, r.Pause = events.RunDone, w.exit, w.verdict, ""
		if w.exit != nil {
			r.End = events.EndOf(st.end, w.exit)
			r.Verdict = verdict(*w.exit, r.End)
		}
	}
	// A run that ended at the offer to update its files, with no design,
	// tells a page that opens after its end what the note says.
	r.Migrate = nil
	if w.over && st.offered != nil && w.design == nil {
		r.Migrate = migrateEndOf(st.offered, st.migrated, r.End)
	}
	if w.titled != nil {
		r.Title = *w.titled
	}
	r.Retitle = w.mayRetitle()
	if st.op != nil || st.ask {
		o := &operatorView{State: model.OperatorRunning, Reflecting: w.reflecting != nil}
		if st.op != nil {
			o.State, o.Error, o.Note = st.op.State, st.op.Error, st.op.Note
			if st.op.Status != nil {
				latest := statusOf(*st.op.Status)
				o.Status = &latest
			}
			for _, ev := range st.op.Statuses {
				o.Statuses = append(o.Statuses, statusOf(ev))
			}
		}
		live := !w.over && st.state != events.RunDone
		o.Ask = live && st.ask || !live && st.exit != nil && st.operated && (w.after.Reflect != nil || w.after.Ask != nil) && (!w.over || w.exit != nil)
		o.Stop = live && st.ask
		r.Operator = o
	} else {
		r.Operator = nil
	}
	st.run = r
	w.sendOnce("run", message{Type: "run", Run: &st.run})
	close(w.redrawn)
	w.redrawn = make(chan struct{})
}

// sendOnce sends m unless the message last sent about key was the same.
// w.mu must be held.
func (w *Web) sendOnce(key string, m message) {
	b, err := json.Marshal(m)
	if err != nil || w.sent[key] == string(b) {
		return
	}
	w.sent[key] = string(b)
	w.sendRaw(b)
}

// changedStep builds the view of the step s, keeping what the logs said of
// it in step with the model, and sends it when it changed. w.mu must be
// held.
func (w *Web) changedStep(s *model.Step, run *model.Run) {
	ls := w.liveOf(s.Name)
	if s.Finished != nil && model.Settled(s.Status) {
		w.settleOutput(ls, s.Name, nil, s.Started, *s.Finished)
	}
	for _, it := range s.Items {
		if it.Finished != nil && model.Settled(it.Status) {
			i := it.Index
			w.settleOutput(ls, s.Name, &i, it.Started, *it.Finished)
		}
	}
	if d := s.Decision; d != "" {
		key := strconv.Itoa(len(s.Attempts)+s.Dropped) + "|" + d
		if ls.decided != key {
			ls.decided = key
			w.line(ls, s.Name, nil, live.Decision, d, decidedAt(s))
		}
	}
	w.outputLogs[outputKey(s.Name, nil)] = s.OutputLog
	for _, it := range s.Items {
		i := it.Index
		w.outputLogs[outputKey(s.Name, &i)] = it.OutputLog
	}
	w.namedStartStates(s)
	v := stepOf(s, run)
	v.Labels = run.ItemLabels(s, v.Labels)
	w.times[s.Name] = timesOf(s)
	ls.fill(v, w.times[s.Name])
	if _, ok := w.steps[s.Name]; !ok {
		w.order = append(w.order, s.Name)
	}
	w.steps[s.Name] = v
	if w.sent["note "+s.Name] != s.Note {
		w.sent["note "+s.Name] = s.Note
		if s.Note != "" {
			w.broadcast(message{Type: "note", Name: s.Name, Note: s.Note})
		}
	}
	w.sendOnce("step "+s.Name, message{Type: "step", Step: v})
}

// decidedAt is when the run decided what the step s's Decision says: as
// its run started, for one that runs again, else as it ended.
func decidedAt(s *model.Step) time.Time {
	switch {
	case s.Status == model.Running && s.Started != nil:
		return *s.Started
	case s.Finished != nil:
		return *s.Finished
	}
	return time.Now().UTC()
}

// stepOf is the page's view of the step s of run, but for its lines,
// which liveStep.fill gives it.
func stepOf(s *model.Step, run *model.Run) *stepView {
	v := &stepView{Dropped: s.Dropped, Cut: slices.Clone(s.Cut), Name: s.Name, Path: s.Path, Kind: s.Kind, Status: s.Status,
		Loops: s.Loops, Accepted: s.Accepted != nil && *s.Accepted, Error: s.Error, Outcome: s.Outcome, Started: s.Started,
		Finished: s.Finished, Model: s.Model, Input: s.Input, Output: s.Output, Tokens: s.Tokens, Changes: s.Changes,
		Files: s.Files, Waiting: s.Waiting, Outputs: s.Outputs, Retry: s.Retry, Feedback: s.Feedback, Tools: s.Tools, Note: s.Note,
		OutputLog: s.OutputLog, StartState: s.StartState}
	v.LoopPath, v.Earlier = s.LoopPath, s.Earlier
	if shown := run.ShownName(s.Name); shown != s.Name {
		v.Shown = shown
	}
	for _, r := range s.Rounds {
		v.Rounds = append(v.Rounds, roundView{N: r.N, Name: model.LoopName(r.N), Status: r.Status, Started: r.Started, Finished: r.Finished, Items: r.Items})
	}
	v.Items = itemsOf(s.Items)
	v.Labels = labelsOf(s.Items)
	now := time.Now()
	v.Wait = waitOf(run.WaitOf(s.Name, nil), now)
	for _, it := range v.Items {
		it.Wait = waitOf(run.WaitOf(s.Name, &it.Index), now)
	}
	for _, a := range s.Attempts {
		v.Attempts = append(v.Attempts, attemptView{Kind: a.Kind, Loop: a.Loop, Retry: a.Retry, Feedback: a.Feedback, Status: a.Status,
			Started: a.Started, Finished: a.Finished, Output: a.Output, Error: a.Error, Outputs: a.Outputs, Outcome: a.Outcome,
			Items: itemsOf(a.Items), Labels: labelsOf(a.Items), StartState: a.StartState})
	}
	return v
}

// stepNow is the view of the step name with the lines the logs gave since
// it last changed. w.mu must be held.
func (w *Web) stepNow(name string) *stepView {
	v := w.steps[name]
	if ls := w.live[name]; ls != nil {
		ls.fill(v, w.times[name])
	}
	return v
}

// itemsOf are the page's views of a step's items.
func itemsOf(items []*model.Item) []*itemView {
	if len(items) == 0 {
		return nil
	}
	out := make([]*itemView, 0, len(items))
	for _, it := range items {
		v := &itemView{Dropped: it.Dropped, Index: it.Index, Label: it.Label, Title: it.Title, Status: it.Status, Error: it.Error, Outcome: it.Outcome,
			Started: it.Started, Finished: it.Finished, Model: it.Model, Output: it.Output, Tokens: it.Tokens, Outputs: it.Outputs,
			StartState: it.StartState}
		for _, a := range it.Attempts {
			v.Attempts = append(v.Attempts, attemptView{Kind: a.Kind, Status: a.Status, Started: a.Started, Finished: a.Finished,
				Output: a.Output, Error: a.Error, Outputs: a.Outputs, StartState: a.StartState})
		}
		out = append(out, v)
	}
	return out
}

// labelsOf names a for_each step's items by their values, as JSON, by
// index: those the events named so far.
func labelsOf(items []*model.Item) []string {
	var out []string
	for _, it := range items {
		if it.Label == "" {
			continue
		}
		for len(out) <= it.Index {
			out = append(out, "")
		}
		out[it.Index] = it.Label
	}
	return out
}

// changedRequests sends each request that opened or changed, and closes
// each that is no longer open. w.mu must be held.
func (w *Web) changedRequests(run *model.Run) {
	next := make([]*request, 0, len(run.Requests))
	open := map[string]bool{}
	for _, r := range run.Requests {
		v := w.requestOf(r)
		open[v.ID] = true
		next = append(next, v)
		w.sendOnce("request "+v.ID, message{Type: "request", Request: v})
	}
	for _, r := range w.requests {
		if !open[r.ID] {
			delete(w.sent, "request "+r.ID)
			delete(w.uploads, r.ID)
			delete(w.uploadBytes, r.ID)
			delete(w.answering, r.ID)
			w.broadcast(message{Type: "closed", ID: r.ID})
		}
	}
	w.requests = next
}

// requestOf is the page's view of the model's request r. w.mu must be
// held.
func (w *Web) requestOf(r *model.Request) *request {
	v := &request{ID: r.ID, Kind: r.Kind, Step: r.Step, Path: r.Path, Item: r.Item, Ask: r.Ask, Choices: r.Choices, Failure: r.Failure, About: r.About, Command: r.Command,
		Dir: r.Dir, Saved: r.Saved, Finished: r.Finished, Why: r.Why, Authorize: r.Authorize}
	if r.Kind == model.KindMigrate && r.Migrate != nil {
		migrateOf(v, r)
		return v
	}
	if r.Kind == model.KindConfirm {
		w.confirmOf(v, r)
		return v
	}
	if r.Kind == model.KindQuestion && r.Failure == nil && typed(r.Source, r.QuestionKind) {
		w.askedOf(v, r)
		return v
	}
	if r.Kind != model.KindInputs {
		return v
	}
	for _, f := range r.Fields {
		v.Fields = append(v.Fields, w.fieldOf(f))
		v.inputs = append(v.inputs, formInput{name: f.Name, schema: confirm.FieldSchema(f.Schema)})
	}
	for _, e := range r.Errors {
		v.Errors = append(v.Errors, fieldErr{Field: e.Field, Msg: e.Message})
		v.errorsOf = append(v.errorsOf, e.Reply)
	}
	return v
}

// fieldOf is the inputs form's field for the input f, as the inputs event
// declares it, with what the invocation gave. w.mu must be held.
func (w *Web) fieldOf(f events.Field) field {
	out := field{Name: f.Name, Schema: f.Schema, Describe: confirm.FieldSchema(f.Schema).Describe(), Description: f.Description, Required: f.Default == nil}
	if f.Default != nil {
		out.Default = confirm.ValueText(f.Default)
	}
	if v, ok := w.given[f.Name]; ok && v != nil {
		out.Given = confirm.ValueText(v)
	}
	return out
}

func limitsOf(limits map[string]events.Limit) map[string]limitView {
	out := make(map[string]limitView, len(limits))
	for k, l := range limits {
		v := limitView{Max: l.Max, InUse: l.InUse}
		if l.Waiting != nil {
			v.Waiting = *l.Waiting
		}
		out[k] = v
	}
	return out
}
