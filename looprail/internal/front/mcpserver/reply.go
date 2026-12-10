package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator/oprun"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/supervisor"
)

// The hints a write tool's answer gives after the status: which of its two
// ways the tool took.
const (
	resumedByReply   = "resume_looprail sent the run the control resume: it was paused, and goes on in its process."
	resumedByProcess = "resume_looprail started a process that continues the run from its checkpoint."
	cancelledByReply = "cancel_looprail sent the run the control kill: it settled its steps and wrote its own done event."
	cancelledByStop  = "cancel_looprail interrupted the run's process, as the run took no control: its checkpoint is kept."
)

// liveRun is the run id, which a process runs.
func (t *tracker) liveRun(id string) (runView, error) {
	rv, err := t.one(id)
	if err != nil {
		return runView{}, err
	}
	if !rv.facts.Live || !live(rv.state) {
		return runView{}, fmt.Errorf("run %s is not running; it is %s", rv.facts.ID, rv.state)
	}
	return rv, nil
}

// control sends the run rv the control reply action, and reports it once
// the run took it: a pause or a resume once its run event says so, a kill
// once its process ended after its done event, or the wait passed. A
// control the run refuses is an error that says why.
func (t *tracker) control(ctx context.Context, rv runView, action string) (runView, error) {
	id := attach.NewID()
	o := outgoing{line: events.ControlReply{ReplyMeta: events.ReplyMeta{ID: id}, Control: action}, id: id, wait: answerWait,
		closed: fmt.Sprintf("run %s takes no control now", rv.facts.ID), took: controlTook(action)}
	if action == events.ControlKill {
		o.wait = stopWait
	}
	since, _, err := t.sendReply(ctx, rv.facts.ID, o)
	if err != nil {
		return runView{}, err
	}
	if got := t.outcome(rv.facts.ID, id); got.refused != "" {
		return runView{}, fmt.Errorf("run %s refused the %s: %s", rv.facts.ID, action, got.refused)
	}
	if action == events.ControlKill {
		// The facts as they are now: the process may have ended since rv.
		f := rv.facts
		if all, err := t.runs.Runs(f.ID); err == nil && len(all) == 1 {
			f = all[0]
		}
		return t.drained(ctx, f, stopWait), nil
	}
	return t.settle(ctx, rv.facts, since, answerWait), nil
}

// controlTook says an event is the outcome of the control action: a run
// event that is paused or pausing for a pause, one that is not for a
// resume, and the done event for any of them.
func controlTook(action string) func(any) bool {
	return func(ev any) bool {
		switch v := ev.(type) {
		case *events.Run:
			return action == events.ControlPause && v.Pause != "" || action == events.ControlResume && v.Pause == ""
		case *events.Done:
			return true
		}
		return false
	}
}

// sender is the oprun.Sender of the run id: it appends a reply through the
// follow of the run, and hands outcome each event that follow reads after
// it, and the error event of a refusal. It gives attach.ErrGone once no
// process runs the run and its last event was read.
func (t *tracker) sender(id string) oprun.Sender {
	return func(ctx context.Context, line []byte, outcome func(events.Line) (bool, error)) error {
		var meta events.ReplyMeta
		if err := json.Unmarshal(line, &meta); err != nil || meta.ID == "" {
			return errors.New("a reply to the run needs an id")
		}
		var result error
		o := outgoing{line: json.RawMessage(line), id: meta.ID, took: func(ev any) bool {
			done, err := outcome(events.Line{Direction: events.DirEvent, Value: ev})
			if done {
				result = err
			}
			return done
		}}
		if _, _, err := t.sendReply(ctx, id, o); err != nil {
			return err
		}
		defer t.outcome(id, meta.ID)
		for {
			t.mu.Lock()
			fr, ch := t.byID[id], t.changed
			w := fr.answers[meta.ID]
			gone := !fr.facts.Live && !fr.following
			t.mu.Unlock()
			select {
			case <-w.done:
				if w.refusal != nil {
					_, err := outcome(events.Line{Direction: events.DirEvent, Value: w.refusal})
					return err
				}
				return result
			default:
			}
			if gone {
				return attach.ErrGone
			}
			select {
			case <-ch:
			case <-w.done:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
}

type controlIn struct {
	RunID   string `json:"run_id" jsonschema:"the live run, as start_looprail or get_looprail_status gave it"`
	Control string `json:"control" jsonschema:"pause lets the steps at work finish and starts no other, resume lets a paused run go on, and kill ends the run at once"`
	Detail  string `json:"detail,omitempty" jsonschema:"how much data: brief (state, counts, steps that run or failed, pending, next; all steps once ended), normal (all steps, tokens, changes, outputs, operator) or full, the default, adding the last output"`
}

// controlRun sends a live run a control reply, and answers with its status
// after it.
func (h *handlers) controlRun(ctx context.Context, _ *mcp.CallToolRequest, in controlIn) (*mcp.CallToolResult, *StatusOutput, error) {
	detail, err := parseDetail(in.Detail)
	if err != nil {
		return nil, nil, err
	}
	if !slices.Contains([]string{events.ControlPause, events.ControlResume, events.ControlKill}, in.Control) {
		return nil, nil, fmt.Errorf("control is pause, resume or kill, not %q", in.Control)
	}
	rv, err := h.t.liveRun(in.RunID)
	if err != nil {
		return nil, nil, err
	}
	if !rv.m.Controls {
		return nil, nil, fmt.Errorf("run %s takes no control now: a run takes them once its steps start, and until it ends", rv.facts.ID)
	}
	if rv, err = h.t.control(ctx, rv, in.Control); err != nil {
		return nil, nil, err
	}
	res, out := runResult(rv, view{detail: detail})
	return res, out, nil
}

type titleIn struct {
	RunID  string `json:"run_id" jsonschema:"the live run, as start_looprail or get_looprail_status gave it"`
	Title  string `json:"title" jsonschema:"the run's title, kept on one line of at most 80 characters; empty clears a person's title, and the operator's last title is the run's again"`
	Detail string `json:"detail,omitempty" jsonschema:"how much data: brief (state, counts, steps that run or failed, pending, next; all steps once ended), normal (all steps, tokens, changes, outputs, operator) or full, the default, adding the last output"`
}

// setTitle sends a live run a person's title, and answers with its status
// after it.
func (h *handlers) setTitle(ctx context.Context, _ *mcp.CallToolRequest, in titleIn) (*mcp.CallToolResult, *StatusOutput, error) {
	detail, err := parseDetail(in.Detail)
	if err != nil {
		return nil, nil, err
	}
	rv, err := h.t.liveRun(in.RunID)
	if err != nil {
		return nil, nil, err
	}
	id := attach.NewID()
	o := outgoing{line: events.TitleReply{ReplyMeta: events.ReplyMeta{ID: id}, Title: in.Title}, id: id, wait: answerWait,
		closed: fmt.Sprintf("run %s takes no title now: it takes one once its folder is known, and until it ends", rv.facts.ID),
		took:   titleTook(in.Title)}
	since, _, err := h.t.sendReply(ctx, rv.facts.ID, o)
	if err != nil {
		return nil, nil, err
	}
	if got := h.t.outcome(rv.facts.ID, id); got.refused != "" {
		return nil, nil, fmt.Errorf("run %s refused the title: %s", rv.facts.ID, got.refused)
	}
	res, out := runResult(h.t.settle(ctx, rv.facts, since, answerWait), view{detail: detail})
	return res, out, nil
}

// titleTook says a run event shows the title reply taken: a person's title
// equal to title, cleaned as the run cleans it, or with title empty once
// cleaned, no person's title. The run event names no reply, so another
// change to the run before it reads the reply, such as a pause, must not
// end the wait while an earlier person's title still stands. A title whose
// secrets the run hides shows as other text, which no event matches, so
// the wait then ends at its timeout.
func titleTook(title string) func(ev any) bool {
	want := operator.CleanTitle(title)
	return func(ev any) bool {
		r, ok := ev.(*events.Run)
		if !ok {
			return false
		}
		if want == "" {
			return r.TitleBy != events.TitleByPerson
		}
		return r.TitleBy == events.TitleByPerson && r.Title == want
	}
}

type stopTurnIn struct {
	RunID  string `json:"run_id" jsonschema:"the live run whose operator takes the turn, as start_looprail or get_looprail_status gave it"`
	Turn   string `json:"turn" jsonschema:"the id of the operator's queued or running turn, such as t4, as get_looprail_operator gives it"`
	Detail string `json:"detail,omitempty" jsonschema:"how much data: brief (state, counts, steps that run or failed, pending, next; all steps once ended), normal (all steps, tokens, changes, outputs, operator) or full, the default, adding the last output"`
}

// stopTurn sends the operator reply that stops one of the operator's
// queued or running turns, and answers with the run's status after it.
func (h *handlers) stopTurn(ctx context.Context, _ *mcp.CallToolRequest, in stopTurnIn) (*mcp.CallToolResult, *StatusOutput, error) {
	detail, err := parseDetail(in.Detail)
	if err != nil {
		return nil, nil, err
	}
	rv, err := h.t.liveRun(in.RunID)
	if err != nil {
		return nil, nil, err
	}
	op := rv.m.Operator
	if op == nil || !rv.m.Ask {
		return nil, nil, fmt.Errorf("run %s has no operator that takes a reply now", rv.facts.ID)
	}
	var ids []string
	for _, t := range slices.Concat(op.Running, op.Queue) {
		ids = append(ids, t.ID)
	}
	if !slices.Contains(ids, in.Turn) {
		if len(ids) == 0 {
			return nil, nil, fmt.Errorf("run %s's operator has no turn queued or running", rv.facts.ID)
		}
		return nil, nil, fmt.Errorf("run %s's operator has no turn %q queued or running; it has %s", rv.facts.ID, in.Turn, strings.Join(ids, ", "))
	}
	id := attach.NewID()
	o := outgoing{line: events.OperatorReply{ReplyMeta: events.ReplyMeta{ID: id}, Operator: events.OperatorStop, Turn: in.Turn}, id: id, wait: answerWait,
		closed: fmt.Sprintf("run %s's operator takes no reply now", rv.facts.ID),
		took: func(ev any) bool {
			e, ok := ev.(*events.OperatorTurn)
			return ok && e.Turn.ID == in.Turn
		}}
	since, _, err := h.t.sendReply(ctx, rv.facts.ID, o)
	if err != nil {
		return nil, nil, err
	}
	if got := h.t.outcome(rv.facts.ID, id); got.refused != "" {
		return nil, nil, fmt.Errorf("run %s refused to stop turn %s: %s", rv.facts.ID, in.Turn, got.refused)
	}
	res, out := runResult(h.t.settle(ctx, rv.facts, since, answerWait), view{detail: detail})
	return res, out, nil
}

// resume continues a run: a paused run, which its process still runs, with
// the control resume, and a run whose process is gone from its checkpoint,
// in a process the server starts. A run another process runs is refused.
func (h *handlers) resume(ctx context.Context, _ *mcp.CallToolRequest, in resumeIn) (*mcp.CallToolResult, *StatusOutput, error) {
	detail, err := parseDetail(in.Detail)
	if err != nil {
		return nil, nil, err
	}
	if rv, err := h.t.one(in.RunID); err == nil && rv.facts.Live && !rv.facts.Foreign && rv.m.Pause != "" && rv.m.Controls {
		if rv, err = h.t.control(ctx, rv, events.ControlResume); err != nil {
			return nil, nil, err
		}
		out := runStatus(rv, view{detail: detail})
		return out.result(resumedByReply), out, nil
	}
	f, err := h.o.Runs.Resume(ctx, in.RunID, in.Unattended)
	if err != nil {
		return nil, nil, err
	}
	h.t.watch()
	h.t.sync([]supervisor.Run{f})
	rv := h.t.settle(ctx, f, h.t.movedOf(f.ID), settleWait)
	out := runStatus(rv, view{detail: detail})
	return out.result(resumedByProcess), out, nil
}

func (h *handlers) cancel(ctx context.Context, _ *mcp.CallToolRequest, in cancelIn) (*mcp.CallToolResult, *StatusOutput, error) {
	detail, err := parseDetail(in.Detail)
	if err != nil {
		return nil, nil, err
	}
	rv, how, err := h.cancelRun(ctx, in.RunID)
	if err != nil {
		return nil, nil, err
	}
	out := runStatus(rv, view{detail: detail})
	return out.result(how), out, nil
}

// cancelRun stops the run id, and reports it once its last events were
// read, with which of its two ways it took: the control kill, for a run
// that takes controls, after which the run settles its steps and writes its
// own done event; or an interrupt of its process, for any other run, and
// one that refused the kill or whose process did not end after it. A run
// another process runs is refused.
func (h *handlers) cancelRun(ctx context.Context, id string) (runView, string, error) {
	if rv, err := h.t.one(id); err == nil && rv.facts.Live && !rv.facts.Foreign && rv.m.Controls {
		killed, err := h.t.control(ctx, rv, events.ControlKill)
		switch {
		case err == nil && killed.m.Exit != nil && !killed.facts.Live:
			return killed, cancelledByReply, nil
		case err == nil && killed.m.Exit != nil:
			// The run wrote its own done event, and its process has not ended
			// yet: the interrupt below waits for it.
			v, err := h.stopProcess(ctx, id)
			return v, cancelledByReply, err
		}
	}
	v, err := h.stopProcess(ctx, id)
	return v, cancelledByStop, err
}

// stopProcess interrupts the process of the run id, and reports the run
// once its last events were read.
func (h *handlers) stopProcess(ctx context.Context, id string) (runView, error) {
	f, err := h.o.Runs.Cancel(ctx, id)
	if errors.Is(err, supervisor.ErrNotRunning) {
		rv, verr := h.t.one(f.ID)
		if verr != nil {
			return runView{}, verr
		}
		return runView{}, fmt.Errorf("run %s is not running; it is %s", f.ID, rv.state)
	}
	if err != nil {
		return runView{}, err
	}
	return h.t.drained(ctx, f, stopWait), nil
}

// askOperator puts a person's question to the operator of a run: while a
// process runs the run, as the operator reply, which joins the operator's
// queue there; once the run ended, or its process ends before the turn
// does, to the operator opened on the run folder.
func (h *handlers) askOperator(ctx context.Context, _ *mcp.CallToolRequest, in askIn) (*mcp.CallToolResult, any, error) {
	if in.RunID == "" {
		return nil, nil, errors.New("name the run with run_id")
	}
	rv, err := h.t.one(in.RunID)
	if err != nil {
		return nil, nil, err
	}
	if rv.facts.Live && rv.m.Ask {
		answer, path, ended, err := oprun.AskLive(ctx, rv.facts.Dir, in.Question, h.t.sender(rv.facts.ID))
		if err != nil {
			return nil, nil, err
		}
		if !ended {
			return text(answer, "The answer is in "+path+". Show the user the answer above."), nil, nil
		}
	}
	answer, path, err := oprun.AskRun(ctx, rv.facts.Dir, in.Question, h.o.Runs.Command())
	if err != nil {
		return nil, nil, err
	}
	return text(answer, "The answer is in "+path+". Show the user the answer above."), nil, nil
}
