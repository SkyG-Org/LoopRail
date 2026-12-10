package mcpserver

import (
	"github.com/SkyG-Org/Looprail/looprail/internal/askhuman"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/supervisor"
)

// The states of a run, as the tools report them.
const (
	runAwaitingInputs = "awaiting_inputs"
	runRunning        = "running"
	runNeedsInput     = "needs_input"
	// runWaiting is a live run that asks nothing and whose steps at work
	// all wait on their condition (LRP-0041).
	runWaiting     = "waiting"
	runPassed      = "passed"
	runFailed      = "failed"
	runCancelled   = "cancelled"
	runInterrupted = "interrupted"
)

// runStates are the states runState gives.
var runStates = []string{runAwaitingInputs, runRunning, runNeedsInput, runWaiting, runPassed, runFailed, runCancelled, runInterrupted}

// live says the state is that of a run a process runs.
func live(state string) bool {
	return state == runAwaitingInputs || state == runRunning || state == runNeedsInput || state == runWaiting
}

// going says the run goes on with no answer: its steps are at work, or
// wait on their condition.
func going(state string) bool {
	return state == runRunning || state == runWaiting
}

// runState is the state of the run m, as its events tell it, with what
// the server knows of its process in f. following says the server still
// reads events of the run's latest process, so a process that ended is
// taken for live until its last event is read: the state its done event
// says comes once, with no state between.
//
// A live run waits for its inputs, for an answer, or on its wait steps
// alone, else runs. A run whose done event came, and whose process, when
// the server started it, exited, ended as it says, but one cancel_looprail
// stopped is cancelled. A run whose process ended with no
// done event passed when it exited 0, is cancelled when cancel_looprail
// stopped it, interrupted when it left a checkpoint, and failed otherwise.
func runState(m *model.Run, f supervisor.Run, following bool) string {
	// The server's own runner ends just after its done event: its state
	// is final once it exited, so a change to it is told once, with
	// what only an ended run has, as whether it can be resumed.
	if m.Exit != nil && (!f.Live || f.Foreign) {
		return ended(m.End, *m.Exit, f.Cancelled)
	}
	if f.StartErr != "" && !f.Live {
		return runFailed
	}
	if f.Live || following {
		switch {
		case m.Request(model.KindInputs) != nil:
			return runAwaitingInputs
		case len(m.Requests) > 0:
			return runNeedsInput
		case m.Idle():
			return runWaiting
		}
		return runRunning
	}
	switch {
	case f.Exit != nil && *f.Exit == 0:
		return runPassed
	case f.Cancelled:
		return runCancelled
	case f.Checkpoint:
		return runInterrupted
	}
	return runFailed
}

// ended is the state of a run whose done event said end and exit.
func ended(end string, exit int, cancelled bool) string {
	switch {
	case exit == 0:
		return runPassed
	case cancelled || end == runCancelled:
		return runCancelled
	case end == runInterrupted:
		return runInterrupted
	}
	return runFailed
}

// requestKind is the kind a status gives the request r: the proceed
// question is a checkpoint request, named by its id, as
// provide_looprail_input's continue answers both.
func requestKind(r *model.Request) string {
	if r.Kind == model.KindProceed {
		return model.KindCheckpoint
	}
	return r.Kind
}

// agent says the request is a question a step's agent asks.
func agent(r *model.Request) bool {
	return r.Kind == model.KindQuestion && r.Source == events.SourceAgent
}

// typed says the request is a question of a kind, which takes values: an
// agent's, or a human step's with input.
func typed(r *model.Request) bool {
	return r.Kind == model.KindQuestion && (r.Source == events.SourceAgent || r.QuestionKind != "")
}

// kindName is the kind of a typed question, text when it names none.
func kindName(r *model.Request) string {
	if r.QuestionKind == "" {
		return string(askhuman.KindText)
	}
	return r.QuestionKind
}
