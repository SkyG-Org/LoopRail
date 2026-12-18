package cli

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"math"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/harness"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/ui"
	"github.com/SkyG-Org/Looprail/looprail/internal/harnessauth"
	"github.com/SkyG-Org/Looprail/looprail/internal/install"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/catalog"
	"github.com/SkyG-Org/Looprail/looprail/internal/systemone"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
	"github.com/SkyG-Org/Looprail/looprail/internal/update"
	"github.com/SkyG-Org/Looprail/looprail/internal/userconfig"
)

// doctorWait bounds how long one harness has to start and close. Every
// harness starts at once, so it bounds doctor's probes as a whole too.
const doctorWait = 2 * time.Minute

// knownHarnesses are the harnesses doctor looks for on PATH, besides the
// ones a looprail names: the built-in recipes.
func knownHarnesses() [][]string {
	out := [][]string{}
	for _, r := range harness.Recipes() {
		out = append(out, r.Command)
	}
	return out
}

// doctorReport is what doctor --json prints. Its field names are stable:
// "Checking with doctor" in site/mds/agent-setup.md documents them, and
// other programs read them.
type doctorReport struct {
	Version   string             `json:"version"`
	Looprail  string             `json:"loop,omitempty"`
	OK        bool               `json:"ok"`
	Exit      int                `json:"exit"`
	Harnesses []harnessReport    `json:"harnesses"`
	Steps     []stepReport       `json:"steps"`
	Agents    []namedAgentReport `json:"named_agents"`
	Providers []providerReport   `json:"providers"`
	Nix       []nixToolReport    `json:"nix"`
	// Latest is the latest release the update check knows, and Outdated
	// whether this build is older; both are left out when it knows none.
	Latest   string `json:"latest,omitempty"`
	Outdated *bool  `json:"outdated,omitempty"`
	// Config is the check of the person's config file.
	Config configCheck `json:"config"`
}

// configCheck is whether the config file can be used: its path, and when
// it cannot, why and the fix.
type configCheck struct {
	Path    string `json:"path"`
	OK      bool   `json:"ok"`
	Managed bool   `json:"managed,omitempty"`
	Error   string `json:"error,omitempty"`
	Fix     string `json:"fix,omitempty"`
}

type nixToolReport struct {
	Tool  string `json:"tool"`
	Found bool   `json:"found"`
	Path  string `json:"path,omitempty"`
}

type harnessReport struct {
	Command      []string      `json:"command"`
	Found        bool          `json:"found"`
	Path         string        `json:"path,omitempty"`
	OK           bool          `json:"ok"`
	Error        string        `json:"error,omitempty"`
	Name         string        `json:"name,omitempty"`
	Version      string        `json:"version,omitempty"`
	Models       []modelReport `json:"models"`
	DefaultModel string        `json:"default_model,omitempty"`
	// AuthMethods are the ways to sign in the harness advertised in
	// initialize: those of type agent when it started, and of type
	// terminal too when it refused the session for want of a sign-in.
	AuthMethods []authMethodReport `json:"auth_methods,omitempty"`
}

// authMethodReport is one way a harness offers to sign in.
type authMethodReport struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Type        string `json:"type"`
	Description string `json:"description,omitempty"`
}

func authMethodReports(ms []harness.AuthMethod) []authMethodReport {
	var out []authMethodReport
	for _, m := range ms {
		out = append(out, authMethodReport{ID: m.ID, Name: m.Name, Type: m.Type, Description: m.Description})
	}
	return out
}

type modelReport struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
}

type stepReport struct {
	Step        string   `json:"step"`
	Kind        string   `json:"kind"`
	Description string   `json:"description,omitempty"`
	Agent       string   `json:"agent,omitempty"`
	LLM         *int     `json:"llm,omitempty"`
	Command     []string `json:"command,omitempty"`
	Model       string   `json:"model"`
	Pinned      string   `json:"pinned,omitempty"`
	Env         []string `json:"env"`
	Provider    string   `json:"provider,omitempty"`
	OK          bool     `json:"ok"`
	Error       string   `json:"error,omitempty"`
}

type providerReport struct {
	Name        string `json:"name"`
	Implemented bool   `json:"implemented"`
	Env         string `json:"env"`
	KeySet      bool   `json:"key_set"`
	Note        string `json:"note,omitempty"`
}

// doctorCmd is doctor with no terminal to ask at.
func init() {
	register(&node{
		name: "doctor", group: "Looprails", position: 40, usage: "[looprail]",
		summary: "Check the harnesses a looprail uses", example: "looprail doctor --json .agents/looprails/checks.toml",
		details: []string{
			"Validates the looprail, applies any --set, then starts every harness and model it names at once and checks the model is offered. It runs no step, and exits 1 when a line fails.",
			"With no looprail, checks the built-in providers' harnesses. One not installed is no failure; one that does not start is. One not signed in is fixed by looprail login, and looprail list marks it.",
			"A line per check, then each fix once as a hint naming its lines; --verbose adds raw errors and logs. Notes nix and nix-shell on PATH. Fails if ~/.looprail/config.toml does not parse or is not private.",
			"Lists each decision-model preset with env, key_set and a note, calls no provider, and fails a decision-model step none of whose llm rows has its key set.",
			"At a terminal, without --json, a looprail, or one it runs, of an older spec major, or loading only once moved to the current spec, is offered migrate --write's update, and checked once updated.",
			"Says if a newer release is out, daily on stderr at a terminal; --json adds latest and outdated. Shows the global and project installs: current, N files outdated or missing, with the fix. Never fails.",
		},
		arguments: []argument{{name: "looprail", complete: completeLooprail, about: "The looprail whose harnesses and models to check. The harnesses on PATH when left out, which --set needs."}},
		values:    setValues,
		exits: []exitCode{
			{0, "Every harness and model checked out."},
			{1, "A harness or model failed, or the config file cannot be used."},
			{2, "The invocation or the file was wrong."},
		},
		output: outputOf[doctorReport],
		flags:  doctorFlags,
		run:    doctorCmd,
	})
}

// doctorOptions are doctor's flags: --json, --verbose, and the --sets,
// which parseSets parses into sets.
type doctorOptions struct {
	asJSON, verbose bool
	sets            spec.Sets
	parseSets       func(stderr io.Writer) error
}

func doctorFlags(fs *flag.FlagSet) any {
	o := &doctorOptions{sets: spec.Sets{}}
	fs.BoolVar(&o.asJSON, "json", false, "print the report as JSON: the same checks as one object, with the harnesses and the ways each offers to sign in, each named agent with its llm rows, the models a step could switch to, and nix")
	fs.BoolVar(&o.verbose, "verbose", false, "show under each check the harness's path, how long it took, its raw error and its own log lines; with --json the log lines go to stderr")
	o.parseSets = setFlag(fs, o.sets, nil)
	return o
}

// doctorCmd checks the harnesses a looprail names, or with no looprail the
// known ones on PATH: it starts each, sends initialize, opens a session
// and applies the model as a step would. It needs no inputs and runs no
// step. A looprail of an older spec major gets the offer to update it when
// stdin and stdout are terminals.
func doctorCmd(c *call) int {
	ctx, env, stdin, stdout, stderr := c.ctx, c.env, c.stdin, c.stdout, c.stderr
	errs, o, pos := c.errs(), c.opts.(*doctorOptions), c.pos
	sets := o.sets
	err := o.parseSets(stderr)
	if err != nil {
		errs.Error(err.Error())
		return 2
	}
	if len(pos) > 1 || len(pos) == 0 && len(sets) > 0 {
		errs.Error("doctor takes one looprail file, or none to check the harnesses on PATH")
		return c.usage()
	}
	if !o.asJSON {
		telemetry.Notice(stderr)
	}
	update.Start()
	r := doctorReport{Version: version, Steps: []stepReport{}, Agents: []namedAgentReport{}}
	var f *spec.File
	if len(pos) == 1 {
		path := pos[0]
		r.Looprail = path
		f, err = loadAll(path)
		hint := ""
		if err != nil {
			var updated bool
			updated, hint = newMigrateAsk(ctx, stdin, stdout, stderr, !o.asJSON, !o.asJSON).offer(path, path)
			if updated {
				f, err = loadAll(path)
				hint = ""
			}
		}
		if err != nil {
			errs.Error(fmt.Sprintf("%s is not valid:\n%v\n%s", path, err, hint))
			return 2
		}
		if err := f.ApplySets(sets); err != nil {
			errs.Error(err.Error())
			return 2
		}
	}
	var named []*namedUse
	var rows []*rowProbe
	records := env.harnessRecords()
	if f != nil {
		named, rows = newRowChecker(records).plan(f)
	}
	var checks []*harnessCheck
	if o.asJSON || f == nil {
		checks = harnessChecks(f, named, records)
	}
	for _, p := range spec.Providers {
		r.Providers = append(r.Providers, providerReportOf(p))
	}
	r.Nix = nixToolReports()
	r.Config = checkConfig()
	probes := []*doctorProbe{}
	for _, rp := range rows {
		probes = append(probes, rp.probe)
	}
	for _, c := range checks {
		if c.probe != nil {
			probes = append(probes, c.probe)
		}
	}
	// The lines are planned before the probes start, which then write what
	// the lines read once they end.
	var view *doctorView
	if !o.asJSON {
		again := "looprail doctor --verbose"
		if f != nil {
			again += " " + r.Looprail
		}
		var lines []*doctorLine
		if f != nil {
			lines = append(namedLines(named, again, o.verbose), decisionLines(f)...)
		} else {
			lines = append(harnessLines(checks, again, o.verbose), providerLines(r.Providers, o.verbose)...)
		}
		lines = append(lines, configLine(r.Config))
		if reports := installReports(env); len(reports) > 0 {
			lines = append(lines, installLine(reports))
		}
		lines = append(lines, nixLines(r.Nix)...)
		view = newDoctorView(ui.New(stdout, env.get), o.verbose, again, cmp.Or(r.Looprail, "harnesses on PATH"), lines)
	}
	run := startProbes(ctx, probes)
	if view != nil {
		view.follow(run)
	} else {
		<-run.all
	}
	for _, u := range named {
		u.fill()
	}
	if f != nil {
		r.Steps = stepReports(f, named)
		r.Agents = namedAgentReports(named)
	}
	r.Harnesses = []harnessReport{}
	for _, c := range checks {
		r.Harnesses = append(r.Harnesses, c.report)
	}
	r.Exit = doctorExit(r)
	r.OK = r.Exit == 0
	if s := update.Cached(); s.Latest != "" {
		r.Latest, r.Outdated = s.Latest, &s.Outdated
	}
	var warnings []string
	if f != nil {
		warnings = f.DeprecationLines()
	} else {
		warnings = projectWarnings(".")
	}
	if o.asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		enc.Encode(r)
		if o.verbose {
			printProbeLogs(stderr, probes)
		}
		printWarnings(stderr, warnings)
		return r.Exit
	}
	view.finish(updateLines(r))
	update.Notice(stderr)
	printWarnings(stdout, warnings)
	return r.Exit
}

// projectWarnings warns of the deprecated fields the project's looprails
// set, each warning naming its file. A looprail that does not load gives
// none: list and validate report it.
func projectWarnings(dir string) []string {
	paths, _ := catalog.Files(catalog.LooprailsDir(dir))
	var out []string
	for _, path := range paths {
		f, errs := catalog.LoadAll(path, dir)
		if errs != nil {
			continue
		}
		for _, w := range f.DeprecationLines() {
			out = append(out, path+": "+w)
		}
	}
	return out
}

// providerReportOf says whether the key of a decision-model preset is set.
// doctor calls no provider: a call costs money and proves little more.
func providerReportOf(p string) providerReport {
	b, _ := systemone.Lookup(p)
	r := providerReport{Name: p, Implemented: true, Env: b.AuthEnv, KeySet: os.Getenv(b.AuthEnv) != ""}
	if !r.KeySet {
		r.Note = fmt.Sprintf("decision-model provider %s: %s is not set", p, b.AuthEnv)
	}
	return r
}

// doctorExit is 1 when the config file cannot be used, when a step of the
// looprail fails, or, with no looprail, when a harness on PATH fails. A
// known harness that is not installed is no failure.
func doctorExit(r doctorReport) int {
	if !r.Config.OK {
		return 1
	}
	if r.Looprail != "" {
		if slices.ContainsFunc(r.Steps, func(s stepReport) bool { return !s.OK }) {
			return 1
		}
		return 0
	}
	if slices.ContainsFunc(r.Harnesses, func(h harnessReport) bool { return h.Found && !h.OK }) {
		return 1
	}
	return 0
}

func stepReports(f *spec.File, named []*namedUse) []stepReport {
	out := namedReports(named)
	for _, d := range decisionSteps(f, "") {
		out = append(out, decisionReport(d))
	}
	return out
}

// nixToolReports says which tools enable_nix enters a shell with are on PATH.
// It is information only: doctorExit does not read it.
func nixToolReports() []nixToolReport {
	out := []nixToolReport{}
	for _, tool := range []string{"nix", "nix-shell"} {
		r := nixToolReport{Tool: tool}
		if path, err := exec.LookPath(tool); err == nil {
			r.Found, r.Path = true, path
		}
		out = append(out, r)
	}
	return out
}

// harnessCheck is one harness doctor starts with no model and no env, and
// what it offers, once its probe is done: err is why it failed, which
// report.Error gives as text.
type harnessCheck struct {
	probe  *doctorProbe
	report harnessReport
	err    error
}

// harnessChecks plans a check of each known harness and each one the
// looprail names, in a step, a named agent's row or under [harnesses],
// each noting what it found of the harness's sign-in in records.
func harnessChecks(f *spec.File, named []*namedUse, records harnessauth.Store) []*harnessCheck {
	commands := knownHarnesses()
	add := func(cmd []string) {
		if len(cmd) > 0 && !slices.ContainsFunc(commands, func(c []string) bool { return slices.Equal(c, cmd) }) {
			commands = append(commands, cmd)
		}
	}
	if f != nil {
		for _, u := range named {
			for _, i := range slices.Sorted(maps.Keys(u.probes)) {
				add(u.probes[i].command)
			}
		}
		for _, name := range slices.Sorted(maps.Keys(f.Harnesses)) {
			add(f.Harnesses[name].Command)
		}
	}
	out := []*harnessCheck{}
	for _, cmd := range commands {
		c := &harnessCheck{report: harnessReport{Command: cmd, Models: []modelReport{}}}
		path, err := exec.LookPath(cmd[0])
		if err != nil {
			// A harness that is not installed needs no probe.
			c.err = fmt.Errorf("%s is not on PATH", cmd[0])
			c.report.Error = c.err.Error()
		} else {
			c.probe = newProbe(strings.Join(cmd, " "), func(ctx context.Context, p *doctorProbe) {
				c.report, c.err = probeHarness(ctx, cmd, path, p, records)
			})
		}
		out = append(out, c)
	}
	return out
}

// probeHarness starts the harness cmd, and notes in records whether it
// took a session. One that refused it for want of a sign-in is started
// again, to sign in, for every way it offers.
func probeHarness(ctx context.Context, cmd []string, path string, p *doctorProbe, records harnessauth.Store) (harnessReport, error) {
	h := harnessReport{Command: cmd, Models: []modelReport{}, Found: true, Path: path}
	ctx, cancel := context.WithTimeout(ctx, doctorWait)
	defer cancel()
	s, err := harness.Start(ctx, harness.Spec{Command: cmd, Stderr: &p.log})
	noteSignIn(records, cmd, s, err)
	if err != nil {
		h.Error = err.Error()
		if harness.IsAuthRequired(err) {
			p.setPhase("reading its sign-in methods")
			h.AuthMethods = authMethodReports(signInMethods(ctx, cmd, p))
		}
		return h, err
	}
	h.OK, h.Name, h.Version, h.DefaultModel = true, s.Agent, s.Version, s.DefaultModel
	h.AuthMethods = authMethodReports(s.AuthMethods)
	for _, m := range s.Models {
		h.Models = append(h.Models, modelReport{ID: m.ID, Name: m.Name})
	}
	p.setPhase("closing")
	s.Close()
	return h, nil
}

// signInMethods are the ways the harness cmd offers to sign in, as it
// gives them to a client that signs in, or none when it does not start.
func signInMethods(ctx context.Context, cmd []string, p *doctorProbe) []harness.AuthMethod {
	s, err := harness.Start(ctx, harness.Spec{Command: cmd, Stderr: &p.log, AuthOnly: true})
	if err != nil {
		return nil
	}
	defer s.Close()
	return s.AuthMethods
}

// noteSignIn keeps in records what a start of the harness cmd found of its
// sign-in: a session it took, which Store.Opened weighs, needed when it
// refused one for want of a sign-in, and nothing when it failed before it
// could tell.
func noteSignIn(records harnessauth.Store, cmd []string, s *harness.Session, err error) {
	var se *harness.StartError
	switch {
	case err == nil && s != nil:
		records.Opened(cmd, s.Agent, s.Version, false)
	case harness.IsAuthRequired(err):
		errors.As(err, &se)
		agent, version := "", ""
		if se != nil {
			agent, version = se.Agent, se.Version
		}
		records.Refused(cmd, agent, version)
	case errors.As(err, &se) && (se.Stage == "model" || se.Stage == "config"):
		// The session opened before its model or config failed.
		records.Opened(cmd, se.Agent, se.Version, false)
	}
}

// doctorProbe is one harness start, run beside all the others. The
// harness's own output goes to its log, never to doctor's stderr: --verbose
// shows it under the probe's line.
type doctorProbe struct {
	name string
	run  func(context.Context, *doctorProbe)
	log  probeLog
	done chan struct{}
	// start and end are set before the probe runs and before done closes.
	start, end time.Time

	mu    sync.Mutex
	phase string
}

func newProbe(name string, run func(context.Context, *doctorProbe)) *doctorProbe {
	return &doctorProbe{name: name, run: run, done: make(chan struct{}), phase: "starting"}
}

func (p *doctorProbe) setPhase(phase string) {
	p.mu.Lock()
	p.phase = phase
	p.mu.Unlock()
}

func (p *doctorProbe) currentPhase() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.phase
}

func (p *doctorProbe) finished() bool {
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}

// took is how long the probe ran; it is read once done is closed.
func (p *doctorProbe) took() time.Duration { return p.end.Sub(p.start) }

// probeLog keeps a harness's output: its process's stderr and the lines its
// connection logs, which arrive from more than one goroutine.
type probeLog struct {
	mu  sync.Mutex
	buf strings.Builder
}

func (l *probeLog) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(b)
}

func (l *probeLog) lines() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []string
	for line := range strings.Lines(l.buf.String()) {
		if line = strings.TrimRight(line, "\r\n"); strings.TrimSpace(line) != "" {
			out = append(out, line)
		}
	}
	return out
}

// probeRun is every probe of one doctor, started at once.
type probeRun struct {
	probes []*doctorProbe
	start  time.Time
	// changed has a value when a probe has ended since it was last read, and
	// all closes when the last one has.
	changed chan struct{}
	all     chan struct{}
}

// startProbes starts every probe at once. Each bounds its harness by
// doctorWait on its own, so they all end within it.
func startProbes(ctx context.Context, probes []*doctorProbe) *probeRun {
	r := &probeRun{probes: probes, start: time.Now(), changed: make(chan struct{}, 1), all: make(chan struct{})}
	var wg sync.WaitGroup
	for _, p := range probes {
		p.start = r.start
		wg.Go(func() {
			p.run(ctx, p)
			p.end = time.Now()
			close(p.done)
			select {
			case r.changed <- struct{}{}:
			default:
			}
		})
	}
	go func() {
		wg.Wait()
		close(r.all)
	}()
	return r
}

// times is how long the probes took together, and how long they would have
// taken one after another, as doctor ran them before.
func (r *probeRun) times() (parallel, sequential time.Duration) {
	for _, p := range r.probes {
		parallel = max(parallel, p.took())
		sequential += p.took()
	}
	return parallel, sequential
}

// printProbeLogs prints each probe's log under its name, for --json
// --verbose, whose stdout holds the report alone.
func printProbeLogs(w io.Writer, probes []*doctorProbe) {
	for _, p := range probes {
		lines := p.log.lines()
		if len(lines) == 0 {
			continue
		}
		fmt.Fprintf(w, "%s:\n", p.name)
		for _, line := range lines {
			fmt.Fprintf(w, "  %s\n", line)
		}
	}
}

var configValueNotFound = regexp.MustCompile(`Configuration value not found: (\w+)`)

// explainError turns a probe's error into a few words and the one command
// that fixes it, or no command when doctor knows none. cmd is the
// harness's command, and again the doctor command that shows the raw
// error and the harness's log. A harness that refused for want of a
// sign-in is signed in to with looprail login. Of a JSON-RPC error it does
// not know it keeps the message, and from any other error it cuts the
// JSON, so the line never shows raw JSON. --json keeps every error raw.
func explainError(cmd []string, err error, again string) (msg, fix string) {
	if err == nil {
		return "", ""
	}
	raw, bin := err.Error(), ""
	if len(cmd) > 0 {
		bin = cmd[0]
	}
	switch {
	case harness.IsAuthRequired(err):
		return "not signed in", loginFix(cmd)
	case strings.Contains(raw, "is not on PATH"), strings.Contains(raw, exec.ErrNotFound.Error()):
		return "not installed", ""
	case strings.Contains(raw, context.DeadlineExceeded.Error()):
		return fmt.Sprintf("no answer within %v", doctorWait), again
	}
	if m := configValueNotFound.FindStringSubmatch(raw); m != nil {
		fix := "set " + m[1]
		if bin == "goose" {
			fix = harnessauth.KnownHint(bin)
		}
		return fmt.Sprintf("no provider set (%s is unset)", m[1]), fix
	}
	if e, ok := jsonRPCError(raw); ok {
		return cmp.Or(strings.ToLower(e.Message), fmt.Sprintf("error %d", e.Code)), again
	}
	// Any other JSON the error carries is cut from the line: --verbose
	// shows it raw.
	if text, cut := withoutJSON(raw); cut {
		return cmp.Or(text, "error"), again
	}
	return raw, ""
}

// loginFix is the command that signs in to the harness cmd starts:
// looprail login with its provider for a built-in harness, else with the
// command itself.
func loginFix(cmd []string) string {
	for _, r := range harness.Recipes() {
		if slices.Equal(r.Command, cmd) {
			return "looprail login " + r.Provider
		}
	}
	if len(cmd) == 0 {
		return "looprail login"
	}
	return "looprail login -- " + install.ShellCommand(cmd)
}

// rpcError is a JSON-RPC error object.
type rpcError struct {
	Code    int
	Message string
}

// jsonRPCError finds the JSON-RPC error object an ACP error string carries,
// such as session/new: {"code":-32000,"message":"Authentication required"},
// whatever the order of its keys and however deep it is nested.
func jsonRPCError(raw string) (rpcError, bool) {
	for i := range len(raw) {
		if raw[i] != '{' {
			continue
		}
		var e struct {
			Code    *int   `json:"code"`
			Message string `json:"message"`
		}
		if json.NewDecoder(strings.NewReader(raw[i:])).Decode(&e) == nil && e.Code != nil {
			return rpcError{Code: *e.Code, Message: e.Message}, true
		}
	}
	return rpcError{}, false
}

// withoutJSON cuts every JSON object and array out of an error, with the
// separators it leaves dangling at the end, and says whether it cut any.
func withoutJSON(raw string) (string, bool) {
	var b strings.Builder
	cut := false
	for i := 0; i < len(raw); {
		if raw[i] == '{' || raw[i] == '[' {
			var v any
			d := json.NewDecoder(strings.NewReader(raw[i:]))
			if d.Decode(&v) == nil {
				i += int(d.InputOffset())
				cut = true
				continue
			}
		}
		b.WriteByte(raw[i])
		i++
	}
	if !cut {
		return raw, false
	}
	return strings.TrimRight(strings.TrimSpace(b.String()), ":;, "), true
}

// failure is a failed line's result for a probe's error.
func failure(cmd []string, err error, again string) doctorResult {
	msg, fix := explainError(cmd, err, again)
	return doctorResult{state: doctorFailed, detail: msg, fix: fix}
}

// probeDetail is what --verbose shows under a probe's line: where the
// harness is, how long it took, the raw error when the line shortened it,
// and the harness's own log.
func probeDetail(p *doctorProbe, path, raw, shown string) [][2]string {
	var out [][2]string
	if path != "" {
		out = append(out, [2]string{"path", path})
	}
	out = append(out, [2]string{"took", seconds(p.took())})
	if raw != "" && raw != shown {
		out = append(out, [2]string{"raw", raw})
	}
	for _, line := range p.log.lines() {
		out = append(out, [2]string{"log", line})
	}
	return out
}

// harnessLines are the lines of doctor with no looprail: one per harness.
func harnessLines(checks []*harnessCheck, again string, verbose bool) []*doctorLine {
	var out []*doctorLine
	for _, c := range checks {
		l := &doctorLine{section: sectionHarnesses, name: strings.Join(c.report.Command, " ")}
		if c.probe != nil {
			l.probes = []*doctorProbe{c.probe}
		}
		out = append(out, l)
		l.resolve = func() doctorResult {
			h := c.report
			var r doctorResult
			switch {
			case !h.Found:
				r = doctorResult{state: doctorSkipped, detail: "not installed"}
			case !h.OK:
				r = failure(h.Command, c.err, again)
			default:
				var ids []string
				for _, m := range h.Models {
					ids = append(ids, m.ID)
				}
				models := func(ids []string, more string) string {
					if len(ids) == 0 {
						return "no model option"
					}
					return "models " + strings.Join(ids, ", ") + more + ", default " + h.DefaultModel
				}
				line := func(models string) string { return fmt.Sprintf("%s %s, %s", h.Name, h.Version, models) }
				r = doctorResult{state: doctorOK, detail: line(models(ids, ""))}
				// A harness can offer hundreds: the live view names the
				// first few, and piped output, --verbose and --json all
				// of them, so grep finds every model.
				if n := len(ids) - doctorModels; n > 0 && !verbose {
					r.brief = line(models(ids[:doctorModels], fmt.Sprintf(" and %d more", n)))
				}
			}
			if verbose && h.Found {
				r.more = probeDetail(c.probe, h.Path, h.Error, r.detail)
			}
			return r
		}
	}
	return out
}

// providerLines fold the decision-model keys onto a line of those set and
// one of those not; --verbose gives each key its own line.
func providerLines(providers []providerReport, verbose bool) []*doctorLine {
	var out []*doctorLine
	if verbose {
		for _, p := range providers {
			r := doctorResult{state: doctorOK, detail: p.Env + " is set"}
			if !p.KeySet {
				r = doctorResult{state: doctorSkipped, detail: p.Env + " is not set"}
			}
			out = append(out, staticLine(sectionKeys, "key "+p.Name, r))
		}
		return out
	}
	var set, unset []string
	for _, p := range providers {
		if p.KeySet {
			set = append(set, p.Name)
		} else {
			unset = append(unset, p.Name)
		}
	}
	if len(set) > 0 {
		out = append(out, staticLine(sectionKeys, "keys set", doctorResult{state: doctorOK, detail: strings.Join(set, ", ")}))
	}
	if len(unset) > 0 {
		out = append(out, staticLine(sectionKeys, "keys not set", doctorResult{state: doctorSkipped, detail: strings.Join(unset, ", ") + " (decision-model providers)"}))
	}
	return out
}

func nixLines(tools []nixToolReport) []*doctorLine {
	var out []*doctorLine
	for _, t := range tools {
		r := doctorResult{state: doctorOK, detail: t.Path}
		if !t.Found {
			r = doctorResult{state: doctorSkipped, detail: t.Tool + " is not on PATH"}
		}
		out = append(out, staticLine(sectionSetup, t.Tool, r))
	}
	return out
}

// decisionLines are a line for each decision-model step: doctor calls no
// provider, so they need no probe.
func decisionLines(f *spec.File) []*doctorLine {
	var out []*doctorLine
	for _, d := range decisionSteps(f, "") {
		s := decisionReport(d)
		r := doctorResult{state: doctorOK, detail: "decision-model " + s.Provider + " " + s.Model}
		if !s.OK {
			// Its error names the keys not set, so it needs no fix.
			r = failure(nil, errors.New(s.Error), "")
		}
		out = append(out, staticLine(sectionSteps, "step "+s.Step, r))
	}
	return out
}

// updateLines says a newer release is out, when the update check knows one
// is. A current build gets none, and it never fails doctor.
func updateLines(r doctorReport) []*doctorLine {
	if r.Outdated == nil || !*r.Outdated {
		return nil
	}
	s := update.Status{Version: r.Version, Latest: r.Latest, Outdated: true}
	return []*doctorLine{staticLine(sectionSetup, "looprail", doctorResult{
		state: doctorNews, detail: fmt.Sprintf("%s is out, and this is %s", s.Latest, s.Version),
		fix: update.InstallCommand, why: "installs it, or update it however you installed it: " + s.URL(),
	})}
}

type doctorState int

const (
	doctorOK doctorState = iota
	doctorFailed
	// doctorSkipped is a check of something optional that is not set up,
	// such as a harness that is not installed: it fails nothing.
	doctorSkipped
	// doctorNews is a line that neither passes nor fails, such as the update.
	doctorNews
)

// uiState is the check state the output package draws s with.
func (s doctorState) uiState() ui.State {
	return [...]ui.State{ui.OK, ui.Failed, ui.Skipped, ui.Outdated}[s]
}

// doctorResult is a line's result.
type doctorResult struct {
	state  doctorState
	detail string
	// brief, when set, is a shorter detail the live frame shows instead.
	brief string
	// fix is the command a hint under the checklist gives, and why its
	// reason; "for" and the line's name when empty.
	fix, why string
	// also are the hints the line gives after fix, each a command of its
	// own.
	also []ui.Hint
	// more is what --verbose shows under the line, label and text.
	more [][2]string
}

// doctorLine is one line of doctor's checklist. It waits for its probes,
// then resolve gives its result.
type doctorLine struct {
	// section is the heading the line is under.
	section string
	// indent nests it under the line before.
	indent int
	name   string
	// flat is its name out of its nest, as a hint names it; name when
	// empty.
	flat   string
	probes []*doctorProbe
	// waiting is what it shows while its probes run, instead of their
	// phase: a line that sums up others.
	waiting string
	// sums is set on a line whose result follows from others, such as an
	// agent's or a step's from its rows': the summary does not count it, so
	// one broken check counts once.
	sums    bool
	resolve func() doctorResult

	result *doctorResult
}

func staticLine(section, name string, r doctorResult) *doctorLine {
	return &doctorLine{section: section, name: name, resolve: func() doctorResult { return r }}
}

// ready resolves the line once its probes are done, and says whether it is.
func (l *doctorLine) ready() bool {
	if l.result != nil {
		return true
	}
	for _, p := range l.probes {
		if !p.finished() {
			return false
		}
	}
	r := l.resolve()
	l.result = &r
	return true
}

func (l *doctorLine) flatName() string { return cmp.Or(l.flat, l.name) }

// The sections of doctor's checklist.
const (
	sectionAgents    = "Agents"
	sectionSteps     = "Steps"
	sectionHarnesses = "Harnesses"
	sectionKeys      = "Decision-model keys"
	sectionSetup     = "Setup"
)

// doctorView draws doctor's checklist through the output package. On a
// live terminal every line shows from the start and resolves in place in a
// live region. Elsewhere the checklist prints once every probe has ended,
// in the same layout, with the plain symbols when it does not colour.
type doctorView struct {
	w       io.Writer
	out     *ui.Out
	verbose bool
	again   string
	subject string
	lines   []*doctorLine
	run     *probeRun
	region  *ui.Region
}

const (
	doctorTick = 80 * time.Millisecond
	// doctorModels is how many of its models a harness's line names in the
	// live frame.
	doctorModels  = 8
	doctorSpinner = "⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏"
	// doctorNameWidth is the widest the name column grows.
	doctorNameWidth = 32
)

func newDoctorView(out *ui.Out, verbose bool, again, subject string, lines []*doctorLine) *doctorView {
	return &doctorView{w: out.W, out: out, verbose: verbose, again: again, subject: subject, lines: lines}
}

// follow shows the lines until every probe has ended: redrawn in a live
// region on a live terminal, and elsewhere nothing until finish.
func (v *doctorView) follow(run *probeRun) {
	v.run = run
	v.region = v.out.Region()
	if !v.out.Live {
		<-run.all
		return
	}
	tick := time.NewTicker(doctorTick)
	defer tick.Stop()
	for {
		select {
		case <-run.all:
			return
		default:
		}
		v.region.Draw(v.frame())
		select {
		case <-tick.C:
		case <-run.all:
		}
	}
}

// drawn is what draw writes on the view's Out, as lines for a region.
func (v *doctorView) drawn(draw func(o *ui.Out)) []string {
	var b strings.Builder
	o := *v.out
	o.W = &b
	draw(&o)
	if b.Len() == 0 {
		return nil
	}
	return strings.Split(strings.TrimSuffix(b.String(), "\n"), "\n")
}

// title is the checklist's title: doctor, what it checks and the version.
func (v *doctorView) title(o *ui.Out) {
	o.Title("doctor", v.subject+" "+o.Sym(ui.Dot)+" "+version)
}

// frame is the live frame: every line on one row, resolved or with its
// spinner and phase.
func (v *doctorView) frame() []string {
	o := v.out
	elapsed := time.Since(v.run.start)
	done := 0
	for _, p := range v.run.probes {
		if p.finished() {
			done++
		}
	}
	rows := v.drawn(func(o *ui.Out) {
		v.title(o)
		o.Line(o.Faint(fmt.Sprintf("%d/%d probes %s %s", done, len(v.run.probes), o.Sym(ui.Dot), seconds(elapsed))))
	})
	// A check is drawn on one row, which the region cuts to the width.
	wide := *o
	wide.Width = math.MaxInt32
	width := v.nameWidth()
	spinner := []rune(doctorSpinner)
	spin := string(spinner[int(elapsed/doctorTick)%len(spinner)])
	section := ""
	for _, l := range v.lines {
		if l.section != section {
			section = l.section
			rows = append(rows, "", o.Bold(section))
		}
		if l.ready() {
			rows = append(rows, wide.CheckLines(v.check(l, true), width)...)
			continue
		}
		status := l.waiting
		if status == "" {
			for _, p := range l.probes {
				if !p.finished() {
					status = p.currentPhase()
					break
				}
			}
		}
		// A plain check's marker is four columns wide, as this one is.
		mark, ellipsis := "wait", "..."
		if o.Color {
			mark, ellipsis = o.Command(spin), "…"
		}
		name := strings.Repeat(" ", l.indent) + l.name
		rows = append(rows, "  "+mark+" "+name+strings.Repeat(" ", max(width-ui.Width(name), 0))+"  "+o.Faint(status+ellipsis))
	}
	return rows
}

// check is l's resolved line, with its brief detail when brief is set.
func (v *doctorView) check(l *doctorLine, brief bool) ui.Check {
	r := l.result
	detail := r.detail
	if brief {
		detail = cmp.Or(r.brief, r.detail)
	}
	return ui.Check{State: r.state.uiState(), Name: strings.Repeat(" ", l.indent) + l.name, Detail: detail}
}

// nameWidth is the width of the name column: the widest name, at most
// doctorNameWidth.
func (v *doctorView) nameWidth() int {
	w := 0
	for _, l := range v.lines {
		w = max(w, l.indent+ui.Width(l.name))
	}
	return min(w, doctorNameWidth)
}

// finish draws the whole checklist once every probe has ended, with the
// tail lines, the summary and the hints, in place of the live frame.
func (v *doctorView) finish(tail []*doctorLine) {
	v.lines = append(v.lines, tail...)
	for _, l := range v.lines {
		l.ready()
	}
	parallel, sequential := v.run.times()
	width := v.nameWidth()
	lines := v.drawn(func(o *ui.Out) {
		v.title(o)
		section := ""
		for _, l := range v.lines {
			if l.section != section {
				section = l.section
				o.Line("")
				o.Heading(section)
			}
			for _, line := range o.CheckLines(v.check(l, false), width) {
				o.Line(line)
			}
			for _, m := range l.result.more {
				o.Line(strings.Repeat(" ", 6+l.indent) + o.Faint(fmt.Sprintf("%-6s", m[0])) + m[1])
			}
		}
		o.Line("")
		summary := v.summary(o)
		if len(v.run.probes) > 0 {
			summary += o.Faint(fmt.Sprintf(" %s the probes took %s at once, not %s one after another", o.Sym(ui.Dot), seconds(parallel), seconds(sequential)))
		}
		o.Line(summary)
		if hints := v.hints(); len(hints) > 0 {
			o.Line("")
			o.Hints(hints...)
		}
	})
	if v.region == nil {
		v.region = v.out.Region()
	}
	v.region.Done(lines)
}

// summary counts the checks that failed, passed and were skipped.
func (v *doctorView) summary(o *ui.Out) string {
	counts := v.counts()
	if v.failed() {
		counts[0] = o.Paint(ui.Bad, counts[0])
	}
	return strings.Join(counts, ", ")
}

// hints are the fixes of the lines, each command once, and with a failed
// line and no --verbose the doctor command that shows the raw errors.
func (v *doctorView) hints() []ui.Hint {
	var order []string
	why := map[string][]string{}
	for _, l := range v.lines {
		r := l.result
		if r == nil || r.fix == "" {
			continue
		}
		for _, h := range append([]ui.Hint{{Command: r.fix, Reason: cmp.Or(r.why, "for "+l.flatName())}}, r.also...) {
			if h.Command == v.again {
				continue
			}
			if _, ok := why[h.Command]; !ok {
				order = append(order, h.Command)
			}
			if !slices.Contains(why[h.Command], h.Reason) {
				why[h.Command] = append(why[h.Command], h.Reason)
			}
		}
	}
	var out []ui.Hint
	for _, fix := range order {
		out = append(out, ui.Hint{Command: fix, Reason: strings.Join(why[fix], "; ")})
	}
	if v.failed() && !v.verbose {
		out = append(out, ui.Hint{Command: v.again, Reason: "shows the raw errors and the harnesses' logs"})
	}
	return out
}

func (v *doctorView) failed() bool {
	return slices.ContainsFunc(v.lines, func(l *doctorLine) bool { return l.result != nil && l.result.state == doctorFailed })
}

// counts are the summary's: how many checks failed, passed and were
// skipped. A line that sums up others is not one.
func (v *doctorView) counts() []string {
	n := map[doctorState]int{}
	for _, l := range v.lines {
		if l.result != nil && !l.sums {
			n[l.result.state]++
		}
	}
	var out []string
	if n[doctorFailed] > 0 {
		out = append(out, fmt.Sprintf("%d failed", n[doctorFailed]))
	}
	out = append(out, fmt.Sprintf("%d ok", n[doctorOK]))
	if n[doctorSkipped] > 0 {
		out = append(out, fmt.Sprintf("%d skipped", n[doctorSkipped]))
	}
	return out
}

// printPlain prints a line as doctor printed it piped before it took the
// output package's layout. Only the test of config's line still reads it.
func (v *doctorView) printPlain(l *doctorLine) {
	prefix := map[doctorState]string{doctorOK: "ok    ", doctorFailed: "FAIL  ", doctorSkipped: "-     ", doctorNews: "-     "}[l.result.state]
	text := l.result.detail
	if l.result.fix != "" && (!v.verbose || l.result.fix != v.again) {
		text += "; fix: " + l.result.fix
	}
	fmt.Fprintf(v.w, "%s%s: %s\n", prefix, l.flatName(), text)
	for _, m := range l.result.more {
		fmt.Fprintf(v.w, "      %-6s%s\n", m[0], m[1])
	}
}

func seconds(d time.Duration) string { return fmt.Sprintf("%.1fs", d.Seconds()) }

type decision struct {
	name        string
	description string
	// rows are the llm rows a call tries: every row, or the one --set pins.
	rows []*spec.DecisionLLM
}

func decisionSteps(f *spec.File, prefix string) []decision {
	var out []decision
	for _, s := range f.Steps {
		if s.Kind == spec.KindDecisionModel {
			m := s.DecisionModel.Model
			d := decision{name: prefix + s.Name, description: s.Description}
			for _, i := range m.Rows() {
				d.rows = append(d.rows, m.LLM[i])
			}
			out = append(out, d)
		}
		if s.Child != nil {
			out = append(out, decisionSteps(s.Child, prefix+s.Name+"/")...)
		}
	}
	return out
}

// loadAll loads the looprail at path and every looprail it runs.
func loadAll(path string) (*spec.File, error) {
	f, err := spec.Load(path)
	if err == nil {
		err = f.LoadRuns(".")
	}
	return f, err
}

// decisionReport checks that some llm row of a decision-model step has its
// key, and names the first such row: the one a run tries first that can
// answer.
func decisionReport(d decision) stepReport {
	r := stepReport{Step: d.name, Kind: spec.KindDecisionModel, Description: d.description, Env: []string{}}
	var missing []string
	for _, l := range d.rows {
		b, ok := l.Backend()
		if !ok {
			continue
		}
		if b.AuthEnv != "" && !slices.Contains(r.Env, b.AuthEnv) {
			r.Env = append(r.Env, b.AuthEnv)
		}
		if b.AuthEnv != "" && os.Getenv(b.AuthEnv) == "" {
			missing = append(missing, b.AuthEnv)
			continue
		}
		if !r.OK {
			r.OK, r.Provider, r.Model = true, l.Provider, l.Model
		}
	}
	if !r.OK {
		r.Error = "no llm row has its key: " + strings.Join(missing, ", ") + " not set"
	}
	return r
}

// checkConfig checks the person's config file, and the variables that
// outrank it, as a command that loads settings would, without moving the
// older files into it.
func checkConfig() configCheck {
	home, _ := os.UserHomeDir()
	f, err := userconfig.Load(home)
	if err == nil {
		err = userconfig.CheckEnvironment(userconfig.Environment{Getenv: os.Getenv})
	}
	c := configCheck{Path: f.Path, OK: err == nil, Managed: f.Managed}
	var cerr *userconfig.Error
	switch {
	case errors.As(err, &cerr):
		c.Error, c.Fix = cerr.Error(), cerr.Fix
	case err != nil:
		c.Error = err.Error()
	}
	return c
}

// configLine is doctor's line for the config file.
func configLine(c configCheck) *doctorLine {
	if !c.OK {
		return staticLine(sectionSetup, "config", doctorResult{state: doctorFailed, detail: c.Error, fix: c.Fix})
	}
	detail := userconfig.ShownPath
	if c.Managed {
		detail += ", managed and read-only"
	}
	return staticLine(sectionSetup, "config", doctorResult{state: doctorOK, detail: detail})
}
