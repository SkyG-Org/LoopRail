package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/term"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/userconfig"
)

type runInfo struct {
	Run        string         `json:"run"`
	Dir        string         `json:"dir"`
	Looprail   string         `json:"loop"`
	File       string         `json:"file,omitempty"`
	Project    string         `json:"project,omitempty"`
	Inputs     map[string]any `json:"inputs,omitempty"`
	Started    time.Time      `json:"started"`
	State      string         `json:"state"`
	Steps      string         `json:"steps"`
	Resumable  bool           `json:"resumable"`
	Checkpoint string         `json:"checkpoint_saved,omitempty"`
}

// listRuns reads the run folders under rundir.RunsDir, newest first.
func listRuns(project string) ([]runInfo, error) {
	root := rundir.RunsDir(project)
	entries, err := os.ReadDir(root)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []runInfo
	for _, e := range entries {
		dir := filepath.Join(root, e.Name())
		st, err := rundir.Read(dir)
		if err != nil {
			continue
		}
		done := 0
		for _, s := range st.Steps {
			if s.Status == engine.Passed || s.Status == engine.Skipped {
				done++
			}
		}
		info := runInfo{Run: e.Name(), Dir: dir, Looprail: st.Looprail, File: st.File, Project: st.Project, Inputs: st.Inputs, Started: st.Started,
			State: "unfinished", Steps: fmt.Sprintf("%d/%d", done, len(st.Steps))}
		switch {
		case st.Exit != nil && *st.Exit == 0:
			info.State = "passed"
		case st.Exit != nil:
			info.State = "failed (exit " + strconv.Itoa(*st.Exit) + ")"
		case rundir.ShownPause(dir, st) != "":
			info.State = st.Pause
		}
		if cp, err := rundir.ReadCheckpoint(dir); err == nil {
			info.Resumable, info.Checkpoint = true, cp.Saved.Format(time.RFC3339)
		}
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Started.After(out[j].Started) })
	return out, nil
}

func init() {
	register(&node{
		name: "runs", group: "Run", position: 20,
		summary: "List the project's runs, and at a terminal act on one", example: "looprail runs --json",
		details: []string{
			"At a terminal, opens the runs, newest first: ↑/↓ or k/j move, Enter opens a run, and q, Esc or Ctrl-C quits. Otherwise, or with --json, prints the runs as a table or as JSON.",
			"/ and ? search the runs, n and N repeat the search, f cycles the state filter, s the sort and S its direction, and u rereads the runs.",
			"A run's page shows its file, project, state, steps, inputs, checkpoint and whether a process runs it, with the actions (r)esume, (d)elete, (w)atch, (s)top and (c)ancel.",
			"Resume continues a run that is not live, as looprail runs resume does. Delete asks y/n and removes the run's folder, never a live run's.",
			"Watch follows a live run as status --watch does, or prints a finished run's status. Stop asks a live run to stop as Ctrl-C would, keeping its checkpoint.",
			"Cancel goes back to the list. An action the run does not allow is dimmed, with a line saying why.",
		},
		values: map[string]value{"dir": {complete: completeFolder}},
		exits:  exitsDone,
		output: outputOf[[]runInfo],
		flags:  func(fs *flag.FlagSet) { runsFlags(fs) },
		run:    func(c *call) int { return runsCmd(c.ctx, c.args, c.stdin, c.stdout, c.stderr) },
	})
	register(&node{
		name: "resume", parent: "runs", position: 10, usage: "[--web | --web2 | --tui | --std | --detach] [run]",
		summary: "Continue a run from its checkpoint", example: "looprail runs resume --tui a-028aac4ddb2f",
		details: []string{
			"Picks the run by name or prefix or, at a terminal, from the runs table, which / and ? search as the runs list does.",
			"With no mode flag, asks how to follow it as run does. --web, --web2, --tui, --std and --detach go to run as they are, and so do --stop-with-parent and --unattended, for this resume only.",
		},
		arguments: []argument{{name: "run", complete: completeRunID, about: "The run's name or a prefix of it. At a terminal, picked from the runs table when left out. Needed with --std."}},
		values:    map[string]value{"dir": {complete: completeFolder}, "addr": {complete: completeNone}, "stop-with-parent": {complete: completeNone}, "redo": {complete: completeNone}},
		conflicts: [][]string{{"web", "web2", "tui", "std", "detach"}},
		requires:  map[string][]string{"addr": {"web", "web2"}, "stop-with-parent": {"std"}},
		exits: []exitCode{
			exitsRun[0], exitsRun[1],
			{2, "The invocation was wrong, no resumable run matched, no mode was picked at the prompt, or the run could not continue, as when its looprail changed without --force, or the looprail, or one it runs, declares an older spec major, which run --fresh starts over."},
			{130, "A person declined the run's inputs, before any step."},
		},
		flags: func(fs *flag.FlagSet) { resumeFlags(fs) },
		run:   func(c *call) int { return resumeCmd(c.ctx, c.args, c.stdin, c.stdout, c.stderr) },
	})
}

// runsFlags registers the flags of runs on fs: --dir and --json.
func runsFlags(fs *flag.FlagSet) (dir *string, asJSON *bool) {
	dir = fs.String("dir", ".", "`path` the project, whose runs folder (.tmp/agents/looprail/runs, or LOOPRAIL_RUN_DIR) holds the runs")
	asJSON = fs.Bool("json", false, "print the runs as JSON")
	return dir, asJSON
}

func runsCmd(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := newFlags("runs", stderr)
	dir, asJSON := runsFlags(fs)
	pos, err := parseFlags(fs, args)
	if err != nil {
		return 2
	}
	if len(pos) > 0 {
		return usageError(stderr, "runs")
	}
	runs, err := listRuns(*dir)
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	if *asJSON {
		if runs == nil {
			runs = []runInfo{}
		}
		b, _ := json.MarshalIndent(runs, "", "  ")
		fmt.Fprintf(stdout, "%s\n", b)
		return 0
	}
	if len(runs) == 0 {
		fmt.Fprintf(stdout, "No runs under %s\n", rundir.RunsDir(*dir))
		return 0
	}
	if in, out, ok := terminals(stdin, stdout); ok {
		return browseRuns(ctx, *dir, runs, in, out, stderr)
	}
	writeRuns(stdout, runs, *dir, useColor(stdout))
	return 0
}

const (
	bold   = "\x1b[1m"
	dim    = "\x1b[2m"
	red    = "\x1b[31m"
	green  = "\x1b[32m"
	yellow = "\x1b[33m"
	blue   = "\x1b[34m"
	cyan   = "\x1b[36m"
	reset  = "\x1b[0m"
)

// useColor says whether to color the table: on a terminal, unless NO_COLOR
// is set.
func useColor(w io.Writer) bool {
	f, ok := w.(*os.File)
	return ok && os.Getenv("NO_COLOR") == "" && term.IsTerminal(f)
}

func stateColor(state string) string {
	switch {
	case state == "passed":
		return green
	case strings.HasPrefix(state, "failed"):
		return red
	}
	return yellow
}

// writeRuns prints the runs as a table.
func writeRuns(w io.Writer, runs []runInfo, project string, color bool) {
	header, blocks := runsTable(runs, project, color)
	fmt.Fprintln(w, header)
	for _, b := range blocks {
		for _, l := range b {
			fmt.Fprintln(w, l)
		}
	}
}

// runsTable lays the runs out as a table: the header line, and each run's
// lines. A run's inputs run down its INPUTS cell, one per line, each value cut
// to inputCut runes. Cells are
// padded before they are colored, so the escape codes never throw the
// columns off.
func runsTable(runs []runInfo, project string, color bool) (string, [][]string) {
	abs, _ := filepath.Abs(project)
	paint := func(code, s string) string {
		if !color || s == "" || code == "" {
			return s
		}
		return code + s + reset
	}
	type cell struct{ text, code string }
	header := []cell{{"RUN", bold}, {"STARTED", bold}, {"LOOPRAIL", bold}, {"STATE", bold}, {"STEPS", bold}, {"CHECKPOINT", bold}, {"FILE", bold}, {"INPUTS", bold}}
	inputs := len(header) - 1
	rows := [][][]cell{{header}}
	for _, r := range runs {
		cp := cell{"-", dim}
		if r.Resumable {
			cp = cell{"yes", green}
		}
		var block [][]cell
		for i, l := range tableInputs(r.Inputs) {
			if i > 0 {
				block = append(block, []cell{{}, {}, {}, {}, {}, {}, {}, {l, ""}})
				continue
			}
			block = append(block, []cell{{r.Run, cyan + bold}, {r.Started.Local().Format("2006-01-02 15:04"), dim},
				{r.Looprail, ""}, {r.State, stateColor(r.State)}, {r.Steps, ""}, cp, {dash(engine.RelTo(abs, r.File)), dim}, {l, ""}})
		}
		rows = append(rows, block)
	}
	width := make([]int, len(header))
	for _, block := range rows {
		for _, row := range block {
			for i, c := range row {
				width[i] = max(width[i], len([]rune(c.text)))
			}
		}
	}
	line := func(row []cell, body bool) string {
		var b strings.Builder
		for i, c := range row {
			text := c.text
			if body && i == inputs && strings.Contains(text, "=") && color {
				k, v, _ := strings.Cut(text, "=")
				b.WriteString(blue + k + reset + "=" + v)
			} else {
				b.WriteString(paint(c.code, text))
			}
			if i < len(row)-1 {
				b.WriteString(strings.Repeat(" ", width[i]-len([]rune(text))+2))
			}
		}
		return strings.TrimRight(b.String(), " ")
	}
	blocks := make([][]string, len(runs))
	for n, block := range rows[1:] {
		for _, row := range block {
			blocks[n] = append(blocks[n], line(row, true))
		}
	}
	return line(header, false), blocks
}

// resumeOptions are the flags of runs resume.
type resumeOptions struct {
	dir, addr                                      string
	web, web2, tui, std, detach, force, unattended bool
	stopWithParent                                 time.Duration
	redo                                           []string
}

// resumeFlags registers the flags of runs resume on fs.
func resumeFlags(fs *flag.FlagSet) *resumeOptions {
	o := &resumeOptions{}
	fs.StringVar(&o.dir, "dir", ".", "`path` the project, whose runs folder (.tmp/agents/looprail/runs, or LOOPRAIL_RUN_DIR) holds the runs")
	fs.BoolVar(&o.web, "web", false, "follow and answer the run in the browser, as run --web does")
	fs.BoolVar(&o.web2, "web2", false, "follow and answer the run in the browser on the new, simpler page (a preview), as run --web2 does")
	fs.StringVar(&o.addr, "addr", "", "with --web or --web2, the loopback `address` or port to serve on, as run --addr says")
	fs.BoolVar(&o.tui, "tui", false, "follow and answer the run in the terminal UI, without asking for a mode")
	fs.BoolVar(&o.std, "std", false, "use --std events instead of the terminal UI; needs the run named")
	fs.BoolVar(&o.detach, "detach", false, "continue the run in the background, print its run id and return, as run --detach does")
	fs.BoolVar(&o.force, "force", false, "go on even if the looprail, a brief or the inputs changed")
	fs.BoolVar(&o.unattended, "unattended", false, "nobody watches the run, as run --unattended says; it holds for this resume only")
	fs.Var((*graceFlag)(&o.stopWithParent), "stop-with-parent", "with --std, stop the run when the process that started looprail goes away or stdin ends, and kill it if it has not stopped `grace` after, as run --stop-with-parent does: "+defaultGrace.String()+" for the flag alone, or a grace above 0 after =, such as =30s")
	fs.Func("redo", "run `step` and everything downstream of it again (repeatable)", func(s string) error {
		o.redo = append(o.redo, s)
		return nil
	})
	return o
}

// resumeCmd continues a run from its checkpoint: looprail run --continue with
// the run's folder, looprail file and static inputs.
func resumeCmd(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	return resumeWith(ctx, args, stdin, stdout, stderr, runCmd)
}

// resumeWith is resumeCmd, which hands the run command it builds to start.
func resumeWith(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer, start func(context.Context, []string, io.Reader, io.Writer, io.Writer) int) int {
	fs := newFlags("runs resume", stderr)
	o := resumeFlags(fs)
	pos, err := parseFlags(fs, args)
	if err != nil {
		return 2
	}
	if len(pos) > 1 {
		return usageError(stderr, "runs resume")
	}
	if err := modeConflict(o.web, o.web2, o.tui, o.std, o.detach); err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	if o.addr != "" && !o.web && !o.web2 {
		fmt.Fprintln(stderr, "looprail: --addr goes with --web or --web2")
		return 2
	}
	if o.stopWithParent > 0 && !o.std {
		fmt.Fprintln(stderr, "looprail: --stop-with-parent goes with --std")
		return 2
	}
	// The run command loads the settings; a config file it would stop on
	// stops the resume before it picks a run.
	home, _ := os.UserHomeDir()
	if _, err := userconfig.Load(home); err != nil {
		printSettingsError(stderr, err)
		return 2
	}
	project, err := filepath.Abs(o.dir)
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	runs, err := listRuns(project)
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	var resumable []runInfo
	for _, r := range runs {
		if r.Resumable {
			resumable = append(resumable, r)
		}
	}
	name := ""
	if len(pos) == 1 {
		name = pos[0]
	}
	run, err := pickRun(resumable, project, name, o.std, stdin, stdout)
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	cp, err := rundir.ReadCheckpoint(run.Dir)
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	if run.File == "" {
		fmt.Fprintf(stderr, "looprail: %s records no looprail file\n", run.Run)
		return 2
	}
	if run.Project != "" {
		project = run.Project
	}
	file := run.File
	if !filepath.IsAbs(file) {
		file = filepath.Join(project, file)
	}
	inputs, err := json.Marshal(cp.Inputs)
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	if err := os.Chdir(project); err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	runArgs := []string{"--continue", "--dir", run.Dir}
	for _, f := range []struct {
		name string
		set  bool
	}{{"--web", o.web}, {"--web2", o.web2}, {"--tui", o.tui}, {"--std", o.std}, {"--detach", o.detach}, {"--force", o.force}, {"--unattended", o.unattended}} {
		if f.set {
			runArgs = append(runArgs, f.name)
		}
	}
	if o.addr != "" {
		runArgs = append(runArgs, "--addr", o.addr)
	}
	if o.stopWithParent > 0 {
		runArgs = append(runArgs, "--stop-with-parent="+o.stopWithParent.String())
	}
	for _, s := range o.redo {
		runArgs = append(runArgs, "--redo", s)
	}
	return start(ctx, append(runArgs, file, string(inputs)), stdin, stdout, stderr)
}

// pickRun finds the run named by a prefix, or asks for one: on a terminal
// from the runs table, otherwise by number.
func pickRun(runs []runInfo, project, name string, std bool, stdin io.Reader, stdout io.Writer) (runInfo, error) {
	if len(runs) == 0 {
		return runInfo{}, fmt.Errorf("no run has a checkpoint to continue from; see looprail runs")
	}
	if name != "" {
		var hit []runInfo
		for _, r := range runs {
			if r.Run == name {
				return r, nil
			}
			if strings.HasPrefix(r.Run, name) {
				hit = append(hit, r)
			}
		}
		if len(hit) != 1 {
			return runInfo{}, fmt.Errorf("%q matches %d runs with a checkpoint; see looprail runs", name, len(hit))
		}
		return hit[0], nil
	}
	if std {
		return runInfo{}, fmt.Errorf("--std needs the run named: looprail runs resume --std <run>")
	}
	if len(runs) == 1 {
		return runs[0], nil
	}
	if in, out, ok := terminals(stdin, stdout); ok {
		return pickRunOnScreen(runs, project, in, out)
	}
	for i, r := range runs {
		fmt.Fprintf(stdout, "%2d  %s  %s  %s  %s\n", i+1, r.Run, r.Started.Local().Format("01-02 15:04"), r.State, r.Steps)
	}
	fmt.Fprintf(stdout, "Continue which run [1-%d]? ", len(runs))
	line, err := readLine(stdin)
	if err != nil {
		return runInfo{}, fmt.Errorf("no run picked: %w", err)
	}
	n, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil || n < 1 || n > len(runs) {
		return runInfo{}, fmt.Errorf("%q is not a number from 1 to %d", strings.TrimSpace(line), len(runs))
	}
	return runs[n-1], nil
}

// readLine reads one byte at a time, so the terminal UI that starts next
// still gets everything typed after the line.
func readLine(r io.Reader) (string, error) {
	var b strings.Builder
	buf := make([]byte, 1)
	for {
		n, err := r.Read(buf)
		if n == 1 {
			if buf[0] == '\n' {
				return b.String(), nil
			}
			b.WriteByte(buf[0])
		}
		if err != nil {
			if b.Len() > 0 && err == io.EOF {
				return b.String(), nil
			}
			return "", err
		}
	}
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

type inputPair struct{ key, value string }

// inputPairs is a run's inputs sorted by key, each value on one line.
func inputPairs(in map[string]any) []inputPair {
	keys := make([]string, 0, len(in))
	for k := range in {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]inputPair, len(keys))
	for i, k := range keys {
		out[i] = inputPair{k, strings.Join(strings.Fields(fmt.Sprint(in[k])), " ")}
	}
	return out
}

// inputLines is a run's inputs as key=value lines, with a line longer than
// inputWidth wrapped onto the next.
func inputLines(in map[string]any) []string {
	const inputWidth = 60
	var out []string
	for _, kv := range inputPairs(in) {
		line := []rune(kv.key + "=" + kv.value)
		for len(line) > inputWidth {
			out = append(out, string(line[:inputWidth]))
			line = line[inputWidth:]
		}
		out = append(out, string(line))
	}
	if len(out) == 0 {
		return []string{"-"}
	}
	return out
}

const inputCut = 100

// tableInputs is a run's inputs as key=value lines, one per input, with a
// value longer than inputCut runes cut to fit, ending in "…".
func tableInputs(in map[string]any) []string {
	var out []string
	for _, kv := range inputPairs(in) {
		v := []rune(kv.value)
		if len(v) > inputCut {
			v = append(v[:inputCut-1], '…')
		}
		out = append(out, kv.key+"="+string(v))
	}
	if len(out) == 0 {
		return []string{"-"}
	}
	return out
}

// runText is what a search of the runs looks in: the run's id, looprail,
// file, state and full input values.
func runText(r runInfo) string {
	parts := []string{r.Run, r.Looprail, r.File, r.State}
	for _, kv := range inputPairs(r.Inputs) {
		parts = append(parts, kv.value)
	}
	return strings.Join(parts, "\n")
}
