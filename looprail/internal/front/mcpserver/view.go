package mcpserver

import (
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/supervisor"
)

// The detail levels of a status answer.
const (
	// DetailBrief is the head line, the steps on one line, what the run
	// waits for and Next; once the run ended, its final table too.
	DetailBrief = "brief"
	// DetailNormal is DetailFull without the commands that follow the run,
	// the Details part and the last output.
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
}

func (v view) full() bool { return v.detail == "" || v.detail == DetailFull }

// table says whether the answer shows the whole steps table: every view
// does but brief and since while the run is live.
func (v view) table(st supervisor.Status) bool {
	return !st.State.Live() || v.since == nil && v.detail != DetailBrief
}

// runResult is the answer about one run as v shows it: its text, the JSON
// copy of the status, and the machine line and cursor. The full view's
// JSON copy is the whole status, as it always was; any other view's, like
// its structured content, holds only what its text shows.
func runResult(st supervisor.Status, v view) (*mcp.CallToolResult, *StatusOutput) {
	st = withFilesOf(st, v.step)
	var b strings.Builder
	writeView(&b, st, v)
	run := runOutput(st, v.table(st))
	copied := asJSON(run)
	if v.full() && v.since == nil {
		copied = asJSON(st)
	}
	res := text(b.String(), copied, trailer(st))
	out := &StatusOutput{Runs: []RunOutput{run}, Cursor: &st.Version, Since: v.since, Next: nextFor(st, v)}
	for _, d := range v.changes {
		out.Changes = append(out.Changes, changeOutput(d))
	}
	return res, out
}

// trailer is the last block of an answer about one run: the machine line
// and the cursor that since takes.
func trailer(st supervisor.Status) string {
	return fmt.Sprintf("%s\ncursor: %d\n", machineLine(st), st.Version)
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

func runHead(st supervisor.Status) string {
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
	return head
}

// writeView writes the status of one run as v shows it. The full view is
// the status as it has always been.
func writeView(w io.Writer, st supervisor.Status, v view) {
	now := time.Now()
	full := v.full()
	fmt.Fprintln(w, "## Show the user")
	fmt.Fprintf(w, "%s is %s.\n", runHead(st), st.State)
	if st.Note != "" {
		fmt.Fprintf(w, "Note: %s.\n", st.Note)
	}
	if v.expired != nil {
		fmt.Fprintf(w, "Cursor %d is not one this run still knows, so this is its full status.\n", *v.expired)
	}
	if v.since != nil {
		writeChanges(w, *v.since, v.changes)
	}
	if v.table(st) {
		if len(st.Steps) > 0 {
			writeStepTable(w, st.Steps, now)
			fmt.Fprintf(w, "Changes: %s\n", st.Changes)
		}
		rundir.FormatOutputs(w, st.Outputs)
	} else if len(st.Steps) > 0 {
		fmt.Fprintf(w, "Steps: %s\n", stepsLine(st.Steps, now))
	}
	if v.since == nil && v.detail != DetailBrief {
		writeOperatorState(w, st.Operator)
	}
	if v.step != "" {
		writeStepFiles(w, st.Steps, v.step)
	}
	if full {
		writeViewCommands(w, st.Dir)
	}
	if len(st.Pending) > 0 {
		fmt.Fprintln(w, "\n## Waiting on you")
		for _, req := range st.Pending {
			writeRequestFor(w, st.ID, foreignDir(st), req)
		}
	}
	if full {
		writeDetails(w, st)
	}
	fmt.Fprintln(w, "\n## Next")
	fmt.Fprintln(w, nextFor(st, v))
}

func writeDetails(w io.Writer, st supervisor.Status) {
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
}

// stepsLine is the steps on one line: how many are done, and the ones that
// run with their elapsed time, failed or wait.
func stepsLine(steps []supervisor.Step, now time.Time) string {
	done, total := stepCounts(steps)
	line := fmt.Sprintf("%d/%d done", done, total)
	var running, failed []string
	for _, s := range steps {
		switch s.Status {
		case "running":
			r := s.Name
			if s.Started != nil {
				r += " " + shortElapsed(now.Sub(*s.Started))
			}
			if s.Waiting != "" {
				r += " (waiting for " + s.Waiting + ")"
			}
			running = append(running, r)
		case "failed":
			failed = append(failed, s.Name)
		}
	}
	if len(running) > 0 {
		line += ", running: " + strings.Join(running, ", ")
	}
	if len(failed) > 0 {
		line += ", failed: " + strings.Join(failed, ", ")
	}
	return line
}

// shortElapsed is d to the largest whole unit that says it: 42s, 3m or
// 1h05m.
func shortElapsed(d time.Duration) string {
	d = max(d, 0)
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
	return fmt.Sprintf("%dh%02dm", int(d.Hours()), int(d.Minutes())%60)
}

// writeChanges lists what changed since the cursor since.
func writeChanges(w io.Writer, since uint64, changes []supervisor.Delta) {
	if len(changes) == 0 {
		fmt.Fprintf(w, "No step or request changed since cursor %d.\n", since)
		return
	}
	fmt.Fprintf(w, "Since cursor %d:\n", since)
	for _, d := range changes {
		fmt.Fprintf(w, "- %s\n", deltaText(d))
	}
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
// answer, waiting up to wait seconds: as it always was for the full view,
// else with the same detail, or since the answer's cursor, and only for a
// step or the state.
func pollCall(st supervisor.Status, v view, wait int) string {
	args := map[string]any{"run_id": st.ID, "wait_seconds": wait}
	if v.full() && v.since == nil {
		return call(args)
	}
	args["wait_for"] = string(supervisor.WaitStep)
	if v.since != nil {
		args["since"] = st.Version
	} else {
		args["detail"] = v.detail
	}
	return call(args)
}

// listResult is the answer that lists runs: one line each, or for detail
// full each run's full status, as it always was. more counts the runs the
// limit left out. The JSON copy and the structured content follow: every
// run's whole status for full, else what each run's line shows.
func listResult(all []supervisor.Status, detail string, more int) (*mcp.CallToolResult, *StatusOutput) {
	full := detail == DetailFull
	out := &StatusOutput{Runs: []RunOutput{}, More: more}
	var b, lines strings.Builder
	for i, st := range all {
		st = withFilesOf(st, "")
		all[i] = st
		out.Runs = append(out.Runs, runOutput(st, full))
		fmt.Fprintln(&lines, machineLine(st))
	}
	if detail == DetailFull {
		for i, st := range all {
			if i > 0 {
				b.WriteString("\n")
			}
			writeStatus(&b, st)
		}
	} else {
		writeRunList(&b, all, more)
	}
	if more > 0 && detail == DetailFull {
		fmt.Fprintf(&b, "\n%s\n", moreText(more))
	}
	out.Next = listNext(all)
	if full {
		return text(b.String(), asJSON(map[string]any{"runs": all}), lines.String()), out
	}
	fmt.Fprintf(&b, "\n## Next\n%s\n", out.Next)
	return text(b.String(), asJSON(map[string]any{"runs": out.Runs}), lines.String()), out
}

func moreText(more int) string {
	if more == 1 {
		return "1 older run is not listed; pass a larger limit to list it."
	}
	return fmt.Sprintf("%d older runs are not listed; pass a larger limit to list them.", more)
}

// writeRunList writes one line per run.
func writeRunList(w io.Writer, all []supervisor.Status, more int) {
	now := time.Now()
	fmt.Fprintln(w, "## Show the user")
	if len(all) == 1 {
		fmt.Fprintln(w, "1 run:")
	} else {
		fmt.Fprintf(w, "%d runs:\n", len(all))
	}
	for _, st := range all {
		line := fmt.Sprintf("- %s is %s", runHead(st), st.State)
		var parts []string
		if len(st.Steps) > 0 {
			parts = append(parts, stepsLine(st.Steps, now))
		}
		if len(st.Pending) > 0 {
			var asks []string
			for _, p := range st.Pending {
				asks = append(asks, p.ID+" ("+p.Kind+")")
			}
			parts = append(parts, "waits for "+strings.Join(asks, ", "))
		}
		if st.Foreign {
			parts = append(parts, "run by another process")
		}
		if st.Resumable {
			parts = append(parts, "resume_looprail continues it")
		}
		if len(parts) > 0 {
			line += ": " + strings.Join(parts, "; ")
		}
		fmt.Fprintln(w, line)
	}
	if more > 0 {
		fmt.Fprintln(w, moreText(more))
	}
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

// StatusOutput is a status answer as structured content, for a client that
// takes it; the answer's text is its rendering.
type StatusOutput struct {
	Runs    []RunOutput    `json:"runs" jsonschema:"the run the answer reports, or every run a listing shows"`
	Cursor  *uint64        `json:"cursor,omitempty" jsonschema:"the run's version, which since takes to give only what changed after this answer"`
	Since   *uint64        `json:"since,omitempty" jsonschema:"the cursor the changes are after"`
	Changes []ChangeOutput `json:"changes,omitempty" jsonschema:"what changed since the cursor since"`
	More    int            `json:"more,omitempty" jsonschema:"how many runs the listing left out"`
	Next    string         `json:"next" jsonschema:"the one thing to do next, with the call to make"`
}

// RunOutput is one run in a StatusOutput.
type RunOutput struct {
	ID        string          `json:"run_id"`
	Looprail  string          `json:"looprail,omitempty"`
	Title     string          `json:"title,omitempty"`
	State     string          `json:"state"`
	Started   time.Time       `json:"started"`
	Line      string          `json:"line" jsonschema:"the machine line: looprail-run: <id> <state> <done>/<total>"`
	Done      int             `json:"done" jsonschema:"the steps that passed or were skipped"`
	Total     int             `json:"total"`
	Steps     []StepOutput    `json:"steps" jsonschema:"every step, or while a brief or since answer or a listing shows the steps on one line only the steps that run or failed"`
	Pending   []RequestOutput `json:"pending"`
	Changes   string          `json:"changes,omitempty" jsonschema:"the lines the run's agents added and removed, and the files they edited and read"`
	Outputs   map[string]any  `json:"outputs,omitempty"`
	Resumable bool            `json:"resumable"`
	Foreign   bool            `json:"foreign,omitempty" jsonschema:"another process runs it, which only it can answer, cancel or resume"`
	Dir       string          `json:"dir"`
}

// StepOutput is one step of a RunOutput.
type StepOutput struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Model  string `json:"model,omitempty"`
	Error  string `json:"error,omitempty"`
}

// RequestOutput is one pending request of a RunOutput.
type RequestOutput struct {
	ID           string   `json:"id"`
	Kind         string   `json:"kind"`
	Step         string   `json:"step,omitempty"`
	Ask          string   `json:"ask,omitempty"`
	Choices      []string `json:"choices,omitempty"`
	QuestionKind string   `json:"question_kind,omitempty"`
	Answer       string   `json:"answer" jsonschema:"the provide_looprail_input arguments that answer it"`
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

// runOutput is st as structured content. whole gives every step, the
// changes and the outputs, as the steps table shows them; else only the
// steps that run or failed, as the steps line shows them.
func runOutput(st supervisor.Status, whole bool) RunOutput {
	done, total := stepCounts(st.Steps)
	out := RunOutput{ID: st.ID, Looprail: st.Looprail, Title: st.Title, State: string(st.State), Started: st.Started, Line: machineLine(st), Done: done, Total: total,
		Steps: []StepOutput{}, Pending: []RequestOutput{}, Resumable: st.Resumable, Foreign: st.Foreign, Dir: st.Dir}
	if out.Title == "" && st.Operator != nil {
		out.Title = st.Operator.Title
	}
	if whole {
		out.Outputs = st.Outputs
		if st.Changes != nil {
			out.Changes = st.Changes.String()
		}
	}
	for _, s := range st.Steps {
		if !whole && s.Status != "running" && s.Status != "failed" {
			continue
		}
		e, _, _ := strings.Cut(s.Error, "\n")
		out.Steps = append(out.Steps, StepOutput{Name: s.Name, Status: s.Status, Model: s.Model, Error: e})
	}
	for _, q := range st.Pending {
		r := RequestOutput{ID: q.ID, Kind: q.Kind, Step: q.Step, Ask: q.Ask, Choices: q.Choices, Answer: answerCall(st.ID, q)}
		if q.Agent() {
			r.QuestionKind = q.KindName()
		}
		if q.Failure != nil && r.Ask == "" {
			r.Ask = "step " + q.Step + " failed: " + q.Failure.Error
		}
		out.Pending = append(out.Pending, r)
	}
	return out
}

func changeOutput(d supervisor.Delta) ChangeOutput {
	return ChangeOutput{Version: d.Version, What: d.What, Name: d.Name, Kind: d.Kind, Step: d.Step, From: d.From, To: d.To, Text: deltaText(d)}
}
