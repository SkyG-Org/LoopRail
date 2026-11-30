package mcpserver

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/supervisor"
)

func statusResult(st supervisor.Status) *mcp.CallToolResult {
	return stepStatusResult(st, "")
}

// stepStatusResult is the status with the files and commands of the step
// named step, the only step whose lists it carries.
func stepStatusResult(st supervisor.Status, step string) *mcp.CallToolResult {
	st = withFilesOf(st, step)
	var b strings.Builder
	writeStepStatus(&b, st, step)
	return text(b.String(), asJSON(st))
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

func writeStatus(w io.Writer, st supervisor.Status) {
	writeStepStatus(w, st, "")
}

func writeStepStatus(w io.Writer, st supervisor.Status, step string) {
	name := st.Looprail
	if name == "" {
		name = st.File
	}
	head := fmt.Sprintf("Run %s (%s)", st.ID, name)
	title := st.Title
	if op := st.Operator; title == "" && op != nil {
		title = op.Title
	}
	if title != "" {
		head += ": " + strings.Join(strings.Fields(title), " ")
	}
	fmt.Fprintln(w, "## Show the user")
	fmt.Fprintf(w, "%s is %s.\n", head, st.State)
	if st.Note != "" {
		fmt.Fprintf(w, "Note: %s.\n", st.Note)
	}
	if len(st.Steps) > 0 {
		writeStepTable(w, st.Steps, time.Now())
		fmt.Fprintf(w, "Changes: %s\n", st.Changes)
	}
	rundir.FormatOutputs(w, st.Outputs)
	writeOperatorState(w, st.Operator)
	if step != "" {
		writeStepFiles(w, st.Steps, step)
	}
	writeViewCommands(w, st.Dir)
	if len(st.Pending) > 0 {
		fmt.Fprintln(w, "\n## Waiting on you")
		for _, req := range st.Pending {
			writeRequestFor(w, st.ID, foreignDir(st), req)
		}
	}
	fmt.Fprintln(w, "\n## Details")
	fmt.Fprintf(w, "Run folder: %s\n", st.Dir)
	if st.LastEvent != nil {
		fmt.Fprintf(w, "Last event: %s\n", st.LastEvent.Format(time.RFC3339))
	}
	if st.Exit != nil {
		fmt.Fprintf(w, "Exit: %d\n", *st.Exit)
	}
	if len(st.Limited) > 0 {
		fmt.Fprintf(w, "Limited (the harness hit a usage limit): %s\n", strings.Join(st.Limited, ", "))
	}
	for _, e := range st.Errors {
		fmt.Fprintf(w, "Error: %s\n", e)
	}
	if lines := readableOutput(st.Output); len(lines) > 0 {
		fmt.Fprintln(w, "Last output:")
		for _, line := range lines {
			fmt.Fprintf(w, "  %s\n", line)
		}
	}
	fmt.Fprintln(w, "\n## Next")
	fmt.Fprintln(w, nextStep(st))
}

// writeViewCommands gives the commands that follow the run in a terminal and
// in a browser, so the user can watch it without asking for them.
func writeViewCommands(w io.Writer, dir string) {
	q := "'" + strings.ReplaceAll(dir, "'", `'\''`) + "'"
	fmt.Fprintf(w, "To follow the run, in a terminal: looprail status --watch %s\n", q)
	fmt.Fprintf(w, "To follow the run, in a browser: looprail status --web %s\n", q)
}

var (
	ansiCode = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)
	// harnessNoise matches the lines a harness writes for its own debugging:
	// claude-agent-acp's session timings and the ACP connection's info logs.
	harnessNoise = regexp.MustCompile(`^(\[session/[a-z-]+\] sessionId=|time=\S+ level=(DEBUG|INFO) )`)
)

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

// nextStep is the one thing to do after this answer, with the call to make.
func nextStep(st supervisor.Status) string {
	run := call(map[string]any{"run_id": st.ID})
	after := ""
	if st.Resumable {
		after = fmt.Sprintf(" It left a checkpoint; resume_looprail continues it: resume_looprail %s, once the user wants it to go on.", run)
	}
	if st.Operator != nil && !st.State.Live() {
		after += fmt.Sprintf(" Its operator can look back at it: when the user asks for a reflection, call reflect %s.", run)
	}
	switch st.State {
	case supervisor.Running:
		return fmt.Sprintf("The run is still going. Call get_looprail_status %s, then show the user the table above and what changed.", call(map[string]any{"run_id": st.ID, "wait_seconds": 120}))
	case supervisor.AwaitingInputs, supervisor.NeedsInput:
		if st.Foreign {
			return fmt.Sprintf("The run asks for an answer under \"Waiting on you\", and a process this server did not start runs it, so this server cannot answer it. Tell the user, and give them the looprail answer command shown. Then call get_looprail_status %s to follow the run.", call(map[string]any{"run_id": st.ID, "wait_seconds": 60}))
		}
		if len(st.Pending) == 0 {
			return fmt.Sprintf("Call get_looprail_status %s to see what the run asks.", call(map[string]any{"run_id": st.ID, "wait_seconds": 60}))
		}
		req := st.Pending[0]
		next := fmt.Sprintf("Ask the user what the run asks under \"Waiting on you\", unless they already answered it, then call provide_looprail_input %s with their answer.", answerCall(st.ID, req))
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
		return "The run passed. Show the user the final table above, the tokens spent and the changes." + cmp.Or(after, " There is nothing more to call.")
	case supervisor.Interrupted:
		return "It stopped before it finished. Show the user the final table above." + cmp.Or(after, " There is nothing more to call.")
	case supervisor.Failed, supervisor.Cancelled:
		what := "The run failed. Show the user the final table above, the step that failed and its last output."
		if st.State == supervisor.Cancelled {
			what = "The run was cancelled. Show the user the final table above."
		}
		return what + cmp.Or(after, " There is nothing more to call.")
	}
	return "Show the user the table above." + after
}

func answerCall(runID string, req supervisor.Request) string {
	switch req.Kind {
	case supervisor.KindInputs:
		return fmt.Sprintf(`{"run_id":%q,"inputs":{...}}`, runID)
	case supervisor.KindCheckpoint:
		return call(map[string]any{"run_id": runID, "continue": true})
	}
	if req.Agent() {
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

func writeStepTable(w io.Writer, steps []supervisor.Step, now time.Time) {
	fmt.Fprintln(w, "Steps:")
	fmt.Fprintln(w, "| Step | Status | Elapsed | Model | Tokens | Brief | Input | Output |")
	fmt.Fprintln(w, "| --- | --- | --- | --- | --- | --- | --- | --- |")
	var total *engine.Tokens
	for _, s := range steps {
		brief := "-"
		if s.Brief != "" {
			brief = fmt.Sprintf("[%s](file://%s)", filepath.Base(s.Brief), s.Brief)
		}
		tokens := stepTokens(s)
		if tokens != nil {
			if total == nil {
				total = &engine.Tokens{}
			}
			*total = total.Add(*tokens)
		}
		fmt.Fprintf(w, "| %s | %s%s | %s | %s | %s | %s | %s | %s |\n", cell(s.Name), s.Status, cell(stepNotes(s)),
			engine.Elapsed(s.Started, s.Finished, now), cell(dash(s.Model)), tokens, brief, cell(dash(s.Input)), cell(dash(s.Output)))
	}
	fmt.Fprintf(w, "Tokens spent: %s\n", total)
}

func stepTokens(s supervisor.Step) *engine.Tokens {
	if s.Tokens == nil {
		return nil
	}
	return &engine.Tokens{In: s.Tokens.In, Out: s.Tokens.Out, Context: s.Tokens.Context}
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func cell(s string) string {
	return strings.ReplaceAll(s, "|", "\\|")
}

func stepNotes(s supervisor.Step) string {
	var notes []string
	if s.Loops > 1 {
		notes = append(notes, fmt.Sprintf("loop %d", s.Loops))
	}
	for i, feedback := range s.Retries {
		note := fmt.Sprintf("retry %d", i+1)
		if feedback != "" {
			note += fmt.Sprintf(": %q", feedback)
		}
		notes = append(notes, note)
	}
	if s.Accepted != nil && s.Status == "passed" {
		notes = append(notes, map[bool]string{true: "accepted", false: "not accepted"}[*s.Accepted])
	}
	if len(s.Items) > 0 {
		var parts []string
		for _, status := range sortedKeys(s.Items) {
			parts = append(parts, fmt.Sprintf("%d %s", s.Items[status], status))
		}
		notes = append(notes, "items: "+strings.Join(parts, ", "))
	}
	if s.Waiting != "" && s.Status == "running" {
		notes = append(notes, "waiting for "+s.Waiting)
	}
	if s.Outcome != "" {
		notes = append(notes, "outcome "+s.Outcome)
	}
	if s.Error != "" {
		line, _, _ := strings.Cut(s.Error, "\n")
		notes = append(notes, "error: "+line)
	}
	if s.OperatorNote != "" {
		notes = append(notes, "the operator's note: "+strings.Join(strings.Fields(s.OperatorNote), " "))
	}
	if len(notes) == 0 {
		return ""
	}
	return " (" + strings.Join(notes, "; ") + ")"
}

func writeBlock(w io.Writer, title, text string) {
	if text == "" {
		return
	}
	fmt.Fprintf(w, "  %s:\n", title)
	for _, line := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
		fmt.Fprintf(w, "    %s\n", line)
	}
}

// foreignDir is the run folder of a run another process runs, which the server
// cannot answer, and empty for any other run.
func foreignDir(st supervisor.Status) string {
	if st.Foreign {
		return st.Dir
	}
	return ""
}

func writeRequest(w io.Writer, runID string, req supervisor.Request) {
	writeRequestFor(w, runID, "", req)
}

// writeRequestFor writes what the request asks, and how to answer it: with
// provide_looprail_input, or for a run in the folder foreign, which another
// process runs, with looprail answer.
func writeRequestFor(w io.Writer, runID, foreign string, req supervisor.Request) {
	answer := func(suffix string) {
		if foreign != "" {
			fmt.Fprintf(w, "  This server did not start the run and cannot answer it. The user answers from a terminal with %s\n", foreignAnswer(foreign, req))
			return
		}
		fmt.Fprintf(w, "  Answer with provide_looprail_input %s%s\n", answerCall(runID, req), suffix)
		if req.Agent() {
			fmt.Fprintf(w, "  Or leave it to the agent with provide_looprail_input %s\n", declineCall(runID, req))
			if prop := proposalCall(runID, req); prop != "" {
				fmt.Fprintf(w, "  To give the operator's proposal, only if the user takes it: provide_looprail_input %s\n", prop)
			}
		}
	}
	switch req.Kind {
	case supervisor.KindInputs:
		fmt.Fprintf(w, "Waiting for the inputs. The form's fields: %s\n", req.Schema)
		for _, e := range req.Errors {
			fmt.Fprintf(w, "  %s: %s\n", e.Field, e.Message)
		}
		answer(".")
	case supervisor.KindQuestion:
		where := req.Step
		if req.Item != nil {
			where += fmt.Sprintf(", item %d", *req.Item)
		}
		if f := req.Failure; f != nil {
			fmt.Fprintf(w, "Waiting for an answer to question %s: step %s failed.\n", req.ID, where)
			fmt.Fprintf(w, "  Error: %s\n", f.Error)
			if f.Summary != "" {
				fmt.Fprintf(w, "  Explanation: %s\n", f.Summary)
			}
			if f.SessionError != "" {
				fmt.Fprintf(w, "  Session: %s\n", f.SessionError)
			}
			writeBlock(w, "The agent replied", f.Reply)
			if f.Output != "" {
				fmt.Fprintln(w, "  End of its output:")
				for _, line := range readableOutput(strings.Split(strings.TrimRight(f.Output, "\n"), "\n")) {
					fmt.Fprintf(w, "    %s\n", line)
				}
			}
			if f.Log != "" {
				fmt.Fprintf(w, "  Log folder: %s\n", f.Log)
			}
			writeOperatorResponse(w, runID, req)
		} else if req.About == engine.AboutOperatorQueue {
			fmt.Fprintf(w, "Waiting for an answer to question %s, from the run's operator: %s\n", req.ID, req.Ask)
		} else if req.Agent() {
			fmt.Fprintf(w, "Waiting for an answer to question %s, which the agent of step %s asks: %s\n", req.ID, where, req.Ask)
			for _, line := range agentQuestion(req).Lines() {
				fmt.Fprintf(w, "  %s\n", line)
			}
		} else {
			fmt.Fprintf(w, "Waiting for an answer to question %s (step %s): %s\n", req.ID, where, req.Ask)
		}
		if len(req.Choices) > 0 && !req.Agent() {
			fmt.Fprintf(w, "  Choices: %s\n", strings.Join(req.Choices, ", "))
		}
		answer(".")
	case supervisor.KindCheckpoint:
		fmt.Fprintf(w, "Waiting on the checkpoint: %s\n", req.Ask)
		answer(", or false to start from the first step.")
	}
}

// agentQuestion is what the agent's question req shows besides its ask.
func agentQuestion(req supervisor.Request) rundir.AgentQuestion {
	return rundir.AgentQuestion{Kind: req.KindName(), Options: req.Options, Schema: req.Schema, Default: req.Default, Attachments: req.Attachments, Proposal: req.Proposal}
}

// foreignAnswer is the looprail answer command that answers req of the run
// in the folder dir, which another process runs.
func foreignAnswer(dir string, req supervisor.Request) string {
	if req.Kind != supervisor.KindQuestion {
		return "looprail answer '" + strings.ReplaceAll(dir, "'", `'\''`) + "' <action> [text]."
	}
	kind := ""
	if req.Agent() {
		kind = req.KindName()
	}
	cmd := rundir.AnswerCommand(dir, req.ID, kind, req.Choices) + "."
	if req.Agent() {
		cmd += " Or, to leave it to the agent: " + rundir.DeclineCommand(dir, req.ID) + "."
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

// writeStepFiles lists the files the step named step read and edited and
// the commands it ran.
func writeStepFiles(w io.Writer, steps []supervisor.Step, step string) {
	i := slices.IndexFunc(steps, func(s supervisor.Step) bool { return s.Name == step })
	if i < 0 {
		fmt.Fprintf(w, "\nThe run has no step %s.\n", step)
		return
	}
	s := steps[i]
	fmt.Fprintf(w, "\nStep %s: %s, changes %s.\n", step, s.Status, s.Changes)
	var f engine.Files
	if s.Files != nil {
		f = *s.Files
	}
	writeList(w, "Files read", f.Read, f.ReadDropped)
	writeList(w, "Files edited", f.Edited, f.EditedDropped)
	writeList(w, "Commands run", f.Commands, f.CommandsDropped)
}

func writeList(w io.Writer, title string, list []string, dropped int) {
	if len(list) == 0 {
		fmt.Fprintf(w, "%s: none.\n", title)
		return
	}
	fmt.Fprintf(w, "%s (%d):\n", title, len(list)+dropped)
	for _, v := range list {
		fmt.Fprintf(w, "- %s\n", strings.ReplaceAll(v, "\n", " "))
	}
	if dropped > 0 {
		fmt.Fprintf(w, "- … and %d more not listed\n", dropped)
	}
}

// writeOperatorState says what the run's operator is doing, and, once it
// failed, that its questions stand.
func writeOperatorState(w io.Writer, op *supervisor.Operator) {
	if op == nil {
		return
	}
	if op.State == rundir.OperatorFailed {
		fmt.Fprintf(w, "The operator failed: %s. Its failure questions stand; answer them as before.\n", cmp.Or(op.Error, "no reason given"))
	} else {
		fmt.Fprintf(w, "Operator: %s.\n", op.State)
	}
	if op.Note != "" {
		fmt.Fprintf(w, "The operator's note on the run: %s\n", op.Note)
	}
}

// writeOperatorResponse writes the sections the run's operator attached to
// a failure question, above its choices. It recommends; a person decides.
// An investigation a person stopped says only that.
func writeOperatorResponse(w io.Writer, runID string, req supervisor.Request) {
	op := req.Failure.Operator
	if op == nil {
		return
	}
	if op.Verdict == engine.VerdictStopped {
		fmt.Fprintln(w, "  A person stopped the operator's investigation before it answered: answer as with no operator.")
		return
	}
	verdict := "responded"
	if op.Verdict == engine.VerdictGiveUp {
		verdict = "gave up"
	}
	fmt.Fprintf(w, "  The operator investigated and %s. It recommends; the user decides.\n", verdict)
	writeBlock(w, "What happened", op.WhatHappened)
	cause := "Likely cause"
	if op.Confidence != "" {
		cause += " (confidence " + op.Confidence + ")"
	}
	writeBlock(w, cause, op.LikelyCause)
	if rec := op.Recommended; rec != nil {
		fmt.Fprintf(w, "  Recommended answer: %s\n", rec.Choice)
		writeBlock(w, "With the text", rec.Text)
		writeBlock(w, "Evidence", rec.Evidence)
		if c := recommendedCall(runID, req); c != "" {
			fmt.Fprintf(w, "  To give it: provide_looprail_input %s\n", c)
		}
	}
	if fix := op.Fix; fix != nil {
		fmt.Fprintf(w, "  Fix step fix-%d (%s), which the choice fix runs, in this run only: %s\n", fix.Number, fix.Kind, fix.Description)
		if len(fix.Commands) > 0 {
			writeBlock(w, "Its commands", strings.Join(fix.Commands, "\n"))
		}
		writeBlock(w, "Its brief", fix.Brief)
		fmt.Fprintln(w, "  Answering fix with text runs the text in place of the proposed command or brief.")
	}
	writeBlock(w, "Looked at", strings.Join(op.LookedAt, "\n"))
	writeBlock(w, "Ruled out", strings.Join(op.RuledOut, "\n"))
	writeBlock(w, "Access it did not have", strings.Join(op.MissingAccess(), "\n"))
	writeBlock(w, "What else would help", strings.Join(op.WouldHelp, "\n"))
}
