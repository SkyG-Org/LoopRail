package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
)

const (
	pollInterval = 2000
)

// Task is a run as the Tasks extension shows it. Its id is the run's id,
// which no other run ever has, and which stays the same when the run is
// resumed.
type Task struct {
	ID            string         `json:"taskId"`
	Status        string         `json:"status"`
	StatusMessage string         `json:"statusMessage,omitempty"`
	CreatedAt     string         `json:"createdAt"`
	LastUpdatedAt string         `json:"lastUpdatedAt"`
	TTL           *int64         `json:"ttl"`
	PollInterval  int            `json:"pollInterval"`
	Meta          map[string]any `json:"_meta"`
}

// The keys of a task's _meta: the run's own state, whether
// resume_looprail can continue it, the URI of the run's resource and,
// from tasks/get, the run as that resource gives it.
const (
	MetaState     = "looprail/state"
	MetaRetryable = "looprail/retryable"
	MetaURI       = "looprail/uri"
	MetaRun       = "looprail/run"
	metaRelated   = "io.modelcontextprotocol/related-task"
)

// TaskStatus is the task status of a run in state, which runState takes
// from the run's model. A live run with an open request of any kind, the
// offer to update its files, the confirmation, the inputs, a question, a
// checkpoint or a proceed, needs input; any other live run works, its
// wait steps included. A run that passed completed, one a person or a
// client cancelled is cancelled, and one that ended on a failure, or
// stopped with its process gone, failed.
func TaskStatus(state string) string {
	switch state {
	case runAwaitingInputs, runNeedsInput:
		return "input_required"
	case runRunning, runWaiting:
		return "working"
	case runPassed:
		return "completed"
	case runCancelled:
		return "cancelled"
	}
	return "failed"
}

func taskOf(rv runView, state string, at time.Time) Task {
	return Task{
		ID: rv.facts.ID, Status: TaskStatus(state), StatusMessage: taskMessage(rv, state),
		CreatedAt: rv.facts.Started.UTC().Format(time.RFC3339Nano), LastUpdatedAt: at.UTC().Format(time.RFC3339Nano),
		PollInterval: pollInterval,
		Meta:         map[string]any{MetaState: state, MetaRetryable: retryable(rv, state), MetaURI: RunURI + rv.facts.ID},
	}
}

// taskGet is the task tasks/get gives of the run rv at now, with the run
// in its _meta as resources/read of its URI gives it, from the same
// function.
func taskGet(rv runView, now time.Time) Task {
	task := taskOf(rv, rv.state, rv.updated)
	task.Meta[MetaRun] = runResource(rv, now)
	return task
}

// retryable says resume_looprail can continue the run rv, which stopped
// in state: its model holds the Resume its last run event gave, it was
// interrupted, or the server found its checkpoint.
func retryable(rv runView, state string) bool {
	if live(state) || state == runPassed {
		return false
	}
	return rv.m.Resume != "" || state == runInterrupted || rv.facts.Resumable
}

// taskMessage words the run rv in state: each open request, with the step
// it is about and the call that answers it; else what the run waits on,
// how it stopped, its last error, or its state and changes.
func taskMessage(rv runView, state string) string {
	switch state {
	case runAwaitingInputs, runNeedsInput:
		var asks []string
		for _, r := range rv.m.Requests {
			asks = append(asks, "waits for "+requestWords(r)+": call provide_looprail_input "+answerCall(rv.facts.ID, r))
		}
		if len(asks) > 0 {
			return strings.Join(asks, "; ")
		}
	case runWaiting:
		var waits []string
		for _, w := range rv.m.Waits {
			waits = append(waits, w.Step+" waiting for: "+w.Description)
		}
		return "waiting: " + strings.Join(waits, ", ")
	case runInterrupted:
		return "interrupted: it stopped before it finished; resume_looprail continues it from its checkpoint"
	case runCancelled:
		return "cancelled; its checkpoint is kept, and resume_looprail continues it"
	case runFailed:
		if errs := runErrors(rv); len(errs) > 0 {
			return errs[len(errs)-1]
		}
		if exit := runExit(rv); exit != nil {
			return fmt.Sprintf("looprail run exited %d", *exit)
		}
	}
	if c := rv.m.Changes; c != nil {
		return state + ": " + model.ChangesText(c)
	}
	return state
}

// requestWords names the open request r, of any of the six kinds, with its
// id and the step it is about.
func requestWords(r *model.Request) string {
	var what string
	switch r.Kind {
	case model.KindMigrate:
		what = "the offer to update its files to the current spec major"
	case model.KindConfirm:
		what = "the confirmation to start"
	case model.KindInputs:
		what = "its inputs"
	case model.KindCheckpoint:
		what = "whether to continue from its checkpoint"
	case model.KindProceed:
		what = "whether to proceed although its checkpoint no longer matches"
	case model.KindAuthorize:
		what = "a sign-in to its MCP servers"
		if len(r.Authorize.Harnesses) > 0 {
			what = "a sign-in to its agent harnesses"
		}
	default:
		what = "question " + r.ID
		if agent(r) {
			what = "the agent's " + kindName(r) + " " + what
		} else if typed(r) {
			what = "a " + kindName(r) + " " + what
		}
	}
	if r.Kind != model.KindQuestion {
		what += " (" + r.ID + ")"
	}
	if r.Step != "" {
		what += " about step " + r.Step
		if r.Item != nil {
			what += fmt.Sprintf(", item %d", *r.Item)
		}
	}
	return what
}

// watchRuns follows each state a run enters, from now until the
// connection closes. The tracker logs a state from the model.Change of
// each event its run's model applies, and from the server facts, as bump
// does. A client with the Tasks extension gets notifications/tasks/status
// for each; any other client gets a notifications/message when a run
// needs a person or fails.
func (c *extConn) watchRuns() {
	c.watch.Do(func() {
		t := c.h.t
		t.watch()
		_, seq, wake := t.stateChanges(0)
		go func() {
			for {
				select {
				case <-wake:
				case <-c.ctx.Done():
					return
				}
				var changes []stateChange
				changes, seq, wake = t.stateChanges(seq)
				for _, ch := range changes {
					c.mu.Lock()
					tasks := c.tasks
					logs := c.logs(runLogLevel(ch.State))
					c.mu.Unlock()
					if !tasks && !logs {
						continue
					}
					rv, err := t.one(ch.Run)
					if err != nil {
						continue
					}
					method, params := "notifications/tasks/status", any(taskOf(rv, ch.State, ch.At))
					if !tasks {
						method, params = "notifications/message", runLog(rv, ch.State)
					}
					if c.notify(method, params) != nil {
						return
					}
				}
			}
		}()
	})
}

// RunLogger is the logger of the notifications/message a client without
// the Tasks extension gets about a run.
const RunLogger = "looprail.run"

// logLevels are the MCP log levels, lowest first.
var logLevels = []string{"debug", "info", "notice", "warning", "error", "critical", "alert", "emergency"}

// defaultLogLevel is the lowest level a client gets before it sends
// logging/setLevel.
const defaultLogLevel = "warning"

// runLogLevel is the level of the log message about a run entering state:
// warning when it needs a person, error when it failed or was
// interrupted, and none for any other state.
func runLogLevel(state string) string {
	switch TaskStatus(state) {
	case "input_required":
		return "warning"
	case "failed":
		return "error"
	}
	return ""
}

// runLog is the log message about a run entering state, which names the
// run and the tool that goes on with it.
func runLog(rv runView, state string) map[string]any {
	data := "run " + rv.facts.ID + ": " + taskMessage(rv, state)
	if state == runFailed && rv.facts.Resumable {
		data += "; resume_looprail continues it"
	}
	return map[string]any{"level": runLogLevel(state), "logger": RunLogger, "data": data}
}

func (c *extConn) taskCall(ctx context.Context, method string, params json.RawMessage) (any, error) {
	t := c.h.t
	if method == "tasks/list" {
		all, err := t.get("")
		if err != nil {
			return nil, err
		}
		tasks := []Task{}
		for _, rv := range all {
			tasks = append(tasks, taskOf(rv, rv.state, rv.updated))
		}
		return map[string]any{"tasks": tasks}, nil
	}
	var p struct {
		ID string `json:"taskId"`
	}
	if err := json.Unmarshal(params, &p); err != nil || p.ID == "" {
		return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: method + " needs taskId, the run's id"}
	}
	rv, err := t.one(p.ID)
	if err != nil {
		return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: err.Error()}
	}
	switch method {
	case "tasks/cancel":
		// What cancel_looprail does: the control reply kill to a run that
		// takes controls, which ends with the run's own done event, else
		// the interrupt.
		if !live(rv.state) {
			return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: fmt.Sprintf("task %s is already %s, so it cannot be cancelled", p.ID, TaskStatus(rv.state))}
		}
		if rv, _, err = c.h.cancelRun(ctx, p.ID); err != nil {
			return nil, err
		}
		return taskOf(rv, rv.state, rv.updated), nil
	case "tasks/result":
		return c.taskResult(ctx, p.ID)
	}
	return taskGet(rv, time.Now()), nil
}

// taskResult waits for the run to end, or for ctx to, and answers what
// get_looprail_status would say about it: the outputs its done event
// gave, and for a failed run its errors and last output.
func (c *extConn) taskResult(ctx context.Context, id string) (any, error) {
	t := c.h.t
	for {
		wake := t.wake()
		rv, err := t.one(id)
		if err != nil {
			return nil, err
		}
		if !live(rv.state) {
			res := statusResult(rv)
			res.Meta = map[string]any{metaRelated: map[string]any{"taskId": id}}
			return res, nil
		}
		select {
		case <-wake:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}
