// Package logs is every log a run writes: one JSONL record per line, under
// the run folder's logs/ folder.
//
//	<run folder>/logs/
//	  0001/                      a session: one per start or --continue of the run
//	    looprail/000001.jsonl    the run itself: step events, questions, answers
//	    operator/000001.jsonl    the operator's records after the run ended
//	    code~1/000001.jsonl      a step run: <step>~<loop>
//	    review~1~3/000001.jsonl  a for_each item: <step>~<loop>~<item>
//	  0002/ …
//
// To write, Open the run folder once per session, which starts its next
// session, and take a Writer for each producer from the Log: Run for the
// run itself, Step for each step run. A Writer has one method per kind of
// work: Write for a whole record, Start for one that opens a block, such
// as a call its result closes, Thought and Message for text that
// arrives a few words at a time, and Output for the whole output of a
// failed call. Close the Log when the run ends.
//
// To read, Tail gives the last records, Search pages through the ones a
// filter picks, either way or around one, Follow hands over new records as
// they are written, and a Follower reads every record from the start, a
// Read at a time. They read the run folders of looprail steps too, unless
// told not to.
package logs

import (
	"encoding/json"
	"time"
	"unicode/utf8"

	"github.com/SkyG-Org/Looprail/looprail/bgtask"
)

// Version is the format version every record holds in v.
const Version = 1

// Record is one line of every log looprail writes. Every key is always
// written; an empty value as "", 0 or null.
type Record struct {
	// V is the format version: Version.
	V int `json:"v"`
	// Seq orders the records of one run folder, rising across sessions and
	// files.
	Seq uint64 `json:"seq"`
	// At is when the record was written, in UTC. It never falls within a
	// run folder.
	At time.Time `json:"at"`
	// Session is which start or --continue of the run wrote it: 1, 2, …
	Session int    `json:"session"`
	Source  string `json:"source"`
	Kind    string `json:"kind"`
	// Step is the step's name, "" for the run itself. In a file it is the
	// name inside its own run folder; the readers prefix the steps of a
	// nested run folder, as in checks[1]/probe.
	Step string `json:"step"`
	// LoopPath is set by the readers on a record of a nested run folder:
	// its Step with the loop of each looprail step in it, as w@2[0]/probe
	// for w[0]/probe. A file never holds it.
	LoopPath string `json:"loop_path,omitempty"`
	// Loop is which loop of the step.
	Loop int `json:"loop"`
	// Item is the for_each item, or nil.
	Item *int `json:"item"`
	// Block ties together the records of one thought, message, tool call
	// or failed output.
	Block string `json:"block"`
	// Text is the readable line: what the trail shows and search matches.
	Text string `json:"text"`
	// Data holds the extra fields of the kind, one of the *Data types, or
	// null.
	Data json.RawMessage `json:"data"`
}

// The sources: who a record comes from.
const (
	SourceLooprail = "looprail"
	SourceAgent    = "agent"
	SourceHarness  = "harness"
	SourceShell    = "shell"
	SourceAPI      = "api"
	SourceMCP      = "mcp"
	SourceHuman    = "human"
	// SourceOperator is the run's operator, the agent of LRP-0025.
	SourceOperator = "operator"
)

// The kinds of record, each with its sources, its text and its data.
const (
	// KindStep is a step event from looprail: its status as text, StepData.
	KindStep = "step"
	// KindQuestion is what looprail asked: QuestionData.
	KindQuestion = "question"
	// KindAnswer is what a human answered: AnswerData.
	KindAnswer = "answer"
	// KindClosed is a question looprail stopped waiting for with no answer,
	// its text why, as timed out: ClosedData.
	KindClosed = "closed"
	// KindWait is a wait step that began to wait on its condition (LRP-0041),
	// its text the step's description: WaitData. A later one with the same
	// id shows the wait anew, and a closed record with its id ends it.
	KindWait = "wait"
	// KindThought is a piece of an agent's thinking, with no data.
	KindThought = "thought"
	// KindMessage is a piece of an agent's message, with no data.
	KindMessage = "message"
	// KindCall is a call starting: an agent's tool title (AgentCallData),
	// a shell command line (ShellCallData), "GET url" or "tool on server".
	KindCall = "call"
	// KindResult is a call ending: "done: edit (+3 -1)" (AgentResultData),
	// "exit 1" (ShellResultData), "200" (APIResultData) or "ok"
	// (MCPResultData).
	KindResult = "result"
	// KindOutput is a piece of a failed call's output, ShellOutputData for
	// a shell.
	KindOutput = "output"
	// KindFile is a path an agent read or edited: FileData.
	KindFile = "file"
	// KindTask is an agent's background task update: TaskData.
	KindTask = "task"
	// KindStderr is a line of the harness's own output, or of a started MCP
	// server's stderr, with no data.
	KindStderr = "stderr"
	// KindOperator is one thing the run's operator did, its text what it
	// wrote: OperatorData.
	KindOperator = "operator"
	// KindResolution is how a failure question was resolved, its text the
	// answer given: ResolutionData.
	KindResolution = "resolution"
	// KindState is a change a step made to the run's state, its text the
	// change as "set errors []": StateData.
	KindState = "state"
)

// StateData is the data of a state record: set or append, the entry of
// [state] it changed, and the value set or the entries appended.
type StateData struct {
	Op    string `json:"op"`
	Name  string `json:"name"`
	Value any    `json:"value"`
}

// StepData is the data of a step record. It holds what looprail's step
// event holds.
type StepData struct {
	Status     string     `json:"status"`
	Loops      int        `json:"loops"`
	Accepted   *bool      `json:"accepted,omitempty"`
	Error      string     `json:"error,omitempty"`
	Outcome    string     `json:"outcome,omitempty"`
	Started    *time.Time `json:"started_at,omitempty"`
	Finished   *time.Time `json:"finished_at,omitempty"`
	Model      string     `json:"model,omitempty"`
	Brief      string     `json:"brief,omitempty"`
	Input      string     `json:"input,omitempty"`
	Output     string     `json:"output,omitempty"`
	Tokens     *Tokens    `json:"tokens,omitempty"`
	Changes    *Changes   `json:"changes,omitempty"`
	RunChanges *Changes   `json:"run_changes,omitempty"`
	Waiting    string     `json:"waiting,omitempty"`
	Retry      int        `json:"retry,omitempty"`
	Feedback   string     `json:"feedback,omitempty"`
}

// Tokens is what a step's agents spent.
type Tokens struct {
	In      int  `json:"in"`
	Out     int  `json:"out"`
	Context int  `json:"context,omitempty"`
	Unknown bool `json:"unknown,omitempty"`
}

// Changes is what a step's agents changed and read.
type Changes struct {
	Added       int `json:"added"`
	Removed     int `json:"removed"`
	FilesEdited int `json:"files_edited,omitempty"`
	FilesRead   int `json:"files_read"`
}

// QuestionData is the data of a question: its id, the choices it offers,
// and the failure it asks about: its error, and the rest of what the run
// page shows of it, so a page that reads the folder shows it too.
type QuestionData struct {
	ID      string   `json:"id"`
	Choices []string `json:"choices,omitempty"`
	Failure string   `json:"failure,omitempty"`
	// Output is the end of the failed command's output.
	Output string `json:"output,omitempty"`
	// Log is the failed step run's log folder, relative to the run folder,
	// as logs/0001/ci~1.
	Log string `json:"log,omitempty"`
	// Summary is what the agent's live session said failed.
	Summary string `json:"summary,omitempty"`
	// Reply is what the agent's live session answered the person's last ask.
	Reply string `json:"reply,omitempty"`
	// SessionError says why the last ask to the agent's live session failed.
	SessionError string `json:"session_error,omitempty"`
	// Operator is the operator's response, an engine.OperatorResponse as
	// JSON, once it investigated.
	Operator json.RawMessage `json:"operator,omitempty"`
	// Revised marks a question that replaces the open one of the same id.
	Revised bool `json:"revised,omitempty"`
	// About says what a question about no step, the operator's, is about:
	// operator_queue or operator_command.
	About string `json:"about,omitempty"`

	// Source is agent for a question a step's agent asked, Prompt the
	// agent's own prompt, without the answer instructions and options the
	// record's text adds, and Kind, Options, Schema, Default and
	// Attachments the shape of the answer it wants and the files it shows.
	// Proposal is the answer the run's operator proposed.
	Source      string               `json:"source,omitempty"`
	Prompt      string               `json:"prompt,omitempty"`
	Kind        string               `json:"kind,omitempty"`
	Options     []QuestionOption     `json:"options,omitempty"`
	Schema      json.RawMessage      `json:"schema,omitempty"`
	Default     any                  `json:"default,omitempty"`
	Attachments []QuestionAttachment `json:"attachments,omitempty"`
	Proposal    *QuestionProposal    `json:"proposal,omitempty"`
}

// QuestionOption is one option of a choice or multi_choice question.
type QuestionOption struct {
	ID          string `json:"id"`
	Label       string `json:"label,omitempty"`
	Description string `json:"description,omitempty"`
	Group       string `json:"group,omitempty"`
	Selected    bool   `json:"selected,omitempty"`
}

// QuestionAttachment is a file a question shows.
type QuestionAttachment struct {
	Path  string `json:"path"`
	Label string `json:"label,omitempty"`
	Size  int64  `json:"size,omitempty"`
	Type  string `json:"type,omitempty"`
}

// QuestionProposal is the answer the run's operator proposed to an agent's
// question.
type QuestionProposal struct {
	Value    any    `json:"value,omitempty"`
	Text     string `json:"text,omitempty"`
	Evidence string `json:"evidence,omitempty"`
}

// OperatorData is the data of an operator record: which event it is, one of
// the engine.Operator* kinds, what the turn spent, how an investigation
// ended, and whether a person edited the fix step they ran.
type OperatorData struct {
	Event   string  `json:"event"`
	Tokens  *Tokens `json:"tokens,omitempty"`
	Seconds float64 `json:"seconds,omitempty"`
	Verdict string  `json:"verdict,omitempty"`
	Edited  bool    `json:"edited,omitempty"`
}

// ResolutionData is the data of a resolution record: the question's id, the
// answer given and the one the operator recommended, whether they match, how
// the operator's investigation ended, whether a fix step ran, the four
// times, and the two spans measured, in seconds: from the question to the
// answer, and from the failure to the run moving again.
type ResolutionData struct {
	ID          string    `json:"id"`
	Answer      string    `json:"answer"`
	Recommended string    `json:"recommended,omitempty"`
	Matched     bool      `json:"matched"`
	Verdict     string    `json:"verdict,omitempty"`
	Fixed       bool      `json:"fixed,omitempty"`
	Failed      time.Time `json:"failed_at"`
	Asked       time.Time `json:"asked_at"`
	Answered    time.Time `json:"answered_at"`
	Moving      time.Time `json:"moving_at"`
	ToAnswer    float64   `json:"to_answer_seconds"`
	ToMoving    float64   `json:"to_moving_seconds"`
}

// ClosedData is the data of a closed record: the id of the question
// nobody answered.
type ClosedData struct {
	ID string `json:"id"`
}

// WaitData is the data of a wait: its id, which the closed record that ends
// it names, the condition the step waits on, as file, command, signal or
// api, when it began to wait, and what the wait met so far, as
// engine.Wait has it.
type WaitData struct {
	ID        string       `json:"id"`
	Until     string       `json:"until"`
	Since     time.Time    `json:"since"`
	Attempt   int          `json:"attempt,omitempty"`
	Attempts  int          `json:"attempts,omitempty"`
	Timeout   string       `json:"timeout,omitempty"`
	TimeoutAt *time.Time   `json:"timeout_at,omitempty"`
	RetryAt   *time.Time   `json:"retry_at,omitempty"`
	Signal    bool         `json:"takes_signal,omitempty"`
	Command   string       `json:"runs,omitempty"`
	API       *WaitAPIData `json:"api,omitempty"`
}

// WaitAPIData is what the requests of a wait on until.api met, as
// engine.WaitAPI has it.
type WaitAPIData struct {
	Requests      int        `json:"requests"`
	Status        int        `json:"status,omitempty"`
	Unanswered    int        `json:"unanswered"`
	MaxUnanswered int        `json:"max_unanswered"`
	NextAt        *time.Time `json:"next_at,omitempty"`
}

// AnswerData is the data of an answer: the question's id and the choice
// taken, "" for a text answer. An answer to an agent's question also holds
// the value and the files it gave, and whether it declined, leaving the
// answer to the agent.
type AnswerData struct {
	ID       string   `json:"id"`
	Choice   string   `json:"choice,omitempty"`
	Values   any      `json:"values,omitempty"`
	Files    []string `json:"files,omitempty"`
	Declined bool     `json:"declined,omitempty"`
}

// AgentCallData is the data of an agent's tool call starting.
type AgentCallData struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// AgentResultData is the data of an agent's tool call ending, with the
// lines it added and removed, and for a failed call the text it returned,
// when it returned any.
type AgentResultData struct {
	ID      string `json:"id"`
	Added   int    `json:"added"`
	Removed int    `json:"removed"`
	Error   string `json:"error,omitempty"`
}

// ErrorLimit caps how many characters of a failed tool call's error its
// result record holds, the trailing "..." of a cut error included.
const ErrorLimit = 2000

// CutError is the error text s cut to ErrorLimit characters, ending in
// "..." when it was longer. Cut s only once its secrets are hidden: a cut
// through a secret would leave its start for the hiding to miss.
func CutError(s string) string {
	if utf8.RuneCountInString(s) <= ErrorLimit {
		return s
	}
	return string([]rune(s)[:ErrorLimit-len("...")]) + "..."
}

// ResultError is the error text of an agent's failed tool call that the
// result record r holds, and "" for any other record.
func ResultError(r Record) string {
	if r.Source != SourceAgent || r.Kind != KindResult || len(r.Data) == 0 {
		return ""
	}
	var d AgentResultData
	if json.Unmarshal(r.Data, &d) != nil {
		return ""
	}
	return d.Error
}

// ResultText is a record's text, with the error of an agent's failed tool
// call on the lines under it. Every live view of a record shows it so.
func ResultText(r Record) string {
	if e := ResultError(r); e != "" {
		return r.Text + "\n" + e
	}
	return r.Text
}

// ShellCallData is the data of a shell command starting: its index in the
// step. Attempt, here and in the other data of a shell or api step's
// records, is the attempt that made it, from 1, on a step with retries, and
// 0 on one without.
type ShellCallData struct {
	Index   int `json:"index"`
	Attempt int `json:"attempt,omitempty"`
}

// ShellResultData is the data of a shell command ending.
type ShellResultData struct {
	Index   int `json:"index"`
	Exit    int `json:"exit"`
	Attempt int `json:"attempt,omitempty"`
}

// ShellOutputData is the data of a piece of a failed shell command's
// output.
type ShellOutputData struct {
	Index   int `json:"index"`
	Attempt int `json:"attempt,omitempty"`
}

// APICallData is the data of an API call starting on a step with retries.
type APICallData struct {
	Attempt int `json:"attempt,omitempty"`
}

// APIResultData is the data of an API call ending: its HTTP status, 0 when
// no answer came. NotYet marks an answer a wait on until.api keeps waiting
// on (LRP-0045), which is no failure.
type APIResultData struct {
	Status  int  `json:"status"`
	Attempt int  `json:"attempt,omitempty"`
	NotYet  bool `json:"not_yet,omitempty"`
}

// MCPResultData is the data of an MCP tool call ending.
type MCPResultData struct {
	IsError bool `json:"is_error"`
}

// FileData is the data of a file record: whether the agent read the path,
// edited it, or both.
type FileData struct {
	Read   bool `json:"read"`
	Edited bool `json:"edited"`
}

// TaskData is the data of a task record: the update as bgtask parsed it.
type TaskData bgtask.Update
