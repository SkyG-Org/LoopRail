package cli

import (
	"context"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/SkyG-Org/LoopRail/looprail/internal/agent/harness"
	"github.com/SkyG-Org/LoopRail/looprail/internal/spec"
)

// namedUse is a step that names a named agent, with the env its session
// starts with.
type namedUse struct {
	step        string
	kind        string
	description string
	file        *spec.File
	agent       *spec.NamedAgent
	env         map[string]string
}

// namedCheck is a named agent started as a run starts it, for the steps
// that name it with one env: its rows in order, until one starts.
type namedCheck struct {
	uses []namedUse
	// row is the index of the row that started, llm that row and command
	// its harness. note says why doctor did not start it.
	row     int
	llm     spec.LLM
	command []string
	note    string
	err     error
}

func namedUses(f *spec.File, prefix string) []namedUse {
	var out []namedUse
	for _, s := range f.Steps {
		agentStep := s.Kind == spec.KindAgent || s.Kind == spec.KindAgentGate
		if agentStep && s.Agent != nil && s.Agent.Name != "" {
			if a := f.NamedAgent(s.Agent.Name); a != nil {
				out = append(out, namedUse{step: prefix + s.Name, kind: s.Kind, description: s.Description, file: f, agent: a, env: s.Env})
			}
		}
		if s.Child != nil {
			out = append(out, namedUses(s.Child, prefix+s.Name+"/")...)
		}
	}
	return out
}

func checkNamed(ctx context.Context, f *spec.File, stderr io.Writer) []*namedCheck {
	var out []*namedCheck
	for _, u := range namedUses(f, "") {
		i := slices.IndexFunc(out, func(c *namedCheck) bool {
			return c.uses[0].agent.Name == u.agent.Name && maps.Equal(c.uses[0].env, u.env)
		})
		if i < 0 {
			out = append(out, &namedCheck{})
			i = len(out) - 1
		}
		out[i].uses = append(out[i].uses, u)
	}
	for _, c := range out {
		c.start(ctx, stderr)
	}
	return out
}

func (c *namedCheck) start(ctx context.Context, stderr io.Writer) {
	u := c.uses[0]
	var errs []string
	for _, i := range u.agent.Rows() {
		if i < 0 || i >= len(u.agent.LLM) {
			errs = append(errs, fmt.Sprintf("llm[%d]: the agent has no such row", i))
			continue
		}
		row := u.agent.Row(i)
		c.row, c.llm = i, row
		if len(row.Command) == 0 && slices.Contains(spec.HTTPProviders, row.Provider) {
			c.note = "looprail calls " + row.Provider + " itself, so doctor does not start it"
			return
		}
		command, err := doctorRow(ctx, u, row, stderr)
		if err == nil {
			c.command = command
			return
		}
		errs = append(errs, fmt.Sprintf("llm[%d]: %v", i, err))
	}
	c.row = -1
	c.err = fmt.Errorf("agent %s: no llm row started: %s", u.agent.Name, strings.Join(errs, "; "))
}

// doctorRow starts an llm row's harness with its model, config and env, as
// a run does, and returns the command it started.
func doctorRow(ctx context.Context, u namedUse, row spec.LLM, stderr io.Writer) ([]string, error) {
	commands := map[string][]string{}
	for name, h := range u.file.Harnesses {
		commands[name] = h.Command
	}
	command, err := harness.ResolveCommand(row.Provider, row.Command, commands)
	if err != nil {
		return nil, err
	}
	model, env := row.Model, map[string]string(nil)
	if harness.IsClaude(row.Provider, row.Command) {
		m, err := harness.ParseClaudeModel(model)
		if err != nil {
			return nil, err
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
		return nil, fmt.Errorf("%s: %w", command[0], err)
	}
	return command, s.Close()
}

func namedReports(checks []*namedCheck) []stepReport {
	out := []stepReport{}
	for _, c := range checks {
		for _, u := range c.uses {
			s := stepReport{
				Step: u.step, Kind: u.kind, Description: u.description, Agent: u.agent.Name, Command: c.command,
				Env: slices.Sorted(maps.Keys(u.env)), OK: c.err == nil,
			}
			if s.Env == nil {
				s.Env = []string{}
			}
			if c.err != nil {
				s.Error = c.err.Error()
			} else {
				row := c.row
				s.LLM, s.Model, s.Provider, s.Pinned = &row, c.llm.Model, c.llm.Provider, pinnedVersion(c.llm, u.env)
			}
			out = append(out, s)
		}
	}
	return out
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

func printNamed(w io.Writer, checks []*namedCheck) {
	for _, c := range checks {
		var names []string
		for _, u := range c.uses {
			names = append(names, u.step)
		}
		line := fmt.Sprintf("%s: agent %s", strings.Join(names, ", "), c.uses[0].agent.Name)
		switch {
		case c.err != nil:
			fmt.Fprintf(w, "FAIL  %s: %v\n", line, c.err)
		case c.note != "":
			fmt.Fprintf(w, "ok    %s llm[%d]: %s\n", line, c.row, c.note)
		default:
			model := " (its default model)"
			if text := c.llm.ModelText(c.uses[0].env); text != "" {
				model = ", model " + text
			}
			fmt.Fprintf(w, "ok    %s llm[%d]: harness %s%s\n", line, c.row, c.command[0], model)
		}
	}
}
