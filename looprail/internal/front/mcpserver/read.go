package mcpserver

import (
	"context"
	"errors"
	"fmt"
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
			return stepsOutput(rv, stepsQuery{}, now)
		}
		return stepPartOutput(rv, ref.arg, partQuery{}, now)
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
	Since *int   `json:"since,omitempty" jsonschema:"the cursor a status or an earlier answer gave: only the steps that changed since, with the new cursor; one the server does not know, as from before a restart, gives every step from the first"`
	Under string `json:"under,omitempty" jsonschema:"only the step or item of this path, as batch[0]/run-waves[0]/single-ticket[2], and the steps below it; not with step"`
	Page  string `json:"page,omitempty" jsonschema:"the next_page an answer gave: the page after it, called with the same other arguments, as the same since or step; one of another answer is an error that names it"`
	Limit int    `json:"limit,omitempty" jsonschema:"how many steps, or with step its outputs, items and attempts, a page holds: 50 by default, at most 500; a page also stops before 16 KiB, and holds one at least"`
}

func (h *handlers) steps(_ context.Context, _ *mcp.CallToolRequest, in stepsIn) (*mcp.CallToolResult, any, error) {
	switch {
	case in.Step != "" && in.Under != "":
		return nil, nil, errors.New("under takes no step: step names one step, and under the steps below a path")
	case in.Since != nil && (in.Step != "" || *in.Since < 0):
		return nil, nil, errors.New("since takes no step, and is a cursor an earlier answer gave")
	}
	q := stepsQuery{under: in.Under, page: in.Page, limit: in.Limit}
	var rv runView
	var err error
	if in.Since == nil {
		rv, err = h.t.one(in.RunID)
	} else {
		since := uint64(*in.Since)
		var changes []Delta
		var ok bool
		if rv, changes, ok, err = h.t.since(in.RunID, since); err == nil {
			q.cursor = &rv.version
			if !ok {
				q.expired = &since
			} else {
				q.since, q.changed = &since, map[string]bool{}
				for _, d := range changes {
					if d.What == DeltaStep {
						q.changed[d.Name] = true
					}
				}
			}
		}
	}
	if err != nil {
		return nil, nil, err
	}
	var v any
	if in.Step != "" {
		v, err = stepPartOutput(rv, in.Step, partQuery{page: in.Page, limit: in.Limit}, time.Now())
	} else {
		v, err = stepsOutput(rv, q, time.Now())
	}
	if err != nil {
		return nil, nil, err
	}
	return textResult(asJSON(v)), nil, nil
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
	Step  string `json:"step,omitempty" jsonschema:"the shell or script step whose latest output log to read; the step that started last of those with one when left out"`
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
