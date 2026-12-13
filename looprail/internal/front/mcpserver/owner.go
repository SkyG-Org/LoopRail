package mcpserver

import (
	"context"
	"errors"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// Runs is what the server reads of the owner of the runs' processes, the
// supervisor, which cli/mcp.go wires in: it starts, resumes and
// interrupts a run's process, knows the runs of the runs folder, and says
// what only the owner of a process knows, the server facts. It also puts a
// question to a run's operator, or has it look back, in a process of its
// own, and words the commands that answer a request of a run another
// process runs. Everything else a tool answers comes from the run's
// events, which the server follows through front/follow into one
// model.Run per run. The server imports nothing of run/supervisor,
// run/rundir or run/operator: the import rules of the parity check hold it
// to this interface.
type Runs interface {
	Discover()
	RunsDir() string
	Start(ctx context.Context, file string, inputs map[string]any, mode Mode, unattended bool) (Facts, error)
	Resume(ctx context.Context, id string, unattended bool) (Facts, error)
	// Cancel interrupts the run's process, and fails with ErrNotRunning
	// when none of the owner's runs it.
	Cancel(ctx context.Context, id string) (Facts, error)
	// Runs reads the runs folder again and reports the run id, or every
	// run when id is empty, and fails with ErrNoRun for an id no run has;
	// Known reports every run it knows, and reads nothing.
	Runs(id string) ([]Facts, error)
	Known() []Facts
	// Refresh reads the runs folder again, which a long poll of every run
	// does every PollEvery while Watching says a foreign run is known.
	Refresh()
	Watching() bool
	PollEvery() time.Duration
	// Changed closes at the next change of a run's server facts.
	Changed() <-chan struct{}
	Capacity() Capacity
	Operator
	answerer
}

// answerer words the looprail runs answer commands that answer the
// question id of the run in the folder dir, which another process runs:
// AnswerCommand for a question that offers choices, of kind for a typed
// one; StepAnswerCommand for a human step's typed question; CommandAnswers
// for an operator_command question; and DeclineCommand to leave an agent's
// question to the agent.
type answerer interface {
	AnswerCommand(dir, id, kind string, choices []string) string
	StepAnswerCommand(dir, id, kind string, choices []string) string
	CommandAnswers(dir, id string) (asked, edited, decline string)
	DeclineCommand(dir, id string) string
}

// Operator is how the server puts a person's question to a run's operator,
// or has it look back at the run. AskLive sends the operator reply with
// send to the process that runs the run in dir, and ended says that process
// ended before the turn did. AskRun puts the question to the operator
// opened on the run folder, in a process of the owner's, and Reflect has
// that operator look back, with the note to show beside its reflection.
type Operator interface {
	AskLive(ctx context.Context, dir, question string, send Sender) (answer, path string, ended bool, err error)
	AskRun(ctx context.Context, dir, question string) (answer, path string, err error)
	Reflect(ctx context.Context, dir string) (reflection, path, note string, err error)
	// CleanTitle is title as the run keeps a person's title.
	CleanTitle(title string) string
}

// Sender sends the reply line to a run, and hands outcome each event the
// run writes after it, until outcome says it is done.
type Sender = func(ctx context.Context, line []byte, outcome func(events.Line) (bool, error)) error

// Facts are what the owner of the runs' processes says of a run, which no
// event does: the server facts of front/parity.toml.
type Facts struct {
	ID   string
	Dir  string
	File string
	// Note is what the server says about the run, such as where it found
	// it.
	Note string
	// Started is when the server started the run's runner, or when the
	// run's record says it started; Finished when the runner ended, or
	// when the record says the run did.
	Started  time.Time
	Finished *time.Time
	// Events is the folder the events of the run's latest runner begin in:
	// the folder that runner started in, which goes on in Dir, or Dir
	// itself for a run the server did not start.
	Events string
	// Gen counts the runners the server started for the run, so a front end
	// that followed one follows the next.
	Gen uint64
	// Live says a process runs the run: a runner of this server, or the
	// process of a foreign run.
	Live bool
	// Foreign says a process this server did not start runs the run: the
	// server reports it from its run folder and answers it, and only that
	// process can cancel or resume it. PID is the process of the run, this server's runner or the
	// foreign one, while it runs.
	Foreign bool
	PID     int
	// Exit is how the server's latest runner of the run exited, nil while
	// it runs and for a run it did not start; ExitErr says why it ended,
	// empty when it exited 0.
	Exit    *int
	ExitErr string
	// Cancelled says cancel_looprail stopped the latest runner, and
	// StartErr why the server could not start it.
	Cancelled bool
	StartErr  string
	// Checkpoint says the run folder holds a checkpoint, and Resumable
	// that resume_looprail can continue the run from it: no process runs
	// it, and it records its looprail file.
	Checkpoint bool
	Resumable  bool
	// Output is the last lines the runner wrote to stderr, and Errors what
	// went wrong in the server itself, such as a runner that did not start.
	Output []string
	Errors []string
	// Given is the inputs the latest runner was started with.
	Given map[string]any
}

// Mode is how start_looprail starts a run: Fresh, from its first step, or
// Continue, from the checkpoint of its run folder.
type Mode string

const (
	Fresh    Mode = "fresh"
	Continue Mode = "continue"
)

// Capacity is what only the owner knows of get_looprail_capacity: how
// many of its runs are active, and per kind limit the steps running in the
// home, of every run there, against the limit.
type Capacity struct {
	Active int
	Kinds  map[string]KindCapacity
}

// MaxWait is the longest a call waits on a run.
const MaxWait = 300 * time.Second

var (
	// ErrNoRun is the error of a run id that no run has.
	ErrNoRun = errors.New("no run has the id")
	// ErrNotRunning is Cancel's error for a run no process of the owner
	// runs.
	ErrNotRunning = errors.New("the run is not running")
)
