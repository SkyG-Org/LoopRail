package mcpserver

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/supervisor"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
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
	changes []supervisor.Delta
	// expired is the cursor of a since call the run no longer knows, which
	// is answered with the full status.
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
func (v view) whole(st supervisor.Status) bool {
	return !v.listed && (!st.State.Live() || v.since == nil && v.detail != DetailBrief)
}

// runResult is the answer about one run as v shows it: its data, and the
// machine line and cursor.
func runResult(st supervisor.Status, v view) (*mcp.CallToolResult, *StatusOutput) {
	out := runStatus(st, v)
	return out.result(""), out
}

// runStatus is the data of the answer about one run as v shows it.
func runStatus(st supervisor.Status, v view) *StatusOutput {
	st = withFilesOf(st, v.step)
	out := &StatusOutput{Runs: []RunOutput{runOutput(st, v, time.Now())}, Cursor: &st.Version, Since: v.since, Expired: v.expired, Next: nextStep(st)}
	if v.step != "" && !slices.ContainsFunc(st.Steps, func(s supervisor.Step) bool { return s.Name == v.step }) {
		out.Runs[0].Missing = v.step
	}
	for _, d := range v.changes {
		out.Changes = append(out.Changes, changeOutput(d))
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
	return text(parts...)
}

func machineLine(st supervisor.Status) string {
	done, total := stepCounts(st.Steps)
	return fmt.Sprintf("%s %s %s %d/%d", MachineLinePrefix, st.ID, st.State, done, total)
}

// stepCounts counts the steps that passed or were skipped, and every step.
func stepCounts(steps []supervisor.Step) (done, total int) {
	for _, s := range steps {
		if s.Status == "passed" || s.Status == "skipped" {
			done++
		}
	}
	return done, len(steps)
}

func deltaText(d supervisor.Delta) string {
	switch d.What {
	case supervisor.DeltaStep:
		switch {
		case d.To == "running" && (d.From == "" || d.From == "pending"):
			return "step " + d.Name + " started"
		case d.From == "" || d.From == "pending" || d.From == "running":
			return "step " + d.Name + " " + d.To
		}
		return fmt.Sprintf("step %s went from %s to %s", d.Name, d.From, d.To)
	case supervisor.DeltaRequest:
		what := d.Kind + " " + d.Name
		if d.Kind != supervisor.KindQuestion {
			what = d.Kind + " request"
		}
		if d.Step != "" {
			what += " (step " + d.Step + ")"
		}
		if d.To == supervisor.RequestOpen {
			return what + " opened"
		}
		return what + " was answered or closed"
	}
	return fmt.Sprintf("the run went from %s to %s", d.From, d.To)
}

// pollCall is the get_looprail_status call that follows the run after this
// answer: since the answer's cursor, so it answers at once on a change it
// would otherwise miss, waiting a short while for a step or the state.
func pollCall(st supervisor.Status) string {
	return call(map[string]any{"run_id": st.ID, "since": st.Version, "wait_for": string(supervisor.WaitStep), "wait_seconds": pollWait})
}

// listResult is the answer that lists runs: each run in short, or for
// detail full each run's full status. more counts the runs the limit left
// out.
func listResult(all []supervisor.Status, detail string, more int) (*mcp.CallToolResult, *StatusOutput) {
	out := listStatus(all, detail, more)
	return out.result(""), out
}

// listStatus is the data of a listing.
func listStatus(all []supervisor.Status, detail string, more int) *StatusOutput {
	now := time.Now()
	v := view{detail: detail, listed: detail != DetailFull}
	out := &StatusOutput{Runs: []RunOutput{}, More: more, Next: listNext(all)}
	for _, st := range all {
		out.Runs = append(out.Runs, runOutput(withFilesOf(st, ""), v, now))
	}
	return out
}

// listNext is the call to make after a listing: the status of the run that
// waits on an answer, else of the latest live run, else of the latest run.
func listNext(all []supervisor.Status) string {
	if len(all) == 0 {
		return "There is nothing to call."
	}
	pick, why := all[len(all)-1], "for the latest run's status"
	for _, st := range slices.Backward(all) {
		if st.State.Live() {
			pick, why = st, "for the status of the latest live run"
			break
		}
	}
	for _, st := range all {
		if len(st.Pending) > 0 && !st.Foreign {
			pick, why = st, "to see what run "+st.ID+" asks"
			break
		}
	}
	return fmt.Sprintf("Call get_looprail_status %s %s.", call(map[string]any{"run_id": pick.ID, "detail": DetailNormal, "wait_seconds": 0}), why)
}

// filterRuns keeps the runs in state, or every live one for live, and the
// last limit of them; more counts the runs the limit left out.
func filterRuns(all []supervisor.Status, state string, limit int) (kept []supervisor.Status, more int, err error) {
	if state != "" && state != "live" && !slices.ContainsFunc(States(), func(s State) bool { return s.Name == state }) {
		return nil, 0, fmt.Errorf("state is live or a run state, such as running or needs_input, not %q", state)
	}
	for _, st := range all {
		if state == "" || string(st.State) == state || state == "live" && st.State.Live() {
			kept = append(kept, st)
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
	Runs    []RunOutput    `json:"runs" jsonschema:"the run the answer reports, or every run a listing shows"`
	Cursor  *uint64        `json:"cursor,omitempty" jsonschema:"the run's version, which since takes to give only what changed after this answer"`
	Since   *uint64        `json:"since,omitempty" jsonschema:"the cursor the changes are after"`
	Changes []ChangeOutput `json:"changes,omitempty" jsonschema:"what changed since the cursor since, left out when nothing did"`
	Expired *uint64        `json:"expired,omitempty" jsonschema:"the since cursor the run no longer knows, so the answer is its full status"`
	More    int            `json:"more,omitempty" jsonschema:"how many older runs the listing left out; a larger limit lists them"`
	Update  string         `json:"update,omitempty" jsonschema:"each line once a session, maybe in a later answer: a newer looprail release is out and how to install it, or the install is outdated and how to update it, or was updated: show it to the user as it is"`
	Next    string         `json:"next" jsonschema:"the one thing to do next, with the call to make"`
}

// RunOutput is one run in a StatusOutput.
type RunOutput struct {
	ID         string                      `json:"run_id"`
	Looprail   string                      `json:"looprail,omitempty"`
	File       string                      `json:"file,omitempty"`
	Title      string                      `json:"title,omitempty" jsonschema:"the run's title, a person's over the one its operator set"`
	State      string                      `json:"state"`
	Note       string                      `json:"note,omitempty" jsonschema:"what the server says about the run, such as where it found it"`
	Started    time.Time                   `json:"started"`
	Finished   *time.Time                  `json:"finished,omitempty"`
	Line       string                      `json:"line" jsonschema:"the machine line: looprail-run: <id> <state> <done>/<total>"`
	Done       int                         `json:"done" jsonschema:"the steps that passed or were skipped"`
	Total      int                         `json:"total"`
	Steps      []StepOutput                `json:"steps" jsonschema:"every step in the looprail's order, or while a brief or since answer or a listing gives the run in short only the steps that run or failed and the step named by step"`
	Tokens     *supervisor.Tokens          `json:"tokens,omitempty" jsonschema:"what the steps' agents spent so far, summed: input with cached tokens, output, the context of running turns; unknown: a cut-off turn went unreported"`
	Changes    *engine.Changes             `json:"changes,omitempty" jsonschema:"the lines the run's agents added and removed, and the files they edited and read"`
	Outputs    map[string]any              `json:"outputs,omitempty" jsonschema:"the looprail's outputs by name, each value whole, once the run ended"`
	Pending    []RequestOutput             `json:"pending" jsonschema:"what the run waits for a person to answer, each with the call that answers it"`
	Waiting    []WaitOutput                `json:"waiting,omitempty" jsonschema:"the wait steps waiting on their condition, apart from pending: show each as waiting for its description, never as a question; no answer ends one, and only signal_looprail ends one that takes_signal"`
	Operator   *OperatorOutput             `json:"operator,omitempty"`
	Limited    []string                    `json:"limited,omitempty" jsonschema:"the steps whose harness hit a usage or rate limit, or a 4xx or 5xx API error from its provider: resume the run once the limit resets or the provider recovers"`
	Errors     []string                    `json:"errors,omitempty"`
	Limits     map[string]supervisor.Limit `json:"limits,omitempty" jsonschema:"the limit slots the run holds and waits for, by limit key"`
	LastEvent  *time.Time                  `json:"last_event,omitempty"`
	Exit       *int                        `json:"exit,omitempty"`
	LastOutput []string                    `json:"last_output,omitempty" jsonschema:"the run's last output lines, without colour codes or harness noise: a failed run's says why"`
	Follow     *FollowOutput               `json:"follow,omitempty"`
	Missing    string                      `json:"missing_step,omitempty" jsonschema:"the step named by step, which the run does not have"`
	Resumable  bool                        `json:"resumable"`
	Foreign    bool                        `json:"foreign,omitempty" jsonschema:"another process runs it, which only it can answer, cancel or resume"`
	PID        int                         `json:"pid,omitempty"`
	Dir        string                      `json:"dir"`
}

// StepOutput is one step of a RunOutput.
type StepOutput struct {
	Name     string     `json:"name"`
	Kind     string     `json:"kind,omitempty"`
	Status   string     `json:"status"`
	Started  *time.Time `json:"started,omitempty"`
	Finished *time.Time `json:"finished,omitempty"`
	Elapsed  string     `json:"elapsed,omitempty" jsonschema:"how long the step has run, as 3m07s, until the answer for a running step; absent before it starts"`
	Model    string     `json:"model,omitempty" jsonschema:"the harness and model of an agent step"`
	// Tokens is a pointer so a step that spent none leaves it out.
	Tokens       *supervisor.Tokens `json:"tokens,omitempty" jsonschema:"what the step's agents spent over all its loops: input with cached tokens and output of the turns that ended, and the context of a running turn; unknown: a cut-off turn went unreported"`
	Brief        string             `json:"brief,omitempty" jsonschema:"the path of the step's brief file"`
	Input        string             `json:"input,omitempty" jsonschema:"a one-line summary of what the step is given"`
	Output       string             `json:"output,omitempty" jsonschema:"a one-line summary of what the step produced"`
	Changes      *engine.Changes    `json:"changes,omitempty"`
	Loops        int                `json:"loops,omitempty"`
	Retries      []string           `json:"retries,omitempty" jsonschema:"the feedback of each retry of the step's current loop, in order, empty for one with none"`
	Accepted     *bool              `json:"accepted,omitempty"`
	Items        map[string]int     `json:"items,omitempty" jsonschema:"how many of a for_each step's items are in each status"`
	Waiting      string             `json:"waiting,omitempty" jsonschema:"what a running step waits for, such as a slot, or a wait step's description while it waits on its condition"`
	Outcome      string             `json:"outcome,omitempty" jsonschema:"how the step ended, such as limited"`
	Error        string             `json:"error,omitempty" jsonschema:"the first line of the step's error"`
	Ended        string             `json:"ended,omitempty" jsonschema:"for a wait step that settled, how its wait ended, in the words every front end uses: its condition held, it timed out, or its condition failed with why"`
	OperatorNote string             `json:"operator_note,omitempty"`
	Files        *engine.Files      `json:"files,omitempty" jsonschema:"what the step named by step read, edited and ran"`
}

// RequestOutput is one pending request of a RunOutput.
type RequestOutput struct {
	ID           string                  `json:"id"`
	Kind         string                  `json:"kind"`
	Step         string                  `json:"step,omitempty"`
	Item         *int                    `json:"item,omitempty"`
	Ask          string                  `json:"ask,omitempty"`
	About        string                  `json:"about,omitempty"`
	Schema       any                     `json:"schema,omitempty" jsonschema:"the input form's fields, or an agent's form question's schema"`
	Errors       []supervisor.InputError `json:"errors,omitempty" jsonschema:"what is still wrong with the inputs"`
	Choices      []string                `json:"choices,omitempty"`
	Failure      *engine.Failure         `json:"failure,omitempty" jsonschema:"what failed: the error, the end of its output, its log folder, and the operator's response"`
	Source       string                  `json:"source,omitempty"`
	QuestionKind string                  `json:"question_kind,omitempty"`
	Options      []engine.Option         `json:"options,omitempty"`
	Default      any                     `json:"default,omitempty"`
	Attachments  []engine.Attachment     `json:"attachments,omitempty"`
	Proposal     *engine.Proposal        `json:"proposal,omitempty" jsonschema:"the answer the run's operator proposes, which only a person decides to give"`
	Answer       string                  `json:"answer" jsonschema:"the provide_looprail_input arguments that answer it"`
	Decline      string                  `json:"decline,omitempty" jsonschema:"the provide_looprail_input arguments that leave an agent's question to the agent"`
	Recommended  string                  `json:"recommended,omitempty" jsonschema:"the provide_looprail_input arguments that give the operator's recommended answer, only if the user takes it"`
	Proposed     string                  `json:"proposed,omitempty" jsonschema:"the provide_looprail_input arguments that give the operator's proposal, only if the user takes it"`
	Terminal     string                  `json:"terminal,omitempty" jsonschema:"for a run another process runs, the looprail runs answer command the user answers it with from a terminal"`
}

// WaitOutput is a wait step of a RunOutput that waits on its condition.
type WaitOutput struct {
	ID          string     `json:"id"`
	Step        string     `json:"step"`
	Item        *int       `json:"item,omitempty"`
	Description string     `json:"description" jsonschema:"what the step waits for: show it as waiting for: <description>"`
	Until       string     `json:"until" jsonschema:"the condition the step waits on: file, command, signal or api"`
	Since       *time.Time `json:"since,omitempty" jsonschema:"when the step began to wait"`
	Waited      string     `json:"waited,omitempty" jsonschema:"how long the step has waited, as 3m07s, until the answer"`
	Attempt     int        `json:"attempt,omitempty" jsonschema:"the attempt under way, from 1"`
	Attempts    int        `json:"attempts,omitempty" jsonschema:"how many attempts the step may make, its retries and its first"`
	Timeout     string     `json:"timeout,omitempty" jsonschema:"the step's timeout, as written; absent with none"`
	TimeoutAt   *time.Time `json:"timeout_at,omitempty" jsonschema:"when the attempt's timeout runs out; absent with none, and in a retry_delay"`
	TimeoutLeft string     `json:"timeout_left,omitempty" jsonschema:"how much of the attempt's timeout is left, as 3m07s, at the answer"`
	RetryAt     *time.Time `json:"retry_at,omitempty" jsonschema:"set while the step is in its retry_delay: when its next attempt starts to wait"`
	TakesSignal bool       `json:"takes_signal,omitempty" jsonschema:"for until.signal: the step takes a signal now, which signal_looprail sends to release or fail it; no other wait can be ended by hand"`
	Runs        string     `json:"runs,omitempty" jsonschema:"for until.command: the command that runs, its hidden values masked"`
	API         *WaitAPI   `json:"api,omitempty" jsonschema:"for until.api: what its requests met in the attempt under way"`
}

// WaitAPI is what the requests of a wait on until.api met in the attempt
// under way.
type WaitAPI struct {
	Requests      int        `json:"requests" jsonschema:"how many requests the attempt under way sent"`
	Status        int        `json:"status,omitempty" jsonschema:"the status code of the last answer; absent before the first"`
	Unanswered    int        `json:"unanswered" jsonschema:"how many requests in a row got no answer"`
	MaxUnanswered int        `json:"max_unanswered" jsonschema:"how many requests in a row may get no answer before the step fails"`
	NextAt        *time.Time `json:"next_at,omitempty" jsonschema:"when the next request is sent; absent while one is under way"`
}

// OperatorOutput is the run's operator.
type OperatorOutput struct {
	State string `json:"state"`
	Error string `json:"error,omitempty" jsonschema:"why it failed; its failure questions stand"`
	Note  string `json:"note,omitempty" jsonschema:"its latest note on the run"`
	// Status is a pointer so a run whose operator posted no update leaves
	// it out.
	Status *OperatorStatusOutput `json:"status,omitempty" jsonschema:"its latest status update, absent before its first"`
}

// OperatorStatusOutput is the latest status update the run's operator
// posted. The estimate's times are the operator's own or, when it gave
// none, looprail's, computed from the run's timings; the ETA's Source says
// which.
type OperatorStatusOutput struct {
	Posted     time.Time  `json:"posted" jsonschema:"when the operator posted it"`
	Headline   string     `json:"headline" jsonschema:"one line on how the run goes"`
	Detail     string     `json:"detail,omitempty" jsonschema:"a paragraph on what the run does and why"`
	Worries    []string   `json:"worries,omitempty" jsonschema:"what worries the operator, one short line each"`
	Estimate   string     `json:"estimate" jsonschema:"when the work ends, in words, from the time of the answer: such as about 12 to 20 min more, or unknown when the update has no eta or its latest time passed"`
	ETA        *ETAOutput `json:"eta,omitempty" jsonschema:"the earliest and the latest time the update gave for the work's end, absent when it gave none; once the latest passed, the estimate says unknown"`
	Confidence string     `json:"confidence" jsonschema:"how confident the operator is of the estimate: high, medium or low"`
}

// ETAOutput is the estimate of a status update.
type ETAOutput struct {
	From   time.Time `json:"from" jsonschema:"the earliest time the work ends"`
	To     time.Time `json:"to" jsonschema:"the latest time the work ends"`
	Basis  string    `json:"basis,omitempty" jsonschema:"what the times rest on"`
	Source string    `json:"source,omitempty" jsonschema:"who made the range: operator for its own estimate, computed for the one looprail computes from the run's timings"`
	Check  string    `json:"check,omitempty" jsonschema:"for the operator's own estimate: a sentence that gives looprail's range, when the middles of the two ranges are more than about 3 times apart"`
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

// runOutput is st as v shows it, with the elapsed times at now.
func runOutput(st supervisor.Status, v view, now time.Time) RunOutput {
	done, total := stepCounts(st.Steps)
	out := RunOutput{ID: st.ID, Looprail: st.Looprail, Title: st.Title, State: string(st.State), Note: st.Note, Started: st.Started, Finished: st.Finished,
		File: st.File, Line: machineLine(st), Done: done, Total: total, Steps: []StepOutput{}, Pending: []RequestOutput{}, Limited: st.Limited, Errors: st.Errors,
		Resumable: st.Resumable, Foreign: st.Foreign, PID: st.PID, Dir: st.Dir}
	if out.Title == "" && st.Operator != nil {
		out.Title = st.Operator.Title
	}
	out.Title = strings.Join(strings.Fields(out.Title), " ")
	whole := v.whole(st)
	if whole {
		out.Outputs = st.Outputs
		out.Changes = st.Changes
	}
	if op := st.Operator; op != nil && !v.listed && v.since == nil && v.detail != DetailBrief {
		out.Operator = &OperatorOutput{State: op.State, Error: op.Error, Note: op.Note, Status: statusUpdateOutput(op.Status, now)}
	}
	if v.full() {
		out.LastEvent, out.Exit, out.Limits = st.LastEvent, st.Exit, st.Limits
		q := "'" + strings.ReplaceAll(st.Dir, "'", `'\''`) + "'"
		out.Follow = &FollowOutput{Terminal: "looprail runs status --watch " + q, Browser: "looprail runs status --web " + q}
	}
	if v.full() || st.State == supervisor.Failed && !v.listed {
		out.LastOutput = readableOutput(st.Output)
	}
	for _, s := range st.Steps {
		if t := s.Tokens; t != nil && whole {
			if out.Tokens == nil {
				out.Tokens = &supervisor.Tokens{}
			}
			out.Tokens.In, out.Tokens.Out, out.Tokens.Context = out.Tokens.In+t.In, out.Tokens.Out+t.Out, out.Tokens.Context+t.Context
			out.Tokens.Unknown = out.Tokens.Unknown || t.Unknown
		}
		if !whole && s.Status != "running" && s.Status != "failed" && (v.step == "" || s.Name != v.step) {
			continue
		}
		so := stepOutput(s, now)
		if i := slices.IndexFunc(st.Waiting, func(w supervisor.Wait) bool { return w.Step == s.Name }); i >= 0 && so.Waiting == "" {
			so.Waiting = st.Waiting[i].Description
		}
		out.Steps = append(out.Steps, so)
	}
	for _, q := range st.Pending {
		out.Pending = append(out.Pending, requestOutput(st, q))
	}
	for _, w := range st.Waiting {
		out.Waiting = append(out.Waiting, waitOutput(w, now))
	}
	return out
}

// waitOutput is the wait w, with its times at now.
func waitOutput(w supervisor.Wait, now time.Time) WaitOutput {
	wo := WaitOutput{ID: w.ID, Step: w.Step, Item: w.Item, Description: w.Description, Until: w.Until, Since: w.Since,
		Attempt: w.Attempt, Attempts: w.Attempts, Timeout: w.Timeout, TimeoutAt: w.TimeoutAt, RetryAt: w.RetryAt,
		TakesSignal: w.TakesSignal, Runs: w.Runs}
	if w.Since != nil {
		wo.Waited = engine.Elapsed(w.Since, nil, now)
	}
	if w.TimeoutAt != nil {
		wo.TimeoutLeft = engine.Elapsed(&now, w.TimeoutAt, now)
	}
	if w.API != nil {
		api := WaitAPI(*w.API)
		wo.API = &api
	}
	return wo
}

func stepOutput(s supervisor.Step, now time.Time) StepOutput {
	e, _, _ := strings.Cut(s.Error, "\n")
	out := StepOutput{Name: s.Name, Kind: s.Kind, Status: s.Status, Started: s.Started, Finished: s.Finished, Model: s.Model, Tokens: s.Tokens,
		Brief: s.Brief, Input: s.Input, Output: s.Output, Changes: s.Changes, Loops: s.Loops, Retries: s.Retries, Items: s.Items,
		Outcome: s.Outcome, Error: e, OperatorNote: strings.Join(strings.Fields(s.OperatorNote), " "), Files: s.Files}
	if s.Started != nil {
		out.Elapsed = engine.Elapsed(s.Started, s.Finished, now)
	}
	if s.Status == "passed" {
		out.Accepted = s.Accepted
	}
	if s.Status == "running" {
		out.Waiting = s.Waiting
	}
	if s.Kind == spec.KindWait {
		out.Ended = model.WaitEnd(s.Status, s.Outcome, s.Error)
	}
	return out
}

// requestOutput is the pending request q of the run st, with the calls
// that answer it.
func requestOutput(st supervisor.Status, q supervisor.Request) RequestOutput {
	r := RequestOutput{ID: q.ID, Kind: q.Kind, Step: q.Step, Item: q.Item, Ask: q.Ask, About: q.About, Errors: q.Errors, Choices: q.Choices,
		Failure: q.Failure, Source: q.Source, Options: q.Options, Default: q.Default, Attachments: q.Attachments, Proposal: q.Proposal,
		Answer: answerCall(st.ID, q), Recommended: recommendedCall(st.ID, q), Proposed: proposalCall(st.ID, q)}
	if len(q.Schema) > 0 {
		var schema any
		if json.Unmarshal(q.Schema, &schema) == nil {
			r.Schema = schema
		}
	}
	if q.Typed() {
		r.QuestionKind = q.KindName()
	}
	if q.Agent() {
		r.Decline = declineCall(st.ID, q)
	}
	if f := q.Failure; f != nil {
		failure := *f
		failure.Output = strings.Join(readableOutput(strings.Split(strings.TrimRight(f.Output, "\n"), "\n")), "\n")
		r.Failure = &failure
		if r.Ask == "" {
			r.Ask = "step " + q.Step + " failed: " + f.Error
		}
	}
	if st.Foreign {
		r.Terminal = foreignAnswer(st.Dir, q)
	}
	return r
}

func changeOutput(d supervisor.Delta) ChangeOutput {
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
