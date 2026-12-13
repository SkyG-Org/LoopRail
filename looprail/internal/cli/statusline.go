package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/mcpserver"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/term"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/text"
)

// maxHookInput caps what statusline and hook read from stdin, so a stray
// stream cannot hold them up.
const maxHookInput = 16 << 20

// claudeInput is the part of the JSON Claude Code passes a status line
// command or a hook that looprail reads.
type claudeInput struct {
	Cwd       string `json:"cwd"`
	Workspace struct {
		CurrentDir string `json:"current_dir"`
		ProjectDir string `json:"project_dir"`
	} `json:"workspace"`
	ToolName     string          `json:"tool_name"`
	ToolInput    json.RawMessage `json:"tool_input"`
	ToolResponse json.RawMessage `json:"tool_response"`
}

func (in claudeInput) project() string {
	for _, dir := range []string{in.Workspace.ProjectDir, in.Workspace.CurrentDir, in.Cwd} {
		if dir != "" {
			return dir
		}
	}
	return ""
}

func readClaudeInput(stdin io.Reader) (claudeInput, bool) {
	var in claudeInput
	if stdin == nil {
		return in, false
	}
	b, err := io.ReadAll(io.LimitReader(stdin, maxHookInput))
	if err != nil || json.Unmarshal(b, &in) != nil {
		return in, false
	}
	return in, in.project() != ""
}

func init() {
	register(&node{
		name: "statusline", group: "Setup", position: 30, quiet: true,
		summary: "Print the active runs for Claude Code's status line", example: "looprail statusline",
		details: []string{
			"Reads the JSON Claude Code passes a status line on stdin and prints one line for the project's active runs.",
			"With one, the line shows its looprail, steps done, the step running with its model and elapsed time, and its tokens; with several, each one's steps done; with none, nothing.",
			"It reads only the run folders, and on any error prints nothing and exits 0.",
			"looprail install sets it as the status line when none is set.",
		},
		exits: exitsQuiet,
		run:   func(c *call) int { return statuslineCmd(c.args, c.stdin, c.stdout, c.stderr) },
	})
	register(&node{
		name: "hook", group: "Setup", position: 40, quiet: true,
		summary: "Run a Claude Code hook", example: "looprail hook post-tool-use",
		details: []string{
			"Holds the hooks looprail install adds to Claude Code's settings, each a command of its own that reads the hook's JSON on stdin.",
		},
		exits: []exitCode{{2, "No hook, or one that is not one of them, was named."}},
	})
	register(&node{
		name: "post-tool-use", parent: "hook", position: 10,
		summary: "Show a run's progress after a looprail tool call in Claude Code", example: "looprail hook post-tool-use",
		details: []string{
			"A Claude Code PostToolUse hook for start_looprail, get_looprail_status and provide_looprail_input.",
			"Reads the hook's JSON on stdin and prints a systemMessage with the run's state and a short line per step (status, name, elapsed time, model), or a line per active run when the call named none.",
			"For a run the call named, the message also carries the operator's latest status update, marked as its own, with its estimate in words and its confidence.",
			"On any error it prints nothing and exits 0.",
			"looprail install adds it to Claude Code's settings.",
		},
		exits: exitsQuiet,
		run:   func(c *call) int { return postToolUseCmd(c.args, c.stdin, c.stdout, c.stderr) },
	})
}

func statuslineCmd(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := newFlags("statusline", stderr)
	if _, err := parseFlags(fs, args); err != nil {
		return 2
	}
	home, _ := os.UserHomeDir()
	writeStatusLine(stdin, stdout, home, time.Now())
	return 0
}

// writeStatusLine prints the status line for the session JSON on stdin,
// and nothing on any error.
func writeStatusLine(stdin io.Reader, stdout io.Writer, home string, now time.Time) {
	defer func() { recover() }()
	in, ok := readClaudeInput(stdin)
	if !ok {
		return
	}
	if line := statusLine(activeRuns(runsRoot(in.project(), home), home), now); line != "" {
		fmt.Fprintln(stdout, line)
	}
}

type activeRun struct {
	id  string
	dir string
	st  rundir.State
	act rundir.Activity
}

// activeRuns are the runs of project that have not finished and whose
// process still lives, oldest first: those under the project's runs folder,
// and those of the project under home's, where a global server keeps them.
func activeRuns(project, home string) []activeRun {
	project, _ = filepath.Abs(project)
	var out []activeRun
	collect := func(scope string, mine func(rundir.State) bool) {
		entries, err := os.ReadDir(rundir.RunsDir(scope))
		if err != nil {
			return
		}
		for _, e := range entries {
			dir := filepath.Join(rundir.RunsDir(scope), e.Name())
			st, err := rundir.Read(dir)
			if err != nil || st.Exit != nil || !mine(st) || rundir.Dead(dir, st) {
				continue
			}
			act, _ := rundir.ReadNestedActivity(dir)
			out = append(out, activeRun{id: e.Name(), dir: dir, st: st, act: act})
		}
	}
	collect(project, func(rundir.State) bool { return true })
	if home != "" && filepath.Clean(home) != project && rundir.RunsDir(home) != rundir.RunsDir(project) {
		collect(home, func(st rundir.State) bool { return within(project, st.File) })
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].st.Started.Before(out[j].st.Started) })
	return out
}

func within(dir, file string) bool {
	if file == "" || !filepath.IsAbs(file) {
		return false
	}
	rel, err := filepath.Rel(dir, file)
	return err == nil && rel != "." && !strings.HasPrefix(rel, "..")
}

// statusLine is the one line Claude Code shows under the prompt: the one
// active run in some detail, or each run's progress, or nothing.
func statusLine(runs []activeRun, now time.Time) string {
	switch len(runs) {
	case 0:
		return ""
	case 1:
		return "⚙ " + runSummary(runs[0], now)
	}
	parts := make([]string, len(runs))
	for i, r := range runs {
		parts[i] = r.st.Looprail + " " + stepsDone(r.st.Steps)
	}
	return fmt.Sprintf("⚙ %d runs: %s", len(runs), strings.Join(parts, ", "))
}

// runSummary is a run's looprail, its steps done, the step running now with
// its model and elapsed time, any question it waits on, its tokens and what
// its agents changed and read.
func runSummary(r activeRun, now time.Time) string {
	parts := []string{r.st.Looprail + " " + stepsDone(r.st.Steps)}
	var running []engine.StepState
	for _, s := range r.st.Steps {
		if s.Status == engine.Running && s.Kind != spec.KindWait {
			running = append(running, s)
		}
	}
	if len(running) > 0 {
		s := running[0]
		step := s.Name
		if s.Model != "" {
			step += " (" + s.Model + ")"
		}
		step += " " + text.Elapsed(s.Started, s.Finished, now)
		if len(running) > 1 {
			step += fmt.Sprintf(" +%d more", len(running)-1)
		}
		parts = append(parts, step)
		if s.Waiting != "" {
			parts = append(parts, "waiting for "+s.Waiting)
		}
	}
	for _, q := range r.act.Open {
		if q.Waits() {
			parts = append(parts, q.Step+" waiting for: "+q.Description)
		}
	}
	if len(openQuestions(r.st, r.act)) > 0 {
		parts = append(parts, "waiting for an answer")
	}
	if t := totalTok(r.st.Steps); t != "" {
		parts = append(parts, t)
	}
	if r.st.Changes != nil {
		parts = append(parts, r.st.Changes.String())
	}
	return strings.Join(parts, " · ")
}

// stepsDone counts the steps that passed or were skipped, of all of them.
func stepsDone(steps []engine.StepState) string {
	done := 0
	for _, s := range steps {
		if s.Status == engine.Passed || s.Status == engine.Skipped {
			done++
		}
	}
	return fmt.Sprintf("%d/%d", done, len(steps))
}

func postToolUseCmd(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := newFlags("hook post-tool-use", stderr)
	if _, err := parseFlags(fs, args); err != nil {
		return 2
	}
	home, _ := os.UserHomeDir()
	writeHook(stdin, stdout, home, time.Now())
	return 0
}

// writeHook prints the hook's systemMessage for the hook JSON on stdin,
// and nothing on any error.
func writeHook(stdin io.Reader, stdout io.Writer, home string, now time.Time) {
	defer func() { recover() }()
	in, ok := readClaudeInput(stdin)
	if !ok {
		return
	}
	msg := hookMessage(in, home, now)
	if msg == "" {
		return
	}
	b, err := json.Marshal(map[string]string{"systemMessage": msg})
	if err != nil {
		return
	}
	fmt.Fprintf(stdout, "%s\n", b)
}

// hookMessage is the status of the run the tool call named, with its
// operator's latest status update, or a line per active run of the project
// when it named none.
func hookMessage(in claudeInput, home string, now time.Time) string {
	project := runsRoot(in.project(), home)
	id := findRunID(in.ToolInput)
	// A status of every run answers with every run's id.
	if id == "" && !strings.HasSuffix(in.ToolName, "get_looprail_status") {
		id = findRunID(in.ToolResponse)
	}
	if id == "" {
		var lines []string
		for _, r := range activeRuns(project, home) {
			lines = append(lines, "⚙ "+r.id+": "+runSummary(r, now))
		}
		return strings.Join(lines, "\n")
	}
	dir, err := rundir.Find(project, id)
	if err != nil && home != "" {
		dir, err = rundir.Find(home, id)
	}
	if err != nil {
		return ""
	}
	st, err := rundir.Read(dir)
	if err != nil {
		return ""
	}
	act, _ := rundir.ReadNestedActivity(dir)
	head := fmt.Sprintf("⚙ %s %s: %s, %s steps done", st.Looprail, id, runState(dir, st, act), stepsDone(st.Steps))
	if t := totalTok(st.Steps); t != "" {
		head += ", " + t
	}
	if st.Changes != nil {
		head += ", " + st.Changes.String()
	}
	if u, ok := recordedUpdate(st); ok {
		head += "\n" + updateLine(u, st.Exit != nil, now)
	}
	if len(st.Steps) == 0 {
		return head
	}
	return head + "\n" + term.Compact(modelSteps(st.Steps), now)
}

// modelSteps are the run record's steps as the front ends' model has them,
// with what the compact list shows of each.
func modelSteps(steps []engine.StepState) []*model.Step {
	out := make([]*model.Step, len(steps))
	for i, s := range steps {
		accepted := s.Accepted
		m := &model.Step{Name: s.Name, Kind: s.Kind, Status: s.Status, Loops: s.Loops, Accepted: &accepted, Error: s.Error,
			Outcome: s.Outcome, Failover: s.Failover, Started: s.Started, Finished: s.Finished, Model: s.Model, Waiting: s.Waiting}
		for _, it := range s.Items {
			m.Items = append(m.Items, &model.Item{Index: it.Index, Status: it.Status, Error: it.Error, Outcome: it.Outcome})
		}
		out[i] = m
	}
	return out
}

// runsRoot is the nearest folder from dir up that holds a runs folder,
// short of home, whose runs are a global server's: a hook's cwd can be a
// subfolder of the project. It is dir when none does.
func runsRoot(dir, home string) string {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return dir
	}
	if home != "" {
		home, _ = filepath.Abs(home)
	}
	for d := dir; d != home; d = filepath.Dir(d) {
		if info, err := os.Stat(rundir.RunsDir(d)); err == nil && info.IsDir() {
			return d
		}
		if filepath.Dir(d) == d {
			break
		}
	}
	return dir
}

// runState is a run's state as its record and locks tell it.
func runState(dir string, st rundir.State, act rundir.Activity) string {
	switch {
	case st.Exit != nil && *st.Exit == 0:
		return "passed"
	case st.Exit != nil:
		return fmt.Sprintf("failed (exit %d)", *st.Exit)
	case rundir.Dead(dir, st):
		return "interrupted"
	case len(openQuestions(st, act)) > 0:
		return "waiting for an answer"
	case slices.ContainsFunc(act.Open, rundir.Question.Waits) && !slices.ContainsFunc(st.Steps, func(s engine.StepState) bool {
		return s.Status == engine.Running && s.Kind != spec.KindWait && s.Kind != spec.KindLooprail
	}):
		return "waiting"
	}
	return "running"
}

// findRunID looks for a run_id in a tool's input or answer, at any depth,
// and in the JSON text of an MCP content block.
func findRunID(raw json.RawMessage) string {
	var v any
	if len(raw) == 0 || json.Unmarshal(raw, &v) != nil {
		return ""
	}
	return runIDIn(v, 0)
}

func runIDIn(v any, depth int) string {
	if depth > 8 {
		return ""
	}
	switch v := v.(type) {
	case map[string]any:
		if id, ok := v["run_id"].(string); ok && id != "" {
			return id
		}
		for _, key := range []string{"structuredContent", "content", "text", "result"} {
			if id := runIDIn(v[key], depth+1); id != "" {
				return id
			}
		}
	case []any:
		for _, e := range v {
			if id := runIDIn(e, depth+1); id != "" {
				return id
			}
		}
	case string:
		s := strings.TrimSpace(v)
		if strings.HasPrefix(s, "{") || strings.HasPrefix(s, "[") {
			var inner any
			if json.Unmarshal([]byte(s), &inner) == nil {
				return runIDIn(inner, depth+1)
			}
		}
		if m := machineLine.FindStringSubmatch(s); m != nil {
			return m[1]
		}
		if m := runLine.FindStringSubmatch(s); m != nil {
			return m[1]
		}
	}
	return ""
}

// machineLine is the line every status answer carries for a program to
// read, looprail-run: <id> <state> <done>/<total>. Claude Code gets only
// the text, as the server leaves the JSON copy out for it.
var machineLine = regexp.MustCompile(`(?m)^` + mcpserver.MachineLinePrefix + ` (\S+) \S+ \d+/\d+$`)

// runLine is the first line of a status answer's text, which an older
// server's answer names the run by.
var runLine = regexp.MustCompile(`(?m)^Run (\S+) \(.*\) is \S+\.$`)

// openQuestions are the run's unanswered questions whose step still runs:
// a step that stopped asking left its question unanswered. A wait step's
// wait is no question.
func openQuestions(st rundir.State, act rundir.Activity) []rundir.Question {
	status := map[string]string{}
	for _, s := range st.Steps {
		status[s.Name] = s.Status
	}
	var out []rundir.Question
	for _, q := range act.Open {
		if s, ok := status[q.Step]; ok && s != engine.Running || q.Waits() {
			continue
		}
		out = append(out, q)
	}
	return out
}

// totalTok is the steps' tokens short, "126.5k tok", with " + unknown" when
// a cut-off turn's spend is missing, "tokens unknown (cut off)" when that is
// all, and empty for none.
func totalTok(steps []engine.StepState) string {
	t := engine.TotalTokens(steps)
	switch {
	case t == nil || *t == (engine.Tokens{}):
		return ""
	case t.In+t.Out+t.Context == 0:
		return "tokens unknown (cut off)"
	case t.Unknown:
		return events.CountTokens(t.In+t.Out+t.Context) + " tok + unknown"
	}
	return events.CountTokens(t.In+t.Out+t.Context) + " tok"
}
