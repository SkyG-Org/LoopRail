package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
)

// The tools that read one part of a run. Each answers with the part as
// JSON, in one text block, as get_looprail_events does, so a client that
// keeps no JSON copy of an answer's text still gets it: the same JSON as
// the part's resource, from the same function, when the call gives what the
// resource does.

// readPart is the part ref names of the run id, as its resource gives it, or
// an error that says what the run does not have.
func (h *handlers) readPart(id string, ref runRef) (*mcp.CallToolResult, any, error) {
	rv, err := h.t.one(id)
	if err != nil {
		return nil, nil, err
	}
	v, err := partValue(rv, ref, time.Now())
	if err != nil {
		return nil, nil, err
	}
	return textResult(asJSON(v)), nil, nil
}

// partValue is the value runPart gives as JSON.
func partValue(rv runView, ref runRef, now time.Time) (any, error) {
	switch ref.part {
	case partDesign:
		if rv.m.Design == nil {
			return nil, fmt.Errorf("run %s has no design yet: its design event has not come", rv.facts.ID)
		}
		return rv.m.Design, nil
	case partSteps:
		if ref.arg == "" {
			return stepsOutput(rv, now), nil
		}
		return stepPartOutput(rv, ref.arg, now)
	case partRequests:
		if ref.arg == "" {
			return requestsOutput(rv), nil
		}
		return requestPartOutput(rv, ref.arg)
	case partState:
		return statePartOutput(rv, ref.arg)
	case partOperator:
		return operatorPartOutput(rv, now)
	case partTurns:
		return turnPartOutput(rv, ref.arg)
	case partLimits:
		return limitsOutput(rv), nil
	case partInputs:
		if ref.arg == "" {
			return inputsOutput(rv), nil
		}
		return prefixInputsOutput(rv, ref.arg)
	}
	return nil, fmt.Errorf("a run has no part %q", ref.part)
}

// itemPath is the name of a step, or of its item, as the parts of a run
// take it: step, or step[item].
func itemPath(step string, item *int) (string, error) {
	switch {
	case item == nil:
		return step, nil
	case step == "":
		return "", errors.New("item takes step, the for_each step it is an item of")
	case *item < 0:
		return "", errors.New("item is an index of the step's items, 0 or more")
	}
	return fmt.Sprintf("%s[%d]", step, *item), nil
}

type designIn struct {
	RunID string `json:"run_id" jsonschema:"the run's id, as start_looprail or get_looprail_status gave it"`
}

func (h *handlers) design(_ context.Context, _ *mcp.CallToolRequest, in designIn) (*mcp.CallToolResult, any, error) {
	return h.readPart(in.RunID, runRef{part: partDesign})
}

type stepsIn struct {
	RunID string `json:"run_id" jsonschema:"the run's id, as start_looprail or get_looprail_status gave it"`
	Step  string `json:"step,omitempty" jsonschema:"one step, by its name as single[0]/review or loop path as w@1[0]/probe, or an item as rollout[1], with its attempts and files; every step when left out"`
	Since *int   `json:"since,omitempty" jsonschema:"the cursor a status or an earlier answer gave: only the steps that changed since, with the new cursor; a cursor the server does not know, as one from before it restarted, gives every step"`
}

func (h *handlers) steps(_ context.Context, _ *mcp.CallToolRequest, in stepsIn) (*mcp.CallToolResult, any, error) {
	if in.Since == nil {
		return h.readPart(in.RunID, runRef{part: partSteps, arg: in.Step})
	}
	if in.Step != "" || *in.Since < 0 {
		return nil, nil, errors.New("since takes no step, and is a cursor an earlier answer gave")
	}
	since := uint64(*in.Since)
	rv, changes, ok, err := h.t.since(in.RunID, since)
	if err != nil {
		return nil, nil, err
	}
	out := stepsOutput(rv, time.Now())
	out.Cursor = &rv.version
	if !ok {
		out.Expired = &since
		return textResult(asJSON(out)), nil, nil
	}
	var changed []string
	for _, d := range changes {
		if d.What == DeltaStep {
			changed = append(changed, d.Name)
		}
	}
	keep := func(s StepRowOutput) bool { return !slices.Contains(changed, s.Name) }
	out.Since, out.Steps, out.Earlier = &since, slices.DeleteFunc(out.Steps, keep), slices.DeleteFunc(out.Earlier, keep)
	return textResult(asJSON(out)), nil, nil
}

type requestsIn struct {
	RunID string `json:"run_id" jsonschema:"the run's id, as start_looprail or get_looprail_status gave it"`
	ID    string `json:"id,omitempty" jsonschema:"one open request, by its id, such as q2, confirm or migrate; every open request when left out"`
}

func (h *handlers) requests(_ context.Context, _ *mcp.CallToolRequest, in requestsIn) (*mcp.CallToolResult, any, error) {
	return h.readPart(in.RunID, runRef{part: partRequests, arg: in.ID})
}

type stateIn struct {
	RunID string `json:"run_id" jsonschema:"the run's id, as start_looprail or get_looprail_status gave it"`
	Key   string `json:"key,omitempty" jsonschema:"the loop path of a looprail step's run, such as w@3[0], for its [state]; the run's own [state] when left out"`
}

func (h *handlers) state(_ context.Context, _ *mcp.CallToolRequest, in stateIn) (*mcp.CallToolResult, any, error) {
	return h.readPart(in.RunID, runRef{part: partState, arg: in.Key})
}

type operatorIn struct {
	RunID string `json:"run_id" jsonschema:"the run's id, as start_looprail or get_looprail_status gave it"`
	Turn  string `json:"turn,omitempty" jsonschema:"one turn, by its id such as t4 or the number of its folder operator/turns/<n>, with its transcript; the operator and its turns when left out"`
}

func (h *handlers) operator(_ context.Context, _ *mcp.CallToolRequest, in operatorIn) (*mcp.CallToolResult, any, error) {
	if in.Turn != "" {
		return h.readPart(in.RunID, runRef{part: partTurns, arg: in.Turn})
	}
	return h.readPart(in.RunID, runRef{part: partOperator})
}

type trailIn struct {
	RunID string `json:"run_id" jsonschema:"the run's id, as start_looprail or get_looprail_status gave it"`
	Step  string `json:"step,omitempty" jsonschema:"only the records of this step, or of a step within it, such as checks or checks[1]/probe; every record when left out"`
	Item  *int   `json:"item,omitempty" jsonschema:"with step, only the records of this item of the for_each step"`
	After string `json:"after,omitempty" jsonschema:"the id of a record, as after or more in an earlier answer gave it: the records just after it, oldest first; the newest records when left out"`
	Limit int    `json:"limit,omitempty" jsonschema:"how many records, 50 by default, at most 500"`
}

func (h *handlers) trail(_ context.Context, _ *mcp.CallToolRequest, in trailIn) (*mcp.CallToolResult, any, error) {
	if in.Item != nil && in.Step == "" {
		return nil, nil, errors.New("item takes step, the for_each step it is an item of")
	}
	rv, err := h.t.one(in.RunID)
	if err != nil {
		return nil, nil, err
	}
	out, err := trailOutput(rv, trailQuery{step: in.Step, item: in.Item, after: in.After, limit: in.Limit})
	if err != nil {
		return nil, nil, err
	}
	return textResult(asJSON(out)), nil, nil
}

type logsIn struct {
	RunID string `json:"run_id" jsonschema:"the run's id, as start_looprail or get_looprail_status gave it"`
	Step  string `json:"step,omitempty" jsonschema:"the step whose latest log folder to read, such as single[0]/review; the whole run's records when left out"`
	Item  *int   `json:"item,omitempty" jsonschema:"with step, the item of the for_each step whose log folder to read"`
	N     int    `json:"n,omitempty" jsonschema:"how many of the newest records, 50 by default, at most 500"`
}

func (h *handlers) logs(_ context.Context, _ *mcp.CallToolRequest, in logsIn) (*mcp.CallToolResult, any, error) {
	path, err := itemPath(in.Step, in.Item)
	if err != nil {
		return nil, nil, err
	}
	rv, err := h.t.one(in.RunID)
	if err != nil {
		return nil, nil, err
	}
	out, err := logsOutput(rv, path, in.N)
	if err != nil {
		return nil, nil, err
	}
	return textResult(asJSON(out)), nil, nil
}

type outputIn struct {
	RunID string `json:"run_id" jsonschema:"the run's id, as start_looprail or get_looprail_status gave it"`
	Step  string `json:"step,omitempty" jsonschema:"the shell step whose latest output log to read; the step that started last of those with one when left out"`
	Item  *int   `json:"item,omitempty" jsonschema:"with step, the item of the for_each step whose output log to read"`
	From  *int64 `json:"from,omitempty" jsonschema:"a byte offset, such as next of an earlier answer: up to 64 KiB of the log from it; the log's last 64 KiB when left out"`
}

func (h *handlers) output(_ context.Context, _ *mcp.CallToolRequest, in outputIn) (*mcp.CallToolResult, any, error) {
	path, err := itemPath(in.Step, in.Item)
	if err != nil {
		return nil, nil, err
	}
	rv, err := h.t.one(in.RunID)
	if err != nil {
		return nil, nil, err
	}
	if path == "" {
		if path = latestOutput(rv.m); path == "" {
			return nil, nil, fmt.Errorf("run %s has no step with an output log", rv.facts.ID)
		}
	}
	out, err := outputPart(rv, path, in.From)
	if err != nil {
		return nil, nil, err
	}
	return textResult(asJSON(out)), nil, nil
}

// latestOutput is the step, or the item, of the run m that started last of
// those with an output log, empty when none has one.
func latestOutput(m *model.Run) string {
	path, at := "", time.Time{}
	pick := func(name string, started *time.Time, log string) {
		if log == "" {
			return
		}
		if path == "" || started != nil && started.After(at) {
			path = name
			if started != nil {
				at = *started
			}
		}
	}
	for _, s := range m.Steps {
		pick(s.Name, s.Started, s.OutputLog)
		for _, it := range s.Items {
			pick(fmt.Sprintf("%s[%d]", s.Name, it.Index), it.Started, it.OutputLog)
		}
	}
	return path
}

type limitsIn struct {
	RunID string `json:"run_id" jsonschema:"the run's id, as start_looprail or get_looprail_status gave it"`
}

func (h *handlers) limits(_ context.Context, _ *mcp.CallToolRequest, in limitsIn) (*mcp.CallToolResult, any, error) {
	return h.readPart(in.RunID, runRef{part: partLimits})
}
