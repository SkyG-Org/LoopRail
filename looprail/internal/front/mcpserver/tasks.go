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
	taskEvents   = 50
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
// resume_looprail can continue it, and, from tasks/get, the run itself.
const (
	MetaState     = "looprail/state"
	MetaRetryable = "looprail/retryable"
	MetaRun       = "looprail/run"
	metaRelated   = "io.modelcontextprotocol/related-task"
)

// TaskStatus is the task status of a run state. A run waiting for inputs
// or an answer needs input, and one waiting on its wait steps works; an
// interrupted run failed, and is retryable.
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
		Meta:         map[string]any{MetaState: state, MetaRetryable: state == runInterrupted || rv.facts.Resumable && rv.state != runPassed},
	}
}

func taskMessage(rv runView, state string) string {
	switch state {
	case runAwaitingInputs, runNeedsInput:
		var asks []string
		for _, r := range rv.m.Requests {
			kind := requestKind(r)
			if agent(r) {
				kind = "the agent's " + kindName(r) + " " + kind
			} else if typed(r) {
				kind = "a " + kindName(r) + " " + kind
			}
			asks = append(asks, r.ID+" ("+kind+")")
		}
		return "waits for " + strings.Join(asks, ", ") + "; answer with provide_looprail_input"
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
	rv, page, err := t.events(p.ID, nil, taskEvents)
	if err != nil {
		return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: err.Error()}
	}
	switch method {
	case "tasks/cancel":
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
	task := taskOf(rv, rv.state, rv.updated)
	task.Meta[MetaRun] = eventsOutput(rv, page)
	return task, nil
}

// taskResult waits for the run to end, or for ctx to, and answers what
// get_looprail_status would say about it.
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
