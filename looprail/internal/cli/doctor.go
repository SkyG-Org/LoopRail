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
	"github.com/SkyG-Org/Looprail/looprail/internal/systemone"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
	"github.com/SkyG-Org/Looprail/looprail/internal/update"
)

// doctorWait bounds how long one harness has to start and close.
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
	asJSON := fs.Bool("json", false, "print the report as JSON: the same checks as one object, with the harnesses, each named agent with its llm rows, the models a step could switch to, and nix")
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
		fmt.Fprintln(stderr, "looprail: doctor takes one looprail file, or none to check the harnesses on PATH: looprail doctor [--json] [--set @agent model=M]... [looprail.toml]")
		return 2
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
	if f != nil {
		named = checkNamed(ctx, f, stderr)
		r.Steps = stepReports(f, named)
		r.Agents = namedAgentReports(named)
	}
	r.Harnesses = []harnessReport{}
	if *asJSON || f == nil {
		r.Harnesses = harnessReports(ctx, f, named, stderr)
	}
	for _, p := range spec.Providers {
		r.Providers = append(r.Providers, providerReportOf(p))
	}
	r.Nix = nixToolReports()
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
		printWarnings(stderr, warnings)
		return r.Exit
	}
	if f != nil {
		printSteps(stdout, named, r)
	} else {
		printHarnesses(stdout, r)
	}
	printNixTools(stdout, r.Nix)
	printUpdate(stdout, r)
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

func stepReports(f *spec.File, named []*namedUse) []stepReport {
	out := namedReports(named)
	for _, d := range decisionSteps(f, "") {
		out = append(out, decisionReport(d))
	}
	return out
}

func printSteps(w io.Writer, named []*namedUse, r doctorReport) {
	printNamed(w, named, r.Agents)
	for _, s := range r.Steps {
		if s.Kind != spec.KindDecisionModel {
			continue
		}
		if s.OK {
			fmt.Fprintf(w, "ok    %s: %s %s\n", s.Step, s.Provider, s.Model)
		} else {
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
		if !p.KeySet {
			fmt.Fprintf(w, "-     %s\n", p.Note)
		}
	}
}

// printUpdate says a newer release is out, when the update check knows one
// is. A current build prints nothing, and it never fails doctor.
func printUpdate(w io.Writer, r doctorReport) {
	if r.Outdated != nil && *r.Outdated {
		fmt.Fprintf(w, "-     looprail: %s\n", update.Status{Version: r.Version, Latest: r.Latest, Outdated: true}.Text())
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
