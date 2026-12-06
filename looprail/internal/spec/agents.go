package spec

import (
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/harness"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/tmpl"
)

func badName(name string) bool {
	return name == "" || strings.ContainsAny(name, `"{}`)
}

func (v *validator) namedAgents() {
	for _, name := range sortedKeys(v.f.Harnesses) {
		field := "harnesses." + tmpl.QuoteName(name)
		if badName(name) {
			v.add(field, ruleHarnessesName)
		}
		h := v.f.Harnesses[name]
		if len(h.Command) == 0 {
			v.add(field+".command", ruleHarnessesCommand, "is required; name the harness and its arguments")
		}
		for i, arg := range h.Command {
			if arg == "" {
				v.add(fmt.Sprintf("%s.command[%d]", field, i), ruleHarnessesCommand, "is empty")
			}
		}
	}
	for _, name := range sortedKeys(v.f.NamedAgents) {
		a := v.f.NamedAgents[name]
		field := "agents." + tmpl.QuoteName(name)
		if badName(name) {
			v.add(field, ruleAgentsName)
		}
		switch {
		case a.Lifetime == "":
			v.add(field+".lifetime", ruleAgentsLifetime, "is required; use step, item or run")
		case !slices.Contains(Lifetimes, a.Lifetime):
			v.add(field+".lifetime", ruleAgentsLifetime, fmt.Sprintf("%q is not a lifetime; use step, item or run", a.Lifetime))
		}
		if len(a.LLM) == 0 {
			v.add(field+".llm", ruleAgentsLLMEmpty)
		}
		for i, l := range a.LLM {
			v.llm(fmt.Sprintf("%s.llm[%d]", field, i), l)
		}
	}
}

func (v *validator) llm(field string, l *LLM) {
	if l.Provider == "" && l.Command == nil {
		v.add(field, ruleLLMHarness)
	}
	if l.Command != nil && len(l.Command) == 0 {
		v.add(field+".command", ruleCommandNone)
	}
	for i, arg := range l.Command {
		if arg == "" {
			v.add(fmt.Sprintf("%s.command[%d]", field, i), ruleCommandEmpty)
		}
	}
	_, extra := v.f.Harnesses[l.Provider]
	if l.Provider != "" && l.Command == nil && !extra && !slices.Contains(ACPProviders, l.Provider) {
		if slices.Contains(RemovedProviders, l.Provider) {
			v.add(field+".provider", ruleLLMProviderRemoved, l.Provider)
		} else {
			v.add(field+".provider", ruleLLMProvider, l.Provider, strings.Join(OfferedProviders, ", "))
		}
	}
	if l.Endpoint != nil {
		v.add(field+".endpoint", ruleLLMFieldRemoved, "endpoint")
	}
	if l.AuthEnv != nil {
		v.add(field+".auth_env", ruleLLMFieldRemoved, "auth_env")
	}
	if harness.IsClaude(l.Provider, l.Command) {
		var unknown *harness.UnknownFamilyError
		if _, err := harness.ParseClaudeModel(l.Model); errors.As(err, &unknown) {
			v.add(field+".model", ruleLLMClaudeFamily, l.Model, unknown.Family, strings.Join(harness.ClaudeFamilies, ", "))
		}
	}
	for _, k := range sortedKeys(l.Config) {
		switch l.Config[k].(type) {
		case string, int64, float64, bool:
		default:
			v.add(field+".config."+tmpl.QuoteName(k), ruleLLMConfig)
		}
	}
}

// agent checks a step's, an override's or the operator's agent, and records
// the named agent it uses. An agent is a name and nothing else: the fields of
// an inline agent are gone.
func (v *validator) agent(field string, a *Agent) {
	if a.Lifetime != "" {
		v.add(field+".lifetime", ruleAgentLifetime)
	}
	removed := false
	for _, f := range []struct {
		key string
		set bool
	}{{"provider", a.Provider != nil}, {"command", a.Command != nil}, {"model", a.Model != nil}} {
		if f.set {
			removed = true
			v.add(field+"."+f.key, ruleAgentFieldRemoved, f.key)
		}
	}
	switch {
	case a.Name != "":
		v.f.named[a.Name] = true
		if v.f.NamedAgent(a.Name) == nil {
			v.add(field+".name", ruleAgentNameMissing, a.Name)
		}
	case !removed:
		v.add(field+".name", ruleAgentNameRequired)
	}
}

// unused reports the named agents and decision models no step names. A file
// that runs other looprails leaves this to LoadRuns, since their steps may
// name them.
func (v *validator) unused() {
	if v.f.runsLooprails() {
		return
	}
	for _, name := range sortedKeys(v.f.NamedAgents) {
		if !v.f.named[name] {
			v.add("agents."+tmpl.QuoteName(name), ruleAgentsUnused, name)
		}
	}
	v.errs = append(v.errs, v.f.unusedDecisionModels(v.f.namedModels)...)
}

// sessions reports two steps that share the session of an item or run
// agent, may run apart, and want a different cwd or env.
func (v *validator) sessions() {
	var shared []*Step
	for _, s := range v.f.Steps {
		if isAgent(s) && s.Agent != nil && s.Agent.Name != "" {
			if a := v.f.NamedAgent(s.Agent.Name); a != nil && a.Reusable() {
				shared = append(shared, s)
			}
		}
	}
	for i, a := range shared {
		for _, b := range shared[i+1:] {
			if a.Agent.Name != b.Agent.Name || v.upstream[a.Name][b.Name] || v.upstream[b.Name][a.Name] {
				continue
			}
			literal := !strings.Contains(a.Cwd, "{{") && !strings.Contains(b.Cwd, "{{")
			if literal && a.Cwd != b.Cwd {
				v.add(b.Field+".cwd", ruleLifetimeCwdEnv, a.Name, b.Name, a.Agent.Name, "cwd")
			}
			if !maps.Equal(a.Env, b.Env) {
				v.add(b.Field+".env", ruleLifetimeCwdEnv, a.Name, b.Name, a.Agent.Name, "env")
			}
		}
	}
}

func sameAgent(a, b *NamedAgent) bool {
	return a.Lifetime == b.Lifetime && reflect.DeepEqual(a.LLM, b.LLM)
}

// passedAgents are the named agents a looprail this one runs may name.
func (f *File) passedAgents() map[string]*NamedAgent {
	out := maps.Clone(f.inherited.agents)
	if out == nil {
		out = map[string]*NamedAgent{}
	}
	maps.Copy(out, f.NamedAgents)
	return out
}

// childAgents checks the named agents of the looprail step s runs against
// this file's, and the overrides that replace them.
func (f *File) childAgents(s *Step, child *File) Errors {
	var errs Errors
	for _, name := range sortedKeys(child.NamedAgents) {
		if a := f.NamedAgent(name); a != nil && !sameAgent(a, child.NamedAgents[name]) {
			errs = append(errs, at(s.Field+".looprail", ruleAgentsRedefine, s.Looprail, name))
		}
	}
	return errs
}

// names lists every named agent the steps of the file, and of the looprails
// it runs, name.
func (f *File) names() map[string]bool {
	out := maps.Clone(f.named)
	for _, s := range f.Steps {
		if s.Child != nil {
			maps.Copy(out, s.Child.names())
		}
	}
	return out
}

// NamesAgent reports that a step of the file, or of a looprail it runs,
// names the agent.
func (f *File) NamesAgent(name string) bool {
	return f.names()[name]
}

func (f *File) unusedAgents() Errors {
	var errs Errors
	used := f.names()
	for _, name := range sortedKeys(f.NamedAgents) {
		if !used[name] {
			errs = append(errs, at("agents."+tmpl.QuoteName(name), ruleAgentsUnused, name))
		}
	}
	return errs
}
