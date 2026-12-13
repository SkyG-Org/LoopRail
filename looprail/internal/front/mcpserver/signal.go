package mcpserver

import (
	"context"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
)

// signalMode is the mode the signal replies of the server name.
const signalMode = "mcp"

// signalTimeout is how long signal_looprail waits for a live run to
// answer a signal.
const signalTimeout = 30 * time.Second

type signalIn struct {
	RunID   string `json:"run_id" jsonschema:"the run, running or stopped, as start_looprail or get_looprail_status gave it"`
	Step    string `json:"step" jsonschema:"the wait step on until.signal, or <step>[<index>] for an item of a for_each step"`
	Fail    bool   `json:"fail,omitempty" jsonschema:"true fails the step; false, the default, releases it, which passes it"`
	Message string `json:"message,omitempty" jsonschema:"one line the signal carries: for a failure, the step's reason"`
}

// signalOut is what became of a signal, beside its text.
type signalOut struct {
	Signal  string `json:"signal" std:"signal.signal"`
	Fail    bool   `json:"fail"`
	Outcome string `json:"outcome" std:"signal.outcome,error.error"`
	Reason  string `json:"reason,omitempty" std:"error.message"`
	Early   bool   `json:"early,omitempty" std:"error.error"`
}

// signal sends a signal to a run, and answers with what became of it, as
// looprail runs signal says it. A refused signal is an error result.
func (h *handlers) signal(ctx context.Context, _ *mcp.CallToolRequest, in signalIn) (*mcp.CallToolResult, any, error) {
	dir, err := h.runDir(in.RunID)
	if err != nil {
		return nil, nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, signalTimeout)
	defer cancel()
	a, err := attach.Signal(ctx, dir, signalMode, in.Step, in.Fail, in.Message)
	if err != nil {
		return nil, nil, err
	}
	place := attach.SignalName(in.Step)
	res := textResult(attach.SignalText(place, in.Fail, a), asJSON(signalOut{Signal: place, Fail: in.Fail, Outcome: string(a.Outcome), Reason: a.Reason, Early: a.Early}))
	res.IsError = attach.Refused(a)
	return res, nil, nil
}
