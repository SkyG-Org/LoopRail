package mcpserver

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/supervisor"
)

func statusResult(st supervisor.Status) *mcp.CallToolResult {
	return stepStatusResult(st, "")
}

// stepStatusResult is the full status with the files and commands of the
// step named step, the only step whose lists it carries.
func stepStatusResult(st supervisor.Status, step string) *mcp.CallToolResult {
	res, _ := runResult(st, view{step: step})
	return res
}

// withFilesOf keeps the Files of the step named step and drops every other
// step's, which would make every status long.
func withFilesOf(st supervisor.Status, step string) supervisor.Status {
	steps := slices.Clone(st.Steps)
	for i := range steps {
		if steps[i].Name != step {
			steps[i].Files = nil
		}
	}
	st.Steps = steps
	return st
}

var (
	ansiCode = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)
	// harnessNoise matches the lines a harness writes for its own debugging:
	// claude-agent-acp's session timings and the ACP connection's info logs.
	harnessNoise = regexp.MustCompile(`^(\[session/[a-z-]+\] sessionId=|time=\S+ level=(DEBUG|INFO) )`)
)

// nextStep is the one thing to do after a status of st, with the call to
// make.
func nextStep(st supervisor.Status) string {
	run := call(map[string]any{"run_id": st.ID})
	after := ""
	if len(st.Limited) > 0 && !st.State.Live() {
		after = fmt.Sprintf(" Steps %s hit a usage limit or an API error: tell the user to resume once the limit resets or the provider recovers.", strings.Join(st.Limited, ", "))
	}
	if st.Resumable {
		after += fmt.Sprintf(" It left a checkpoint; resume_looprail continues it: resume_looprail %s, once the user wants it to go on.", run)
	}
	if st.Operator != nil && !st.State.Live() {
		after += fmt.Sprintf(" Its operator can look back at it: when the user asks for a reflection, call reflect %s.", run)
	}
	nothing := after
	if nothing == "" {
		nothing = " There is nothing more to call."
	}
	switch st.State {
	case supervisor.Running:
		return fmt.Sprintf("The run is still going. Call get_looprail_status %s now, then tell the user what changed.", pollCall(st))
	case supervisor.Waiting:
		return fmt.Sprintf("The run waits on its wait steps' conditions, under waiting: tell the user what each waits for, since when, its attempt, the time left of its timeout and what its condition met. No answer ends a wait, so there is nothing to ask the user; only a wait that takes_signal can be released or failed, with signal_looprail, and only when the user asks. Call get_looprail_status %s now, then tell the user what changed.", pollCall(st))
	case supervisor.AwaitingInputs, supervisor.NeedsInput:
		if st.Foreign {
			return fmt.Sprintf("The run waits for an answer in pending, and a process this server did not start runs it, so this server cannot answer it. Tell the user, and give them the request's terminal command. Then call get_looprail_status %s to follow the run.", pollCall(st))
		}
		if len(st.Pending) == 0 {
			return fmt.Sprintf("Call get_looprail_status %s to see what the run asks.", pollCall(st))
		}
		req := st.Pending[0]
		next := fmt.Sprintf("Ask the user what the run's pending request %s asks, unless they already answered it, then call provide_looprail_input %s with their answer.", req.ID, answerCall(st.ID, req))
		if req.Agent() {
			next += fmt.Sprintf(" If they would rather leave it to the agent, call provide_looprail_input %s.", declineCall(st.ID, req))
		}
		if rec := recommendedCall(st.ID, req); rec != "" {
			next += fmt.Sprintf(" The operator recommends %s; it never answers on its own. If the user takes its recommendation, call provide_looprail_input %s.", req.Failure.Operator.Recommended.Choice, rec)
		}
		if prop := proposalCall(st.ID, req); prop != "" {
			next += fmt.Sprintf(" The operator proposes an answer; it never answers on its own, and only the user decides to give it. If the user takes its proposal, call provide_looprail_input %s.", prop)
		}
		return next
	case supervisor.Passed:
		return "The run passed. Show the user its steps once more, with the tokens spent and the changes." + nothing
	case supervisor.Interrupted:
		return "It stopped before it finished. Show the user its steps once more." + nothing
	case supervisor.Failed:
		return "The run failed. Show the user its steps once more, name the step that failed and give its last output." + nothing
	case supervisor.Cancelled:
		return "The run was cancelled. Show the user its steps once more." + nothing
	}
	return "Show the user the run's steps." + after
}

func answerCall(runID string, req supervisor.Request) string {
	switch req.Kind {
	case supervisor.KindInputs:
		return fmt.Sprintf(`{"run_id":%q,"inputs":{...}}`, runID)
	case supervisor.KindCheckpoint:
		// The proceed request is answered only by its id, so the call
		// names the request it answers.
		return call(map[string]any{"run_id": runID, "id": req.ID, "continue": true})
	}
	if req.Typed() {
		// A text question takes text, as any question with no choices.
		values := map[string]string{
			engine.QuestionConfirm:     `<true|false>`,
			engine.QuestionChoice:      `"<` + strings.Join(optionIDs(req.Options), "|") + `>"`,
			engine.QuestionMultiChoice: `["<` + strings.Join(optionIDs(req.Options), "|") + `>", ...]`,
			engine.QuestionForm:        `{"<field>": <value>, ...}`,
		}[req.KindName()]
		if values != "" {
			return fmt.Sprintf(`{"run_id":%q,"id":%q,"values":%s}`, runID, req.ID, values)
		}
	}
	if req.About == engine.AboutOperatorCommand {
		// run_edited runs the answer's text, which it needs, in place of
		// the command asked.
		return fmt.Sprintf(`{"run_id":%q,"id":%q,"action":"<%s|%s|%s>","text":"<with run_edited only: the command to run in its place>"}`,
			runID, req.ID, engine.CommandRun, engine.CommandRunEdited, engine.CommandDecline)
	}
	if len(req.Choices) > 0 {
		return fmt.Sprintf(`{"run_id":%q,"id":%q,"action":"<%s>"}`, runID, req.ID, strings.Join(req.Choices, "|"))
	}
	return fmt.Sprintf(`{"run_id":%q,"id":%q,"text":"..."}`, runID, req.ID)
}

// recommendedCall is the call that gives the answer the run's operator
// recommends to the question req, empty when it recommends none of req's
// choices.
func recommendedCall(runID string, req supervisor.Request) string {
	if req.Kind != supervisor.KindQuestion || req.Failure == nil || req.Failure.Operator == nil {
		return ""
	}
	rec := req.Failure.Operator.Recommended
	if rec == nil || !slices.Contains(req.Choices, rec.Choice) {
		return ""
	}
	args := map[string]any{"run_id": runID, "id": req.ID, "action": rec.Choice}
	if rec.Text != "" {
		args["text"] = rec.Text
	}
	return call(args)
}

// declineCall is the call that declines the agent's question req, which
// leaves the answer to the agent.
func declineCall(runID string, req supervisor.Request) string {
	return call(map[string]any{"run_id": runID, "id": req.ID, "action": engine.ActionDecline})
}

// proposalCall is the call that gives the agent's question req the answer
// the run's operator proposes, empty when it proposes none of the
// question's kind: a text alone answers only a text question.
func proposalCall(runID string, req supervisor.Request) string {
	p := req.Proposal
	if !req.Agent() || p == nil || p.Value == nil && (p.Text == "" || req.KindName() != engine.QuestionText) {
		return ""
	}
	args := map[string]any{"run_id": runID, "id": req.ID}
	if p.Value != nil {
		args["values"] = p.Value
	}
	if p.Text != "" {
		args["text"] = p.Text
	}
	return call(args)
}

func optionIDs(options []engine.Option) []string {
	ids := make([]string, len(options))
	for i, o := range options {
		ids[i] = o.ID
	}
	return ids
}

func call(args map[string]any) string {
	b, _ := json.Marshal(args)
	return string(b)
}

// foreignAnswer is the looprail runs answer command that answers req of the run
// in the folder dir, which another process runs.
func foreignAnswer(dir string, req supervisor.Request) string {
	if req.Kind != supervisor.KindQuestion {
		return "looprail runs answer '" + strings.ReplaceAll(dir, "'", `'\''`) + "' <action> [text]"
	}
	if req.About == engine.AboutOperatorCommand {
		asked, edited, decline := rundir.CommandAnswers(dir, req.ID)
		return asked + ". Or, to run your own command in its place: " + edited + ". Or, to run nothing: " + decline
	}
	kind := ""
	if req.Typed() {
		kind = req.KindName()
	}
	cmd := rundir.AnswerCommand(dir, req.ID, kind, req.Choices)
	if req.Typed() && !req.Agent() {
		cmd = rundir.StepAnswerCommand(dir, req.ID, kind, req.Choices)
	}
	if req.Agent() {
		cmd += ". Or, to leave it to the agent: " + rundir.DeclineCommand(dir, req.ID)
	}
	return cmd
}

func writeCapacity(w io.Writer, c supervisor.Capacity) {
	fmt.Fprintf(w, "%d runs of this server are active. Runs are not capped by count: each step waits for a free slot of its kind, shared by every run in your home, and each run's limits.*.max_parallel caps only that run.\n", c.Active)
	for _, kind := range sortedKeys(c.Kinds) {
		k := c.Kinds[kind]
		fmt.Fprintf(w, "%s steps: %d of %d running in your home\n", kind, k.Running, k.Max)
	}
	for _, key := range sortedKeys(c.Limits) {
		u := c.Limits[key]
		fmt.Fprintf(w, "%s: %d in use, %d waiting, across the runs\n", key, u.InUse, u.Waiting)
		for _, r := range u.Runs {
			limit := "no max"
			if r.Max > 0 {
				limit = fmt.Sprintf("max %d in that run", r.Max)
			}
			fmt.Fprintf(w, "  %s: %d in use, %d waiting, %s\n", r.ID, r.InUse, r.Waiting, limit)
		}
	}
	for _, r := range c.Runs {
		fmt.Fprintf(w, "Run %s is %s", r.ID, r.State)
		if r.LastEvent != nil {
			fmt.Fprintf(w, ", last event %s", r.LastEvent.Format(time.RFC3339))
		}
		if len(r.Limited) > 0 {
			fmt.Fprintf(w, ", limited at %s", strings.Join(r.Limited, ", "))
		}
		fmt.Fprintln(w)
	}
}

func sortedKeys[V any](m map[string]V) []string {
	return slices.Sorted(maps.Keys(m))
}

// showUpdate puts the lines that say a newer looprail is out, or what the
// install check found, in the update field of out, each once a session. It
// asks for them on every answer, so a stale cache is checked again in the
// background however long the session lasts, and a line that comes later,
// such as the install check's, still shows.
func (h *handlers) showUpdate(out *StatusOutput) {
	if h.o.UpdateNotice == nil {
		return
	}
	text := h.o.UpdateNotice()
	if text == "" {
		return
	}
	h.updateMu.Lock()
	defer h.updateMu.Unlock()
	var lines []string
	for _, line := range strings.Split(text, "\n") {
		if line == "" || h.updateShown[line] {
			continue
		}
		if h.updateShown == nil {
			h.updateShown = map[string]bool{}
		}
		h.updateShown[line] = true
		lines = append(lines, line)
	}
	out.Update = strings.Join(lines, "\n")
}

// statusUpdateOutput is the operator's status update u as an answer gives it,
// with its estimate in words from now, as every front says it: unknown
// once its latest time passed, as model.LiveETA says. nil for no update.
func statusUpdateOutput(u *engine.StatusUpdate, now time.Time) *OperatorStatusOutput {
	if u == nil {
		return nil
	}
	out := &OperatorStatusOutput{Posted: u.Posted, Headline: u.Headline, Detail: u.Detail, Worries: u.Worries, Confidence: u.Confidence}
	ev := events.Operator{Headline: u.Headline}
	if u.ETA != nil {
		out.ETA = &ETAOutput{From: u.ETA.From, To: u.ETA.To, Basis: u.ETA.Basis, Source: u.ETA.Source, Check: u.ETA.Check}
		eta := events.ETA(*u.ETA)
		ev.ETA = &eta
	}
	out.Estimate = model.ETAWords(ev, now)
	return out
}
