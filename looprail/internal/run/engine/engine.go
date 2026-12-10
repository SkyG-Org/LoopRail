// Package engine runs a validated looprail. It owns which step runs next,
// the state transitions and the result. What a step does lives in a Runner
// per kind, and anything that needs a person goes through Attention.
package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/tmpdirs"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/tmpl"
)

const (
	Pending = "pending"
	Running = "running"
	Passed  = "passed"
	Failed  = "failed"
	Skipped = "skipped"
)

// ItemState is one item of a for_each step.
type ItemState struct {
	Index   int            `json:"index"`
	Status  string         `json:"status"`
	Outputs map[string]any `json:"outputs,omitempty"`
	Error   string         `json:"error,omitempty"`
	Outcome string         `json:"outcome,omitempty"`
	// Log, OutputLog and StartState are where the item's run keeps its
	// records, its output and the state it started with, as on Event. They
	// are empty for an item that did not run in this invocation.
	Log        string `json:"-"`
	OutputLog  string `json:"-"`
	StartState string `json:"-"`
}

// Limited is the outcome of a step that failed because its harness hit a
// usage or rate limit. It is not a crash, so on_fail does not loop on it.
const Limited = "limited"

// Rejected is the outcome of a gate whose verdict or exit was not accepted,
// which tells it apart from a gate that crashed. A gate whose on_fail names
// a step downstream of it then counts as passed, with accepted false, so
// that step and those before it run.
const Rejected = "rejected"

// TimedOut is the outcome of a wait step whose last attempt failed as its
// timeout ran out, which tells it apart from one whose condition reported a
// failure (LRP-0041).
const TimedOut = "timed_out"

// StepState is the engine's record of one step. It is what the todo shows.
type StepState struct {
	Name     string         `json:"name"`
	Kind     string         `json:"kind"`
	Status   string         `json:"status"`
	Loops    int            `json:"loops"`
	Accepted bool           `json:"accepted"`
	Outputs  map[string]any `json:"outputs,omitempty"`
	// Entries are a for_each step's outputs: one per item, holding the
	// item's fields and the outputs the step added.
	Entries []any       `json:"entries,omitempty"`
	Items   []ItemState `json:"items,omitempty"`
	// Each is the list a for_each step's current loop runs over.
	Each  []any  `json:"-"`
	Error string `json:"error,omitempty"`
	// Outcome tells a failure apart from a crash, as Limited does.
	Outcome string `json:"outcome,omitempty"`
	// Usage is what the harness reported, a lower bound.
	Usage any `json:"usage,omitempty"`
	// Returns counts how often on_fail sent this step back.
	Returns int `json:"returns,omitempty"`
	// Rejections counts how often this gate's verdict or exit was not
	// accepted in this invocation: a continued run starts it at zero, and a
	// gate that crashed adds none.
	Rejections int `json:"-"`
	// Failover says how a failure was handled when on_fail did not apply.
	Failover string `json:"failover,omitempty"`
	// Retry counts the times a person answered a failure of the step's
	// current loop with retry, and Feedback is what the latest said.
	Retry    int    `json:"retry,omitempty"`
	Feedback string `json:"feedback,omitempty"`
	// Started and Finished bracket the step's current run; Finished is set
	// once it ends, so the elapsed time of a running step is until now.
	Started  *time.Time `json:"started,omitempty"`
	Finished *time.Time `json:"finished,omitempty"`
	// Model is the harness and model an agent step runs, Brief the absolute
	// path of its brief, and Input and Output one-line summaries of what
	// the step is given and what it produced.
	Model  string `json:"model,omitempty"`
	Brief  string `json:"brief,omitempty"`
	Input  string `json:"input,omitempty"`
	Output string `json:"output,omitempty"`
	// Tokens is what the step's agents spent, over all its loops.
	Tokens *Tokens `json:"tokens,omitempty"`
	// Changes is what the step's agents changed and read, over all its
	// loops.
	Changes *Changes `json:"changes,omitempty"`
	// Files lists what the step's agents read and edited and the commands
	// the step ran, over all its loops.
	Files *Files `json:"files,omitempty"`
	// Waiting says what a running agent step waits for after its turn
	// ended, such as "2 background tasks: looprail-dev test, sleep 60", and is
	// empty otherwise.
	Waiting string `json:"waiting,omitempty"`
	// Session says why the step's named agent got a new session in place of
	// the live one it shares, and is empty otherwise.
	Session string `json:"session,omitempty"`
}

// Tokens is what agents spent. In and Out count the turns that ended: In
// holds every input token, cached ones included. Context is the size of the
// context of the turns still running, the only figure a harness reports
// before a turn ends. Unknown is set when a turn was cut off and its harness
// did not report what it spent: In and Out then leave that turn out.
type Tokens struct {
	In      int  `json:"in"`
	Out     int  `json:"out"`
	Context int  `json:"context,omitempty"`
	Unknown bool `json:"unknown,omitempty"`
}

// Add returns the sum of t and o.
func (t Tokens) Add(o Tokens) Tokens {
	return Tokens{In: t.In + o.In, Out: t.Out + o.Out, Context: t.Context + o.Context, Unknown: t.Unknown || o.Unknown}
}

// String is the tokens as a table shows them: "120.4k in / 6.1k out", with
// ", 45.2k context" while a turn runs, or "-" for none. A cut-off turn's
// unknown spend reads "unknown (cut off)" alone, or " + unknown" after the
// figures.
func (t *Tokens) String() string {
	if t == nil {
		return "-"
	}
	return FormatTokens(t.In, t.Out, t.Context, t.Unknown)
}

// FormatTokens writes tokens as Tokens.String does, for the front ends that
// keep tokens in a type of their own.
func FormatTokens(in, out, context int, unknown bool) string {
	var parts []string
	switch {
	case in > 0 || out > 0:
		spent := CountTokens(in) + " in / " + CountTokens(out) + " out"
		if unknown {
			spent += " + unknown"
		}
		parts = append(parts, spent)
	case unknown:
		parts = append(parts, "unknown (cut off)")
	}
	if context > 0 {
		parts = append(parts, CountTokens(context)+" context")
	}
	if len(parts) == 0 {
		return "-"
	}
	return strings.Join(parts, ", ")
}

// CountTokens writes a token count short: 850, 12.3k, 1.24M.
func CountTokens(n int) string {
	switch {
	case n < 1000:
		return strconv.Itoa(n)
	case n < 1_000_000:
		return strconv.FormatFloat(float64(n)/1000, 'f', 1, 64) + "k"
	}
	return strconv.FormatFloat(float64(n)/1_000_000, 'f', 2, 64) + "M"
}

// TotalTokens adds up the steps' tokens, nil when none spent any.
func TotalTokens(steps []StepState) *Tokens {
	var sum *Tokens
	for _, s := range steps {
		if s.Tokens != nil {
			if sum == nil {
				sum = &Tokens{}
			}
			*sum = sum.Add(*s.Tokens)
		}
	}
	return sum
}

// Spend is what one agent session reports: the context of its running turn
// and Window, the size of the model's whole context window when the harness
// says it, or, with Ended set, the input and output of a turn that ended.
// Unknown marks an ended turn that was cut off with its spend unreported, so
// In and Out leave it out.
type Spend struct {
	In, Out, Context int
	Window           int
	Ended            bool
	Unknown          bool
}

// Event is one change of a step's state, or of one of its items when Item
// is set.
type Event struct {
	Step     string
	Kind     string
	Status   string
	Loops    int
	Accepted bool
	Error    string
	Outcome  string
	Item     *int
	Started  *time.Time
	Finished *time.Time
	Model    string
	Brief    string
	Input    string
	Output   string
	Tokens   *Tokens
	Changes  *Changes
	// Files is the step's Files, set when they changed since the step's
	// last event and when its status changed; nil keeps what the last
	// event that carried them said.
	Files *Files
	// Run is what the whole run's agents changed and read so far, those of
	// its looprail steps included.
	Run     *Changes
	Waiting string
	// Retry is which retry of its loop the step runs, 0 for none, and
	// Feedback what the person who asked for it said.
	Retry    int
	Feedback string
	Session  string
	// Log is the folder of the log records of the step's latest run, or of
	// the item's, relative to the run folder. It is empty for a step that
	// did not run in this invocation, and on the events of a for_each step
	// itself, whose items each have their own.
	Log string
	// OutputLog is the OutputLog of a shell or shell-gate step's latest
	// run, or of the item's, relative to the run folder, and empty for
	// any other step.
	OutputLog string
	// StartState is the StartStateFile of the step's latest run, or of the
	// item's, relative to the run folder, set where Log is for a file that
	// declares [state], and empty otherwise.
	StartState string
	// LoopPath is set on a step of a looprail step's run: Step with the
	// loop of each looprail step above it, as w@3[0]/ci for w[0]/ci.
	LoopPath string
}

// OutputLog is the file in the folder of a shell or shell-gate step's run
// that holds the output of all the commands it ran, appended as they write.
// A wait step on until.command keeps one too.
const OutputLog = "output.log"

// WritesOutputLog says the runs of s keep an OutputLog: s is a shell or a
// shell-gate step, or a wait step on until.command.
func WritesOutputLog(s *spec.Step) bool {
	return s.Kind == spec.KindShell || s.Kind == spec.KindShellGate || s.Kind == spec.KindWait && s.Until.Condition() == spec.UntilCommand
}

// Observer hears every change, with a copy of all step states after it.
type Observer interface {
	Changed(Event, []StepState)
}

// LiveKind says what a live line is: an agent's thinking, what an agent
// says, a line a command wrote, the command a shell step starts, a tool
// call of an agent starting or ending, or a file a finished tool call wrote
// or read, its path on the first line and the start of its text after.
type LiveKind string

const (
	LiveThought LiveKind = "thought"
	LiveMessage LiveKind = "message"
	LiveLog     LiveKind = "log"
	LiveCommand LiveKind = "command"
	LiveTool    LiveKind = "tool"
	LiveFile    LiveKind = "file"
)

// LiveOf is the live line a log record stands for, false for a record that
// stands for none. The kinds show the calls and results they log through
// it, and a page that follows a run from its folder reads its live lines
// from the records through it, so the two cannot drift. A file record holds
// only the path, which is the first line of a file's live line.
func LiveOf(r logs.Record) (LiveKind, string, bool) {
	switch r.Kind {
	case logs.KindThought:
		return LiveThought, r.Text, true
	case logs.KindMessage:
		return LiveMessage, r.Text, true
	case logs.KindCall:
		if r.Source == logs.SourceAgent {
			return LiveTool, "call: " + r.Text, true
		}
		return LiveCommand, r.Text, true
	case logs.KindResult:
		if r.Source == logs.SourceAgent {
			return LiveTool, logs.ResultText(r), true
		}
	case logs.KindOutput, logs.KindStderr:
		return LiveLog, r.Text, true
	case logs.KindFile:
		return LiveFile, r.Text, true
	}
	return "", "", false
}

// Hear shows the live line the log entry e stands for, as LiveOf maps it,
// through the task's hook for its kind. The record is the one the task's
// log writes, its text and data hidden as there, so a failed tool call's
// error reaches the hook as the log holds it. A unit's log lines go to
// Output and a file's text, with its excerpt, to FileText, so neither is
// heard here.
func (t *Task) Hear(e logs.Entry) {
	kind, text, ok := LiveOf(t.Log.Record(e))
	if !ok {
		return
	}
	var hook func(string)
	switch kind {
	case LiveThought:
		hook = t.Thought
	case LiveMessage:
		hook = t.Message
	case LiveCommand:
		hook = t.Command
	case LiveTool:
		hook = t.Tool
	}
	if hook != nil {
		hook(text)
	}
}

// LiveObserver is an Observer that also hears what a running unit does as it
// does it. Thought and message text comes in raw chunks; log, command and
// tool text a line at a time, and file text a file at a time. Live must not block. None of it is part of an Event.
type LiveObserver interface {
	Live(step string, item *int, kind LiveKind, text string)
}

// The actions a failure may offer a person, in this order. Feedback and ask
// are offered only when a gate fails and the named agent of its on_fail
// target, or its own, has a live session: feedback tells that session what
// the person says and runs the gate again, and ask asks it and asks the
// person again with its reply.
const (
	ActionRetry    = "retry"
	ActionSkip     = "skip"
	ActionStop     = "stop"
	ActionFeedback = "feedback"
	ActionAsk      = "ask"
	// ActionDecline answers an agent's question by leaving it to the
	// agent, whether or not its choices list it.
	ActionDecline = "decline"
)

// FailureChoices are the actions a failed step offers while it has retries
// left, and FinalChoices those it offers once they are spent. Retry and
// feedback spend a retry.
var (
	FailureChoices = []string{ActionRetry, ActionSkip, ActionStop}
	FinalChoices   = []string{ActionSkip, ActionStop}
)

// Retry is a person's answer to run a failed step again: the failure it
// answers, and what the person says about it. Limited marks a failure that
// hit a usage limit, whose named agent tries its last limited row again.
type Retry struct {
	Error    string
	Summary  string
	Feedback string
	Limited  bool
}

type Question struct {
	Step string
	Item *int
	Ask  string
	// Choices are the actions an answer may name: a failure's, or those a
	// human step declares.
	Choices []string
	// Failure is set when the question is about a failed step.
	Failure *Failure
	// About says what a question about no step is about, such as
	// AboutOperatorQueue, and is empty for a step's question. Command is
	// the command an AboutOperatorCommand question asks a person to run.
	About   string
	Command *CommandAsk

	// Source is SourceAgent for a question a step's agent asks, and empty
	// for a failure's, a human step's or the operator's.
	Source string
	// Kind is the shape of the answer a typed question wants, one of the
	// Question* kinds: an agent's, or a human step's with input. It comes
	// with Options for a choice, Schema for a form, Default for the answer an
	// empty reply takes and Attachments for the files it shows. Ask and
	// Choices stay filled, for a front end that reads only those. Prompt is
	// the prompt as asked, without the answer instructions and options Ask
	// adds to it.
	Prompt      string
	Kind        string
	Options     []Option
	Schema      json.RawMessage
	Default     any
	Attachments []Attachment
	// Proposal is the answer the run's operator proposes. It proposes; a
	// person decides.
	Proposal *Proposal

	// Check, when set, says what is wrong with an answer before the front
	// end takes it: the front end refuses the answer, as a *BadAnswer
	// says, and the question still waits.
	Check func(Answer) error
	// Sent, when set, hears the id the front end sent the question under.
	Sent func(id string)
	// Hide, when set, hides secrets in each text of the answer that the
	// run record writes.
	Hide func(string) string
}

// SourceAgent is the Source of a question a step's agent asks.
const SourceAgent = "agent"

// Typed tells whether q wants an answer of a kind: a step's agent's
// question, or a human step's with input. A typed question takes values,
// and its Check says whether an answer fits. Only an agent's question
// takes decline and files, and gets the operator's proposal.
func (q Question) Typed() bool {
	return q.Kind != "" || q.Source == SourceAgent
}

// The kinds of an agent's question.
const (
	QuestionText        = "text"
	QuestionConfirm     = "confirm"
	QuestionChoice      = "choice"
	QuestionMultiChoice = "multi_choice"
	QuestionForm        = "form"
)

// Option is one option of a choice or multi_choice question.
type Option struct {
	ID          string `json:"id"`
	Label       string `json:"label,omitempty"`
	Description string `json:"description,omitempty"`
	Group       string `json:"group,omitempty"`
	Selected    bool   `json:"selected,omitempty"`
}

// Attachment is a file a question shows: its path, a label, its size in
// bytes and its media type.
type Attachment struct {
	Path  string `json:"path"`
	Label string `json:"label,omitempty"`
	Size  int64  `json:"size,omitempty"`
	Type  string `json:"type,omitempty"`
}

// Proposal is the answer the run's operator proposes to an agent's
// question: a value in the question's kind, a text note, and what it rests
// on.
type Proposal struct {
	Value    any    `json:"value,omitempty"`
	Text     string `json:"text,omitempty"`
	Evidence string `json:"evidence,omitempty"`
}

// BadAnswer is an answer a question's Check refuses: Field names what is
// wrong in it, as values or values.<form field>, and Msg why.
type BadAnswer struct {
	Field string
	Msg   string
}

func (e *BadAnswer) Error() string { return e.Msg }

// NobodyError is the error an Attention returns when the run has nobody to
// ask a question: it names the step, the item and the question.
type NobodyError struct {
	Step string
	Item *int
	Ask  string
}

func (e *NobodyError) Error() string {
	step := e.Step
	if e.Item != nil {
		step = fmt.Sprintf("%s[%d]", step, *e.Item)
	}
	return fmt.Sprintf("step %s asks a person, and nobody can be asked: %s", step, e.Ask)
}

// AboutOperatorQueue is the About of the question a run's operator asks
// once the run ended while it still had turns queued: whether to finish
// them, OperatorFinish, or close the run, OperatorClose.
const AboutOperatorQueue = "operator_queue"

// The choices of the AboutOperatorQueue question.
const (
	OperatorFinish = "finish"
	OperatorClose  = "close"
)

// AboutOperatorCommand is the About of the question a run's operator asks
// when it asks a person to run a command, which it cannot run itself:
// run it, CommandRun, run the answer's text in its place, CommandRunEdited,
// or run nothing, CommandDecline.
const AboutOperatorCommand = "operator_command"

// The choices of the AboutOperatorCommand question.
const (
	CommandRun       = "run"
	CommandRunEdited = "run_edited"
	CommandDecline   = "decline"
)

// CommandAsk is the command an AboutOperatorCommand question asks a person
// to run: its text, the folder it runs in, and why the operator asks.
type CommandAsk struct {
	Run string
	Cwd string
	Why string
}

// Failure is what a failed step left, for the person who decides what
// happens next.
type Failure struct {
	// Error is the step's error, without the output tail.
	Error string `json:"error"`
	// Output is the end of the failed command's output.
	Output string `json:"output,omitempty"`
	// Log is the absolute path of the failed step run's log folder,
	// logs/<session>/<step>~<loop>[~<item>]/, whose output records hold the
	// failed command's whole output.
	Log string `json:"log,omitempty"`
	// Summary says in at most four sentences what failed and the likely
	// cause, as the live session of an agent that saw the work wrote it,
	// LimitedSummary for a usage limit, or NoSummary when the session gave
	// none in time. It is empty when no live session saw the work.
	Summary string `json:"summary,omitempty"`
	// Reply is what the agent's live session answered the person's last
	// ask.
	Reply string `json:"reply,omitempty"`
	// SessionError says why the last ask or feedback to the agent's live
	// session, or the fix before a retry, failed or timed out.
	SessionError string `json:"session_error,omitempty"`
	// Operator is the operator's response once it investigated, nil before
	// and with no operator.
	Operator *OperatorResponse `json:"operator,omitempty"`
	// FixFailed is the fix step that last failed for this failure, which
	// the operator investigates the failure again with. It is nil before.
	FixFailed *FailedFix `json:"-"`
}

// Answer is a person's answer: one of the question's choices, or text, or
// both. An answer with no action is a plain text answer, as older clients
// send. Values is the JSON value an answer to an agent's question gives,
// decoded, Files the paths of the files it gives, and Declined marks the
// action decline: the person leaves it to the agent.
type Answer struct {
	Action   string
	Text     string
	Values   any
	Files    []string
	Declined bool
}

// Value is what the answer says: its action, or its text when it names
// none.
func (a Answer) Value() string {
	if a.Action != "" {
		return a.Action
	}
	return a.Text
}

// Stops reports whether the answer stops the run.
func (a Answer) Stops() bool {
	if a.Action != "" {
		return IsStop(a.Action)
	}
	return IsStop(a.Text)
}

// Attention asks a person a question and returns the answer. Each failed
// step asks from a goroutine of its own, so steps that fail at once call Ask
// at once.
type Attention interface {
	Ask(context.Context, Question) (Answer, error)
}

// CommandError is a shell command that failed: its error, the end of its
// output, and the step run's log folder, whose output records hold all of
// it. Its message is the error and the output's end. The log folder is an
// absolute path, so it stays out of the message, which a step's error, the
// checkpoint and the question show, and only Failure.Log carries it.
type CommandError struct {
	Msg    string
	Output string
	Log    string
}

func (e *CommandError) Error() string {
	if e.Output == "" {
		return e.Msg
	}
	return e.Msg + "\n" + strings.TrimRight(e.Output, "\n")
}

// loggedError is the error of a failed unit, such as an agent step's, that
// named no log folder of its own, with the step run's log folder beside
// it. Its message is err's, unchanged.
type loggedError struct {
	err error
	log string
}

func (e *loggedError) Error() string { return e.err.Error() }
func (e *loggedError) Unwrap() error { return e.err }

// withLog is err with dir as its log folder, unless err is nil, dir is
// empty or a CommandError inside err already names one.
func withLog(err error, dir string) error {
	var ce *CommandError
	if err == nil || dir == "" || (errors.As(err, &ce) && ce.Log != "") {
		return err
	}
	return &loggedError{err: err, log: dir}
}

// FailureOf is what err says about a failed step, with the output tail and
// log of a CommandError inside it as fields of their own. A failure with no
// CommandError log, such as an agent step's, takes the log folder the
// engine gave its error.
func FailureOf(err error) *Failure {
	f := &Failure{Error: err.Error()}
	var ce *CommandError
	if errors.As(err, &ce) {
		f.Error = strings.Replace(f.Error, ce.Error(), ce.Msg, 1)
		f.Output, f.Log = ce.Output, ce.Log
	}
	var le *loggedError
	if f.Log == "" && errors.As(err, &le) {
		f.Log = le.log
	}
	return f
}

// Task is one unit of work handed to a Runner: a step, or one item of a
// for_each step.
type Task struct {
	Step *spec.Step
	File *spec.File
	// Item is the current for_each item, when HasItem is set.
	Item    any
	Index   int
	HasItem bool
	// Loop is the step's loop the unit runs in, as Loops counts them.
	Loop  int
	Scope tmpl.Resolver
	// State is the unit's hold on the run's state, which Scope reads its
	// state references through. It is nil for a unit outside the steps.
	State *State
	// Dir is this unit's folder in the run folder, already created.
	Dir    string
	RunDir string
	Cwd    string
	// Output receives the output of commands the step runs.
	Output    io.Writer
	Attention Attention
	// Signals is the run's entry point for signals, which a wait step on
	// until.signal waits on. It may be nil.
	Signals *Signals
	// Done lists the shell commands a checkpoint says already exited 0, and
	// Prefill is the outputs file they left.
	Done    []int
	Prefill string
	// CommandDone records that command i exited 0 and left outputs, and
	// CommandsReset forgets every command recorded so, when a retry starts
	// the commands again from a fresh outputs file. Either may be nil.
	CommandDone   func(i int, outputs string)
	CommandsReset func()
	// Spent reports the tokens an agent spends. It may be nil.
	Spent func(Spend)
	// Changed reports each finished tool call of an agent that changed or
	// read files. It may be nil.
	Changed func(Change)
	// Thought hears the agent's thinking and Message what it says, both as
	// they stream, and Command each command a shell step starts. Any of them
	// may be nil.
	Thought func(string)
	Message func(string)
	Command func(string)
	// Tool hears each tool call of an agent start and end, and FileText each
	// file a finished call wrote or read. Either may be nil.
	Tool     func(string)
	FileText func(string)
	// Waiting sets what the unit waits for, as StepState.Waiting says it, or
	// clears it with "". It may be nil.
	Waiting func(string)
	// LiveModel sets the harness and model the unit's session runs on, as
	// StepState.Model says it, once the session is live. It may be nil.
	LiveModel func(string)
	// Retry is set when a person answered the step's failure with retry.
	Retry *Retry
	// Resume is set when the unit runs again in the loop and retry the
	// checkpoint a run continues left active, so a looprail step's child
	// continues from its own checkpoint. It is never set with Retry.
	Resume bool
	// SummaryWait is how long an agent step that fails may take, in its own
	// session before it closes, to summarise the failure for the person the
	// engine will ask about it. Zero asks for no summary.
	SummaryWait time.Duration
	// Session is the unit's hold on the session of its named agent, nil for
	// a step with none.
	Session *Lease
	// Tmpdirs are the temp folders the step sees, which a looprail step hands
	// on to the run it runs.
	Tmpdirs *tmpdirs.Set
	// Slot waits for a slot of a limit key and returns the function that
	// gives it back, for a step that takes its slot as it runs, such as a
	// decision-model step taking that of each llm row it tries. It may be
	// nil.
	Slot func(ctx context.Context, key string) (func(), error)
	// Pool and Within are the run's, for a looprail step to hand on.
	Pool   *Pool
	Within []Place
	// Log writes the unit's records, into logs/<session>/<step>~<loop>/ of
	// the run folder, or <step>~<loop>~<item>/ for a for_each item. A retry
	// and a failover of the loop write there too. The engine closes it when
	// the unit ends.
	Log *logs.Writer
}

type Result struct {
	Outputs  map[string]any
	Accepted bool
	Err      error
	// Limited marks Err as a usage limit refusal rather than a crash.
	Limited bool
	// Rejected marks Err as a gate's verdict or exit that was not accepted,
	// rather than a crash.
	Rejected bool
	Usage    any
	// Stop ends the run at this step, with no on_fail or failover.
	Stop bool
	// Summary is what the step's agent said about its failure, when the
	// task asked for it with SummaryWait.
	Summary string
	// TimedOut marks Err as a wait step's timeout, rather than a failure
	// its condition reported.
	TimedOut bool
}

// Runner does the work of one kind of step.
type Runner interface {
	Run(context.Context, *Task) Result
}

// FailoverRunner is a Runner that can take over a failed step, for
// failover = "agent".
type FailoverRunner interface {
	Failover(ctx context.Context, t *Task, failure error) Result
}

type Engine struct {
	File *spec.File
	// Inputs holds the static and derived inputs.
	Inputs    map[string]any
	Runners   map[string]Runner
	Attention Attention
	// Limits maps a limit key to its max_parallel. A missing key has no cap.
	Limits   map[string]int
	Observer Observer
	RunDir   string
	Output   io.Writer
	// Resume is the checkpoint a run continues: what it marks finished is
	// not run again. Nil starts from the first step.
	Resume *Checkpoint
	// Checkpoints keeps the checkpoint as units of work finish.
	Checkpoints CheckpointSaver
	// Slots are shared with the looprails this run runs. Nil makes them from
	// Limits.
	Slots *Slots
	// KindSlots cap the steps of each kind running at once in the home,
	// shared with every other run there. Nil caps nothing.
	KindSlots *KindSlots
	// Gate holds the run's new units while a person has it paused, shared
	// with the looprails this run runs. Nil never pauses.
	Gate *Gate
	// Tally counts what the run's agents change and read, under the tally
	// of the run whose looprail step runs this one. Nil makes one.
	Tally *Tally
	// SummaryWait caps the time an agent's live session takes to summarise
	// a failure before the person is asked about it. Zero is
	// DefaultSummaryWait.
	SummaryWait time.Duration
	// FixWait caps the fix before a retry. Zero is DefaultFixWait.
	FixWait time.Duration
	// Pool holds the live sessions of named agents, shared with the run
	// whose looprail step runs this one. Nil makes one, closed when the run
	// ends.
	Pool *Pool
	// Within places a nested run under the looprail steps above it.
	Within []Place
	// Signals takes the signals sent to the run's wait steps on
	// until.signal (LRP-0044). Nil takes none.
	Signals *Signals
	// Log is the run folder's log, which each unit's Task.Log writes to.
	// Nil opens one in RunDir, closed when the run ends.
	Log *logs.Log
	// Tmpdirs are the temp folders the run's steps see. Nil is a run with none.
	Tmpdirs *tmpdirs.Set
	// Operator investigates the run's failure questions. Nil is a run with
	// no operator, which runs as it always has.
	Operator Operator
	// Resolved hears how each failure question was resolved, operator or
	// not, so runs with it off and on compare. It may be nil.
	Resolved func(Resolution)
}

type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

// MarshalJSON writes the event as looprail's step event.
// liveWriter writes through to w and hands each complete line to line.
type liveWriter struct {
	w    io.Writer
	line func(string)

	mu      sync.Mutex
	partial []byte
}

func (l *liveWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	l.partial = append(l.partial, p...)
	for {
		i := bytes.IndexByte(l.partial, '\n')
		if i < 0 {
			break
		}
		l.line(strings.TrimRight(string(l.partial[:i]), "\r"))
		l.partial = l.partial[i+1:]
	}
	l.mu.Unlock()
	return l.w.Write(p)
}

func (e Event) MarshalJSON() ([]byte, error) {
	out := struct {
		Event     string     `json:"event"`
		Step      string     `json:"step"`
		Item      *int       `json:"item,omitempty"`
		Status    string     `json:"status"`
		Loops     int        `json:"loops"`
		Accepted  *bool      `json:"accepted,omitempty"`
		Error     string     `json:"error,omitempty"`
		Outcome   string     `json:"outcome,omitempty"`
		Started   *time.Time `json:"started_at,omitempty"`
		Finished  *time.Time `json:"finished_at,omitempty"`
		Model     string     `json:"model,omitempty"`
		Brief     string     `json:"brief,omitempty"`
		Input     string     `json:"input,omitempty"`
		Output    string     `json:"output,omitempty"`
		Tokens    *Tokens    `json:"tokens,omitempty"`
		Changes   *Changes   `json:"changes,omitempty"`
		Run       *Changes   `json:"run_changes,omitempty"`
		Files     *Files     `json:"files,omitempty"`
		Waiting   string     `json:"waiting,omitempty"`
		Retry     int        `json:"retry,omitempty"`
		Feedback  string     `json:"feedback,omitempty"`
		Session   string     `json:"session,omitempty"`
		Log       string     `json:"log,omitempty"`
		OutputLog string     `json:"output_log,omitempty"`
	}{Event: "step", Step: e.Step, Item: e.Item, Status: e.Status, Loops: e.Loops, Error: e.Error, Outcome: e.Outcome,
		Started: e.Started, Finished: e.Finished, Model: e.Model, Brief: e.Brief, Input: e.Input, Output: e.Output, Tokens: e.Tokens,
		Changes: e.Changes, Run: e.Run, Files: e.Files, Waiting: e.Waiting, Retry: e.Retry, Feedback: e.Feedback, Session: e.Session,
		Log: e.Log, OutputLog: e.OutputLog}
	if e.Kind == spec.KindShellGate || e.Kind == spec.KindAgentGate {
		out.Accepted = &e.Accepted
	}
	return json.Marshal(out)
}
