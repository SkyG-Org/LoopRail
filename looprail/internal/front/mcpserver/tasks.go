package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/supervisor"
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
// or an answer needs input; an interrupted run failed, and is retryable.
func TaskStatus(s supervisor.State) string {
	switch s {
	case supervisor.AwaitingInputs, supervisor.NeedsInput:
		return "input_required"
	case supervisor.Running:
		return "working"
	case supervisor.Passed:
		return "completed"
	case supervisor.Cancelled:
		return "cancelled"
	}
	return "failed"
}

func taskOf(d supervisor.Detail, state supervisor.State, at time.Time) Task {
	return Task{
		ID: d.ID, Status: TaskStatus(state), StatusMessage: taskMessage(d.Status, state),
		CreatedAt: d.Started.UTC().Format(time.RFC3339Nano), LastUpdatedAt: at.UTC().Format(time.RFC3339Nano),
		PollInterval: pollInterval,
		Meta:         map[string]any{MetaState: state, MetaRetryable: state == supervisor.Interrupted || d.Resumable},
	}
}

func taskMessage(st supervisor.Status, state supervisor.State) string {
	switch state {
	case supervisor.AwaitingInputs, supervisor.NeedsInput:
		var asks []string
		for _, p := range st.Pending {
			kind := p.Kind
			if p.Agent() {
				kind = "the agent's " + p.KindName() + " " + kind
			}
			asks = append(asks, p.ID+" ("+kind+")")
		}
		return "waits for " + strings.Join(asks, ", ") + "; answer with provide_looprail_input"
	case supervisor.Interrupted:
		return "interrupted: it stopped before it finished; resume_looprail continues it from its checkpoint"
	case supervisor.Cancelled:
		return "cancelled; its checkpoint is kept, and resume_looprail continues it"
	case supervisor.Failed:
		if len(st.Errors) > 0 {
			return st.Errors[len(st.Errors)-1]
		}
		if st.Exit != nil {
			return fmt.Sprintf("looprail run exited %d", *st.Exit)
		}
	}
	if st.Changes != nil {
		return string(state) + ": " + st.Changes.String()
	}
	return string(state)
}

// watchTasks sends notifications/tasks/status for each state a run
// enters, from now until the connection closes.
func (c *extConn) watchTasks() {
	c.watch.Do(func() {
		sup := c.h.o.Supervisor
		_, seq, wake := sup.Changes(0)
		go func() {
			for {
				select {
				case <-wake:
				case <-c.ctx.Done():
					return
				}
				var changes []supervisor.Change
				changes, seq, wake = sup.Changes(seq)
				for _, ch := range changes {
					d, err := sup.Detail(ch.Run, 0)
					if err != nil {
						continue
					}
					if c.notify("notifications/tasks/status", taskOf(d, ch.State, ch.At)) != nil {
						return
					}
				}
			}
		}()
	})
}

func (c *extConn) taskCall(ctx context.Context, method string, params json.RawMessage) (any, error) {
	sup := c.h.o.Supervisor
	if method == "tasks/list" {
		all, err := sup.Status(ctx, "", 0)
		if err != nil {
			return nil, err
		}
		tasks := []Task{}
		for _, st := range all {
			if d, err := sup.Detail(st.ID, 0); err == nil {
				tasks = append(tasks, taskOf(d, d.State, d.Updated))
			}
		}
		return map[string]any{"tasks": tasks}, nil
	}
	var p struct {
		ID string `json:"taskId"`
	}
	if err := json.Unmarshal(params, &p); err != nil || p.ID == "" {
		return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: method + " needs taskId, the run's id"}
	}
	d, err := sup.Detail(p.ID, taskEvents)
	if err != nil {
		return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: err.Error()}
	}
	switch method {
	case "tasks/cancel":
		if !d.State.Live() {
			return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: fmt.Sprintf("task %s is already %s, so it cannot be cancelled", p.ID, TaskStatus(d.State))}
		}
		if _, err := sup.Cancel(ctx, p.ID); err != nil {
			return nil, err
		}
		if d, err = sup.Detail(p.ID, 0); err != nil {
			return nil, err
		}
		return taskOf(d, d.State, d.Updated), nil
	case "tasks/result":
		return c.taskResult(ctx, p.ID)
	}
	t := taskOf(d, d.State, d.Updated)
	t.Meta[MetaRun] = d
	return t, nil
}

// taskResult waits for the run to end, or for ctx to, and answers what
// get_looprail_status would say about it.
func (c *extConn) taskResult(ctx context.Context, id string) (any, error) {
	sup := c.h.o.Supervisor
	for {
		wake := sup.Changed()
		all, err := sup.Status(ctx, id, 0)
		if err != nil {
			return nil, err
		}
		if st := all[0]; !st.State.Live() {
			res := statusResult(st)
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
