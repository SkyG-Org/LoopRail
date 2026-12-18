// Package runner is the engine side of a run: it reads the looprail, checks
// its harnesses, collects the inputs and runs it through flow, whichever
// front end shows it. Its hidden command, Command, is the runner process a
// --std run starts, which speaks only the --std protocol, through the run
// folder's events.jsonl and replies.jsonl. run and the MCP server start it.
// It also checks the controls, records telemetry, runs the notifier beside
// its events, and offers to update the files of an older spec major before
// the run loads them.
//
// It imports no front end but front/std: a front end attaches to the runner
// through front/attach. looprail-dev check parity fails on an import of
// front/web, front/web/simple or front/tui.
package runner

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/notify"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/flow"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
	"github.com/SkyG-Org/Looprail/looprail/internal/userconfig"
)

// Options are what a run is started with.
type Options struct {
	// Path is the looprail file, or "" or "-" to read it from stdin.
	Path string `json:"path,omitempty"`
	// Inputs is the JSON object of the static inputs given.
	Inputs string         `json:"inputs,omitempty"`
	Dir    string         `json:"dir,omitempty"`
	Mode   flow.Mode      `json:"mode,omitempty"`
	Force  bool           `json:"force,omitempty"`
	Redo   []string       `json:"redo,omitempty"`
	Limits map[string]int `json:"limits,omitempty"`
	Kinds  map[string]int `json:"kinds,omitempty"`
	Sets   spec.Sets      `json:"sets,omitempty"`
	// Via is how the run is driven, as its run_end event says.
	Via telemetry.Via `json:"via"`
	// Parent is the process the runner stops the run with when it is gone.
	Parent int `json:"parent,omitempty"`
	// Version is the version telemetry reports, the caller's.
	Version string `json:"version,omitempty"`
	// Command is the command the runner records as its own, as that
	// command records itself, when no process running it started the
	// runner: run, for a run an MCP server started.
	Command string `json:"command,omitempty"`
	// Loaded is the looprail when it was already read, as it may not be
	// readable twice: a runner never reads it again.
	Loaded *Loaded `json:"loaded,omitempty"`
	// Confirm has the run ask a person to confirm its inputs, models and
	// limits before anything runs, when the front end can ask. A run that
	// continues from a checkpoint asks nothing.
	Confirm bool `json:"confirm,omitempty"`
	// Unattended has the run ask nobody: whatever would ask a person stops
	// it instead, as flow.Config.Unattended says. It holds for this
	// invocation only, and the command that continues the run leaves it out.
	Unattended bool `json:"unattended,omitempty"`
	// NoSignIn has the sign-in before the run's first step ask nobody, as
	// an unattended run's does: one it needs fails the run before any server
	// is asked anything. run --detach, which nothing can answer, sets it.
	NoSignIn bool `json:"no_sign_in,omitempty"`
	// Migrate says what a run does when the looprail, or a looprail it runs,
	// declares an older spec major: MigrateNever fails naming the command
	// that updates the files, MigrateAsk offers the update when the front end
	// can ask and the run is not unattended, and MigrateAuto updates them
	// unasked. A run that continues from a checkpoint, or of the looprail on
	// stdin, updates nothing.
	Migrate string `json:"migrate,omitempty"`
	// Notify is what the run's notifier sends, and its notify command, as
	// the process that starts the runner resolved it: the runner reads no
	// configuration of its own.
	Notify notify.Settings `json:"notify"`
	// Gen is the flag features.gen as the process that starts the runner
	// read it: on, the run's operator takes the report turns of the Gen
	// view; off, it writes no report.
	Gen bool `json:"gen,omitempty"`
	// GenSettings are the settings gen.* as the process that starts the
	// runner read them, nil for their defaults: when the operator's report
	// turns are due, how many a run takes and how soon a report may redraw.
	GenSettings *userconfig.Gen `json:"gen_settings,omitempty"`
	// KillAfter, when set, has the runner stop the run when the process
	// that started it goes away, or when its stdin ends, and kill its own
	// process group if the run has not stopped that long after, as
	// EnvKillAfter does for a run an MCP server started: run --std
	// --stop-with-parent.
	KillAfter time.Duration `json:"kill_after,omitempty"`

	// claim takes the run folder once runFile knows it, opened hears that
	// the run's record is open, and closed that flow is done with it. The
	// runner process sets them.
	claim  func(dir string) error
	opened func(dir string, rec *rundir.Record)
	closed func()
}

// Loaded is a looprail already read, and the error reading it gave.
type Loaded struct {
	Data []byte      `json:"data"`
	Src  spec.Source `json:"src"`
	Err  error       `json:"-"`
	// Failed is Err's text, as a runner is handed it.
	Failed string `json:"failed,omitempty"`
}

// MarshalJSON keeps the error as its text.
func (l Loaded) MarshalJSON() ([]byte, error) {
	type plain Loaded
	if l.Err != nil {
		l.Failed = l.Err.Error()
	}
	return json.Marshal(plain(l))
}

// UnmarshalJSON makes the error again from its text.
func (l *Loaded) UnmarshalJSON(b []byte) error {
	type plain Loaded
	if err := json.Unmarshal(b, (*plain)(l)); err != nil {
		return err
	}
	if l.Failed != "" {
		l.Err = errors.New(l.Failed)
	}
	return nil
}

// FromStdin says whether path names the looprail on stdin.
func FromStdin(path string) bool {
	return path == "" || path == "-"
}

// readLooprail reads the looprail as the run loads it: to continue a run,
// the run's saved text stands for a script file it cannot read now.
func (o Options) readLooprail(stdin io.Reader) ([]byte, spec.Source, error) {
	var data []byte
	var src spec.Source
	var err error
	if o.Loaded != nil {
		data, src, err = o.Loaded.Data, o.Loaded.Src, o.Loaded.Err
	} else {
		data, src, err = ReadLooprail(o.Path, stdin)
	}
	src.Continuing = o.Mode == flow.Continue
	return data, src, err
}

// ReadLooprail reads the looprail at path, or from stdin.
func ReadLooprail(path string, stdin io.Reader) ([]byte, spec.Source, error) {
	if FromStdin(path) {
		data, err := io.ReadAll(stdin)
		return data, spec.Source{Dir: ".", JSON: spec.LooksLikeJSON(data)}, err
	}
	data, err := os.ReadFile(path)
	src := spec.Source{Path: path, Dir: filepath.Dir(path), JSON: strings.EqualFold(filepath.Ext(path), ".json")}
	return data, src, err
}

// Front is everything the TUI, --std and --web do differently: how the
// inputs are collected, how a person is asked, whether a run continues from
// its checkpoint, and how the run is shown.
type Front interface {
	flow.Front
	Collect(ctx context.Context, inputs []spec.Input, given map[string]any, initial []spec.InputError, try func(map[string]any) []spec.InputError) error
}

// beginner is a front end that shows the looprail before the run asks
// anything, as --web serves its page.
type beginner interface {
	Begin(f *spec.File, base string) error
}

// locator is a front end that shows where the run folder is.
type locator interface {
	Located(dir string)
}

// stopper is a front end that shows the command that continues a run that
// stopped.
type stopper interface {
	Stopped(resume string)
}

// Folder is the run folder a run used, and what continuing it needs.
type Folder struct {
	Dir, Path string
	Static    map[string]any
	// Killed is set when a person killed the run.
	Killed bool
	// Outputs are the run's outputs once it ended, as flow.Report has them.
	Outputs map[string]any
}

// Stopped says whether the run stopped before its end, by a signal or a
// person's kill, and left a checkpoint to continue from.
func (f Folder) Stopped(ctx context.Context) bool {
	return (ctx.Err() != nil || f.Killed) && f.Dir != "" && rundir.HasCheckpoint(f.Dir)
}

// ResumeCommand is the command that continues the run: runs resume when its
// folder is in the runs folder, rundir.SharedRunsDir, else run --continue with
// the folder, the looprail file and the inputs.
func ResumeCommand(r Folder) string {
	dir, err := filepath.Abs(r.Dir)
	if err != nil {
		dir = r.Dir
	}
	if filepath.Dir(dir) == rundir.SharedRunsDir() {
		return "looprail runs resume " + filepath.Base(dir)
	}
	inputs, _ := json.Marshal(r.Static)
	return "looprail run --continue --dir " + ShellQuote(dir) + " " + ShellQuote(r.Path) + " " + ShellQuote(string(inputs))
}

// ShellQuote quotes s for a POSIX shell, when it needs it.
func ShellQuote(s string) string {
	if s != "" && strings.IndexFunc(s, func(c rune) bool {
		return !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("-_./=:@", c))
	}) < 0 {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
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

// Run is the run itself, whichever front end shows it.
// ran, when not nil, is set to the run folder once the run starts. It
// records the run's run_end event, and its error events, as it returns.
// It returns the exit code and how the run ended, one of the rundir End
// values.
func Run(ctx context.Context, opts Options, stdin io.Reader, front Front, stderr, output io.Writer, ran *Folder) (int, string) {
	tel := newRunTelemetry(opts.Via)
	code := runFile(ctx, opts, stdin, front, stderr, output, ran, tel)
	tel.end(ctx, code)
	return code, endOf(ctx, tel.report, code)
}

func runFile(ctx context.Context, opts Options, stdin io.Reader, front Front, stderr, output io.Writer, ran *Folder, tel *runTelemetry) int {
	data, src, err := opts.readLooprail(stdin)
	if err != nil {
		tel.fail(telemetry.ClassInvalidInvocation)
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	f, err := loadFile(data, src, tel)
	if err != nil {
		if res := planMigration(data, src, f); res != nil {
			ok, code := offerMigration(ctx, opts, res, front, stderr)
			if !ok {
				switch {
				case code == CancelledExit:
					tel.report.End = rundir.EndCancelled
				case ctx.Err() == nil:
					tel.invalidFile(err)
				}
				return code
			}
			// Options.Loaded is the file as it was before the update.
			if data, src, err = ReadLooprail(opts.Path, nil); err == nil {
				src.Continuing = opts.Mode == flow.Continue
				f, err = loadFile(data, src, tel)
			}
		}
	}
	if err != nil {
		tel.invalidFile(err)
		fmt.Fprintf(stderr, "looprail: %s is not valid:\n%v\n", cmp.Or(src.Path, "the looprail"), err)
		return 2
	}
	if err := f.ApplySets(opts.Sets); err != nil {
		tel.fail(telemetry.ClassInvalidInvocation)
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	for _, line := range f.DeprecationLines() {
		fmt.Fprintf(stderr, "looprail: warning: %s\n", line)
	}
	if b, ok := front.(beginner); ok {
		if err := b.Begin(f, "."); err != nil {
			tel.fail(telemetry.ClassOther)
			fmt.Fprintf(stderr, "looprail: %v\n", err)
			return 2
		}
	}
	given, err := parseInputs(opts.Inputs)
	if err != nil {
		tel.fail(telemetry.ClassInvalidInvocation)
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	if c, ok := front.(confirmer); ok && opts.Confirm && opts.Mode != flow.Continue && !opts.Unattended {
		if given, err = confirmRun(ctx, f, &opts, given, c); err != nil {
			if errors.Is(err, ErrCancelled) {
				tel.report.End = rundir.EndCancelled
				fmt.Fprintf(stderr, "looprail: %v\n", err)
				return CancelledExit
			}
			if ctx.Err() == nil && !errors.Is(err, context.Canceled) {
				tel.fail(telemetry.ClassInvalidInvocation)
			}
			fmt.Fprintf(stderr, "looprail: %v\n", err)
			return 2
		}
	}
	collect := collectInputs
	if opts.Unattended {
		collect = givenInputs
	}
	static, err := collect(ctx, f, given, front)
	if err != nil {
		if errors.Is(err, ErrInputsCancelled) {
			tel.report.End = rundir.EndCancelled
			fmt.Fprintf(stderr, "looprail: %v\n", err)
			return CancelledExit
		}
		if ctx.Err() == nil && !errors.Is(err, context.Canceled) {
			tel.fail(telemetry.ClassInvalidInvocation)
		}
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	dir := opts.Dir
	if dir == "" {
		dir = rundir.DefaultDir(src.Path, f.Name, static)
	}
	if opts.claim != nil {
		if err := opts.claim(dir); err != nil {
			fmt.Fprintf(stderr, "looprail: run folder %s: %v\n", dir, err)
			return 2
		}
	}
	if ran != nil {
		*ran = Folder{Dir: dir, Path: opts.Path, Static: static}
	}
	if l, ok := front.(locator); ok {
		l.Located(dir)
	}
	ctx, kill := context.WithCancelCause(ctx)
	defer kill(nil)
	ctl := &control{gate: &engine.Gate{}, kill: kill}
	ignoreOldSignal()
	if c, ok := front.(Controllable); ok {
		c.SetControl(ctl.do)
		defer c.SetControl(nil)
	}
	// The front end keeps the run's signals once the run ended: they refuse a
	// signal then, or keep one for a step that was waiting when it stopped.
	signals := engine.NewSignals()
	if s, ok := front.(Signallable); ok {
		s.SetSignals(signals.Send)
	}
	var opened func(*rundir.Record)
	if opts.opened != nil {
		opened = func(rec *rundir.Record) { opts.opened(dir, rec) }
	}
	resume := ""
	if opts.Unattended {
		resume = ResumeCommand(Folder{Dir: dir, Path: opts.Path, Static: static})
	}
	code, err := flow.Run(ctx, flow.Config{
		File: f, Static: static, Sets: opts.Sets, Dir: dir, Mode: opts.Mode, Force: opts.Force, Redo: opts.Redo,
		Unattended: opts.Unattended, NoSignIn: opts.NoSignIn, Resume: resume, Reports: opts.Gen, GenSettings: opts.GenSettings,
		Limits:    spec.ResolveLimits(f.Limits, f.ChildLimits(), opts.Limits),
		KindSlots: KindSlots(opts.Kinds),
		Gate:      ctl.gate,
		Front:     front, Output: output,
		Report:  &tel.report,
		Gone:    func() bool { return Gone(ctx) },
		Opened:  opened,
		Signals: signals,
	})
	if opts.closed != nil {
		opts.closed()
	}
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
	}
	if ran != nil {
		ran.Outputs = tel.report.Outputs
	}
	if ctl.killed.Load() {
		fmt.Fprintln(stderr, "looprail: a person killed the run")
		if ran != nil {
			ran.Killed = true
		}
	}
	return code
}

// loadFile parses the looprail and loads the looprails it runs. The file
// is nil when it did not parse, and telemetry reads it once it does.
func loadFile(data []byte, src spec.Source, tel *runTelemetry) (*spec.File, error) {
	f, err := spec.Parse(data, src)
	if err != nil {
		return nil, err
	}
	tel.file = f
	return f, f.LoadRuns(".")
}

// collectInputs checks the inputs the invocation gave, and asks the front
// end for the rest, or for any that are wrong, until they all check out.
func collectInputs(ctx context.Context, f *spec.File, given map[string]any, front Front) (map[string]any, error) {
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

// givenInputs checks the inputs the invocation gave, of an unattended run,
// which asks nobody for the rest.
func givenInputs(_ context.Context, f *spec.File, given map[string]any, _ Front) (map[string]any, error) {
	values, errs := f.CheckInputs(given)
	if len(errs) == 0 {
		return values, nil
	}
	msgs := make([]string, len(errs))
	for i, e := range errs {
		msgs[i] = e.Error()
	}
	return nil, fmt.Errorf("the run is unattended, so nobody can give its inputs: %s", strings.Join(msgs, "; "))
}

// KindSlots are the kind limits every run in the home shares: the defaults,
// with shell at 10 per CPU, under the --kind-limit overrides. With no home
// there is nowhere to share them, and nothing is capped.
func KindSlots(overrides map[string]int) *engine.KindSlots {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	limits := spec.DefaultKindLimits(runtime.NumCPU())
	maps.Copy(limits, overrides)
	return &engine.KindSlots{Dir: rundir.SlotsDir(home), Limits: limits}
}
