package cli

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SkyG-Org/LoopRail/looprail/internal/agent/harness"
	"github.com/SkyG-Org/LoopRail/looprail/internal/front/render"
	"github.com/SkyG-Org/LoopRail/looprail/internal/front/std"
	"github.com/SkyG-Org/LoopRail/looprail/internal/front/tui"
	"github.com/SkyG-Org/LoopRail/looprail/internal/run/engine"
	"github.com/SkyG-Org/LoopRail/looprail/internal/run/flow"
	"github.com/SkyG-Org/LoopRail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/LoopRail/looprail/internal/spec"
	"github.com/SkyG-Org/LoopRail/looprail/internal/spec/catalog"
	"github.com/SkyG-Org/LoopRail/looprail/internal/telemetry"
)

type runOptions struct {
	std    bool
	web    bool
	web2   bool
	addr   string
	dir    string
	limits map[string]int
	kinds  map[string]int
	sets   spec.Sets
	// setFiles are the --set-file paths, read once the flags are parsed.
	setFiles []string
	path     string
	inputs   string
	mode     flow.Mode
	force    bool
	redo     []string
	// picked is the bare name the person chose a file for.
	picked string
	// loaded is the looprail when it was already read, as it may not be
	// readable twice.
	loaded *loadedLooprail
	// viaMCP is set when the MCP server's supervisor started the run.
	viaMCP bool
}

// served says whether the run is followed and answered in a browser, on
// the page --web or --web2 serves.
func (o runOptions) served() bool { return o.web || o.web2 }

// frontend is everything the TUI, --std and --web do differently: how the
// inputs are collected, how a person is asked, whether a run continues from
// its checkpoint, and how the run is shown.
type frontend interface {
	flow.Front
	Collect(ctx context.Context, inputs []spec.Input, given map[string]any, initial []spec.InputError, try func(map[string]any) []spec.InputError) error
}

// beginner is a front end that shows the looprail before the run asks
// anything, as --web serves its page.
type beginner interface {
	Begin(f *spec.File, base string) error
}

// user is a front end that shows what the run uses beyond its files.
type user interface {
	Uses(render.RunLimits)
}

// locator is a front end that shows where the run folder is.
type locator interface {
	Located(dir string)
}

func parseRunArgs(args []string, stderr io.Writer) (runOptions, error) {
	opts := runOptions{limits: map[string]int{}, kinds: map[string]int{}, sets: spec.Sets{}}
	fs := newFlags("run", stderr)
	fs.BoolVar(&opts.std, "std", false, "write events to stdout and read answers from stdin, as JSON lines")
	fs.BoolVar(&opts.web, "web", false, "follow and answer the run in the browser, on a page served on 127.0.0.1")
	fs.BoolVar(&opts.web2, "web2", false, "as --web, on the page in the new design (render --v2), live")
	fs.StringVar(&opts.addr, "addr", "", "with --web or --web2, the loopback `address` or port to serve on (default a free port of 127.0.0.1)")
	fs.StringVar(&opts.dir, "dir", "", "`path` the run folder")
	var cont, fresh bool
	fs.BoolVar(&cont, "continue", false, "continue from the run folder's checkpoint")
	fs.BoolVar(&opts.force, "force", false, "with --continue, go on even if the looprail, a brief or the inputs changed")
	fs.Func("redo", "with --continue, run `step` and everything downstream of it again (repeatable)", func(s string) error {
		opts.redo = append(opts.redo, s)
		return nil
	})
	fs.BoolVar(&fresh, "fresh", false, "start over, moving the old checkpoint to previous/")
	fs.Func("limit", "`key=N` override a limit (repeatable)", func(s string) error {
		key, n, err := spec.ParseLimit(s)
		opts.limits[key] = n
		return err
	})
	fs.Func("kind-limit", "`kind=N` cap the steps of a kind (agent, shell, mcp or api) running at once across every run in your home (repeatable)", func(s string) error {
		kind, n, err := spec.ParseKindLimit(s)
		opts.kinds[kind] = n
		return err
	})
	parseSets := setFlag(fs, opts.sets, &opts.setFiles)
	args, err := pairSets(args)
	if err != nil {
		return opts, err
	}
	pos, err := parseFlags(fs, args)
	if err != nil {
		return opts, err
	}
	if err := parseSets(); err != nil {
		return opts, err
	}
	switch {
	case opts.web && opts.web2:
		return opts, errors.New("pass --web or --web2, not both")
	case opts.web && opts.std:
		return opts, errors.New("pass --web or --std, not both")
	case opts.web2 && opts.std:
		return opts, errors.New("pass --web2 or --std, not both")
	case opts.addr != "" && !opts.served():
		return opts, errors.New("--addr goes with --web or --web2")
	case opts.force && !cont:
		return opts, errors.New("--force goes with --continue")
	case len(opts.redo) > 0 && !cont:
		return opts, errors.New("--redo goes with --continue")
	case cont && fresh:
		return opts, errors.New("pass --continue or --fresh, not both")
	case cont:
		opts.mode = flow.Continue
	case fresh:
		opts.mode = flow.Fresh
	}
	switch {
	case len(pos) > 2:
		return opts, fmt.Errorf("run takes a looprail file and the inputs, not %d arguments", len(pos))
	case len(pos) == 2:
		opts.path, opts.inputs = pos[0], pos[1]
	case len(pos) == 1 && spec.LooksLikeJSON([]byte(pos[0])):
		opts.inputs = pos[0]
	case len(pos) == 1:
		opts.path = pos[0]
	}
	return opts, nil
}

// setSep joins the two arguments of a --set into one flag value. No
// argument can hold it.
const setSep = "\x00"

// --set, named setName, takes setArgs arguments after it: the step and its
// settings. pairSets joins them, and help --json says so.
const (
	setName = "set"
	setArgs = 2
)

// setFlag takes each --set and --set-file as it is, and the func it returns
// parses them into sets once the flags are parsed, in the order they were
// given, a later one winning. The flag package would print a value it
// refuses in full, and an env value may be a secret. Each --set-file's path
// is added to files, when it is not nil.
func setFlag(fs *flag.FlagSet, sets spec.Sets, files *[]string) func() error {
	type given struct{ set, file string }
	var raw []given
	fs.Func(setName, "`step|*|@agent key=V,...` set an agent step's model, command, idle_limit or env.NAME, a named agent's model, provider, command, llm or config.OPTION, or with [operator] the operator's model or command (repeatable)", func(s string) error {
		raw = append(raw, given{set: s})
		return nil
	})
	fs.Func("set-file", "`path` read --sets from a JSON file, {\"step\": [\"key=V,...\", ...]}, so a secret env value stays out of the arguments (repeatable)", func(s string) error {
		switch s {
		case "":
			return errors.New("name a file")
		case "-":
			return errors.New("stdin carries the looprail or the answers; pass a file, or a pipe as /dev/fd/<n>")
		}
		raw = append(raw, given{file: s})
		if files != nil {
			*files = append(*files, s)
		}
		return nil
	})
	return func() error {
		for _, g := range raw {
			if g.file != "" {
				if err := addSetFile(sets, g.file); err != nil {
					return err
				}
				continue
			}
			step, text, _ := strings.Cut(g.set, setSep)
			a, err := spec.ParseSet(step, text)
			if err != nil {
				return err
			}
			sets.Add(step, a)
		}
		return nil
	}
}

// addSetFile adds the sets of the --set-file at path to sets.
func addSetFile(sets spec.Sets, path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("--set-file: %w", err)
	}
	file, err := spec.ParseSetFile(data)
	if err != nil {
		return fmt.Errorf("--set-file %s: %w", path, err)
	}
	for step, a := range file {
		sets.Add(step, a)
	}
	return nil
}

// pairSets joins each --set and the two arguments after it, the step and
// its settings, into one flag value, so the flag package can parse it.
func pairSets(args []string) ([]string, error) {
	var out []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			return append(out, args[i:]...), nil
		}
		name, step, inline := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(a, "-"), "-"), "=")
		if !strings.HasPrefix(a, "-") || name != setName {
			out = append(out, a)
			continue
		}
		need := setArgs
		if inline {
			need--
		}
		if i+need >= len(args) {
			return nil, errors.New("--set needs a step, or '*' for every agent step, then its settings: --set code model=opus")
		}
		if !inline {
			step = args[i+1]
		}
		out = append(out, "--set="+step+setSep+args[i+need])
		i += need
	}
	return out, nil
}

func fromStdin(path string) bool {
	return path == "" || path == "-"
}

func runCmd(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	viaMCP := os.Getenv(telemetry.EnvVia) == string(telemetry.ViaMCP)
	opts, err := parseRunArgs(args, stderr)
	if err != nil {
		if !errors.Is(err, errFlagsShown) {
			recordError(telemetry.ClassInvalidInvocation, whereRun)
			fmt.Fprintf(stderr, "looprail: %v\n", err)
		}
		return 2
	}
	opts.viaMCP = viaMCP
	if err := resolveName(&opts, stdin, stdout); err != nil {
		recordError(telemetry.ClassInvalidInvocation, whereRun)
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	if err := enterNixShell(&opts, args, stdin); err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	// LOOPRAIL_VIA survives the Nix shell's re-execution, and stops here, in
	// the process that runs the steps, so no step inherits it.
	os.Unsetenv(telemetry.EnvVia)
	if opts.served() {
		return runWeb(ctx, opts, stdin, stderr, webHooks{})
	}
	if !opts.std {
		return runTUI(ctx, opts, stdin, stdout, stderr)
	}
	answers := stdin
	if fromStdin(opts.path) {
		answers = strings.NewReader("")
	} else {
		var stop func()
		ctx, answers, stop = supervised(ctx, answers, stderr, killOwnGroup)
		defer stop()
	}
	front := std.New(answers, stdout)
	code, end := runLooprail(ctx, opts, stdin, front, stderr, stderr, nil)
	front.Done(code, end)
	return code
}

// isName is whether the looprail argument is a bare name, such as checks,
// and not a path: it has no folder, no .toml or .json ending, and no file of
// that name in the working directory.
func isName(path string) bool {
	if fromStdin(path) || strings.ContainsAny(path, `/\`) {
		return false
	}
	if ext := strings.ToLower(filepath.Ext(path)); ext == ".toml" || ext == ".json" {
		return false
	}
	_, err := os.Stat(path)
	return err != nil
}

// resolveName turns a bare looprail name into the file of the project's or
// the home's looprails folder that has it. When both have one, the person
// picks, and --std fails at once, as nothing there can be asked.
func resolveName(opts *runOptions, stdin io.Reader, stdout io.Writer) error {
	if !isName(opts.path) {
		return nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	found, err := catalog.Find(opts.path, ".", home)
	if err != nil {
		return err
	}
	switch {
	case len(found) == 0:
		return fmt.Errorf("no looprail named %q in .agents/looprails of the project or of your home; see looprail list", opts.path)
	case len(found) == 1:
		opts.path = found[0].File
		return nil
	case opts.std:
		return fmt.Errorf("%q is the name of %d looprails (%s); pass the file's path", opts.path, len(found), matchList(found))
	}
	for i, m := range found {
		fmt.Fprintf(stdout, "%2d  %s (%s)\n", i+1, m.File, m.Scope)
	}
	fmt.Fprintf(stdout, "Run which looprail [1-%d]? ", len(found))
	line, err := readLine(stdin)
	if err != nil {
		return fmt.Errorf("no looprail picked: %w", err)
	}
	n, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil || n < 1 || n > len(found) {
		return fmt.Errorf("%q is not a number from 1 to %d", strings.TrimSpace(line), len(found))
	}
	opts.picked, opts.path = opts.path, found[n-1].File
	return nil
}

func matchList(found []catalog.Match) string {
	files := make([]string, len(found))
	for i, m := range found {
		files[i] = m.File
	}
	return strings.Join(files, ", ")
}

func runTUI(ctx context.Context, opts runOptions, stdin io.Reader, stdout, stderr io.Writer) int {
	in, inOK := stdin.(*os.File)
	out, outOK := stdout.(*os.File)
	if !inOK || !outOK || !tui.IsTerminal(in) || !tui.IsTerminal(out) {
		recordError(telemetry.ClassInvalidInvocation, whereRun)
		fmt.Fprintln(stderr, "looprail: stdin and stdout are not a terminal; pass --std to run with JSON events instead")
		return 2
	}
	if fromStdin(opts.path) {
		recordError(telemetry.ClassInvalidInvocation, whereRun)
		fmt.Fprintln(stderr, "looprail: the terminal UI needs a looprail file; pass its path, or pass --std to read it from stdin")
		return 2
	}
	return runFront(ctx, opts, tui.New(in, out, opts.path, version), stderr)
}

// runFront runs the looprail in the terminal UI front end t, after the
// telemetry notice. It is apart from runTUI so tests can drive t through
// pipes.
func runFront(ctx context.Context, opts runOptions, t *tui.TUI, stderr io.Writer) int {
	telemetry.Notice(stderr)
	var ran runFolder
	code, _ := runLooprail(ctx, opts, nil, t, stderr, t, &ran)
	t.Done(code)
	if ctx.Err() != nil && ran.dir != "" && rundir.HasCheckpoint(ran.dir) {
		fmt.Fprintf(stderr, "looprail: stopped; to continue, run:\n  %s\n", resumeCommand(ran))
	}
	return code
}

// runFolder is the run folder a run used, and what continuing it needs.
type runFolder struct {
	dir, path string
	static    map[string]any
	// killed is set when a person killed the run.
	killed bool
}

// resumeCommand is the command that continues the run: runs resume when its
// folder is under the runs folder LOOPRAIL_RUN_DIR names or, with that unset,
// under a project's .looprail/runs, else run --continue with the folder, the
// looprail file and the inputs.
func resumeCommand(r runFolder) string {
	dir, err := filepath.Abs(r.dir)
	if err != nil {
		dir = r.dir
	}
	runs := filepath.Dir(dir)
	if shared := rundir.SharedRunsDir(); shared != "" {
		if runs == shared {
			return "looprail runs resume " + filepath.Base(dir)
		}
	} else if filepath.Base(runs) == "runs" && rundir.IsBase(filepath.Base(filepath.Dir(runs))) {
		project := filepath.Dir(filepath.Dir(runs))
		if wd, err := os.Getwd(); err == nil && wd == project {
			return "looprail runs resume " + filepath.Base(dir)
		}
		return "looprail runs resume --dir " + shellQuote(project) + " " + filepath.Base(dir)
	}
	inputs, _ := json.Marshal(r.static)
	return "looprail run --continue --dir " + shellQuote(dir) + " " + shellQuote(r.path) + " " + shellQuote(string(inputs))
}

func shellQuote(s string) string {
	if s != "" && strings.IndexFunc(s, func(c rune) bool {
		return !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("-_./=:@", c))
	}) < 0 {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func readLooprail(path string, stdin io.Reader) ([]byte, spec.Source, error) {
	if fromStdin(path) {
		data, err := io.ReadAll(stdin)
		return data, spec.Source{Dir: ".", JSON: spec.LooksLikeJSON(data)}, err
	}
	data, err := os.ReadFile(path)
	src := spec.Source{Path: path, Dir: filepath.Dir(path), JSON: strings.EqualFold(filepath.Ext(path), ".json")}
	return data, src, err
}

func parseInputs(text string) (map[string]any, error) {
	if text == "" {
		return map[string]any{}, nil
	}
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	var given map[string]any
	if err := dec.Decode(&given); err != nil || given == nil {
		return nil, fmt.Errorf("the inputs are not a JSON object: %s", text)
	}
	if dec.More() {
		return nil, fmt.Errorf("the inputs hold more than one JSON object: %s", text)
	}
	return given, nil
}

// runLooprail is the run itself, whichever front end shows it.
// ran, when not nil, is set to the run folder once the run starts. It
// records the run's run_end event, and its error events, as it returns.
// It returns the exit code and how the run ended, one of the rundir End
// values.
func runLooprail(ctx context.Context, opts runOptions, stdin io.Reader, front frontend, stderr, output io.Writer, ran *runFolder) (int, string) {
	tel := newRunTelemetry(opts)
	code := runFile(ctx, opts, stdin, front, stderr, output, ran, tel)
	tel.end(ctx, code)
	return code, endOf(ctx, tel.report, code)
}

func runFile(ctx context.Context, opts runOptions, stdin io.Reader, front frontend, stderr, output io.Writer, ran *runFolder, tel *runTelemetry) int {
	data, src, err := opts.readLooprail(stdin)
	if err != nil {
		tel.fail(telemetry.ClassInvalidInvocation)
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	f, err := spec.Parse(data, src)
	if err != nil {
		tel.invalidFile(err)
		name := src.Path
		if name == "" {
			name = "the looprail"
		}
		fmt.Fprintf(stderr, "looprail: %s is not valid:\n%v\n", name, err)
		return 2
	}
	tel.file = f
	if err := f.LoadRuns("."); err != nil {
		tel.invalidFile(err)
		fmt.Fprintf(stderr, "looprail: %s is not valid:\n%v\n", cmp.Or(src.Path, "the looprail"), err)
		return 2
	}
	if err := f.ApplySets(opts.sets); err != nil {
		tel.fail(telemetry.ClassInvalidInvocation)
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	if u, ok := front.(user); ok {
		uses := render.RunLimits{Overrides: opts.limits}
		if ks := kindSlots(opts.kinds); ks != nil {
			uses.Kinds = ks.Limits
		}
		u.Uses(uses)
	}
	if b, ok := front.(beginner); ok {
		if err := b.Begin(f, "."); err != nil {
			tel.fail(telemetry.ClassOther)
			fmt.Fprintf(stderr, "looprail: %v\n", err)
			return 2
		}
	}
	if opts.mode != flow.Continue {
		if err := verifyModels(ctx, f, front); err != nil {
			tel.models(err)
			fmt.Fprintf(stderr, "looprail: %v\n", err)
			return 2
		}
	}
	given, err := parseInputs(opts.inputs)
	if err != nil {
		tel.fail(telemetry.ClassInvalidInvocation)
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	static, err := collectInputs(ctx, f, given, front)
	if err != nil {
		if ctx.Err() == nil && !errors.Is(err, context.Canceled) {
			tel.fail(telemetry.ClassInvalidInvocation)
		}
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	dir := opts.dir
	if dir == "" {
		dir = rundir.DefaultDir(src.Path, f.Name, static)
	}
	if ran != nil {
		*ran = runFolder{dir: dir, path: opts.path, static: static}
	}
	if l, ok := front.(locator); ok {
		l.Located(dir)
	}
	ctx, kill := context.WithCancelCause(ctx)
	defer kill(nil)
	ctl := &runControl{gate: &engine.Gate{}, kill: kill}
	answers := &flow.Answers{}
	defer ctl.listen(dir, answers, stderr)()
	if c, ok := front.(controllable); ok {
		c.SetControl(ctl.do)
		defer c.SetControl(nil)
	}
	code, err := flow.Run(ctx, flow.Config{
		File: f, Static: static, Dir: dir, Mode: opts.mode, Force: opts.force, Redo: opts.redo,
		Limits:    spec.ResolveLimits(f.Limits, f.ChildLimits(), opts.limits),
		KindSlots: kindSlots(opts.kinds),
		Gate:      ctl.gate,
		Front:     front, Output: output,
		Report:       &tel.report,
		Answers:      answers,
		HoldOperator: ctl.holdOperator,
		Gone:         func() bool { return serverGone(ctx) },
	})
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
	}
	if ctl.killed.Load() {
		fmt.Fprintln(stderr, "looprail: a person killed the run")
		if ran != nil {
			ran.killed = true
		}
	}
	return code
}

// verifyModels starts each distinct harness, model and env the looprail's
// agent steps use, as doctor does, so a run never starts with a harness that
// is missing or a model it refuses. When a harness does not offer a step's
// model, the person picks one it does offer, for this run only. It runs for
// every front end alike, but not on --continue, which resumes steps whose
// harnesses already ran.
func verifyModels(ctx context.Context, f *spec.File, front engine.Attention) error {
	asked := map[string]bool{}
	for {
		var failed []string
		var picked, missing, refused bool
		for _, c := range checkSteps(ctx, f, io.Discard) {
			if c.err == nil {
				continue
			}
			var names []string
			for _, sa := range c.steps {
				names = append(names, sa.Step)
			}
			list := strings.Join(names, ", ")
			var miss *harness.ModelNotOfferedError
			if errors.As(c.err, &miss) && !asked[list] {
				asked[list] = true
				if model, err := pickModel(ctx, front, list, c.agent.Agent.Command[0], miss); err == nil {
					sets := spec.Sets{}
					for _, n := range names {
						sets.Add(n, spec.AgentSet{Model: &model})
					}
					if err := f.ApplySets(sets); err != nil {
						return err
					}
					picked = true
					continue
				}
			}
			if errors.As(c.err, &miss) {
				refused = true
			} else {
				missing = true
			}
			failed = append(failed, fmt.Sprintf("%s: harness %s%s: %v", list, c.agent.Agent.Command[0], modelText(c.agent.Agent), c.err))
		}
		if picked {
			continue
		}
		if len(failed) > 0 {
			return &verifyError{
				err:     fmt.Errorf("not running: the harness or model of an agent step does not check out:\n%s", strings.Join(failed, "\n")),
				missing: missing, refused: refused,
			}
		}
		return nil
	}
}

// verifyError is verifyModels stopping a run: missing when a harness did
// not check out, refused when it did not offer a model.
type verifyError struct {
	err              error
	missing, refused bool
}

func (e *verifyError) Error() string { return e.err.Error() }
func (e *verifyError) Unwrap() error { return e.err }

// pickModel asks which of the models the harness offers the steps should use
// instead of the one it refuses, with a warning beside the choices.
func pickModel(ctx context.Context, front engine.Attention, steps, command string, miss *harness.ModelNotOfferedError) (string, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "WARNING: %s does not offer model %q, which %s uses. Pick one it offers, for this run only:", command, miss.Model, steps)
	for i, m := range miss.Offered {
		fmt.Fprintf(&b, "\n  %d) %s", i+1, m)
	}
	b.WriteString("\nAnswer a number or a model name")
	for {
		a, err := front.Ask(ctx, engine.Question{Step: steps, Ask: b.String()})
		if err != nil {
			return "", err
		}
		text := strings.TrimSpace(a.Value())
		if n, err := strconv.Atoi(text); err == nil && n >= 1 && n <= len(miss.Offered) {
			return miss.Offered[n-1], nil
		}
		if slices.Contains(miss.Offered, text) {
			return text, nil
		}
		b.Reset()
		fmt.Fprintf(&b, "%q is not one of the models offered (%s). Answer a number or a model name", text, strings.Join(miss.Offered, ", "))
	}
}

// collectInputs checks the inputs the invocation gave, and asks the front
// end for the rest, or for any that are wrong, until they all check out.
func collectInputs(ctx context.Context, f *spec.File, given map[string]any, front frontend) (map[string]any, error) {
	values, errs := f.CheckInputs(given)
	if len(errs) == 0 {
		return values, nil
	}
	var bad []spec.InputError
	for _, e := range errs {
		if !e.Missing {
			bad = append(bad, e)
		}
	}
	err := front.Collect(ctx, f.Static, given, bad, func(reply map[string]any) []spec.InputError {
		merged := make(map[string]any, len(given)+len(reply))
		for k, v := range given {
			merged[k] = v
		}
		for k, v := range reply {
			merged[k] = v
		}
		v, errs := f.CheckInputs(merged)
		if len(errs) == 0 {
			values = v
		}
		return errs
	})
	return values, err
}

func statusCmd(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	return statusWith(ctx, args, stdout, stderr, watchPoll, webHooks{})
}

func statusWith(ctx context.Context, args []string, stdout, stderr io.Writer, poll time.Duration, h webHooks) int {
	fs := newFlags("status", stderr)
	dir := fs.String("dir", "", "`path` the run folder, or the id of a run under the project")
	project := fs.String("project", ".", "`path` the project, whose .looprail/runs holds the runs a run id names")
	asJSON := fs.Bool("json", false, "print the record and checkpoint as JSON")
	watch := fs.Bool("watch", false, "follow the run until it ends, and exit 0 when it passed or 1 when it failed")
	inWeb := fs.Bool("web", false, "follow the run on a page served on 127.0.0.1 until it ends, and exit as --watch does")
	inWeb2 := fs.Bool("web2", false, "as --web, on the page in the new design (render --v2), live")
	addr := fs.String("addr", "", "with --web or --web2, the loopback `address` or port to serve on (default a free port of 127.0.0.1)")
	pos, err := parseFlags(fs, args)
	if err != nil {
		return 2
	}
	if *dir == "" && len(pos) == 1 {
		*dir = pos[0]
		pos = nil
	}
	if *dir == "" || len(pos) > 0 || moreThanOne(*watch, *asJSON, *inWeb, *inWeb2) || (*addr != "" && !*inWeb && !*inWeb2) {
		recordError(telemetry.ClassInvalidInvocation, whereStatus)
		fmt.Fprintln(stderr, "looprail: usage: looprail status [--json | --watch | --web | --web2 [--addr address]] [--project path] [--dir] <run folder | run id>")
		return 2
	}
	found, err := rundir.Find(*project, *dir)
	if err != nil {
		recordError(telemetry.ClassRunDirUnreadable, whereStatus)
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	if *inWeb || *inWeb2 {
		design := render.Classic
		if *inWeb2 {
			design = render.V2
		}
		return statusWeb(ctx, found, *project, *addr, design, stderr, h, poll)
	}
	if *watch {
		f, ok := stdout.(*os.File)
		w := &watcher{dir: found, out: stdout, live: ok && tui.IsTerminal(f), poll: poll}
		return w.run(ctx)
	}
	st, err := rundir.Read(found)
	if err != nil {
		recordError(telemetry.ClassRunDirUnreadable, whereStatus)
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	waiting, err := waitingOn(found, st)
	if err != nil {
		recordError(telemetry.ClassRunDirUnreadable, whereStatus)
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	if *asJSON {
		return statusJSON(found, st, waiting, stdout, stderr)
	}
	var b bytes.Buffer
	rundir.Format(&b, st)
	rundir.Waiting(&b, found, waiting)
	stdout.Write(b.Bytes())
	return 0
}

// waitingOn is the questions the run in dir waits on: those its log has
// open while a looprail process runs it, and none once nothing can take an
// answer.
func waitingOn(dir string, st rundir.State) ([]rundir.Question, error) {
	if _, err := rundir.Owner(dir); err != nil || st.Exit != nil {
		return nil, nil
	}
	act, err := rundir.ReadActivity(dir)
	return act.Open, err
}

func moreThanOne(flags ...bool) bool {
	n := 0
	for _, f := range flags {
		if f {
			n++
		}
	}
	return n > 1
}

// statusReport is what status --json prints: the record as state.json holds
// it, the checkpoint, null when the folder has none, and the questions the
// run waits on while a looprail process runs it.
type statusReport struct {
	Version    string            `json:"version"`
	State      rundir.State      `json:"state"`
	Checkpoint *checkpointReport `json:"checkpoint"`
	Waiting    []rundir.Question `json:"waiting"`
}

type checkpointReport struct {
	Saved    time.Time `json:"saved"`
	Finished []string  `json:"finished"`
}

func statusJSON(dir string, st rundir.State, waiting []rundir.Question, stdout, stderr io.Writer) int {
	report := statusReport{Version: version, State: st, Waiting: waiting}
	if report.Waiting == nil {
		report.Waiting = []rundir.Question{}
	}
	if report.State.Steps == nil {
		report.State.Steps = []engine.StepState{}
	}
	cp, err := rundir.ReadCheckpoint(dir)
	switch {
	case err == nil:
		finished := cp.Finished()
		if finished == nil {
			finished = []string{}
		}
		report.Checkpoint = &checkpointReport{Saved: cp.Saved, Finished: finished}
	case !errors.Is(err, os.ErrNotExist):
		recordError(telemetry.ClassRunDirUnreadable, whereStatus)
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	b, err := json.Marshal(report)
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	stdout.Write(append(b, '\n'))
	return 0
}

// kindSlots are the kind limits every run in the home shares: the defaults,
// with shell at 10 per CPU, under the --kind-limit overrides. With no home
// there is nowhere to share them, and nothing is capped.
func kindSlots(overrides map[string]int) *engine.KindSlots {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	limits := spec.DefaultKindLimits(runtime.NumCPU())
	maps.Copy(limits, overrides)
	return &engine.KindSlots{Dir: rundir.SlotsDir(home), Limits: limits}
}
