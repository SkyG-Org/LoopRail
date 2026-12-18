package mcpserver

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/text"
)

// The detail levels of a status answer.
const (
	// DetailBrief is the run's state and counts, the steps that run or
	// failed, what the run waits for and next; once the run ended, every
	// step too.
	DetailBrief = "brief"
	// DetailNormal is DetailFull without the run's last output, its last
	// event, its exit code and the commands that follow it.
	DetailNormal = "normal"
	// DetailFull is every part of the status, the default.
	DetailFull = "full"
)

// MachineLinePrefix starts the line every status answer carries for a
// program to read, such as Claude Code's status line hook:
// looprail-run: <id> <state> <done>/<total>.
const MachineLinePrefix = "looprail-run:"

// defaultLimit is how many runs a listing shows when limit is left out.
const defaultLimit = 20

// maxChanges is the most changes a since answer gives: the newest, with
// how many it left out, which get_looprail_steps with since gives. It is
// 25, not the 40 that #1573 proposed, so that a since answer on a long
// nested run stays under the 16 KiB a client reads (maxAnswer in
// size_test.go): each change names the step's whole path twice, and with
// 40 the since answer of that test holds about 17.9 KB.
const maxChanges = 25

// maxSteps is the most steps a live run may have for a normal or full
// answer to list every one: past it, the answer lists the steps a brief one
// does, and get_looprail_steps pages through every step.
const maxSteps = 60

// pollWait is the wait_seconds of the get_looprail_status call that follows
// a run: short, so each change reaches the user soon.
const pollWait = 10

func parseDetail(s string) (string, error) {
	switch s {
	case "", DetailFull:
		return DetailFull, nil
	case DetailBrief, DetailNormal:
		return s, nil
	}
	return "", fmt.Errorf("detail is brief, normal or full, not %q", s)
}

// view is how a status answer shows one run.
type view struct {
	// detail is brief, normal or full, and full when empty.
	detail string
	// step names the step whose files and commands the status lists.
	step string
	// since is the cursor a since answer gives the changes after, and
	// changes those changes; nil for any other answer.
	since   *uint64
	changes []Delta
	// expired is the cursor of a since call the run no longer knows, which
	// is answered with the brief status.
	expired *uint64
	// listed is one run of a listing that is not full: the run in short.
	listed bool
}

// full says whether the answer gives every part: the full view does, and
// neither a since answer nor a listing's run in short.
func (v view) full() bool {
	return !v.listed && v.since == nil && (v.detail == "" || v.detail == DetailFull)
}

// whole says whether the answer gives every step, the tokens, the changes
// and the outputs: every view does but a listing's, and brief and since
// while the run is live.
func (v view) whole(rv runView) bool {
	return !v.listed && (!live(rv.state) || v.since == nil && v.detail != DetailBrief)
}

// short says whether the answer gives the run in short: a brief or since
// answer, or a listing's run, whose for_each steps give only the items that
// run or failed.
func (v view) short() bool {
	return v.listed || v.since != nil || v.detail == DetailBrief
}

// replyView is the view of the status a tool answers with after it sent
// the run a reply: detail, or when it is left out brief while the run is
// live and full once it ended.
func replyView(rv runView, detail string) view {
	if detail == "" && live(rv.state) {
		return view{detail: DetailBrief}
	}
	return view{detail: detail}
}

// runResult is the answer about one run as v shows it: its data, and the
// machine line and cursor.
func runResult(rv runView, v view) (*mcp.CallToolResult, *StatusOutput) {
	out := runStatus(rv, v)
	return out.result(""), out
}

// runStatus is the data of the answer about one run as v shows it.
func runStatus(rv runView, v view) *StatusOutput {
	return runStatusAt(rv, v, time.Now())
}

// runStatusAt is runStatus with the elapsed times at now.
func runStatusAt(rv runView, v view, now time.Time) *StatusOutput {
	cursor := rv.version
	out := &StatusOutput{Runs: []RunOutput{runOutput(rv, v, now)}, Cursor: &cursor, Since: v.since, Expired: v.expired, Next: nextStep(rv)}
	if v.step != "" && rv.m.Step(v.step) == nil {
		out.Runs[0].Missing = v.step
	}
	changes := v.changes
	if over := len(changes) - maxChanges; over > 0 {
		out.ChangesLeftOut, changes = over, changes[over:]
		out.Next += fmt.Sprintf(" This answer gives the newest %d changes and leaves out %d older ones: get_looprail_steps %s gives every step that changed since the cursor, a page at a time: call it again with each next_page as page until none comes.", maxChanges, over, call(map[string]any{"run_id": rv.facts.ID, "since": *v.since}))
	}
	for _, d := range changes {
		out.Changes = append(out.Changes, changeOutput(d))
	}
	if n := out.Runs[0].StepsLeftOut; n > 0 {
		out.Next += fmt.Sprintf(" This answer lists only the steps that run or failed, and leaves out %d: get_looprail_steps %s gives every step, a page at a time: call it again with each next_page as page until none comes.", n, call(map[string]any{"run_id": rv.facts.ID}))
	}
	out.Runs[0].Closed = closedSince(v.changes)
	return out
}

// closedSince are the ids of the requests the changes close and no later
// change opens again, in the order they closed.
func closedSince(changes []Delta) []string {
	var out []string
	for _, d := range changes {
		if d.What != DeltaRequest {
			continue
		}
		out = slices.DeleteFunc(out, func(id string) bool { return id == d.Name })
		if d.To == RequestClosed {
			out = append(out, d.Name)
		}
	}
	return out
}

// result is the answer that carries o: its data as JSON, the hint when
// there is one, and a last block with each run's machine line and, for one
// run, the cursor that since takes.
func (o *StatusOutput) result(hint string) *mcp.CallToolResult {
	var trailer strings.Builder
	for _, r := range o.Runs {
		fmt.Fprintln(&trailer, r.Line)
	}
	if o.Cursor != nil {
		fmt.Fprintf(&trailer, "cursor: %d\n", *o.Cursor)
	}
	parts := []string{asJSON(o)}
	if hint != "" {
		parts = append(parts, hint)
	}
	if trailer.Len() > 0 {
		parts = append(parts, trailer.String())
	}
	return textResult(parts...)
}

func machineLine(rv runView) string {
	done, total := stepCounts(rv.m.Steps)
	return fmt.Sprintf("%s %s %s %d/%d", MachineLinePrefix, rv.facts.ID, rv.state, done, total)
}

// stepCounts counts the steps that passed or were skipped, and every step.
func stepCounts(steps []*model.Step) (done, total int) {
	for _, s := range steps {
		if s.Status == model.Passed || s.Status == model.Skipped {
			done++
		}
	}
	return done, len(steps)
}

func deltaText(d Delta) string {
	switch d.What {
	case DeltaStep:
		switch {
		case d.To == "running" && (d.From == "" || d.From == "pending"):
			return "step " + d.Name + " started"
		case d.From == "" || d.From == "pending" || d.From == "running":
			return "step " + d.Name + " " + d.To
		}
		return fmt.Sprintf("step %s went from %s to %s", d.Name, d.From, d.To)
	case DeltaRequest:
		what := d.Kind + " " + d.Name
		if d.Kind != model.KindQuestion {
			what = d.Kind + " request"
		}
		if d.Step != "" {
			what += " (step " + d.Step + ")"
		}
		if d.To == RequestOpen {
			return what + " opened"
		}
		return what + " was answered or closed"
	}
	return fmt.Sprintf("the run went from %s to %s", d.From, d.To)
}

// pollCall is the get_looprail_status call that follows the run after this
// answer: since the answer's cursor, so it answers at once on a change it
// would otherwise miss, waiting a short while for a step or the state.
func pollCall(rv runView) string {
	return call(map[string]any{"run_id": rv.facts.ID, "since": rv.version, "wait_for": string(WaitStep), "wait_seconds": pollWait})
}

// listResult is the answer that lists runs: each run in short, or for
// detail full each run's full status. more counts the runs the limit left
// out.
func listResult(all []runView, detail string, more int) (*mcp.CallToolResult, *StatusOutput) {
	out := listStatus(all, detail, more)
	return out.result(""), out
}

// listStatus is the data of a listing.
func listStatus(all []runView, detail string, more int) *StatusOutput {
	now := time.Now()
	v := view{detail: detail, listed: detail != DetailFull}
	out := &StatusOutput{Runs: []RunOutput{}, More: more, Next: listNext(all)}
	for _, rv := range all {
		out.Runs = append(out.Runs, runOutput(rv, v, now))
	}
	return out
}

// listNext is the call to make after a listing: the status of the run that
// waits on an answer, else of the latest live run, else of the latest run.
func listNext(all []runView) string {
	if len(all) == 0 {
		return "There is nothing to call."
	}
	pick, why := all[len(all)-1], "for the latest run's status"
	for _, rv := range slices.Backward(all) {
		if live(rv.state) {
			pick, why = rv, "for the status of the latest live run"
			break
		}
	}
	for _, rv := range all {
		if len(rv.m.Requests) > 0 && live(rv.state) {
			pick, why = rv, "to see what run "+rv.facts.ID+" asks"
			break
		}
	}
	return fmt.Sprintf("Call get_looprail_status %s %s.", call(map[string]any{"run_id": pick.facts.ID, "detail": DetailNormal, "wait_seconds": 0}), why)
}

// filterRuns keeps the runs in state, or every live one for live, and the
// last limit of them; more counts the runs the limit left out.
func filterRuns(all []runView, state string, limit int) (kept []runView, more int, err error) {
	if state != "" && state != "live" && !slices.ContainsFunc(States(), func(s State) bool { return s.Name == state }) {
		return nil, 0, fmt.Errorf("state is live or a run state, such as running or needs_input, not %q", state)
	}
	for _, rv := range all {
		if state == "" || rv.state == state || state == "live" && live(rv.state) {
			kept = append(kept, rv)
		}
	}
	if limit <= 0 {
		limit = defaultLimit
	}
	if len(kept) > limit {
		more = len(kept) - limit
		kept = kept[more:]
	}
	return kept, more, nil
}

// StatusOutput is a status answer's data, as structured content or as the
// JSON of its first text block, whichever the client reads (see toolResult).
// The client shows it to the user in the way that suits them.
type StatusOutput struct {
	Runs           []RunOutput    `json:"runs" std:"run" jsonschema:"the run the answer reports, or every run a listing shows"`
	Cursor         *uint64        `json:"cursor,omitempty" jsonschema:"the run's version, which counts the changes of what its events said; since takes it to give only what changed after this answer"`
	Since          *uint64        `json:"since,omitempty" jsonschema:"the cursor the changes are after"`
	Changes        []ChangeOutput `json:"changes,omitempty" jsonschema:"what changed since the cursor since, left out when nothing did"`
	Expired        *uint64        `json:"expired,omitempty" jsonschema:"the since cursor the server does not know, as one from before it restarted or older than the changes it keeps, so the answer is the run's brief status"`
	ChangesLeftOut int            `json:"changes_left_out,omitempty" jsonschema:"how many older changes since the cursor a since answer left out past its newest 25: get_looprail_steps with since pages through every step that changed, following next_page"`
	More           int            `json:"more,omitempty" jsonschema:"how many older runs the listing left out; a larger limit lists them"`
	Update         string         `json:"update,omitempty" jsonschema:"each line once a session, maybe in a later answer: a newer looprail release is out and how to install it, or the install is outdated and how to update it, or was updated: show it to the user as it is"`
	Next           string         `json:"next" jsonschema:"the one thing to do next, with the call to make"`
}

// RunOutput is one run in a StatusOutput.
type RunOutput struct {
	ID           string                    `json:"run_id"`
	Looprail     string                    `json:"looprail,omitempty" std:"design.looprail"`
	File         string                    `json:"file,omitempty"`
	Title        string                    `json:"title,omitempty" std:"run.title" jsonschema:"the run's title, a person's over the one its operator set"`
	TitleBy      string                    `json:"title_by,omitempty" std:"run.title_by" jsonschema:"who set the title: operator or person"`
	State        string                    `json:"state"`
	Starting     bool                      `json:"starting,omitempty" std:"run.state" jsonschema:"the run is live and has not started its first step yet: it reviews its files, its inputs or its checkpoint first"`
	Note         string                    `json:"note,omitempty" jsonschema:"what the server says about the run, such as where it found it"`
	Started      time.Time                 `json:"started"`
	Finished     *time.Time                `json:"finished,omitempty"`
	Session      int                       `json:"session,omitempty" std:"run.state" jsonschema:"the run's session from 1: the first, and each resume"`
	Sessions     []SessionOutput           `json:"sessions,omitempty" std:"done" jsonschema:"how each session before the current one ended, oldest first"`
	Pause        string                    `json:"pause,omitempty" std:"run.pause" jsonschema:"pausing or paused while a person has the run paused"`
	Controls     bool                      `json:"controls,omitempty" std:"run.controls" jsonschema:"the run takes a pause, resume or kill now"`
	Ask          bool                      `json:"ask,omitempty" std:"run.operator" jsonschema:"the run has an operator that ask_operator can ask now"`
	Resume       string                    `json:"resume,omitempty" std:"run.resume" jsonschema:"the command that continues the run, once it stopped with its checkpoint kept"`
	Inputs       map[string]map[string]any `json:"inputs,omitempty" std:"run.inputs" jsonschema:"the run's own input values, under the empty key; get_looprail_inputs gives those of its looprail steps' runs"`
	InputRuns    int                       `json:"input_runs,omitempty" std:"run.inputs" jsonschema:"how many runs of looprail steps have inputs, which get_looprail_inputs gives by prefix"`
	End          string                    `json:"end,omitempty" std:"done.end" jsonschema:"how the run ended, as its done event says: passed, failed, cancelled or interrupted"`
	WaitMs       int64                     `json:"wait_ms,omitempty" std:"done.wait_ms" jsonschema:"once the run ended, how long its wait steps waited on their condition in the session, in milliseconds"`
	Line         string                    `json:"line" jsonschema:"the machine line: looprail-run: <id> <state> <done>/<total>"`
	Done         int                       `json:"done" std:"step.status" jsonschema:"the steps that passed or were skipped"`
	Total        int                       `json:"total" std:"step"`
	Steps        []StepOutput              `json:"steps" std:"step" jsonschema:"every step in the order the run named them, or in a run in short, or of a live run of over 60 steps, only the steps that run or failed and the step named by step"`
	StepsLeftOut int                       `json:"steps_left_out,omitempty" std:"step" jsonschema:"in a normal or full answer about a live run of over 60 steps, how many steps it left out: get_looprail_steps pages through every one, following next_page"`
	Earlier      []StepOutput              `json:"earlier,omitempty" std:"step.loop_path" jsonschema:"in a full answer, the steps of each looprail step's loops before its latest, each named by its loop path"`
	Tokens       *events.Tokens            `json:"tokens,omitempty" std:"step.tokens" jsonschema:"what the steps' agents spent so far, summed: input with cached tokens, output, the context of running turns; unknown: a cut-off turn went unreported"`
	Changes      *events.Changes           `json:"changes,omitempty" std:"done.changes,step.run_changes" jsonschema:"the lines the run's agents added and removed, and the files they edited and read"`
	Outputs      map[string]any            `json:"outputs,omitempty" std:"done.outputs" jsonschema:"the looprail's outputs by name, each value whole, once the run ended"`
	Pending      []RequestOutput           `json:"pending" std:"question,inputs,confirm,migrate,checkpoint,proceed,authorize" jsonschema:"what the run waits for a person to answer, each with the call that answers it"`
	Closed       []string                  `json:"closed,omitempty" std:"closed.id" jsonschema:"in a since answer, the ids of the requests answered or closed after the cursor"`
	Waiting      []WaitOutput              `json:"waiting,omitempty" std:"question.waiting_on" jsonschema:"the wait steps waiting on their condition, apart from pending: show each as waiting for its description, never as a question; no answer ends one, and only signal_looprail ends one that takes_signal"`
	Signals      []events.SignalKeeper     `json:"signals,omitempty" std:"run.signals" jsonschema:"on a stopped run, the steps on until.signal that keep a signal signal_looprail sends now, and the signal each keeps"`
	Offered      *events.Migrate           `json:"offered,omitempty" std:"migrate" jsonschema:"in a full answer, the offer to update the files of an older spec major, kept once it closed"`
	Migrated     *events.Migrated          `json:"migrated,omitempty" std:"migrated" jsonschema:"what the update of the files of an older spec major wrote"`
	States       []StateOutput             `json:"states,omitempty" std:"state" jsonschema:"in a full answer, the run's [state] and that of each looprail step's run, in the order they started"`
	Dropped      int                       `json:"dropped_states,omitempty" std:"state" jsonschema:"how many states of looprail steps' runs are no longer kept"`
	Operator     *OperatorOutput           `json:"operator,omitempty" std:"operator"`
	Limited      []string                  `json:"limited,omitempty" std:"step.outcome" jsonschema:"the steps whose harness hit a usage or rate limit, or a 4xx or 5xx API error from its provider: resume the run once the limit resets or the provider recovers"`
	Errors       []string                  `json:"errors,omitempty" std:"error"`
	Limits       map[string]events.Limit   `json:"limits,omitempty" std:"limits.limits" jsonschema:"the limit slots the run holds and waits for, by limit key"`
	LastEvent    *time.Time                `json:"last_event,omitempty"`
	Exit         *int                      `json:"exit,omitempty" std:"done.exit"`
	LastOutput   []string                  `json:"last_output,omitempty" jsonschema:"the run's last output lines, without colour codes or harness noise: a failed run's says why"`
	Follow       *FollowOutput             `json:"follow,omitempty"`
	Missing      string                    `json:"missing_step,omitempty" jsonschema:"the step named by step, which the run does not have"`
	Resumable    bool                      `json:"resumable"`
	Foreign      bool                      `json:"foreign,omitempty" jsonschema:"another process runs it: the server answers it and sends it controls, and only that process cancels or resumes it"`
	PID          int                       `json:"pid,omitempty"`
	Dir          string                    `json:"dir"`
	Logs         string                    `json:"logs,omitempty" std:"run.logs" jsonschema:"the run's log folder, relative to dir"`
	Checkpoint   string                    `json:"checkpoint,omitempty" std:"run.checkpoint" jsonschema:"the run's checkpoint file, relative to dir"`
}

// StateOutput is one run's [state] in a RunOutput.
type StateOutput struct {
	Key     string         `json:"key,omitempty" std:"state.loop_path" jsonschema:"the loop path of a looprail step's run, as w@3[0], empty for the run's own state"`
	Prefix  string         `json:"prefix,omitempty" std:"state.run" jsonschema:"the prefix that run's steps show under, as the keys of inputs"`
	Session int            `json:"session,omitempty" std:"run.state" jsonschema:"the session of the run that last started it"`
	Values  map[string]any `json:"values,omitempty" std:"state.values" jsonschema:"the whole state now"`
	Changes int            `json:"changes,omitempty" std:"state.change" jsonschema:"how many changes it had since the run started"`
}

// SessionOutput is how one session of a run ended.
type SessionOutput struct {
	N       int             `json:"n" std:"run.state"`
	Exit    *int            `json:"exit,omitempty" std:"done.exit"`
	End     string          `json:"end,omitempty" std:"done.end"`
	Changes *events.Changes `json:"changes,omitempty" std:"done.changes"`
}

// StepOutput is one step of a RunOutput.
type StepOutput struct {
	Name     string     `json:"name" std:"step.step"`
	Shown    string     `json:"shown,omitempty" std:"step.step,operator.kind,operator.step,operator.item,operator.text" jsonschema:"its name with each looprail step's item in it named by the title the operator gave its run, as run-waves[wave 3]/single-ticket[#1563]/code; absent when no such item has a title"`
	LoopPath string     `json:"loop_path,omitempty" std:"step.loop_path" jsonschema:"on a step of a looprail step's run, its name with the loop of each looprail step above it, as w@3[0]/ci"`
	Kind     string     `json:"kind,omitempty" std:"design.steps.kind"`
	Status   string     `json:"status" std:"step.status"`
	Started  *time.Time `json:"started,omitempty" std:"step.started_at"`
	Finished *time.Time `json:"finished,omitempty" std:"step.finished_at"`
	Elapsed  string     `json:"elapsed,omitempty" std:"step.started_at,step.finished_at" jsonschema:"how long the step has run, as 3m07s, until the answer for a running step; absent before it starts"`
	Model    string     `json:"model,omitempty" std:"step.model" jsonschema:"the harness and model of an agent step"`
	// Tokens is a pointer so a step that spent none leaves it out.
	Tokens       *events.Tokens  `json:"tokens,omitempty" std:"step.tokens" jsonschema:"what the step's agents spent over all its loops: input with cached tokens and output of the turns that ended, and the context of a running turn; unknown: a cut-off turn went unreported"`
	Brief        string          `json:"brief,omitempty" std:"step.brief" jsonschema:"the path of the step's brief file"`
	Input        string          `json:"input,omitempty" std:"step.input" jsonschema:"a one-line summary of what the step is given"`
	Output       string          `json:"output,omitempty" std:"step.output" jsonschema:"a one-line summary of what the step produced"`
	Outputs      map[string]any  `json:"outputs,omitempty" std:"step.outputs,step.outputs.<name>" jsonschema:"what the step wrote once it ended, by name"`
	Changes      *events.Changes `json:"changes,omitempty" std:"step.changes"`
	Loops        int             `json:"loops,omitempty" std:"step.loops"`
	Retries      []string        `json:"retries,omitempty" std:"step.retry,step.feedback" jsonschema:"the feedback of each retry of the step's current loop, in order, empty for one with none or no longer kept"`
	Accepted     *bool           `json:"accepted,omitempty" std:"step.accepted"`
	Items        []ItemOutput    `json:"items,omitempty" std:"step.item" jsonschema:"a for_each step's items, by index; in a run in short only those that run or failed, without outputs: get_looprail_steps with step pages through every one, following next_page"`
	ItemsTotal   int             `json:"items_total,omitempty" std:"step.item" jsonschema:"in a run in short, how many items the for_each step has"`
	ItemCounts   map[string]int  `json:"item_counts,omitempty" std:"step.item,step.status" jsonschema:"in a run in short, how many of the for_each step's items are in each status"`
	Waiting      string          `json:"waiting,omitempty" std:"step.waiting,question.description" jsonschema:"what a running step waits for, such as a slot, or a wait step's description while it waits on its condition"`
	Outcome      string          `json:"outcome,omitempty" std:"step.outcome" jsonschema:"how the step ended, such as limited"`
	Decision     string          `json:"decision,omitempty" std:"step.status,step.loops,step.retry" jsonschema:"what the run last decided about the step's run: a gate's verdict, a skip, a failure, a person's retry or a loop going round"`
	Error        string          `json:"error,omitempty" std:"step.error" jsonschema:"the first line of the step's error"`
	Ended        string          `json:"ended,omitempty" std:"step.status,step.outcome,step.error" jsonschema:"for a wait step that settled, how its wait ended, in the words every front end uses: its condition held, it timed out, or its condition failed with why"`
	Failover     string          `json:"failover,omitempty" std:"step.failover" jsonschema:"how a failure of the step was handled when on_fail did not apply"`
	Session      string          `json:"session,omitempty" std:"step.session" jsonschema:"why the step's named agent got a new session"`
	Tools        int             `json:"tools,omitempty" std:"step.tools" jsonschema:"how many tool calls the step's agents started"`
	Log          string          `json:"log,omitempty" std:"step.log" jsonschema:"the folder of the log records of the step's latest run, relative to the run folder"`
	OutputLog    string          `json:"output_log,omitempty" std:"step.output_log" jsonschema:"the output.log of a shell or script step's latest run, relative to the run folder"`
	StartState   string          `json:"start_state,omitempty" std:"step.start_state" jsonschema:"the run's state as the step's latest run saw it at its start, as a file relative to the run folder"`
	OperatorNote string          `json:"operator_note,omitempty" std:"step.note"`
	Files        *events.Files   `json:"files,omitempty" std:"step.files" jsonschema:"what the step named by step read, edited and ran"`
}

// ItemOutput is one item of a for_each step.
type ItemOutput struct {
	Index      int            `json:"index" std:"step.item"`
	Label      string         `json:"label,omitempty" std:"step.label" jsonschema:"the item's value as JSON, cut"`
	Title      string         `json:"title,omitempty" std:"operator.kind,operator.step,operator.item,operator.text" jsonschema:"the title the operator gave the run of a looprail step's item, which names it in place of its index, as #1563"`
	Status     string         `json:"status" std:"step.status"`
	Error      string         `json:"error,omitempty" std:"step.error" jsonschema:"the first line of the item's error"`
	Outcome    string         `json:"outcome,omitempty" std:"step.outcome"`
	Started    *time.Time     `json:"started,omitempty" std:"step.started_at"`
	Finished   *time.Time     `json:"finished,omitempty" std:"step.finished_at"`
	Model      string         `json:"model,omitempty" std:"step.model"`
	Output     string         `json:"output,omitempty" std:"step.output"`
	Tokens     *events.Tokens `json:"tokens,omitempty" std:"step.tokens"`
	Outputs    map[string]any `json:"outputs,omitempty" std:"step.outputs,step.outputs.<name>"`
	Tools      int            `json:"tools,omitempty" std:"step.tools"`
	Log        string         `json:"log,omitempty" std:"step.log"`
	OutputLog  string         `json:"output_log,omitempty" std:"step.output_log"`
	StartState string         `json:"start_state,omitempty" std:"step.start_state"`
	Tries      int            `json:"tries,omitempty" std:"step.status,step.started_at" jsonschema:"how many times the item ran before the run it is on, counting those no longer kept"`
}

// RequestOutput is one pending request of a RunOutput.
type RequestOutput struct {
	ID           string              `json:"id" std:"question.id"`
	Kind         string              `json:"kind" std:"question,inputs,confirm,migrate,checkpoint,proceed,authorize"`
	Step         string              `json:"step,omitempty" std:"question.step"`
	Item         *int                `json:"item,omitempty" std:"question.item"`
	Ask          string              `json:"ask,omitempty" std:"question.ask,checkpoint.saved,checkpoint.finished,proceed.why"`
	About        string              `json:"about,omitempty" std:"question.about"`
	Command      *events.CommandAsk  `json:"command,omitempty" std:"question.command" jsonschema:"for a question about the operator's command, the command it asks to run and where"`
	Confirm      *events.Confirm     `json:"confirm,omitempty" std:"confirm" jsonschema:"for the confirm request, the run's inputs, agents and limits to review"`
	Migrate      *events.Migrate     `json:"migrate,omitempty" std:"migrate" jsonschema:"for the migrate request, the files it would update, each with its diff and the places it leaves by hand"`
	Authorize    *events.Authorize   `json:"authorize,omitempty" std:"authorize" jsonschema:"for the authorize request, the MCP servers or agent harnesses to sign in to, where each stands and the link to open; a harness also has its methods, terminal lines, hint and error"`
	Schema       any                 `json:"schema,omitempty" std:"inputs.fields,inputs.fields.name,inputs.fields.description,inputs.fields.default,inputs.fields.schema,question.schema" jsonschema:"the input form's fields, or an agent's form question's schema"`
	Errors       []events.Error      `json:"errors,omitempty" std:"error" jsonschema:"what is still wrong with the inputs or the last answer, one per field"`
	Choices      []string            `json:"choices,omitempty" std:"question.choices"`
	Failure      *events.Failure     `json:"failure,omitempty" std:"question.failure" jsonschema:"what failed: the error, the end of its output, its log folder, and the operator's response"`
	Source       string              `json:"source,omitempty" std:"question.source"`
	QuestionKind string              `json:"question_kind,omitempty" std:"question.kind"`
	Options      []events.Option     `json:"options,omitempty" std:"question.options"`
	Default      any                 `json:"default,omitempty" std:"question.default"`
	Attachments  []events.Attachment `json:"attachments,omitempty" std:"question.attachments"`
	Proposal     *events.Proposal    `json:"proposal,omitempty" std:"question.proposal" jsonschema:"the answer the run's operator proposes, which only a person decides to give"`
	Answer       string              `json:"answer" jsonschema:"the provide_looprail_input arguments that answer it"`
	Decline      string              `json:"decline,omitempty" jsonschema:"the provide_looprail_input arguments that leave an agent's question to the agent"`
	Recommended  string              `json:"recommended,omitempty" jsonschema:"the provide_looprail_input arguments that give the operator's recommended answer, only if the user takes it"`
	Proposed     string              `json:"proposed,omitempty" jsonschema:"the provide_looprail_input arguments that give the operator's proposal, only if the user takes it"`
	Terminal     string              `json:"terminal,omitempty" jsonschema:"for a run another process runs, the looprail runs answer command the user answers it with from a terminal"`
}

// WaitOutput is a wait step of a RunOutput that waits on its condition.
type WaitOutput struct {
	ID          string     `json:"id" std:"question.id"`
	Step        string     `json:"step" std:"question.step"`
	Item        *int       `json:"item,omitempty" std:"question.item"`
	Description string     `json:"description" std:"question.description" jsonschema:"what the step waits for: show it as waiting for: <description>"`
	Until       string     `json:"until" std:"question.until" jsonschema:"the condition the step waits on: file, command, signal or api"`
	Since       *time.Time `json:"since,omitempty" std:"question.since" jsonschema:"when the step began to wait"`
	Waited      string     `json:"waited,omitempty" std:"question.since" jsonschema:"how long the step has waited, as 3m07s, until the answer"`
	Attempt     int        `json:"attempt,omitempty" std:"question.attempt" jsonschema:"the attempt under way, from 1"`
	Attempts    int        `json:"attempts,omitempty" std:"question.attempts" jsonschema:"how many attempts the step may make, its retries and its first"`
	Timeout     string     `json:"timeout,omitempty" std:"question.timeout" jsonschema:"the step's timeout, as written; absent with none"`
	TimeoutAt   *time.Time `json:"timeout_at,omitempty" std:"question.timeout_at" jsonschema:"when the attempt's timeout runs out; absent with none, and in a retry_delay"`
	TimeoutLeft string     `json:"timeout_left,omitempty" std:"question.timeout_at" jsonschema:"how much of the attempt's timeout is left, as 3m07s, at the answer"`
	RetryAt     *time.Time `json:"retry_at,omitempty" std:"question.retry_at" jsonschema:"set while the step is in its retry_delay: when its next attempt starts to wait"`
	TakesSignal bool       `json:"takes_signal,omitempty" std:"question.takes_signal" jsonschema:"for until.signal: the step takes a signal now, which signal_looprail sends to release or fail it; no other wait can be ended by hand"`
	Runs        string     `json:"runs,omitempty" std:"question.runs" jsonschema:"for until.command: the command that runs, its hidden values masked"`
	API         *WaitAPI   `json:"api,omitempty" std:"question.api" jsonschema:"for until.api: what its requests met in the attempt under way"`
}

// WaitAPI is what the requests of a wait on until.api met in the attempt
// under way.
type WaitAPI struct {
	Requests      int        `json:"requests" std:"question.api.requests" jsonschema:"how many requests the attempt under way sent"`
	Status        int        `json:"status,omitempty" std:"question.api.status" jsonschema:"the status code of the last answer; absent before the first"`
	Unanswered    int        `json:"unanswered" std:"question.api.unanswered" jsonschema:"how many requests in a row got no answer"`
	MaxUnanswered int        `json:"max_unanswered" std:"question.api.max_unanswered" jsonschema:"how many requests in a row may get no answer before the step fails"`
	NextAt        *time.Time `json:"next_at,omitempty" std:"question.api.next_at" jsonschema:"when the next request is sent; absent while one is under way"`
}

// OperatorOutput is the run's operator.
type OperatorOutput struct {
	State string `json:"state" std:"operator.kind"`
	Error string `json:"error,omitempty" std:"operator.text" jsonschema:"why it failed; its failure questions stand"`
	Note  string `json:"note,omitempty" std:"operator.text" jsonschema:"its latest note on the run"`
	// Status is a pointer so a run whose operator posted no update leaves
	// it out.
	Status *OperatorStatusOutput `json:"status,omitempty" std:"operator" jsonschema:"its latest status update, absent before its first"`
}

// OperatorStatusOutput is the latest status update the run's operator
// posted. The estimate's times are the operator's own or, when it gave
// none, looprail's, computed from the run's timings; the ETA's Source says
// which.
type OperatorStatusOutput struct {
	Posted     time.Time  `json:"posted" jsonschema:"when the server read it"`
	Headline   string     `json:"headline" std:"operator.headline" jsonschema:"one line on how the run goes"`
	Detail     string     `json:"detail,omitempty" std:"operator.detail" jsonschema:"a paragraph on what the run does and why"`
	Worries    []string   `json:"worries,omitempty" std:"operator.worries" jsonschema:"what worries the operator, one short line each"`
	Estimate   string     `json:"estimate" std:"operator.eta" jsonschema:"when the work ends, in words, from the time of the answer: such as about 12 to 20 min more, or unknown when the update has no eta or its latest time passed, or finished once the run ended"`
	ETA        *ETAOutput `json:"eta,omitempty" std:"operator.eta" jsonschema:"the earliest and the latest time the update gave for the work's end, absent when it gave none; once the latest passed the estimate says unknown, and once the run ended it says finished"`
	Confidence string     `json:"confidence" std:"operator.confidence" jsonschema:"how confident the operator is of the estimate: high, medium or low"`
}

// ETAOutput is the estimate of a status update.
type ETAOutput struct {
	From   time.Time `json:"from" std:"operator.eta.from" jsonschema:"the earliest time the work ends"`
	To     time.Time `json:"to" std:"operator.eta.to" jsonschema:"the latest time the work ends"`
	Basis  string    `json:"basis,omitempty" std:"operator.eta.basis" jsonschema:"what the times rest on"`
	Source string    `json:"source,omitempty" std:"operator.eta.source" jsonschema:"who made the range: operator for its own estimate, computed for the one looprail computes from the run's timings"`
	Check  string    `json:"check,omitempty" std:"operator.eta.check" jsonschema:"for the operator's own estimate: a sentence that gives looprail's range, when the middles of the two ranges are more than about 3 times apart"`
}

// FollowOutput is the commands that follow the run.
type FollowOutput struct {
	Terminal string `json:"terminal"`
	Browser  string `json:"browser"`
}

// ChangeOutput is one change of a since answer.
type ChangeOutput struct {
	Version uint64 `json:"version"`
	What    string `json:"what" jsonschema:"step, request or state"`
	Name    string `json:"name,omitempty"`
	Kind    string `json:"kind,omitempty"`
	Step    string `json:"step,omitempty"`
	From    string `json:"from,omitempty"`
	To      string `json:"to"`
	Text    string `json:"text"`
}

// EventsOutput is the answer of get_looprail_events: the run as a brief
// status of it shows it, with its static inputs and a page of its events.
type EventsOutput struct {
	RunOutput
	// Loop is the looprail's name, as looprail is, under the key the events
	// answer and the task's meta always gave it.
	Loop string `json:"loop,omitempty" std:"design.looprail" jsonschema:"the looprail's name, as looprail"`
	// Inputs are the run's own static inputs, as its run event gave them,
	// or before that event the inputs the server started its runner with.
	// It takes the place of RunOutput's inputs by prefix, which keeps the
	// answer's inputs as they always were: get_looprail_inputs gives the
	// inputs of the runs of the looprail steps.
	Inputs map[string]any `json:"inputs,omitempty" std:"run.inputs"`
	// Updated is when the run entered its state.
	Updated time.Time `json:"updated"`
	// Events are the page's events, oldest first. One too large for a page
	// alone has its largest fields left out, and left_out names them.
	Events []json.RawMessage `json:"events" jsonschema:"the page's events, oldest first; one too large for a page alone has its largest fields left out, which its left_out names"`
	// Cursor is the number of the last event given, which after takes to
	// give the events after it.
	Cursor int `json:"cursor"`
	// After is the cursor again when the server keeps events after the
	// page, which a call with it as after gives.
	After *int `json:"after,omitempty" jsonschema:"set when more events follow the page: the after of the call that gives them"`
	// Next is the get_looprail_status call that gives the rest of the run.
	Next string `json:"next"`
	// LeftOut names the parts of the run in short too large for the page,
	// which it comes without.
	LeftOut []string `json:"left_out,omitempty" jsonschema:"the parts of the run as a brief status gives it too large for the page, as inputs or pending, which it comes without: next names the calls that give them"`
	// Dropped counts the events after the one asked for that the server no
	// longer keeps.
	Dropped int `json:"dropped,omitempty"`
	// More is the get_looprail_events call that gives the events the server
	// keeps before these, empty when it keeps none.
	More string `json:"more,omitempty"`
}

// runOutput is rv as v shows it, with the elapsed times at now.
func runOutput(rv runView, v view, now time.Time) RunOutput {
	m, f := rv.m, rv.facts
	done, total := stepCounts(m.Steps)
	out := RunOutput{ID: f.ID, Title: strings.Join(strings.Fields(m.Title), " "), TitleBy: m.TitleBy, State: rv.state, Note: f.Note, Started: f.Started, Finished: f.Finished,
		File: f.File, Line: machineLine(rv), Done: done, Total: total, Steps: []StepOutput{}, Pending: []RequestOutput{}, Limited: limited(m), Errors: runErrors(rv),
		Resumable: f.Resumable && rv.state != runPassed, Foreign: f.Foreign, PID: f.PID, Dir: f.Dir,
		Session: m.Session, Pause: m.Pause, Controls: m.Controls, Ask: m.Ask, Resume: m.Resume, End: m.End, Signals: m.Signals,
		Logs: m.Logs, Checkpoint: m.Checkpoint, Migrated: m.Migrated}
	out.Starting = live(rv.state) && (m.State == "" || m.State == events.RunStarting)
	for prefix, in := range m.Inputs {
		if prefix != "" {
			out.InputRuns++
		} else if in != nil {
			out.Inputs = map[string]map[string]any{"": in}
		}
	}
	if m.Design != nil {
		out.Looprail = m.Design.Looprail
	}
	for _, s := range m.Sessions {
		out.Sessions = append(out.Sessions, SessionOutput{N: s.N, Exit: s.Exit, End: s.End, Changes: s.Changes})
	}
	whole := v.whole(rv)
	// capped is a normal or full answer about a live run with too many
	// steps to list: it lists those a brief one does, and no earlier loops.
	capped := whole && live(rv.state) && len(m.Steps) > maxSteps
	if whole {
		out.Outputs = m.Outputs
		out.Changes = m.Changes
		out.WaitMs = m.WaitMs
	}
	if op := m.Operator; op != nil && !v.listed && v.since == nil && v.detail != DetailBrief {
		out.Operator = &OperatorOutput{State: op.State, Error: op.Error, Note: op.Note, Status: statusUpdateOutput(op.Status, m.Exit != nil, rv.posted, now)}
	}
	if v.full() {
		out.LastEvent, out.Exit = rv.lastEvent, runExit(rv)
		if live(rv.state) && len(m.Limits) > 0 {
			out.Limits = m.Limits
		}
		out.Offered, out.Dropped = m.Offered, m.DroppedStates
		for _, st := range m.States {
			out.States = append(out.States, StateOutput{Key: st.Key, Prefix: st.Prefix, Session: st.Session, Values: st.Values, Changes: st.Changes})
		}
		for _, s := range m.Earlier {
			if capped {
				break
			}
			out.Earlier = append(out.Earlier, stepOutput(s, now, false))
		}
		q := "'" + strings.ReplaceAll(f.Dir, "'", `'\''`) + "'"
		out.Follow = &FollowOutput{Terminal: "looprail runs status --watch " + q, Browser: "looprail runs status --web " + q}
	}
	if v.full() || rv.state == runFailed && !v.listed {
		out.LastOutput = readableOutput(f.Output)
	}
	for _, s := range m.Steps {
		if t := s.Tokens; t != nil && whole {
			if out.Tokens == nil {
				out.Tokens = &events.Tokens{}
			}
			out.Tokens.In, out.Tokens.Out, out.Tokens.Context = out.Tokens.In+t.In, out.Tokens.Out+t.Out, out.Tokens.Context+t.Context
			out.Tokens.Unknown = out.Tokens.Unknown || t.Unknown
		}
		if (!whole || capped) && s.Status != model.Running && s.Status != model.Failed && (v.step == "" || s.Name != v.step) {
			continue
		}
		so := runStepOutput(m, s, now, s.Name == v.step)
		if v.short() || capped {
			shortItems(&so)
		}
		out.Steps = append(out.Steps, so)
	}
	if capped {
		out.StepsLeftOut = len(m.Steps) - len(out.Steps)
	}
	for _, r := range m.Requests {
		out.Pending = append(out.Pending, requestOutput(rv, r))
	}
	for _, w := range m.Waits {
		out.Waiting = append(out.Waiting, waitOutput(w, now))
	}
	return out
}

// runExit is the run's exit code: its done event's, else how the server's
// runner of it exited.
func runExit(rv runView) *int {
	if rv.m.Exit != nil {
		return rv.m.Exit
	}
	return rv.facts.Exit
}

// limited are the steps whose harness hit a usage limit or an API error,
// as their latest events say, or an item's.
func limited(m *model.Run) []string {
	var out []string
	for _, s := range m.Steps {
		if s.Outcome == model.OutcomeLimited || slices.ContainsFunc(s.Items, func(it *model.Item) bool { return it.Outcome == model.OutcomeLimited }) {
			out = append(out, s.Name)
		}
	}
	return out
}

// runErrors are the run's latest errors: the error events no request
// holds and that refuse no reply, which the call that sent the reply says,
// then what went wrong in the server itself.
func runErrors(rv runView) []string {
	var out []string
	for _, e := range rv.m.Errors {
		if e.Reply != "" {
			continue
		}
		msg := e.Error
		for _, part := range []string{e.Field, e.ID, e.Step, e.Message} {
			if part != "" {
				msg += ": " + part
			}
		}
		out = append(out, msg)
	}
	out = append(out, rv.facts.Errors...)
	if rv.followErr != "" {
		out = append(out, rv.followErr)
	}
	if rv.m.Exit == nil && rv.facts.ExitErr != "" && !live(rv.state) {
		out = append(out, "looprail run ended without a done event: "+rv.facts.ExitErr)
	}
	if len(out) > keepErrors {
		out = out[len(out)-keepErrors:]
	}
	return out
}

// waitOutput is the wait w, with its times at now.
func waitOutput(w *model.Wait, now time.Time) WaitOutput {
	wo := WaitOutput{ID: w.ID, Step: w.Step, Item: w.Item, Description: w.Description, Until: w.Until, Since: w.Since,
		Attempt: w.Attempt, Attempts: w.Attempts, Timeout: w.Timeout, TimeoutAt: w.TimeoutAt, RetryAt: w.RetryAt,
		TakesSignal: w.TakesSignal, Runs: w.Runs}
	if w.Since != nil {
		wo.Waited = text.Elapsed(w.Since, nil, now)
	}
	if w.TimeoutAt != nil {
		wo.TimeoutLeft = text.Elapsed(&now, w.TimeoutAt, now)
	}
	if w.API != nil {
		api := WaitAPI(*w.API)
		wo.API = &api
	}
	return wo
}

// runStepOutput is the step s of the run m as stepOutput gives it, with
// what its wait waits for while the step shows no other wait.
func runStepOutput(m *model.Run, s *model.Step, now time.Time, files bool) StepOutput {
	so := stepOutput(s, now, files)
	if shown := m.ShownName(s.Name); shown != s.Name {
		so.Shown = shown
	}
	if w := m.WaitOf(s.Name, nil); w != nil && so.Waiting == "" {
		so.Waiting = w.Description
	}
	return so
}

// stepOutput is the step s with its elapsed time at now, and its files
// when files is set.
func stepOutput(s *model.Step, now time.Time, files bool) StepOutput {
	e, _, _ := strings.Cut(s.Error, "\n")
	out := StepOutput{Name: s.Name, LoopPath: s.LoopPath, Kind: s.Kind, Status: s.Status, Started: s.Started, Finished: s.Finished, Model: s.Model, Tokens: s.Tokens,
		Brief: s.Brief, Input: s.Input, Output: s.Output, Outputs: s.Outputs, Changes: s.Changes, Loops: s.Loops, Retries: retries(s),
		Outcome: s.Outcome, Decision: s.Decision, Error: e, Failover: s.Failover, Session: s.SessionWhy, Tools: s.Tools, Log: s.Log, OutputLog: s.OutputLog, StartState: s.StartState,
		OperatorNote: strings.Join(strings.Fields(s.Note), " ")}
	if files {
		out.Files = s.Files
	}
	if s.Started != nil {
		out.Elapsed = text.Elapsed(s.Started, s.Finished, now)
	}
	if s.Status == model.Passed {
		out.Accepted = s.Accepted
	}
	if s.Status == model.Running {
		out.Waiting = s.Waiting
	}
	if s.Kind == spec.KindWait {
		out.Ended = model.WaitEnd(s.Status, s.Outcome, s.Error)
	}
	for _, it := range s.Items {
		out.Items = append(out.Items, itemOutput(it))
	}
	return out
}

// shortItems keeps of the items of the for_each step so those that run or
// failed, without their outputs, and counts them all and by status.
func shortItems(so *StepOutput) {
	if len(so.Items) == 0 {
		return
	}
	so.ItemsTotal, so.ItemCounts = len(so.Items), map[string]int{}
	var kept []ItemOutput
	for _, it := range so.Items {
		so.ItemCounts[it.Status]++
		if it.Status == model.Running || it.Status == model.Failed {
			it.Outputs = nil
			kept = append(kept, it)
		}
	}
	so.Items = kept
}

// itemOutput is the item it of a for_each step.
func itemOutput(it *model.Item) ItemOutput {
	ie, _, _ := strings.Cut(it.Error, "\n")
	return ItemOutput{Index: it.Index, Label: it.Label, Title: it.Title, Status: it.Status, Error: ie, Outcome: it.Outcome, Started: it.Started,
		Finished: it.Finished, Model: it.Model, Output: it.Output, Tokens: it.Tokens, Outputs: it.Outputs, Tools: it.Tools, Log: it.Log,
		OutputLog: it.OutputLog, StartState: it.StartState, Tries: len(it.Attempts) + it.Dropped}
}

// retries is the feedback of each retry of the step's current loop, in
// order: the run it is on holds the latest, and the attempts it keeps the
// others, "" for one no longer kept.
func retries(s *model.Step) []string {
	if s.Retry == 0 {
		return nil
	}
	out := make([]string, s.Retry)
	out[s.Retry-1] = s.Feedback
	for _, a := range s.Attempts {
		if a.Loop == s.Loops && a.Retry > 0 && a.Retry < s.Retry {
			out[a.Retry-1] = a.Feedback
		}
	}
	return out
}

// requestOutput is the pending request r of the run rv, with the calls
// that answer it.
func requestOutput(rv runView, r *model.Request) RequestOutput {
	id := rv.facts.ID
	out := RequestOutput{ID: r.ID, Kind: requestKind(r), Step: r.Step, Item: r.Item, Ask: requestAsk(r), About: r.About, Command: r.Command, Confirm: r.Confirm, Migrate: r.Migrate, Authorize: r.Authorize,
		Errors: r.Errors, Choices: r.Choices,
		Failure: r.Failure, Source: r.Source, Options: r.Options, Default: r.Default, Attachments: r.Attachments, Proposal: r.Proposal,
		Answer: answerCall(id, r), Recommended: recommendedCall(id, r), Proposed: proposalCall(id, r)}
	switch {
	case r.Kind == model.KindInputs:
		out.Schema = r.Fields
	case len(r.Schema) > 0:
		var schema any
		if json.Unmarshal(r.Schema, &schema) == nil {
			out.Schema = schema
		}
	}
	if typed(r) {
		out.QuestionKind = kindName(r)
	}
	if agent(r) {
		out.Decline = declineCall(id, r)
	}
	if f := r.Failure; f != nil {
		failure := *f
		failure.Output = strings.Join(readableOutput(strings.Split(strings.TrimRight(f.Output, "\n"), "\n")), "\n")
		out.Failure = &failure
		if out.Ask == "" {
			out.Ask = "step " + r.Step + " failed: " + f.Error
		}
	}
	if rv.facts.Foreign && rv.answers != nil {
		out.Terminal = foreignAnswer(rv.answers, rv.facts.Dir, r)
	}
	return out
}

// requestAsk is what the request r asks, in words: a question's ask, and
// for any other request what the run waits for.
func requestAsk(r *model.Request) string {
	switch r.Kind {
	case model.KindCheckpoint:
		finished := "nothing"
		if len(r.Finished) > 0 {
			finished = strings.Join(r.Finished, ", ")
		}
		saved := ""
		if r.Saved != nil {
			saved = " saved " + r.Saved.Format(time.RFC3339)
		}
		return fmt.Sprintf("The run folder has a checkpoint%s, with %s finished. Continue from it (true), or start from the first step (false)?", saved, finished)
	case model.KindProceed:
		return fmt.Sprintf("The checkpoint no longer matches: %s. Continue from it anyway (true), or stop (false)?", r.Why)
	case model.KindMigrate:
		return "The looprail files are of an older spec major: update them before the run starts, or stop?"
	case model.KindConfirm:
		return "Review the run's inputs, models and limits, then start it or cancel it."
	case model.KindAuthorize:
		return authorizeAsk(r.Authorize)
	}
	return r.Ask
}

func changeOutput(d Delta) ChangeOutput {
	return ChangeOutput{Version: d.Version, What: d.What, Name: d.Name, Kind: d.Kind, Step: d.Step, From: d.From, To: d.To, Text: deltaText(d)}
}

// readableOutput is the last output without colour codes or harness noise.
func readableOutput(lines []string) []string {
	var out []string
	for _, line := range lines {
		line = ansiCode.ReplaceAllString(line, "")
		if harnessNoise.MatchString(line) {
			continue
		}
		out = append(out, line)
	}
	return out
}

// authorizeAsk is what the authorize request a asks, in words: the server
// open, with its link, or the one that failed, with why; on a form of
// harnesses, harnessAsk's.
func authorizeAsk(a *events.Authorize) string {
	if len(a.Harnesses) > 0 {
		return harnessAsk(a)
	}
	for _, s := range a.Servers {
		switch s.State {
		case events.AuthorizeOpen:
			return fmt.Sprintf("Sign in to MCP server %s (%s): open %s in a browser and sign in. On this machine the run takes the sign-in itself; elsewhere, paste the address the browser ended on.", s.Name, s.URL, s.Link)
		case events.AuthorizeFailed:
			return fmt.Sprintf("The sign-in to MCP server %s (%s) failed: %s. Try again, which makes a new link, or cancel.", s.Name, s.URL, s.Error)
		case events.AuthorizeWaiting:
			return fmt.Sprintf("MCP server %s (%s): %s.", s.Name, s.URL, s.Error)
		}
	}
	return "Sign in to the run's MCP servers before its steps start."
}

// harnessAsk is what the sign-in to agent harnesses a asks, in words, of
// the harness a person acts on: the method to pick, the link to open and
// the terminal to answer, why it failed, or what it waits for.
func harnessAsk(a *events.Authorize) string {
	h, i := a.ActingHarness()
	if i < 0 {
		return "Every agent harness of the run is signed in or skipped."
	}
	name := "agent harness " + h.Name + " (" + strings.Join(h.Command, " ") + ")"
	var ask string
	switch h.State {
	case events.AuthorizeChoose:
		ask = "Sign in to " + name + ": pick one of its methods."
	case events.AuthorizeOpen:
		ask = "Sign in to " + name + "."
		if h.Link != "" {
			ask += " Open " + h.Link + " in a browser and sign in."
		}
		if h.Redirect != "" {
			ask += " On this machine the run takes the sign-in itself; elsewhere, paste the address the browser ended on."
		}
		if len(h.Terminal) > 0 {
			ask += " Its sign-in printed: " + strings.Join(h.Terminal, " / ")
			if !strings.HasSuffix(ask, ".") {
				ask += "."
			}
		}
		if slices.Contains(events.HarnessActions(h), events.AuthorizeInput) {
			ask += " Type what it asks for with input, only as the user gives it."
		}
	case events.AuthorizeFailed:
		ask = "The sign-in to " + name + " failed: " + h.Error + ". Try again, or cancel."
	case events.AuthorizeWaiting:
		ask = name + ": " + h.Error + "."
	default:
		ask = "Sign in to " + name + " before the run's steps start."
	}
	if h.Skippable && h.State != events.AuthorizeWaiting {
		ask += " Its agents have another llm row, so skip leaves it out."
	}
	return ask
}
