package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/harness"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/catalog"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
)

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
// docs/cli.md documents them, and other programs read them.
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
	Note        string `json:"note,omitempty"`
}

// check is one harness, model and env, and the steps that start them.
type check struct {
	agent spec.StepAgent
	steps []spec.StepAgent
	err   error
}

// doctorCmd checks the harnesses a looprail names, or with no looprail the
// known ones on PATH: it starts each, sends initialize, opens a session
// and applies the model as a step would. It needs no inputs and runs no
// step.
func doctorCmd(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := newFlags("doctor", stderr)
	asJSON := fs.Bool("json", false, "print the report as JSON")
	sets := spec.Sets{}
	parseSets := setFlag(fs, sets, nil)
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
		fmt.Fprintln(stderr, "looprail: doctor takes one looprail file, or none to check the harnesses on PATH: looprail doctor [--json] [--set step model=M]... [looprail.toml]")
		return 2
	}
	if !*asJSON {
		telemetry.Notice(stderr)
	}
	r := doctorReport{Version: version, Steps: []stepReport{}, Agents: []namedAgentReport{}}
	var f *spec.File
	if fs.NArg() == 1 {
		path := fs.Arg(0)
		r.Looprail = path
		f, err = spec.Load(path)
		if err == nil {
			err = f.LoadRuns(".")
		}
		if err != nil {
			fmt.Fprintf(stderr, "looprail: %s is not valid:\n%v\n", path, err)
			return 2
		}
		if err := f.ApplySets(sets); err != nil {
			fmt.Fprintf(stderr, "looprail: %v\n", err)
			return 2
		}
	}
	var checks []*check
	var named []*namedUse
	if f != nil {
		checks = checkSteps(ctx, f, stderr)
		named = checkNamed(ctx, f, stderr)
		r.Steps = stepReports(f, checks, named)
		r.Agents = namedAgentReports(named)
	}
	r.Harnesses = []harnessReport{}
	if *asJSON || f == nil {
		r.Harnesses = harnessReports(ctx, f, named, stderr)
	}
	for _, p := range spec.Providers {
		r.Providers = append(r.Providers, providerReport{Name: p, Note: providerNote(p)})
	}
	r.Nix = nixToolReports()
	r.Exit = doctorExit(r)
	r.OK = r.Exit == 0
	var warnings []string
	if f != nil {
		warnings = deprecationWarnings(f)
	} else {
		warnings = projectWarnings(".")
	}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		enc.Encode(r)
		printWarnings(stderr, warnings)
		return r.Exit
	}
	if f != nil {
		printSteps(stdout, checks, named, r)
	} else {
		printHarnesses(stdout, r)
	}
	printNixTools(stdout, r.Nix)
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
		for _, w := range deprecationWarnings(f) {
			out = append(out, path+": "+w)
		}
	}
	return out
}

func providerNote(p string) string {
	return fmt.Sprintf("decision-model provider %s is not implemented", p)
}

// doctorExit is 1 when a step of the looprail fails, or, with no looprail,
// when a harness on PATH fails. A known harness that is not installed is
// no failure.
func doctorExit(r doctorReport) int {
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

func checkSteps(ctx context.Context, f *spec.File, stderr io.Writer) []*check {
	var out []*check
	for _, sa := range f.Agents() {
		i := slices.IndexFunc(out, func(c *check) bool { return c.agent.Same(sa) })
		if i < 0 {
			out = append(out, &check{agent: sa})
			i = len(out) - 1
		}
		out[i].steps = append(out[i].steps, sa)
	}
	for _, c := range out {
		c.err = doctorAgent(ctx, c.agent, stderr)
	}
	return out
}

func stepReports(f *spec.File, checks []*check, named []*namedUse) []stepReport {
	out := []stepReport{}
	for _, c := range checks {
		for _, sa := range c.steps {
			s := stepReport{
				Step: sa.Step, Kind: sa.Kind, Description: sa.Description, Command: sa.Agent.Command, Model: sa.Agent.Model,
				Env: slices.Sorted(maps.Keys(sa.Env)), OK: c.err == nil,
			}
			if s.Env == nil {
				s.Env = []string{}
			}
			if c.err != nil {
				s.Error = c.err.Error()
			}
			out = append(out, s)
		}
	}
	out = append(out, namedReports(named)...)
	for _, d := range decisionSteps(f, "") {
		out = append(out, stepReport{Step: d.name, Kind: spec.KindDecisionModel, Description: d.description, Provider: d.provider, Env: []string{}, Error: providerNote(d.provider)})
	}
	return out
}

func printSteps(w io.Writer, checks []*check, named []*namedUse, r doctorReport) {
	for _, c := range checks {
		var names []string
		for _, sa := range c.steps {
			names = append(names, sa.Step)
		}
		line := fmt.Sprintf("%s: harness %s%s", strings.Join(names, ", "), c.agent.Agent.Command[0], modelText(c.agent.Agent))
		if c.err != nil {
			fmt.Fprintf(w, "FAIL  %s: %v\n", line, c.err)
			continue
		}
		fmt.Fprintf(w, "ok    %s\n", line)
	}
	printNamed(w, named, r.Agents)
	for _, s := range r.Steps {
		if s.Kind == spec.KindDecisionModel {
			fmt.Fprintf(w, "FAIL  %s: %s\n", s.Step, s.Error)
		}
	}
}

func printHarnesses(w io.Writer, r doctorReport) {
	for _, h := range r.Harnesses {
		name := strings.Join(h.Command, " ")
		switch {
		case !h.Found:
			fmt.Fprintf(w, "-     %s: %s\n", name, h.Error)
		case !h.OK:
			fmt.Fprintf(w, "FAIL  %s: %s\n", name, h.Error)
		default:
			var ids []string
			for _, m := range h.Models {
				ids = append(ids, m.ID)
			}
			models := "no model option"
			if len(ids) > 0 {
				models = "models " + strings.Join(ids, ", ") + ", default " + h.DefaultModel
			}
			fmt.Fprintf(w, "ok    %s: %s %s, %s\n", name, h.Name, h.Version, models)
		}
	}
	for _, p := range r.Providers {
		if !p.Implemented {
			fmt.Fprintf(w, "-     %s\n", p.Note)
		}
	}
}

func printNixTools(w io.Writer, tools []nixToolReport) {
	for _, t := range tools {
		if t.Found {
			fmt.Fprintf(w, "ok    %s: %s\n", t.Tool, t.Path)
			continue
		}
		fmt.Fprintf(w, "-     %s: %s is not on PATH\n", t.Tool, t.Tool)
	}
}

func modelText(a spec.Agent) string {
	if a.Model == "" {
		return " (its default model)"
	}
	return ", model " + a.Model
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

// harnessReports starts each known harness and each one the looprail
// names, in a step, a named agent's row or under [harnesses], with no model
// and no env, and reports what it offers.
func harnessReports(ctx context.Context, f *spec.File, named []*namedUse, stderr io.Writer) []harnessReport {
	commands := knownHarnesses()
	add := func(cmd []string) {
		if len(cmd) > 0 && !slices.ContainsFunc(commands, func(c []string) bool { return slices.Equal(c, cmd) }) {
			commands = append(commands, cmd)
		}
	}
	if f != nil {
		for _, sa := range f.Agents() {
			add(sa.Agent.Command)
		}
		for _, u := range named {
			for _, i := range slices.Sorted(maps.Keys(u.rows)) {
				add(u.rows[i].command)
			}
		}
		for _, name := range slices.Sorted(maps.Keys(f.Harnesses)) {
			add(f.Harnesses[name].Command)
		}
	}
	out := []harnessReport{}
	for _, cmd := range commands {
		out = append(out, probe(ctx, cmd, stderr))
	}
	return out
}

func probe(ctx context.Context, cmd []string, stderr io.Writer) harnessReport {
	h := harnessReport{Command: cmd, Models: []modelReport{}}
	path, err := exec.LookPath(cmd[0])
	if err != nil {
		h.Error = fmt.Sprintf("%s is not on PATH", cmd[0])
		return h
	}
	h.Found, h.Path = true, path
	ctx, cancel := context.WithTimeout(ctx, doctorWait)
	defer cancel()
	s, err := harness.Start(ctx, harness.Spec{Command: cmd, Stderr: stderr})
	if err != nil {
		h.Error = err.Error()
		return h
	}
	defer s.Close()
	h.OK, h.Name, h.Version, h.DefaultModel = true, s.Agent, s.Version, s.DefaultModel
	for _, m := range s.Models {
		h.Models = append(h.Models, modelReport{ID: m.ID, Name: m.Name})
	}
	return h
}

func doctorAgent(ctx context.Context, sa spec.StepAgent, stderr io.Writer) error {
	ctx, cancel := context.WithTimeout(ctx, doctorWait)
	defer cancel()
	s, err := harness.Start(ctx, harness.Spec{
		Command: sa.Agent.Command, Model: sa.Agent.Model, Stderr: stderr,
		Env: harness.MergeEnv(os.Environ(), sa.Env),
	})
	if err != nil {
		return err
	}
	return s.Close()
}

type decision struct {
	name        string
	description string
	provider    string
}

func decisionSteps(f *spec.File, prefix string) []decision {
	var out []decision
	for _, s := range f.Steps {
		if s.Kind == spec.KindDecisionModel {
			out = append(out, decision{name: prefix + s.Name, description: s.Description, provider: s.DecisionProvider()})
		}
		if s.Child != nil {
			out = append(out, decisionSteps(s.Child, prefix+s.Name+"/")...)
		}
	}
	return out
}
