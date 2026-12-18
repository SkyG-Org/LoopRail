package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/notify"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/flow"
	"github.com/SkyG-Org/Looprail/looprail/internal/runner"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/catalog"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/migrate"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
	"github.com/SkyG-Org/Looprail/looprail/internal/userconfig"
)

type runOptions struct {
	std    bool
	web    bool
	tui    bool
	detach bool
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
	// chosen is the mode flag, without its dashes, the person picked at
	// the prompt when no flag gave one.
	chosen string
	// loaded is the looprail when it was already read, as it may not be
	// readable twice.
	loaded *runner.Loaded
	// viaMCP is set when the MCP server's supervisor started the run.
	viaMCP bool
	// yes skips the confirmation --web and --tui show before a new run.
	yes bool
	// confirm has the runner ask for the confirmation, as --web and --tui
	// set it for a run that is new and not skipped.
	confirm bool
	// unattended has the run ask nobody, as runner.Options.Unattended says.
	unattended bool
	// migrate is --migrate: the run updates a looprail of an older spec
	// major without asking, in any mode.
	migrate bool
	// offerMigrate is --offer-migrate: with --std, the program driving the
	// run has a person behind it, who answers the offer to update a looprail
	// of an older spec major as a migrate event.
	offerMigrate bool
	// offer has the runner offer to update a looprail of an older spec
	// major, as --web and --tui set it for a run that asks, and --std with
	// --offer-migrate.
	offer bool
	// notify is what the run notifies, resolved from --notify, --no-notify,
	// --notify-command, LOOPRAIL_NOTIFY, LOOPRAIL_NOTIFY_COMMAND and the
	// notifier's config file.
	notify notify.Resolved
	// notifyFlags are --notify, --no-notify and --notify-command, which
	// applySettings resolves over the config file into notify.
	notifyFlags notify.Flags
	// stopWithParent is --stop-with-parent: with --std, the run stops when the
	// process that started run --std goes away or stdin ends, and is killed
	// if it has not stopped this long after. 0, without the flag, leaves it
	// off.
	stopWithParent time.Duration
	// gen is the flag features.gen, which applySettings reads: the run's
	// operator writes reports, and the page offers the Gen view.
	gen bool
	// genSettings are the settings gen.*, which applySettings reads too.
	genSettings userconfig.Gen
	// planned is the plan that updates the looprail, made at most once in
	// the process: every copy of the options shares it.
	planned *runPlan
}

// run is the options the runner takes.
func (o runOptions) run() runner.Options {
	return runner.Options{
		Path: o.path, Inputs: o.inputs, Dir: o.dir, Mode: o.mode, Force: o.force, Redo: o.redo,
		Limits: o.limits, Kinds: o.kinds, Sets: o.sets, Via: o.via(), Loaded: o.loaded, Confirm: o.confirm,
		Unattended: o.unattended, NoSignIn: o.detach, Migrate: o.migrateMode(),
		Notify: o.notifySettings(), KillAfter: o.stopWithParent, Gen: o.gen, GenSettings: &o.genSettings,
	}
}

// migrateMode is what the runner does with a looprail of an older spec
// major: update it unasked with --migrate, offer the update when the front
// end asks, and otherwise fail naming looprail migrate.
func (o runOptions) migrateMode() string {
	switch {
	case o.migrate:
		return runner.MigrateAuto
	case o.offer:
		return runner.MigrateAsk
	}
	return runner.MigrateNever
}

// defaultGrace is the grace period of --stop-with-parent given alone.
const defaultGrace = 10 * time.Second

// graceFlag is --stop-with-parent[=grace]: the flag alone is defaultGrace,
// and a grace after = must be above 0, so that no value turns it off
// unseen. Without the flag it is 0, which is off.
type graceFlag time.Duration

func (g *graceFlag) String() string {
	if g == nil || *g == 0 {
		return ""
	}
	return time.Duration(*g).String()
}

func (g *graceFlag) Set(s string) error {
	if s == "true" {
		*g = graceFlag(defaultGrace)
		return nil
	}
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 {
		return fmt.Errorf("takes a grace period above 0 after =, such as --stop-with-parent=10s, or none for %s", defaultGrace)
	}
	*g = graceFlag(d)
	return nil
}

// Get makes the flag a flag.Getter, as a flag that is not repeatable is.
func (g *graceFlag) Get() any { return time.Duration(*g) }

// IsBoolFlag lets the flag stand alone; its grace goes after =.
func (*graceFlag) IsBoolFlag() bool { return true }

// optionalValue marks a flag whose value may be left out, which help --json
// describes by its value rather than as a bool.
func (*graceFlag) optionalValue() {}

func init() {
	register(&node{
		name: "run", group: "Run", position: 10, usage: "[looprail] [inputs-json]",
		summary: "Run a looprail", example: `looprail run --tui checks '{"dir": "."}'`,
		details: []string{
			"The looprail is a file path, or a bare name such as checks found in the project's or your home's .agents/looprails. When both have it, run asks which, and --std fails.",
			"--web, --tui, --std and --detach pick how to follow the run, at most one. With none, a terminal asks which, or with CI set opens the terminal UI; no terminal or a looprail on stdin exits 2.",
			"Every mode runs the looprail in a background process. With --std, events go to stdout and replies come from stdin as JSON lines, and the looprail comes from stdin when no file is given.",
			"A new run in --web or the terminal UI first has a person confirm its inputs, models and limits; --yes skips that, as do a continued run, --std and --detach. Any sign-in its MCP servers need is next.",
			"With --unattended or --detach, missing inputs, a checkpoint with neither --continue nor --fresh and a sign-in exit 2. --unattended holds for this call only, and runs status shows where it stopped.",
			"A looprail, or one it runs, of an older spec major, or that loads only once updated, gets the offer to update it before any step. --migrate updates unasked; --std offers only with --offer-migrate.",
		},
		arguments: []argument{
			{name: "looprail", complete: completeLooprail, about: "A looprail file, or a name: an argument with no folder, no .toml or .json ending and no such file here, found by file name or name in the project's and your home's .agents/looprails. - or none reads stdin, as in cat x.toml | looprail run --std, which the looprail uses up, so nothing can answer."},
			{name: "inputs-json", complete: completeNone, about: "The looprail's inputs as a JSON object. A lone argument that starts with { is the inputs, and the looprail comes from stdin. Flags and the two arguments come in any order."},
		},
		values: joinValues(setValues, map[string]value{
			"addr": {complete: completeNone}, "stop-with-parent": {complete: completeNone},
			"notify": {complete: completeNotifyEvent}, "notify-command": {complete: completeNone},
			"dir": {complete: completeFolder}, "redo": {complete: completeNone},
			"limit": {complete: completeNone}, "kind-limit": {complete: completeNone},
		}),
		conflicts: [][]string{{"web", "tui", "std", "detach"}, {"continue", "fresh"}, {"continue", "migrate"}, {"offer-migrate", "migrate"}, {"offer-migrate", "yes"}, {"offer-migrate", "unattended"}, {"offer-migrate", "continue"}},
		requires:  map[string][]string{"addr": {"web"}, "force": {"continue"}, "redo": {"continue"}, "offer-migrate": {"std"}, "stop-with-parent": {"std"}},
		exits:     exitsRun,
		flags:     newRunArgs,
		run:       runCall,
	})
}

var exitsRun = []exitCode{
	{0, "Every step passed or was skipped."},
	{1, "A step failed and the file sent it nowhere else."},
	{2, "The invocation or the file was wrong, no mode was picked at the prompt, or the run could not start, as at a sign-in to MCP servers with nobody to ask, which fails before any step, naming each server."},
	{130, "A person cancelled the run before any step: at the offer to update a looprail of an older spec major, at the confirmation of --web or --tui, or at its inputs, on the page, in the terminal UI or with a --std inputs reply that has \"cancel\": true."},
}

// setValues are how the values of --set and --set-file complete.
var setValues = map[string]value{setName: {complete: completeNone}, "set-file": {complete: completeFile}}

// joinValues is every map of ms in one.
func joinValues(ms ...map[string]value) map[string]value {
	out := map[string]value{}
	for _, m := range ms {
		maps.Copy(out, m)
	}
	return out
}

func newRunOptions() runOptions {
	return runOptions{limits: map[string]int{}, kinds: map[string]int{}, sets: spec.Sets{}}
}

// runArgs are run's flags: the options they set, what parses the --sets,
// and --continue and --fresh.
type runArgs struct {
	opts        runOptions
	parseSets   func(stderr io.Writer) error
	cont, fresh bool
}

func newRunArgs(fs *flag.FlagSet) any {
	a := &runArgs{opts: newRunOptions()}
	a.parseSets = runFlags(fs, &a.opts, &a.cont, &a.fresh)
	return a
}

// runFlags registers run's flags on fs, into opts, cont and fresh, and
// returns what parses the --sets.
func runFlags(fs *flag.FlagSet, opts *runOptions, cont, fresh *bool) (parseSets func(stderr io.Writer) error) {
	fs.BoolVar(&opts.std, "std", false, "write events to stdout and read answers from stdin, as JSON lines")
	fs.BoolVar(&opts.web, "web", false, "follow and answer the run in the browser, on its Simple and Expert pages served on 127.0.0.1; web.first_page picks the one that opens")
	fs.StringVar(&opts.addr, "addr", "", "with --web, the loopback `address` or port to serve on (default a free port of 127.0.0.1)")
	fs.BoolVar(&opts.tui, "tui", false, "follow and answer the run in the terminal UI, without asking for a mode")
	fs.BoolVar(&opts.yes, "yes", false, "with --web or --tui, start without asking to confirm the inputs, models and limits first")
	fs.BoolVar(&opts.detach, "detach", false, "start the run in the background, print its run id once the run has its folder and return; it goes on until it ends. Nothing can answer it, so a checkpoint --continue no longer matches is exit 2 without --force")
	fs.BoolVar(&opts.unattended, "unattended", false, "nobody watches the run: a failure that would ask a person, a human step and an agent's ask_human question stop it, as it asks nobody; a step with failover = \"agent\" still goes to its agent")
	fs.BoolVar(&opts.migrate, "migrate", false, "update a looprail of an older spec major, and the looprails it runs, without asking, and start the run unless a step is left by hand")
	fs.BoolVar(&opts.offerMigrate, "offer-migrate", false, "with --std, offer to update a looprail of an older spec major as a migrate event, and wait for the migrate reply; on a file of the current spec it changes nothing, and a run an MCP server starts and a looprail on stdin never ask, even with it")
	fs.Var((*graceFlag)(&opts.stopWithParent), "stop-with-parent", "with --std, stop the run, as interrupted, when the process that started looprail goes away or stdin ends; kill it if it has not stopped `grace` after: "+defaultGrace.String()+" for the flag alone, or a grace above 0 after =, such as =30s")
	notifyFlags := &opts.notifyFlags
	fs.BoolVar(&notifyFlags.Off, "no-notify", false, "send no notification for this run, to the desktop or the notify command")
	fs.Var((*notifyList)(notifyFlags), "notify", "`events` the notifications this run sends, to the desktop and the notify command: event keys and the groups needs-input, error and done, comma-separated, with default, all and -key")
	fs.Var((*notifyCommand)(notifyFlags), "notify-command", "`command` the command to run with sh -c for each notification, with the event as one JSON object on stdin; wins over LOOPRAIL_NOTIFY_COMMAND and the config file's notify.command, and an empty one runs none")
	fs.StringVar(&opts.dir, "dir", "", "`path` the run folder")
	fs.BoolVar(cont, "continue", false, "continue from the run folder's checkpoint; with no checkpoint, exit 2 before any step")
	fs.BoolVar(&opts.force, "force", false, "with --continue, go on even if the looprail, a brief or the inputs changed")
	fs.Func("redo", "with --continue, run `step` and everything downstream of it again (repeatable)", func(s string) error {
		opts.redo = append(opts.redo, s)
		return nil
	})
	fs.BoolVar(fresh, "fresh", false, "start over, moving the old checkpoint to previous/")
	fs.Func("limit", "`key=N` override a limit (repeatable)", func(s string) error {
		key, n, err := spec.ParseLimit(s)
		opts.limits[key] = n
		return err
	})
	fs.Func("kind-limit", "`kind=N` cap the steps of a kind (agent, shell, mcp, api or script) running at once across every run in your home; merges kind by kind over [global_limits] in ~/.looprail/config.toml (repeatable)", func(s string) error {
		kind, n, err := spec.ParseKindLimit(s)
		opts.kinds[kind] = n
		return err
	})
	return setFlag(fs, opts.sets, &opts.setFiles)
}

// parseRunArgs is run's options from args, its flags and arguments.
func parseRunArgs(args []string, stderr io.Writer) (runOptions, error) {
	c, err := callOf(context.Background(), environ{}, "run", args, nil, io.Discard, stderr)
	if err != nil {
		return newRunOptions(), err
	}
	return runOptionsOf(c.opts.(*runArgs), c.pos, stderr)
}

// runOptionsOf is run's options from a, its parsed flags, and pos, its
// arguments. A warning goes to stderr.
func runOptionsOf(a *runArgs, pos []string, stderr io.Writer) (runOptions, error) {
	opts, cont, fresh := a.opts, a.cont, a.fresh
	if err := a.parseSets(stderr); err != nil {
		return opts, err
	}
	if err := modeConflict(opts.web, opts.tui, opts.std, opts.detach); err != nil {
		return opts, err
	}
	if err := offerMigrateConflict(opts, cont); err != nil {
		return opts, err
	}
	// Resolved here with no config file, so a bad --notify or
	// LOOPRAIL_NOTIFY is a flag error; applySettings resolves it again over
	// the file.
	var err error
	if opts.notify, err = notify.Resolve(opts.notifyFlags, nil, notify.File{}); err != nil {
		return opts, err
	}
	switch {
	case opts.addr != "" && !opts.web:
		return opts, errors.New("--addr goes with --web")
	case opts.stopWithParent > 0 && !opts.std:
		return opts, errors.New("--stop-with-parent goes with --std")
	case opts.force && !cont:
		return opts, errors.New("--force goes with --continue")
	case len(opts.redo) > 0 && !cont:
		return opts, errors.New("--redo goes with --continue")
	case cont && fresh:
		return opts, errors.New("pass --continue or --fresh, not both")
	case cont && opts.migrate:
		return opts, errors.New("--migrate does not go with --continue: a run does not continue across a major, so start it over with --fresh")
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

// offerMigrateConflict says what --offer-migrate does not go with: a mode
// but --std, as --web and the terminal UI offer the update on their own and
// --detach never asks, and a flag with which a run never asks.
func offerMigrateConflict(opts runOptions, cont bool) error {
	if !opts.offerMigrate {
		return nil
	}
	for _, c := range []struct {
		set  bool
		name string
	}{{opts.migrate, "--migrate"}, {opts.yes, "--yes"}, {opts.unattended, "--unattended"}, {cont, "--continue"}} {
		if c.set {
			return fmt.Errorf("--offer-migrate does not go with %s, with which the run never asks", c.name)
		}
	}
	if !opts.std {
		return errors.New("--offer-migrate goes with --std: --web and the terminal UI offer the update on their own, and --detach never asks")
	}
	return nil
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
func setFlag(fs *flag.FlagSet, sets spec.Sets, files *[]string) func(stderr io.Writer) error {
	type given struct{ set, file string }
	var raw []given
	fs.Func(setName, "`step|*|@agent key=V,...` set an agent step's idle_limit or env.NAME, or a named agent's model, provider, command, llm or config.OPTION, which the operator and every step that names the agent use, or a decision model's llm, the row to pin (repeatable)", func(s string) error {
		raw = append(raw, given{set: s})
		return nil
	})
	fs.Func("set-file", "`path` read --sets from a JSON file, {\"step\": [\"key=V,...\", ...]}, so a secret env value stays out of the arguments; a regular file its group or other users can read gets a warning (repeatable)", func(s string) error {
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
	return func(stderr io.Writer) error {
		for _, g := range raw {
			if g.file != "" {
				if err := addSetFile(sets, g.file, stderr); err != nil {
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

// addSetFile adds the sets of the --set-file at path to sets. A regular file
// its group or other users can read gets a warning on stderr, since it may
// hold a secret; a pipe's mode says nothing about who reads it, so it gets
// none.
func addSetFile(sets spec.Sets, path string, stderr io.Writer) error {
	if fi, err := os.Stat(path); err == nil && fi.Mode().IsRegular() && fi.Mode().Perm()&0o077 != 0 {
		drawOn(stderr).Warning(fmt.Sprintf("--set-file %s has mode %04o, open to other users: run chmod 600 %s", path, fi.Mode().Perm(), path))
	}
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
			return nil, errors.New("--set needs a step, or '*' for every agent step, then its settings: --set code idle_limit=1h, or --set @coder model=opus")
		}
		if !inline {
			step = args[i+1]
		}
		out = append(out, "--set="+step+setSep+args[i+need])
		i += need
	}
	return out, nil
}

// runCmd is run with args, under this process's environment.
func runCmd(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	return runPath(ctx, processEnviron(), "run", args, stdin, stdout, stderr)
}

func runCall(c *call) int {
	ctx, stdin, stdout, stderr := c.ctx, c.stdin, c.stdout, c.stderr
	viaMCP := os.Getenv(telemetry.EnvVia) == string(telemetry.ViaMCP)
	opts, err := runOptionsOf(c.opts.(*runArgs), c.pos, stderr)
	if err != nil {
		if !errors.Is(err, errFlagsShown) {
			recordError(telemetry.ClassInvalidInvocation, whereRun)
			drawOn(stderr).Error(err.Error())
		}
		return 2
	}
	opts.viaMCP = viaMCP
	cfg, ok := processSettings(stderr)
	if !ok {
		recordError(telemetry.ClassInvalidInvocation, whereRun)
		return 2
	}
	if err := opts.applySettings(cfg, os.Getenv); err != nil {
		recordError(telemetry.ClassInvalidInvocation, whereRun)
		drawOn(stderr).Error(err.Error())
		return 2
	}
	if err := resolveName(&opts, stdin, stdout); err != nil {
		recordError(telemetry.ClassInvalidInvocation, whereRun)
		drawOn(stderr).Error(err.Error())
		return 2
	}
	opts.planned = &runPlan{}
	if code, ok := offerBeforeMode(ctx, opts, stdin, stdout, stderr); !ok {
		return code
	}
	if err := pickMode(ctx, &opts, stdin, stdout); err != nil {
		recordError(telemetry.ClassInvalidInvocation, whereRun)
		drawOn(stderr).Error(err.Error())
		return 2
	}
	if err := enterNixShell(&opts, c.args, stdin); err != nil {
		drawOn(stderr).Error(err.Error())
		return 2
	}
	// LOOPRAIL_VIA survives the Nix shell's re-execution, and stops here, in
	// the process that runs the steps, so no step inherits it.
	os.Unsetenv(telemetry.EnvVia)
	warnNoBus(opts, stderr)
	return runMode(ctx, opts, stdin, stdout, stderr, webHooks{})
}

// runMode runs the run in the mode opts picks: detached, on the web page
// with the hooks h, with --std, or in the terminal UI.
func runMode(ctx context.Context, opts runOptions, stdin io.Reader, stdout, stderr io.Writer, h webHooks) int {
	if opts.detach {
		return runDetach(opts, stdin, stdout, stderr)
	}
	if opts.web {
		return runWeb(ctx, opts, stdin, stderr, h)
	}
	if !opts.std {
		return runTUI(ctx, opts, stdin, stdout, stderr)
	}
	return runStd(ctx, opts, stdin, stdout, stderr)
}

// ownSession puts the runner in a session of its own, so neither a closed
// terminal nor a Ctrl-C there signals it: only the process that started it
// does. That process going away stops the run, unless the run was kept.
func ownSession() {
	syscall.Setsid()
}

// isName is whether the looprail argument is a bare name, such as checks,
// and not a path: it has no folder, no .toml or .json ending, and no file of
// that name in the working directory.
func isName(path string) bool {
	if runner.FromStdin(path) || strings.ContainsAny(path, `/\`) {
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
	o := drawOn(stdout)
	for i, m := range found {
		o.Line(fmt.Sprintf("%s  %s %s", o.Command(fmt.Sprintf("%2d", i+1)), m.File, o.Faint("("+m.Scope+")")))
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

// confirms says the run shows the confirmation before it starts: a new run
// of --web or --tui, unless --yes skips it. A run that continues from a
// checkpoint, --std, --detach, --unattended and an MCP server's run never do.
func (o runOptions) confirms() bool {
	return !o.yes && !o.viaMCP && !o.unattended && o.mode != flow.Continue
}

// migrates says the run offers to update a looprail of an older spec major,
// as --web and --tui do with a person there: not with --yes, which never
// answers the offer, --unattended, an MCP server's run, a run that
// continues from a checkpoint, nor --migrate, which updates unasked.
func (o runOptions) migrates() bool {
	return !o.yes && !o.viaMCP && !o.unattended && o.mode != flow.Continue && !o.migrate
}

// offerBeforeMode is the text offer of run with no mode flag at a terminal:
// when the looprail, or a looprail it runs, is of an older spec major, it
// offers to update the files before the mode prompt. Like the mode prompt,
// which nobody asked for either, it asks nothing with CI set; --tui, --web
// and --std --offer-migrate ask for an offer, and make it with CI set. It
// says whether the command goes on, and otherwise the exit code: 130 when
// the person cancelled, 2 when a step is left by hand or a file could not
// be written.
func offerBeforeMode(ctx context.Context, opts runOptions, stdin io.Reader, stdout, stderr io.Writer) (int, bool) {
	if opts.std || opts.web || opts.tui || opts.detach || !opts.migrates() || runner.FromStdin(opts.path) {
		return 0, true
	}
	if os.Getenv("CI") != "" || !promptTerminals(stdin, stdout) || loadErr(opts.path) == nil {
		return 0, true
	}
	r := opts.updatePlan()
	if r == nil {
		return 0, true
	}
	switch offerUpdate(ctx, stdin, stdout, stderr, r, opts.path, "and start the run") {
	case offerUpdated:
		opts.planned.forget()
		return 0, true
	case offerCancelled:
		return runner.CancelledExit, false
	}
	recordError(telemetry.ClassInvalidFile, whereRun)
	return 2, false
}

// loadErr is what keeps the looprail at path from loading, as the runner
// loads it with the looprails it runs, or nil.
func loadErr(path string) error {
	data, src, err := runner.ReadLooprail(path, nil)
	_, err = loadRuns(&runner.Loaded{Data: data, Src: src, Err: err})
	return err
}

// loadRuns parses the looprail l, as it was read, and loads the looprails
// it runs, as the runner loads them.
func loadRuns(l *runner.Loaded) (*spec.File, error) {
	if l.Err != nil {
		return nil, l.Err
	}
	f, err := spec.Parse(l.Data, l.Src)
	if err != nil {
		return nil, err
	}
	return f, f.LoadRuns(".")
}

// runPlan holds the plan that updates the run's looprail once it is made.
// plan is migrate.Plan when nil.
type runPlan struct {
	plan func(path string, o migrate.Options) (*migrate.Result, error)
	made bool
	r    *migrate.Result
}

// forget drops the plan, as the files it was made from were written.
func (p *runPlan) forget() {
	if p != nil {
		p.made, p.r = false, nil
	}
}

// updatePlan is the plan that updates the run's looprail, and the
// looprails it runs, from an older spec major, or nil when there is none
// or the looprail is on stdin. It is made once, and kept in planned when
// the options have one.
func (o runOptions) updatePlan() *migrate.Result {
	if runner.FromStdin(o.path) {
		return nil
	}
	p := o.planned
	if p == nil {
		p = &runPlan{}
	}
	if !p.made {
		plan := p.plan
		if plan == nil {
			plan = migrate.Plan
		}
		p.r, p.made = planWith(plan, []string{o.path}), true
	}
	return p.r
}

// hasUpdate says whether the run's looprail, or a looprail it runs, has an
// update to offer: one the plan rewrites.
func (o runOptions) hasUpdate() bool {
	return o.updatePlan() != nil
}
