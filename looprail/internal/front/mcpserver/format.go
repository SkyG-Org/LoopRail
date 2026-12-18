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

	"github.com/SkyG-Org/Looprail/looprail/internal/askhuman"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

func statusResult(rv runView) *mcp.CallToolResult {
	res, _ := runResult(rv, view{})
	return res
}

var (
	ansiCode = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)
	// harnessNoise matches the lines a harness writes for its own debugging:
	// claude-agent-acp's session timings and the ACP connection's info logs.
	harnessNoise = regexp.MustCompile(`^(\[session/[a-z-]+\] sessionId=|time=\S+ level=(DEBUG|INFO) )`)
)

// nextStep is the one thing to do after a status of rv, with the call to
// make.
func nextStep(rv runView) string {
	id := rv.facts.ID
	run := call(map[string]any{"run_id": id})
	after := ""
	if l := limited(rv.m); len(l) > 0 && !live(rv.state) {
		after = fmt.Sprintf(" Steps %s hit a usage limit or an API error: tell the user to resume once the limit resets or the provider recovers.", strings.Join(l, ", "))
	}
	if rv.facts.Resumable && rv.state != runPassed {
		after += fmt.Sprintf(" It left a checkpoint; resume_looprail continues it: resume_looprail %s, once the user wants it to go on.", run)
	}
	if rv.m.Operator != nil && !live(rv.state) {
		after += fmt.Sprintf(" Its operator can look back at it: when the user asks for a reflection, call reflect %s.", run)
	}
	nothing := after
	if nothing == "" {
		nothing = " There is nothing more to call."
	}
	switch rv.state {
	case runRunning:
		return fmt.Sprintf("The run is still going. Call get_looprail_status %s now, then tell the user what changed.", pollCall(rv))
	case runWaiting:
		return fmt.Sprintf("The run waits on its wait steps' conditions, under waiting: tell the user what each waits for, since when, its attempt, the time left of its timeout and what its condition met. No answer ends a wait, so there is nothing to ask the user; only a wait that takes_signal can be released or failed, with signal_looprail, and only when the user asks. Call get_looprail_status %s now, then tell the user what changed.", pollCall(rv))
	case runAwaitingInputs, runNeedsInput:
		if len(rv.m.Requests) == 0 {
			return fmt.Sprintf("Call get_looprail_status %s to see what the run asks.", pollCall(rv))
		}
		req := rv.m.Requests[0]
		next := fmt.Sprintf("Ask the user what the run's pending request %s asks, unless they already answered it, then call provide_looprail_input %s with their answer.", req.ID, answerCall(id, req))
		if agent(req) {
			next += fmt.Sprintf(" If they would rather leave it to the agent, call provide_looprail_input %s.", declineCall(id, req))
		}
		if rec := recommendedCall(id, req); rec != "" {
			next += fmt.Sprintf(" The operator recommends %s; it never answers on its own. If the user takes its recommendation, call provide_looprail_input %s.", req.Failure.Operator.Recommended.Choice, rec)
		}
		if prop := proposalCall(id, req); prop != "" {
			next += fmt.Sprintf(" The operator proposes an answer; it never answers on its own, and only the user decides to give it. If the user takes its proposal, call provide_looprail_input %s.", prop)
		}
		if rv.facts.Foreign {
			next += " Another process runs the run, which takes the answer from this server too; the user can also answer it in that process, or with the request's terminal command."
		}
		return next
	case runPassed:
		return "The run passed. Show the user its steps once more, with the tokens spent and the changes." + nothing
	case runInterrupted:
		return "It stopped before it finished. Show the user its steps once more." + nothing
	case runFailed:
		return "The run failed. Show the user its steps once more, name the step that failed and give its last output." + nothing
	case runCancelled:
		return "The run was cancelled. Show the user its steps once more." + nothing
	}
	return "Show the user the run's steps." + after
}

func answerCall(runID string, req *model.Request) string {
	switch req.Kind {
	case model.KindInputs:
		return fmt.Sprintf(`{"run_id":%q,"inputs":{...}}`, runID)
	case model.KindCheckpoint, model.KindProceed:
		// The proceed request is answered only by its id, so the call
		// names the request it answers.
		return call(map[string]any{"run_id": runID, "id": req.ID, "continue": true})
	case model.KindMigrate:
		return fmt.Sprintf(`{"run_id":%q,"id":%q,"action":"<%s|%s>"}`, runID, req.ID, migrateUpdate, migrateCancel)
	case model.KindAuthorize:
		if len(req.Authorize.Harnesses) > 0 {
			return harnessCall(runID, req)
		}
		return fmt.Sprintf(`{"run_id":%q,"id":%q,"authorize":{"action":"<%s|%s|%s>","url":"<with paste only: the address the browser ended on>"}}`, runID, req.ID, events.AuthorizePaste, events.AuthorizeRetry, events.AuthorizeCancel)
	case model.KindConfirm:
		// An input, model or limit left out keeps what the request shows.
		return fmt.Sprintf(`{"run_id":%q,"id":%q,"confirm":{"start":<true|false>,"inputs":{...}}}`, runID, req.ID)
	}
	if typed(req) {
		// A text question takes text, as any question with no choices.
		values := map[string]string{
			string(askhuman.KindConfirm):     `<true|false>`,
			string(askhuman.KindChoice):      `"<` + strings.Join(optionIDs(req.Options), "|") + `>"`,
			string(askhuman.KindMultiChoice): `["<` + strings.Join(optionIDs(req.Options), "|") + `>", ...]`,
			string(askhuman.KindForm):        `{"<field>": <value>, ...}`,
		}[kindName(req)]
		if values != "" {
			return fmt.Sprintf(`{"run_id":%q,"id":%q,"values":%s}`, runID, req.ID, values)
		}
	}
	if req.About == events.AboutOperatorCommand {
		// run_edited runs the answer's text, which it needs, in place of
		// the command asked.
		return fmt.Sprintf(`{"run_id":%q,"id":%q,"action":"<%s|%s|%s>","text":"<with run_edited only: the command to run in its place>"}`,
			runID, req.ID, events.CommandRun, events.CommandRunEdited, events.CommandDecline)
	}
	if len(req.Choices) > 0 {
		return fmt.Sprintf(`{"run_id":%q,"id":%q,"action":"<%s>"}`, runID, req.ID, strings.Join(req.Choices, "|"))
	}
	return fmt.Sprintf(`{"run_id":%q,"id":%q,"text":"..."}`, runID, req.ID)
}

// recommendedCall is the call that gives the answer the run's operator
// recommends to the question req, empty when it recommends none of req's
// choices.
func recommendedCall(runID string, req *model.Request) string {
	if req.Kind != model.KindQuestion || req.Failure == nil || req.Failure.Operator == nil {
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
func declineCall(runID string, req *model.Request) string {
	return call(map[string]any{"run_id": runID, "id": req.ID, "action": events.ActionDecline})
}

// proposalCall is the call that gives the agent's question req the answer
// the run's operator proposes, empty when it proposes none of the
// question's kind: a text alone answers only a text question.
func proposalCall(runID string, req *model.Request) string {
	p := req.Proposal
	if !agent(req) || p == nil || p.Value == nil && (p.Text == "" || kindName(req) != string(askhuman.KindText)) {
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

func optionIDs(options []events.Option) []string {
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
// in the folder dir, which another process runs, as a words them.
func foreignAnswer(a answerer, dir string, req *model.Request) string {
	if req.Kind != model.KindQuestion {
		return "looprail runs answer '" + strings.ReplaceAll(dir, "'", `'\''`) + "' <action> [text]"
	}
	if req.About == events.AboutOperatorCommand {
		asked, edited, decline := a.CommandAnswers(dir, req.ID)
		return asked + ". Or, to run your own command in its place: " + edited + ". Or, to run nothing: " + decline
	}
	kind := ""
	if typed(req) {
		kind = kindName(req)
	}
	cmd := a.AnswerCommand(dir, req.ID, kind, req.Choices)
	if typed(req) && !agent(req) {
		cmd = a.StepAnswerCommand(dir, req.ID, kind, req.Choices)
	}
	if agent(req) {
		cmd += ". Or, to leave it to the agent: " + a.DeclineCommand(dir, req.ID)
	}
	return cmd
}

func writeCapacity(w io.Writer, c CapacityOutput) {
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

// statusUpdateOutput is the operator's status update u, posted when the
// server read it, as an answer gives it, with its estimate in words from
// now, as every front says it: unknown once its latest time passed, and
// finished once the run ended, as ended says, as model.ETAWords says. nil
// for no update.
func statusUpdateOutput(u *events.Operator, ended bool, posted, now time.Time) *OperatorStatusOutput {
	if u == nil {
		return nil
	}
	out := &OperatorStatusOutput{Posted: posted, Headline: u.Headline, Detail: u.Detail, Worries: u.Worries, Confidence: u.Confidence}
	if u.ETA != nil {
		out.ETA = &ETAOutput{From: u.ETA.From, To: u.ETA.To, Basis: u.ETA.Basis, Source: u.ETA.Source, Check: u.ETA.Check}
	}
	out.Estimate = model.ETAWords(*u, ended, now)
	return out
}

// harnessCall is the call that answers the sign-in to agent harnesses req:
// the actions its acting harness takes, as events.HarnessActions says,
// with the field each that carries one needs.
func harnessCall(runID string, req *model.Request) string {
	h, _ := req.Authorize.ActingHarness()
	actions := events.HarnessActions(h)
	call := fmt.Sprintf(`{"run_id":%q,"id":%q,"authorize":{"action":"<%s>"`, runID, req.ID, strings.Join(actions, "|"))
	if slices.Contains(actions, events.AuthorizeMethodPick) {
		ids := make([]string, len(h.Methods))
		for i, m := range h.Methods {
			ids[i] = m.ID
		}
		call += `,"method":"<with method only: ` + strings.Join(ids, "|") + `>"`
	}
	if slices.Contains(actions, events.AuthorizePaste) {
		call += `,"url":"<with paste only: the address the browser ended on>"`
	}
	if slices.Contains(actions, events.AuthorizeInput) {
		call += `,"text":"<with input only: the line the user types into the sign-in>"`
	}
	return call + "}}"
}
