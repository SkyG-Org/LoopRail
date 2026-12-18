package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/harness"
	"github.com/SkyG-Org/Looprail/looprail/internal/harnessauth"
	"github.com/SkyG-Org/Looprail/looprail/internal/runner"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// namedAgentReport is a named agent of the file or of a looprail it runs,
// with each of its llm rows as --set pins it.
type namedAgentReport struct {
	Name     string      `json:"name"`
	Lifetime string      `json:"lifetime"`
	Steps    []string    `json:"steps"`
	LLM      []llmReport `json:"llm"`
	Row      *int        `json:"row,omitempty"`
	OK       bool        `json:"ok"`
	Error    string      `json:"error,omitempty"`
}

type llmReport struct {
	Index    int            `json:"index"`
	Provider string         `json:"provider,omitempty"`
	Model    string         `json:"model"`
	Pinned   string         `json:"pinned,omitempty"`
	Command  []string       `json:"command,omitempty"`
	Config   map[string]any `json:"config,omitempty"`
	Checked  bool           `json:"checked"`
	// OK is left out of a row that was not checked: it neither passed nor
	// failed.
	OK    *bool  `json:"ok,omitempty"`
	Error string `json:"error,omitempty"`
	Note  string `json:"note,omitempty"`
}

// namedUse is a step, or a looprail step's override, that names a named
// agent, with the env its session starts with and the file whose
// [harnesses] its rows resolve against.
type namedUse struct {
	step        string
	kind        string
	description string
	file        *spec.File
	agent       *spec.NamedAgent
	env         map[string]string
	// probes holds the probe of each row the session may try, by index;
	// fill sets rows, the result of each, and row, the one it starts on, or
	// -1.
	probes map[int]*rowProbe
	rows   map[int]rowResult
	row    int
}

// rowProbe starts one llm row under one env: every row and step that shares
// its harness, model, config and env shares it.
type rowProbe struct {
	probe *doctorProbe
	// command is the harness the row resolves to, or nil when it resolves
	// to none.
	command []string
	result  rowResult
}

// rowResult is one llm row checked under one env: the command it started.
type rowResult struct {
	command []string
	err     error
}

func namedUses(f *spec.File, prefix string) []*namedUse {
	var out []*namedUse
	for _, s := range f.Steps {
		if runner.IsAgentStep(s) && s.Agent.Name != "" {
			if a := f.NamedAgent(s.Agent.Name); a != nil {
				out = append(out, &namedUse{step: prefix + s.Name, kind: s.Kind, description: s.Description, file: f, agent: a, env: s.Env})
			}
		}
		if s.Child == nil {
			continue
		}
		out = append(out, namedUses(s.Child, prefix+s.Name+"/")...)
		for i, o := range s.Override {
			if o.Agent == nil || o.Agent.Name == "" {
				continue
			}
			a := s.Child.NamedAgent(o.Agent.Name)
			if a == nil {
				continue
			}
			var envs []map[string]string
			for _, cs := range s.Child.Steps {
				if runner.IsAgentStep(cs) && !slices.ContainsFunc(envs, func(e map[string]string) bool { return maps.Equal(e, cs.Env) }) {
					envs = append(envs, cs.Env)
					out = append(out, &namedUse{step: fmt.Sprintf("%s%s.override[%d]", prefix, s.Field, i), kind: "override", file: s.Child, agent: a, env: cs.Env})
				}
			}
		}
	}
	return out
}

// rowChecker checks llm rows, each harness, model, config and env once
// however many rows and steps share them.
type rowChecker struct {
	probe func(context.Context, *namedUse, spec.LLM, *doctorProbe) rowResult
}

// newRowChecker checks each row as a run starts it, noting what it found
// of the harness's sign-in in records.
func newRowChecker(records harnessauth.Store) rowChecker {
	return rowChecker{probe: func(ctx context.Context, u *namedUse, row spec.LLM, p *doctorProbe) rowResult {
		return doctorRow(ctx, u, row, p, records)
	}}
}

// named checks the rows of every named agent f's steps use, all at once.
func (rc rowChecker) named(ctx context.Context, f *spec.File) []*namedUse {
	uses, rows := rc.plan(f)
	probes := []*doctorProbe{}
	for _, rp := range rows {
		probes = append(probes, rp.probe)
	}
	<-startProbes(ctx, probes).all
	for _, u := range uses {
		u.fill()
	}
	return uses
}

// plan lists the uses of named agents in f, and the probes their rows need,
// one for each harness, model, config and env.
func (rc rowChecker) plan(f *spec.File) ([]*namedUse, []*rowProbe) {
	uses := namedUses(f, "")
	byKey := map[string]*rowProbe{}
	var out []*rowProbe
	for _, u := range uses {
		u.probes, u.row = map[int]*rowProbe{}, -1
		for _, i := range u.agent.Rows() {
			if i < 0 || i >= len(u.agent.LLM) {
				continue
			}
			row := u.agent.Row(i)
			harnesses := harnessMap(u.file)
			key, _ := json.Marshal([]any{row, harnesses, u.env})
			rp := byKey[string(key)]
			if rp == nil {
				rp = &rowProbe{}
				rp.command, _ = harness.ResolveCommand(row.Provider, row.Command, harnesses)
				rp.probe = newProbe(fmt.Sprintf("agent %s llm[%d]", u.agent.Name, i), func(ctx context.Context, p *doctorProbe) {
					rp.result = rc.probe(ctx, u, row, p)
				})
				byKey[string(key)] = rp
				out = append(out, rp)
			}
			u.probes[i] = rp
		}
	}
	return uses, out
}

// fill sets the result of each of the use's rows, and the row it starts on,
// once their probes are done.
func (u *namedUse) fill() {
	u.rows, u.row = map[int]rowResult{}, -1
	for _, i := range u.agent.Rows() {
		rp, ok := u.probes[i]
		if !ok {
			continue
		}
		u.rows[i] = rp.result
		if rp.result.err == nil && u.row < 0 {
			u.row = i
		}
	}
}

// rowProbes are the probes of the uses' row i, each once.
func rowProbes(uses []*namedUse, i int) []*rowProbe {
	var out []*rowProbe
	for _, u := range uses {
		if rp, ok := u.probes[i]; ok && !slices.Contains(out, rp) {
			out = append(out, rp)
		}
	}
	return out
}

func harnessMap(f *spec.File) map[string][]string {
	out := map[string][]string{}
	for name, h := range f.Harnesses {
		out[name] = h.Command
	}
	return out
}

// doctorRow starts an llm row's harness with its model, config and env, as
// a run does, with its output in the probe's log, notes in records whether
// it took a session, and returns the command it started.
func doctorRow(ctx context.Context, u *namedUse, row spec.LLM, p *doctorProbe, records harnessauth.Store) rowResult {
	command, err := harness.ResolveCommand(row.Provider, row.Command, harnessMap(u.file))
	if err != nil {
		return rowResult{err: err}
	}
	model, env := row.Model, map[string]string(nil)
	if harness.IsClaude(row.Provider, row.Command) {
		m, err := harness.ParseClaudeModel(model)
		if err != nil {
			return rowResult{command: command, err: err}
		}
		model, env = m.Alias, m.Env()
	}
	config := map[string]string{}
	for k, v := range row.Config {
		config[k] = fmt.Sprint(v)
	}
	ctx, cancel := context.WithTimeout(ctx, doctorWait)
	defer cancel()
	s, err := harness.Start(ctx, harness.Spec{
		Command: command, Model: model, Config: config, Stderr: &p.log,
		Env: harness.MergeEnv(harness.MergeEnv(os.Environ(), env), u.env),
	})
	noteSignIn(records, command, s, err)
	if err != nil {
		return rowResult{command: command, err: fmt.Errorf("%s: %w", command[0], err)}
	}
	p.setPhase("closing")
	return rowResult{command: command, err: s.Close()}
}

// err says why no row of the use's agent started, or is nil.
func (u *namedUse) err() error {
	if u.row >= 0 {
		return nil
	}
	var errs []string
	for _, i := range u.agent.Rows() {
		r, ok := u.rows[i]
		if !ok {
			errs = append(errs, fmt.Sprintf("llm[%d]: the agent has no such row", i))
			continue
		}
		errs = append(errs, fmt.Sprintf("llm[%d]: %v", i, r.err))
	}
	return fmt.Errorf("agent %s: no llm row started: %s", u.agent.Name, strings.Join(errs, "; "))
}

func namedReports(uses []*namedUse) []stepReport {
	out := []stepReport{}
	for _, u := range uses {
		s := stepReport{
			Step: u.step, Kind: u.kind, Description: u.description, Agent: u.agent.Name,
			Env: slices.Sorted(maps.Keys(u.env)), OK: u.row >= 0,
		}
		if s.Env == nil {
			s.Env = []string{}
		}
		if err := u.err(); err != nil {
			s.Error = err.Error()
		} else {
			row, llm := u.row, u.agent.Row(u.row)
			s.LLM, s.Command, s.Model, s.Provider, s.Pinned = &row, u.rows[row].command, llm.Model, llm.Provider, pinnedVersion(llm, u.env)
		}
		out = append(out, s)
	}
	return out
}

// namedAgentReports gives one entry per named agent the steps name, by
// name. A row is ok when it started for every step that tries it, and the
// agent when each of its steps started a row.
func namedAgentReports(uses []*namedUse) []namedAgentReport {
	byName := map[string][]*namedUse{}
	for _, u := range uses {
		byName[u.agent.Name] = append(byName[u.agent.Name], u)
	}
	out := []namedAgentReport{}
	for _, name := range slices.Sorted(maps.Keys(byName)) {
		group := byName[name]
		a := group[0].agent
		r := namedAgentReport{Name: name, Lifetime: a.Lifetime, Steps: []string{}, LLM: []llmReport{}, OK: true}
		for _, u := range group {
			r.Steps = append(r.Steps, u.step)
			if err := u.err(); err != nil && r.OK {
				r.OK, r.Error = false, err.Error()
			}
		}
		if row := group[0].row; r.OK && row >= 0 {
			r.Row = &row
		}
		for i := range a.LLM {
			r.LLM = append(r.LLM, llmRowReport(group, i))
		}
		out = append(out, r)
	}
	return out
}

func llmRowReport(group []*namedUse, i int) llmReport {
	row := group[0].agent.Row(i)
	r := llmReport{
		Index: i, Provider: row.Provider, Model: row.Model, Pinned: pinnedVersion(row, group[0].env),
		Command: row.Command, Config: row.Config,
	}
	passed := true
	for _, u := range group {
		res, ok := u.rows[i]
		if !ok {
			continue
		}
		if !r.Checked {
			r.Checked = true
			if res.command != nil {
				r.Command = res.command
			}
		}
		if res.err != nil && passed {
			passed, r.Error = false, res.err.Error()
		}
	}
	if r.Checked {
		r.OK = &passed
	}
	if a := group[0].agent; !r.Checked && a.Set != nil && a.Set.LLM != nil {
		r.Note = fmt.Sprintf("--set %s%s llm=%d pins another row", spec.AgentPrefix, a.Name, *a.Set.LLM)
	}
	return r
}

// pinnedVersion is the Claude model version a claude-agent-acp row runs on,
// or "" when nothing pins its alias.
func pinnedVersion(row spec.LLM, env map[string]string) string {
	if !harness.IsClaude(row.Provider, row.Command) {
		return ""
	}
	m, err := harness.ParseClaudeModel(row.Model)
	if err != nil {
		return ""
	}
	return m.Pinned(env)
}

// namedLines are a line for each named agent, the row its first step starts
// on, with a line for each of its llm rows under it, then a line for each
// step that names an agent, with the row it starts on. A row line resolves
// when its own probes end, an agent's or a step's when all its rows have.
func namedLines(uses []*namedUse, again string, verbose bool) []*doctorLine {
	byName := map[string][]*namedUse{}
	for _, u := range uses {
		byName[u.agent.Name] = append(byName[u.agent.Name], u)
	}
	var out []*doctorLine
	for _, name := range slices.Sorted(maps.Keys(byName)) {
		group := byName[name]
		a := group[0].agent
		var all []*doctorProbe
		for i := range a.LLM {
			for _, rp := range rowProbes(group, i) {
				all = append(all, rp.probe)
			}
		}
		out = append(out, &doctorLine{section: sectionAgents, name: "agent " + name, probes: all, waiting: "waiting for its rows", sums: true, resolve: func() doctorResult {
			for _, u := range group {
				u.fill()
			}
			r := namedAgentReports(group)[0]
			info := fmt.Sprintf("lifetime %s, steps %s", r.Lifetime, strings.Join(r.Steps, ", "))
			if !r.OK {
				return doctorResult{state: doctorFailed, detail: "no llm row starts (" + info + ")"}
			}
			return doctorResult{state: doctorOK, detail: fmt.Sprintf("starts on llm[%d] (%s)", *r.Row, info)}
		}})
		for i := range a.LLM {
			out = append(out, rowLine(group, i, again, verbose))
		}
	}
	for _, u := range uses {
		var all []*doctorProbe
		for _, i := range slices.Sorted(maps.Keys(u.probes)) {
			if !slices.Contains(all, u.probes[i].probe) {
				all = append(all, u.probes[i].probe)
			}
		}
		out = append(out, &doctorLine{section: sectionSteps, name: "step " + u.step, probes: all, waiting: "waiting for its rows", sums: true, resolve: func() doctorResult {
			u.fill()
			if u.row < 0 {
				return doctorResult{state: doctorFailed, detail: fmt.Sprintf("agent %s: no llm row starts", u.agent.Name)}
			}
			return doctorResult{state: doctorOK, detail: fmt.Sprintf("agent %s llm[%d]: %s", u.agent.Name, u.row, rowText(u.agent.Row(u.row), u.rows[u.row], u.env))}
		}})
	}
	return out
}

// rowLine is the line of a named agent's row i: whether it started for each
// step that tries it, or the pin that keeps it from being tried.
func rowLine(group []*namedUse, i int, again string, verbose bool) *doctorLine {
	row := group[0].agent.Row(i)
	label := fmt.Sprintf("llm[%d] %s", i, row.Provider)
	if row.Provider == "" && len(row.Command) > 0 {
		label += filepath.Base(row.Command[0])
	}
	if row.Model != "" {
		label += " " + row.Model
	}
	rps := rowProbes(group, i)
	l := &doctorLine{section: sectionAgents, indent: 2, name: label, flat: "agent " + group[0].agent.Name + " " + label}
	if len(rps) == 0 {
		l.resolve = func() doctorResult {
			return doctorResult{state: doctorSkipped, detail: llmRowReport(group, i).Note}
		}
		return l
	}
	for _, rp := range rps {
		l.probes = append(l.probes, rp.probe)
	}
	l.resolve = func() doctorResult {
		var r *doctorResult
		var more [][2]string
		for _, rp := range rps {
			raw := ""
			if rp.result.err != nil {
				raw = rp.result.err.Error()
				if r == nil || r.state != doctorFailed {
					f := failure(rp.command, rp.result.err, again)
					r = &f
				}
			} else if r == nil {
				r = &doctorResult{state: doctorOK, detail: rowText(row, rp.result, group[0].env)}
			}
			if verbose {
				more = append(more, probeDetail(rp.probe, strings.Join(rp.command, " "), raw, r.detail)...)
			}
		}
		r.more = more
		return *r
	}
	return l
}

func rowText(row spec.LLM, r rowResult, env map[string]string) string {
	model := " (its default model)"
	if text := row.ModelText(env); text != "" {
		model = ", model " + text
	}
	return "harness " + r.command[0] + model
}
