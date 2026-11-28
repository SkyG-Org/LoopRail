package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/harness"
	"github.com/SkyG-Org/Looprail/looprail/internal/agent/httpagent"
	"github.com/SkyG-Org/Looprail/looprail/internal/runner"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// modelListed are the HTTP providers whose rows doctor checks against the
// models the provider lists.
var modelListed = []string{"openrouter", "commandcode"}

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
	Endpoint string         `json:"endpoint,omitempty"`
	AuthEnv  string         `json:"auth_env,omitempty"`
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
	// rows holds the result of each row the session may try, by index, and
	// row the one it starts on, or -1.
	rows map[int]rowResult
	row  int
}

// rowResult is one llm row checked under one env: the command it started,
// or note when doctor did not start it.
type rowResult struct {
	command []string
	note    string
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
	stderr io.Writer
	done   map[string]rowResult
	probe  func(context.Context, *namedUse, spec.LLM) rowResult
}

func checkNamed(ctx context.Context, f *spec.File, stderr io.Writer) []*namedUse {
	rc := rowChecker{stderr: stderr, done: map[string]rowResult{}}
	rc.probe = rc.start
	return rc.named(ctx, f)
}

func (rc rowChecker) named(ctx context.Context, f *spec.File) []*namedUse {
	uses := namedUses(f, "")
	for _, u := range uses {
		u.rows, u.row = map[int]rowResult{}, -1
		for _, i := range u.agent.Rows() {
			if i < 0 || i >= len(u.agent.LLM) {
				continue
			}
			r := rc.check(ctx, u, u.agent.Row(i))
			u.rows[i] = r
			if r.err == nil && u.row < 0 {
				u.row = i
			}
		}
	}
	return uses
}

func (rc rowChecker) check(ctx context.Context, u *namedUse, row spec.LLM) rowResult {
	key, _ := json.Marshal([]any{row, harnessMap(u.file), u.env})
	if r, ok := rc.done[string(key)]; ok {
		return r
	}
	r := rc.probe(ctx, u, row)
	rc.done[string(key)] = r
	return r
}

func (rc rowChecker) start(ctx context.Context, u *namedUse, row spec.LLM) rowResult {
	if len(row.Command) == 0 && slices.Contains(spec.HTTPProviders, row.Provider) {
		if !slices.Contains(modelListed, row.Provider) {
			return rowResult{note: "looprail calls " + row.Provider + " itself, so doctor does not start it"}
		}
		ctx, cancel := context.WithTimeout(ctx, doctorWait)
		defer cancel()
		env := harness.MergeEnv(os.Environ(), u.env)
		err := httpagent.CheckModel(ctx, httpagent.Spec{
			Provider: row.Provider, Model: row.Model, Endpoint: row.Endpoint, AuthEnv: row.AuthEnv,
			Getenv: func(name string) (string, bool) { return lookupEnv(env, name) },
		})
		if err != nil {
			return rowResult{err: fmt.Errorf("%s: %w", row.Provider, err)}
		}
		return rowResult{note: row.Provider + " lists the model"}
	}
	command, err := doctorRow(ctx, u, row, rc.stderr)
	return rowResult{command: command, err: err}
}

func harnessMap(f *spec.File) map[string][]string {
	out := map[string][]string{}
	for name, h := range f.Harnesses {
		out[name] = h.Command
	}
	return out
}

func lookupEnv(env []string, name string) (string, bool) {
	for _, kv := range slices.Backward(env) {
		if k, v, ok := strings.Cut(kv, "="); ok && k == name {
			return v, true
		}
	}
	return "", false
}

// doctorRow starts an llm row's harness with its model, config and env, as
// a run does, and returns the command it started.
func doctorRow(ctx context.Context, u *namedUse, row spec.LLM, stderr io.Writer) ([]string, error) {
	command, err := harness.ResolveCommand(row.Provider, row.Command, harnessMap(u.file))
	if err != nil {
		return nil, err
	}
	model, env := row.Model, map[string]string(nil)
	if harness.IsClaude(row.Provider, row.Command) {
		m, err := harness.ParseClaudeModel(model)
		if err != nil {
			return command, err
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
		Command: command, Model: model, Config: config, Stderr: stderr,
		Env: harness.MergeEnv(harness.MergeEnv(os.Environ(), env), u.env),
	})
	if err != nil {
		return command, fmt.Errorf("%s: %w", command[0], err)
	}
	return command, s.Close()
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
		Endpoint: row.Endpoint, AuthEnv: row.AuthEnv, Command: row.Command, Config: row.Config,
	}
	passed := true
	for _, u := range group {
		res, ok := u.rows[i]
		if !ok {
			continue
		}
		if !r.Checked {
			r.Checked, r.Note = true, res.note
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

// printNamed prints a line for each step that names an agent, with the row
// it starts on, then one for each named agent with the result of each row.
func printNamed(w io.Writer, uses []*namedUse, agents []namedAgentReport) {
	for _, u := range uses {
		line := fmt.Sprintf("%s: agent %s", u.step, u.agent.Name)
		if err := u.err(); err != nil {
			fmt.Fprintf(w, "FAIL  %s: %v\n", line, err)
			continue
		}
		fmt.Fprintf(w, "ok    %s llm[%d]: %s\n", line, u.row, rowText(u.agent.Row(u.row), u.rows[u.row], u.env))
	}
	for _, a := range agents {
		var rows []string
		for _, l := range a.LLM {
			switch {
			case !l.Checked:
				rows = append(rows, fmt.Sprintf("llm[%d] -: %s", l.Index, l.Note))
			case !*l.OK:
				rows = append(rows, fmt.Sprintf("llm[%d] FAIL: %s", l.Index, l.Error))
			default:
				rows = append(rows, fmt.Sprintf("llm[%d] ok", l.Index))
			}
		}
		status := "ok   "
		if !a.OK {
			status = "FAIL "
		}
		fmt.Fprintf(w, "%s agent %s (lifetime %s, steps %s): %s\n", status, a.Name, a.Lifetime, strings.Join(a.Steps, ", "), strings.Join(rows, "; "))
	}
}

func rowText(row spec.LLM, r rowResult, env map[string]string) string {
	model := " (its default model)"
	if text := row.ModelText(env); text != "" {
		model = ", model " + text
	}
	if r.note != "" {
		return row.Provider + model + ": " + r.note
	}
	return "harness " + r.command[0] + model
}
