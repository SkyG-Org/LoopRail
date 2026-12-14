package rundir

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/text"
)

// Format writes a record as the step list looprail runs status prints, under
// the run's title when a person or its operator set one.
func Format(w io.Writer, st State) {
	if title, _ := st.ShownTitle(); title != "" {
		fmt.Fprintf(w, "%s\n", title)
	}
	switch {
	case st.Exit != nil:
		fmt.Fprintf(w, "%s: finished, exit %d\n", st.Looprail, *st.Exit)
	case st.Pause == engine.Pausing:
		fmt.Fprintf(w, "%s: pausing (a person paused it: the steps that run finish, and no new step starts)\n", st.Looprail)
	case st.Pause == engine.Paused:
		fmt.Fprintf(w, "%s: paused (a person paused it: no step runs until they resume it)\n", st.Looprail)
	case onlyWaits(st.Steps):
		fmt.Fprintf(w, "%s: not finished, waiting (each step that runs is a wait step waiting on its condition, or its process died)\n", st.Looprail)
	default:
		fmt.Fprintf(w, "%s: not finished (still running, or its process died)\n", st.Looprail)
	}
	fmt.Fprintf(w, "started %s", st.Started.Local().Format(time.DateTime))
	if st.Finished != nil {
		fmt.Fprintf(w, ", finished %s", st.Finished.Local().Format(time.DateTime))
	}
	fmt.Fprint(w, "\n")
	if op := st.Operator; op != nil {
		if op.State == OperatorFailed {
			fmt.Fprintf(w, "the operator failed: %s\n", text.FirstLine(cmp.Or(op.Error, "it gave no reason")))
		}
		if op.Note != "" {
			indent(w, "operator's note: ", op.Note)
		}
	}
	fmt.Fprint(w, "\n")

	nameW, kindW, statusW := len("STEP"), len("KIND"), len("STATUS")
	for _, s := range st.Steps {
		nameW, kindW, statusW = max(nameW, len(s.Name)), max(kindW, len(s.Kind)), max(statusW, len(stepStatus(s)))
	}
	row := func(name, kind, status, loops, acc string) {
		fmt.Fprintf(w, "%-*s  %-*s  %-*s  %-5s  %s\n", nameW, name, kindW, kind, statusW, status, loops, acc)
	}
	row("STEP", "KIND", "STATUS", "LOOPS", "ACCEPTED")
	for _, s := range st.Steps {
		row(s.Name, s.Kind, stepStatus(s), strconv.Itoa(s.Loops), accepted(s))
		for _, note := range notes(s) {
			fmt.Fprintf(w, "    %s\n", note)
		}
		if op := st.Operator; op != nil && op.Notes[s.Name] != "" {
			indent(w, "    operator's note: ", op.Notes[s.Name])
		}
	}
	fmt.Fprintf(w, "\n%s\n", summary(st.Steps))
	neededPerson(w, st.NeedsPerson)
	if len(st.Outputs) > 0 {
		fmt.Fprint(w, "\n")
		FormatOutputs(w, st.Outputs)
	}
}

// waiting is the status a running wait step shows: it waits on its condition,
// and is not at work (LRP-0041).
const waiting = "waiting"

// onlyWaits says a step runs, and each that runs but a looprail step is a
// wait step.
func onlyWaits(steps []engine.StepState) bool {
	running := false
	for _, s := range steps {
		if s.Status != engine.Running || s.Kind == spec.KindLooprail {
			continue
		}
		if s.Kind != spec.KindWait {
			return false
		}
		running = true
	}
	return running
}

// stepStatus is the status the step list shows of s.
func stepStatus(s engine.StepState) string {
	if s.Status == engine.Running && s.Kind == spec.KindWait {
		return waiting
	}
	return statusText(s.Status)
}

func statusText(status string) string {
	switch status {
	case engine.Failed:
		return "FAILED"
	case engine.Skipped:
		return "skipped"
	}
	return status
}

func accepted(s engine.StepState) string {
	if s.Kind != spec.KindShellGate && s.Kind != spec.KindAgentGate {
		return "-"
	}
	if s.Accepted {
		return "yes"
	}
	return "no"
}

func notes(s engine.StepState) []string {
	var out []string
	if s.Error != "" {
		out = append(out, "error: "+text.FirstLine(s.Error))
	}
	if s.Outcome == engine.Limited {
		out = append(out, "outcome: limited (the harness hit a usage limit or an API error; not a crash)")
	}
	switch {
	case s.Outcome == engine.Rejected && s.Status == engine.Passed:
		out = append(out, "outcome: rejected (its rejection went on to its on_fail step; the run returns to it while max_loops allows)")
	case s.Outcome == engine.Rejected:
		out = append(out, "outcome: rejected (its verdict or exit was not accepted; not a crash)")
	}
	if s.Usage != nil {
		if b, err := json.Marshal(s.Usage); err == nil {
			out = append(out, "usage (a lower bound): "+string(b))
		}
	}
	if s.Failover != "" {
		out = append(out, "failover: "+s.Failover)
	}
	if s.Session != "" {
		out = append(out, "session: "+s.Session)
	}
	if len(s.Items) > 0 {
		count := map[string]int{}
		for _, it := range s.Items {
			count[it.Status]++
		}
		var parts []string
		for _, status := range spec.Statuses {
			if count[status] > 0 {
				parts = append(parts, fmt.Sprintf("%d %s", count[status], status))
			}
		}
		out = append(out, "items: "+strings.Join(parts, ", "))
	}
	if answer, ok := s.Outputs["answer"]; ok && s.Kind == spec.KindHuman {
		if answerText, isText := answer.(string); isText {
			out = append(out, fmt.Sprintf("answer: %q", answerText))
		} else {
			out = append(out, "answer: "+JSONText(answer))
		}
	}
	return out
}

func summary(steps []engine.StepState) string {
	by := map[string][]string{}
	for _, s := range steps {
		status := s.Status
		if stepStatus(s) == waiting {
			status = waiting
		}
		by[status] = append(by[status], s.Name)
	}
	var parts []string
	for _, status := range []string{engine.Passed, engine.Failed, engine.Skipped, engine.Running, waiting, engine.Pending} {
		names := by[status]
		if len(names) == 0 {
			continue
		}
		label := status
		if status == engine.Pending {
			label = "not run"
		}
		part := fmt.Sprintf("%d %s", len(names), label)
		if status != engine.Passed {
			part += " (" + strings.Join(names, ", ") + ")"
		}
		parts = append(parts, part)
	}
	return strings.Join(parts, ", ")
}

// indent writes text after label, each further line of it lined up under
// the first.
func indent(w io.Writer, label, body string) {
	pad := strings.Repeat(" ", len(label))
	for i, line := range strings.Split(strings.TrimRight(body, "\n"), "\n") {
		if i == 0 {
			fmt.Fprintf(w, "%s%s\n", label, line)
		} else {
			fmt.Fprintf(w, "%s%s\n", pad, line)
		}
	}
}

// Waiting writes the sections looprail runs status prints after the steps:
// "Waiting for", each wait step waiting on its condition, which nobody
// answers, and "Waiting on you", each open question with its choices, the
// failure it asks about, the operator's response, and the looprail runs
// answer command that answers it for the run named run, its run folder. A
// step of a looprail step's item's run is named by the item's title, as
// run-waves[wave 3]/code. It writes nothing when neither is open.
func Waiting(w io.Writer, run string, open []Question) {
	shown := ShownNames(run)
	var questions []Question
	for _, q := range open {
		if !q.Waits() {
			questions = append(questions, q)
		}
	}
	waits(w, open, shown)
	if len(questions) == 0 {
		return
	}
	fmt.Fprint(w, "\nWaiting on you:\n")
	for _, q := range questions {
		step := shown(q.Step)
		if q.Item != nil {
			step += fmt.Sprintf(" (item %d)", *q.Item)
		}
		if q.Step == "" {
			fmt.Fprintf(w, "\n  question %s, from the run's operator\n", q.ID)
		} else {
			fmt.Fprintf(w, "\n  question %s, step %s\n", q.ID, step)
		}
		questionBody(w, q)
		if q.About == engine.AboutOperatorCommand {
			asked, edited, decline := CommandAnswers(run, q.ID)
			fmt.Fprintf(w, "    run it as written: %s\n", asked)
			fmt.Fprintf(w, "    or run your own command in its place, given as the text: %s\n", edited)
			fmt.Fprintf(w, "    or run nothing: %s\n", decline)
			continue
		}
		fmt.Fprintf(w, "    answer: %s\n", answerCommand(run, q))
		if agent, isAgent := q.Agent(); isAgent {
			fmt.Fprintf(w, "    or decline: %s\n", DeclineCommand(run, q.ID))
			if cmd := ProposalCommand(run, q.ID, agent.Kind, agent.Proposal); cmd != "" {
				fmt.Fprintf(w, "    the operator's proposal, only if you take it: %s\n", cmd)
			}
		}
	}
}

// questionBody writes q's ask, its kind and options or its choices, and the
// failure it asks about with the operator's response.
func questionBody(w io.Writer, q Question) {
	indent(w, "    ask: ", q.Ask)
	if typed, isTyped := q.Typed(); isTyped {
		for _, line := range typed.Lines() {
			fmt.Fprintf(w, "    %s\n", line)
		}
	} else if len(q.Choices) > 0 {
		fmt.Fprintf(w, "    choices: %s\n", strings.Join(q.Choices, ", "))
	}
	f := q.Failure
	if f == nil {
		return
	}
	if f.Error != "" {
		indent(w, "    error: ", f.Error)
	}
	if f.Summary != "" {
		indent(w, "    summary: ", f.Summary)
	}
	if f.Reply != "" {
		indent(w, "    agent's reply: ", f.Reply)
	}
	if f.SessionError != "" {
		indent(w, "    session error: ", f.SessionError)
	}
	if f.Log != "" {
		fmt.Fprintf(w, "    log: %s\n", f.Log)
	}
	operatorResponse(w, f.Operator)
}

// neededPerson writes the question an unattended run stopped at, and the
// command that continues it with a person to ask.
func neededPerson(w io.Writer, n *NeedsPerson) {
	if n == nil {
		return
	}
	q := n.Question
	step := q.Step
	if q.Item != nil {
		step += fmt.Sprintf(" (item %d)", *q.Item)
	}
	fmt.Fprintf(w, "\nStopped for a person: the run was unattended, and step %s asked\n", step)
	questionBody(w, q)
	fmt.Fprintf(w, "    continue it attended: %s\n", n.Resume)
}

// operatorResponse writes the operator's sections of a failure question,
// the whole command or brief of a fix it proposes included, or only that it
// was stopped, for an investigation a person stopped.
func operatorResponse(w io.Writer, op *engine.OperatorResponse) {
	if op == nil {
		return
	}
	if op.Verdict == engine.VerdictStopped {
		fmt.Fprintf(w, "    the operator was stopped before it answered: answer as with no operator\n")
		return
	}
	verdict := "the operator's response"
	if op.Verdict == engine.VerdictGiveUp {
		verdict = "the operator gave up"
	}
	fmt.Fprintf(w, "    %s:\n", verdict)
	section := func(label, body string) {
		if body != "" {
			indent(w, "      "+label+": ", body)
		}
	}
	list := func(label string, items []string) {
		if len(items) > 0 {
			fmt.Fprintf(w, "      %s:\n", label)
			for _, it := range items {
				indent(w, "        - ", it)
			}
		}
	}
	section("what happened", op.WhatHappened)
	cause := op.LikelyCause
	if cause != "" && op.Confidence != "" {
		cause += " (confidence " + op.Confidence + ")"
	}
	section("likely cause", cause)
	if r := op.Recommended; r != nil {
		section("recommended", r.Choice)
		section("  with text", r.Text)
		section("  evidence", r.Evidence)
	}
	if fix := op.Fix; fix != nil {
		fmt.Fprintf(w, "      fix (step fix-%d, %s): %s\n", fix.Number, fix.Kind, fix.Description)
		if fix.Script {
			fmt.Fprintf(w, "        one script, run as one command:\n")
			indent(w, "          ", strings.Join(fix.Commands, "\n"))
		} else {
			for _, c := range fix.Commands {
				indent(w, "        $ ", c)
			}
		}
		if fix.Brief != "" {
			indent(w, "        brief: ", fix.Brief)
		}
		if len(fix.Verify) > 0 {
			fmt.Fprintf(w, "        then verifies, in the same step:\n")
			for _, c := range fix.Verify {
				indent(w, "        $ ", c)
			}
		}
		if fix.Reverts != "" {
			indent(w, "        to revert it: ", fix.Reverts)
		}
		if len(fix.Checked) > 0 {
			fmt.Fprintf(w, "        what it checked:\n")
			for _, c := range fix.Checked {
				indent(w, "          - ", c)
			}
		}
	}
	list("looked at", op.LookedAt)
	list("ruled out", op.RuledOut)
	list("access I did not have", op.MissingAccess())
	list("what else would help", op.WouldHelp)
}

// answerCommand is the looprail runs answer command that answers q.
func answerCommand(run string, q Question) string {
	typed, isTyped := q.Typed()
	switch {
	case !isTyped:
		return AnswerCommand(run, q.ID, "", q.Choices)
	case !typed.Agent:
		return StepAnswerCommand(run, q.ID, typed.Kind, q.Choices)
	}
	return AnswerCommand(run, q.ID, typed.Kind, q.Choices)
}

// shellWord quotes s for a POSIX shell when it needs it.
func shellWord(s string) string {
	if s != "" && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_./:@%+=,") == "" {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// FormatOutputs writes a run's outputs, by name, as looprail runs status and the
// status of the MCP server print them: each value whole, a multi-line one
// lined up under its name. It writes nothing when there are none.
func FormatOutputs(w io.Writer, outputs map[string]any) {
	if len(outputs) == 0 {
		return
	}
	fmt.Fprintln(w, "Outputs:")
	for _, name := range slices.Sorted(maps.Keys(outputs)) {
		shown := outputText(outputs[name])
		if strings.Contains(strings.TrimRight(shown, "\n"), "\n") {
			fmt.Fprintf(w, "  %s:\n", name)
			indent(w, "    ", shown)
			continue
		}
		fmt.Fprintf(w, "  %s: %s\n", name, shown)
	}
}

// outputText is an output's value: a string as it is, anything else as the
// JSON it came from.
func outputText(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	data, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(data)
}

// waits writes the "Waiting for" section: each wait step of open waiting on
// its condition, with its description, the condition and when it began to
// wait. It writes nothing when none waits.
func waits(w io.Writer, open []Question, shown func(string) string) {
	header := false
	for _, q := range open {
		if !q.Waits() {
			continue
		}
		if !header {
			fmt.Fprint(w, "\nWaiting for:\n")
			header = true
		}
		step := shown(q.Step)
		if q.Item != nil {
			step += fmt.Sprintf(" (item %d)", *q.Item)
		}
		fmt.Fprintf(w, "\n  step %s, waiting for: %s\n", step, q.Description)
		fmt.Fprintf(w, "    until: %s\n", q.Until)
		if q.Since != nil {
			fmt.Fprintf(w, "    since: %s\n", q.Since.Local().Format(time.DateTime))
		}
	}
}
