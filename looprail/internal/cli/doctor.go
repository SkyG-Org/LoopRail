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
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/sys/unix"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/harness"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/term"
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

// doctorLogins is how to sign in to each built-in harness, by the first word
// of its command. Checked against the help of claude 2.1.332, codex-cli
// 0.172.0, grok 1.0.77, goose 1.60.2 and pi 1.5.2. pi's own sign-in, which
// asks for the provider, is its /login, typed in pi and not on its command
// line; pi auth login needs a provider doctor does not know.
var doctorLogins = map[string]string{
	"claude-agent-acp": "claude auth login",
	"codex-acp":        "codex login",
	"grok":             "grok login",
	"goose":            "goose configure",
	"pi-acp":           "run pi, then /login",
}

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
// "Checking with doctor" in docs/guide/agent-setup.md documents them, and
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
			"With no looprail, checks the built-in providers, such as claude-agent-acp, codex-acp, grok agent stdio and goose acp. A harness not installed is no failure; one that does not start is.",
			"A line per check with its fix; --verbose adds raw errors and logs. Says if nix and nix-shell are on PATH, never failing. Fails on a ~/.looprail/config.toml that does not parse or is not private.",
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
		flags:  func(fs *flag.FlagSet) { doctorFlags(fs, spec.Sets{}, io.Discard) },
		run:    func(c *call) int { return doctorAt(c.ctx, c.args, c.stdin, c.stdout, c.stderr) },
	})
}

// doctorFlags registers the flags of doctor on fs, its --sets going to
// sets, and returns --json, --verbose and what parses the --sets.
func doctorFlags(fs *flag.FlagSet, sets spec.Sets, stderr io.Writer) (asJSON, verbose *bool, parseSets func() error) {
	asJSON = fs.Bool("json", false, "print the report as JSON: the same checks as one object, with the harnesses, each named agent with its llm rows, the models a step could switch to, and nix")
	verbose = fs.Bool("verbose", false, "show under each check the harness's path, how long it took, its raw error and its own log lines; with --json the log lines go to stderr")
	return asJSON, verbose, setFlag(fs, sets, nil, stderr)
}

func doctorCmd(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	return doctorAt(ctx, args, nil, stdout, stderr)
}

// doctorAt checks the harnesses a looprail names, or with no looprail the
// known ones on PATH: it starts each, sends initialize, opens a session
// and applies the model as a step would. It needs no inputs and runs no
// step. A looprail of an older spec major gets the offer to update it when
// stdin and stdout are terminals.
func doctorAt(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := newFlags("doctor", stderr)
	sets := spec.Sets{}
	asJSON, verbose, parseSets := doctorFlags(fs, sets, stderr)
	args, err := pairSets(args)
	if err == nil {
		err = fs.Parse(args)
		if err != nil {
			err = errFlagsShown
		}
	}
	if err == nil {
		err = parseSets()
	}
	if err != nil {
		if !errors.Is(err, errFlagsShown) {
			fmt.Fprintf(stderr, "looprail: %v\n", err)
		}
		return 2
	}
	if fs.NArg() > 1 || fs.NArg() == 0 && len(sets) > 0 {
		fmt.Fprintln(stderr, "looprail: doctor takes one looprail file, or none to check the harnesses on PATH")
		return usageError(stderr, "doctor")
	}
	if !*asJSON {
		telemetry.Notice(stderr)
	}
	update.Start()
	r := doctorReport{Version: version, Steps: []stepReport{}, Agents: []namedAgentReport{}}
	var f *spec.File
	if fs.NArg() == 1 {
		path := fs.Arg(0)
		r.Looprail = path
		f, err = loadAll(path)
		hint := ""
		if err != nil {
			var updated bool
			updated, hint = newMigrateAsk(ctx, stdin, stdout, !*asJSON, !*asJSON).offer(path, path)
			if updated {
				f, err = loadAll(path)
				hint = ""
			}
		}
		if err != nil {
			fmt.Fprintf(stderr, "looprail: %s is not valid:\n%v\n%s", path, err, hint)
			return 2
		}
		if err := f.ApplySets(sets); err != nil {
			fmt.Fprintf(stderr, "looprail: %v\n", err)
			return 2
		}
	}
	var named []*namedUse
	var rows []*rowProbe
	if f != nil {
		named, rows = newRowChecker().plan(f)
	}
	var checks []*harnessCheck
	if *asJSON || f == nil {
		checks = harnessChecks(f, named)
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
	if !*asJSON {
		again := "looprail doctor --verbose"
		if f != nil {
			again += " " + r.Looprail
		}
		var lines []*doctorLine
		if f != nil {
			lines = append(namedLines(named, again, *verbose), decisionLines(f)...)
		} else {
			lines = append(harnessLines(checks, again, *verbose), providerLines(r.Providers, *verbose)...)
		}
		lines = append(lines, configLine(r.Config))
		if reports := installReports(processEnviron()); len(reports) > 0 {
			lines = append(lines, installLine(reports))
		}
		lines = append(lines, nixLines(r.Nix)...)
		view = newDoctorView(stdout, *verbose, again, cmp.Or(r.Looprail, "harnesses on PATH"), lines)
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
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		enc.Encode(r)
		if *verbose {
			printProbeLogs(stderr, probes)
		}
		printWarnings(stderr, warnings)
		return r.Exit
	}
	view.finish(updateLines(r))
	printWarnings(stdout, warnings)
	update.Notice(stderr)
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
// what it offers, once its probe is done.
type harnessCheck struct {
	probe  *doctorProbe
	report harnessReport
}

// harnessChecks plans a check of each known harness and each one the
// looprail names, in a step, a named agent's row or under [harnesses].
func harnessChecks(f *spec.File, named []*namedUse) []*harnessCheck {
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
			c.report.Error = fmt.Sprintf("%s is not on PATH", cmd[0])
		} else {
			c.probe = newProbe(strings.Join(cmd, " "), func(ctx context.Context, p *doctorProbe) {
				c.report = probeHarness(ctx, cmd, path, p)
			})
		}
		out = append(out, c)
	}
	return out
}

func probeHarness(ctx context.Context, cmd []string, path string, p *doctorProbe) harnessReport {
	h := harnessReport{Command: cmd, Models: []modelReport{}, Found: true, Path: path}
	ctx, cancel := context.WithTimeout(ctx, doctorWait)
	defer cancel()
	s, err := harness.Start(ctx, harness.Spec{Command: cmd, Stderr: &p.log})
	if err != nil {
		h.Error = err.Error()
		return h
	}
	h.OK, h.Name, h.Version, h.DefaultModel = true, s.Agent, s.Version, s.DefaultModel
	for _, m := range s.Models {
		h.Models = append(h.Models, modelReport{ID: m.ID, Name: m.Name})
	}
	p.setPhase("closing")
	s.Close()
	return h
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

// explainError turns a probe's raw error into a few words and the one
// command that fixes it, or no command when doctor knows none. bin is the
// first word of the harness's command, and again the doctor command that
// shows the raw error and the harness's log. Of a JSON-RPC error it does not
// know it keeps the message, and from any other error it cuts the JSON, so
// the line never shows raw JSON. --json keeps every error raw.
func explainError(bin, raw, again string) (msg, fix string) {
	switch {
	case strings.Contains(raw, "is not on PATH"), strings.Contains(raw, exec.ErrNotFound.Error()):
		return "not installed", ""
	case strings.Contains(raw, context.DeadlineExceeded.Error()):
		return fmt.Sprintf("no answer within %v", doctorWait), again
	}
	if m := configValueNotFound.FindStringSubmatch(raw); m != nil {
		fix := "set " + m[1]
		if bin == "goose" {
			fix = doctorLogins["goose"]
		}
		return fmt.Sprintf("no provider set (%s is unset)", m[1]), fix
	}
	e, ok := jsonRPCError(raw)
	// -32000 is ACP's auth_required. A harness can also give the bare text.
	if strings.Contains(strings.ToLower(raw), "authentication required") ||
		ok && (e.Code == -32000 || strings.Contains(strings.ToLower(e.Message), "authentication")) {
		fix := doctorLogins[bin]
		if fix == "" && bin != "" {
			fix = "sign in to " + filepath.Base(bin)
		}
		return "not signed in", fix
	}
	if ok {
		return cmp.Or(strings.ToLower(e.Message), fmt.Sprintf("error %d", e.Code)), again
	}
	// Any other JSON the error carries is cut from the line: --verbose
	// shows it raw.
	if text, cut := withoutJSON(raw); cut {
		return cmp.Or(text, "error"), again
	}
	return raw, ""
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

// failure is a failed line's result for a probe's raw error.
func failure(bin, raw, again string) doctorResult {
	msg, fix := explainError(bin, raw, again)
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
		l := &doctorLine{name: strings.Join(c.report.Command, " ")}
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
				r = failure(h.Command[0], h.Error, again)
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
			out = append(out, staticLine("key "+p.Name, r))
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
		out = append(out, staticLine("keys set", doctorResult{state: doctorOK, detail: strings.Join(set, ", ")}))
	}
	if len(unset) > 0 {
		out = append(out, staticLine("keys not set", doctorResult{state: doctorSkipped, detail: strings.Join(unset, ", ") + " (decision-model providers)"}))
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
		out = append(out, staticLine(t.Tool, r))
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
			r = failure("", s.Error, "")
		}
		out = append(out, staticLine("step "+s.Step, r))
	}
	return out
}

// updateLines says a newer release is out, when the update check knows one
// is. A current build gets none, and it never fails doctor.
func updateLines(r doctorReport) []*doctorLine {
	if r.Outdated == nil || !*r.Outdated {
		return nil
	}
	text := update.Status{Version: r.Version, Latest: r.Latest, Outdated: true}.Text()
	return []*doctorLine{staticLine("looprail", doctorResult{state: doctorNews, detail: text})}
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

// doctorResult is a line's result.
type doctorResult struct {
	state  doctorState
	detail string
	// brief, when set, is a shorter detail the live view shows instead.
	brief string
	fix   string
	// more is what --verbose shows under the line, label and text.
	more [][2]string
}

// doctorLine is one line of doctor's checklist. It waits for its probes,
// then resolve gives its result.
type doctorLine struct {
	// indent nests it under the line before, on a live terminal only.
	indent int
	name   string
	// flat is its name where lines are not nested, as when piped; name when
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

	result  *doctorResult
	printed bool
}

func staticLine(name string, r doctorResult) *doctorLine {
	return &doctorLine{name: name, resolve: func() doctorResult { return r }}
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

// took is how long the line's probes ran, or 0 for a line with none.
func (l *doctorLine) took() time.Duration {
	var d time.Duration
	for _, p := range l.probes {
		d = max(d, p.took())
	}
	return d
}

// doctorView prints doctor's checklist. On a terminal, unless NO_COLOR is
// set, every line shows from the start and resolves in place. Otherwise
// each line prints once, in ASCII, when its probes end, with the ok, FAIL
// and - prefixes grep reads.
type doctorView struct {
	w       io.Writer
	live    bool
	verbose bool
	width   int
	again   string
	subject string
	lines   []*doctorLine
	run     *probeRun
	// drawn is how many lines of the live frame are on the screen.
	drawn int
}

const (
	doctorTick = 80 * time.Millisecond
	// doctorModels is how many of its models a harness's line names on a
	// live terminal.
	doctorModels  = 8
	doctorSpinner = "⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏"
)

func newDoctorView(w io.Writer, verbose bool, again, subject string, lines []*doctorLine) *doctorView {
	v := &doctorView{w: w, verbose: verbose, again: again, subject: subject, lines: lines}
	v.fitScreen(screenSize(w))
	return v
}

// screenSize is the size of the terminal w writes to, or 0 by 0 when it
// writes to none.
func screenSize(w io.Writer) (cols, rows int) {
	f, ok := w.(*os.File)
	if !ok || !term.IsTerminal(f) {
		return 0, 0
	}
	ws, err := unix.IoctlGetWinsize(int(f.Fd()), unix.TIOCGWINSZ)
	if err != nil {
		return 0, 0
	}
	return int(ws.Col), int(ws.Row)
}

// fitScreen makes the view live on a screen of cols by rows, unless NO_COLOR
// is set. The frame is redrawn by moving up over it, so it must fit the
// screen, each line on one row; otherwise the view stays plain.
func (v *doctorView) fitScreen(cols, rows int) {
	if os.Getenv("NO_COLOR") == "" && cols > 20 && len(v.lines)+3 < rows {
		v.live, v.width = true, cols
	}
}

// follow shows the lines until every probe has ended.
func (v *doctorView) follow(run *probeRun) {
	v.run = run
	if !v.live {
		fmt.Fprintf(v.w, "looprail %s, %s\n\n", version, v.subject)
		for {
			last := false
			select {
			case <-run.all:
				last = true
			default:
			}
			for _, l := range v.lines {
				if !l.printed && l.ready() {
					l.printed = true
					v.printPlain(l)
				}
			}
			if last {
				return
			}
			select {
			case <-run.changed:
			case <-run.all:
			}
		}
	}
	fmt.Fprint(v.w, "\x1b[?25l")
	defer fmt.Fprint(v.w, "\x1b[?25h")
	tick := time.NewTicker(doctorTick)
	defer tick.Stop()
	for {
		select {
		case <-run.all:
			return
		default:
		}
		v.frame()
		select {
		case <-tick.C:
		case <-run.all:
		}
	}
}

// frame draws the live lines over the last frame, each cut to the width.
func (v *doctorView) frame() {
	var b strings.Builder
	if v.drawn > 0 {
		fmt.Fprintf(&b, "\x1b[%dF", v.drawn)
	}
	elapsed := time.Since(v.run.start)
	done := 0
	for _, p := range v.run.probes {
		if p.finished() {
			done++
		}
	}
	rows := []string{
		v.fit([]seg{{bold, "looprail " + version}, {dim, " · " + v.subject}}, fmt.Sprintf("%d/%d probes · %s", done, len(v.run.probes), seconds(elapsed)), v.width, true),
		"",
	}
	frame := int(elapsed / doctorTick)
	for _, l := range v.lines {
		if l.ready() {
			rows = append(rows, v.liveLine(l, true))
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
		spin := []rune(doctorSpinner)[frame%utf8.RuneCountInString(doctorSpinner)]
		segs := []seg{{"", strings.Repeat(" ", 2+l.indent)}, {cyan, string(spin)}, {"", " " + v.pad(l)}, {dim, status + "…"}}
		rows = append(rows, v.fit(segs, seconds(elapsed), v.width, true))
	}
	for _, row := range rows {
		b.WriteString("\x1b[2K" + row + "\n")
	}
	v.drawn = len(rows)
	io.WriteString(v.w, b.String())
}

// finish prints what is left once every probe has ended: on a terminal the
// whole checklist in its final state, then the tail lines and the summary.
func (v *doctorView) finish(tail []*doctorLine) {
	parallel, sequential := v.run.times()
	if !v.live {
		for _, l := range tail {
			l.ready()
			v.printPlain(l)
		}
		counts := v.counts()
		text := strings.Join(counts, ", ")
		if len(v.run.probes) > 0 {
			text += fmt.Sprintf("; the probes took %s at once, %s one after another", seconds(parallel), seconds(sequential))
		}
		fmt.Fprintf(v.w, "\n%s\n", text)
		v.printHint()
		return
	}
	var b strings.Builder
	if v.drawn > 0 {
		fmt.Fprintf(&b, "\x1b[%dF\x1b[J", v.drawn)
	}
	b.WriteString(v.fit([]seg{{bold, "looprail " + version}, {dim, " · " + v.subject}}, fmt.Sprintf("%d probes · %s", len(v.run.probes), seconds(parallel)), v.width, false) + "\n\n")
	for _, l := range append(slices.Clone(v.lines), tail...) {
		l.ready()
		b.WriteString(v.liveLine(l, false) + "\n")
		for _, m := range l.result.more {
			fmt.Fprintf(&b, "%s%s%-6s%s%s\n", strings.Repeat(" ", 4+l.indent), dim, m[0], reset, m[1])
		}
	}
	mark, color := "✓", green
	if v.failed() {
		mark, color = "✗", red
	}
	right := ""
	if len(v.run.probes) > 0 {
		right = fmt.Sprintf("%s at once, not %s one after another", seconds(parallel), seconds(sequential))
	}
	b.WriteString("\n" + v.fit([]seg{{color, mark}, {"", " " + strings.Join(v.counts(), " · ")}}, right, v.width, false) + "\n")
	io.WriteString(v.w, b.String())
	v.printHint()
}

// printHint points at --verbose when a line failed without it.
func (v *doctorView) printHint() {
	if v.failed() && !v.verbose {
		fmt.Fprintf(v.w, "Raw errors and harness logs: %s\n", v.again)
	}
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

// liveLine is a resolved line on a terminal, cut to the width when cut is
// set, as a frame redrawn in place needs.
func (v *doctorView) liveLine(l *doctorLine, cut bool) string {
	r := l.result
	marks := map[doctorState]seg{doctorOK: {green, "✓"}, doctorFailed: {red, "✗"}, doctorSkipped: {dim, "○"}, doctorNews: {cyan, "↑"}}
	segs := []seg{{"", strings.Repeat(" ", 2+l.indent)}, marks[r.state], {"", " " + v.pad(l)}}
	detail := cmp.Or(r.brief, r.detail)
	switch r.state {
	case doctorFailed:
		segs = append(segs, seg{red, detail})
		if r.fix != "" && (!v.verbose || r.fix != v.again) {
			segs = append(segs, seg{dim, " → "}, seg{cyan, r.fix})
		}
	case doctorSkipped:
		segs = append(segs, seg{dim, detail})
	default:
		segs = append(segs, seg{"", detail})
	}
	right := ""
	if len(l.probes) > 0 {
		right = seconds(l.took())
	}
	return v.fit(segs, right, v.width, cut)
}

// pad pads a line's name so the details of all lines start in one column.
func (v *doctorView) pad(l *doctorLine) string {
	w := 0
	for _, o := range v.lines {
		w = max(w, o.indent+utf8.RuneCountInString(o.name))
	}
	w = min(w, 32) - l.indent
	return fmt.Sprintf("%-*s  ", w, l.name)
}

// seg is a run of text in one color.
type seg struct{ color, text string }

// fit paints segs, cut to width when cut is set, with right at the right
// edge when it fits.
func (v *doctorView) fit(segs []seg, right string, width int, cut bool) string {
	var b strings.Builder
	n := 0
	for _, s := range segs {
		text := s.text
		if left := width - 1 - n; cut && utf8.RuneCountInString(text) > left {
			text = string([]rune(text)[:max(left, 0)])
		}
		n += utf8.RuneCountInString(text)
		if s.color != "" && text != "" {
			text = s.color + text + reset
		}
		b.WriteString(text)
	}
	if gap := width - 1 - n - utf8.RuneCountInString(right); right != "" && gap > 0 {
		b.WriteString(strings.Repeat(" ", gap) + dim + right + reset)
	}
	return b.String()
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

// checkConfig checks the person's config file as a command that loads
// settings would, without moving the older files into it.
func checkConfig() configCheck {
	home, _ := os.UserHomeDir()
	f, err := userconfig.Load(home)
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
		return staticLine("config", doctorResult{state: doctorFailed, detail: c.Error, fix: c.Fix})
	}
	detail := userconfig.ShownPath
	if c.Managed {
		detail += " · managed, read-only"
	}
	return staticLine("config", doctorResult{state: doctorOK, detail: detail})
}
