package spec

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/harness"
)

type rawLimit struct {
	MaxParallel *Int `toml:"max_parallel"`
}

type rawLimits struct {
	Agent         map[string]rawLimit `toml:"agent"`
	Shell         *rawLimit           `toml:"shell"`
	Script        *rawLimit           `toml:"script"`
	DecisionModel map[string]rawLimit `toml:"decision-model"`
}

func (l rawLimits) resolve(errs Errors, custom map[string]*DecisionProvider) (map[string]int, Errors) {
	out := map[string]int{}
	add := func(key string, lim rawLimit) {
		field := "limits." + key + ".max_parallel"
		switch {
		case lim.MaxParallel == nil:
			errs = append(errs, at(field, ruleLimitNone))
		case *lim.MaxParallel < 1:
			errs = append(errs, at(field, ruleLimitLow, *lim.MaxParallel))
		default:
			out[key] = int(*lim.MaxParallel)
		}
	}
	for _, cmd := range sortedKeys(l.Agent) {
		add("agent."+cmd, l.Agent[cmd])
	}
	if l.Shell != nil {
		add("shell", *l.Shell)
	}
	if l.Script != nil {
		add("script", *l.Script)
	}
	for _, p := range sortedKeys(l.DecisionModel) {
		if !slices.Contains(Providers, p) && custom[p] == nil {
			errs = append(errs, at("limits.decision-model."+p, ruleProvider, providerProblem(p)))
			continue
		}
		add("decision-model."+p, l.DecisionModel[p])
	}
	return out, errs
}

// DefaultRetries is how many retries a step without max_retries allows.
const DefaultRetries = 3

// Retries is how many times a person may answer the step's failure with
// retry.
func (s *Step) Retries() int {
	if s.MaxRetries == nil {
		return DefaultRetries
	}
	return int(*s.MaxRetries)
}

// LimitKey is the limit a step counts against, or "" for a step that takes
// no slot before it runs. A decision-model step takes the slot of each llm
// row as it tries it, by DecisionLimitKey.
func (s *Step) LimitKey() string {
	switch s.Kind {
	case KindShell, KindShellGate:
		return "shell"
	case KindScript:
		return "script"
	}
	return ""
}

// DecisionLimitKey is the limit a call to the provider of a decision
// model's llm row counts against.
func DecisionLimitKey(provider string) string {
	return "decision-model." + provider
}

// AgentLimitKey is the limit key of the harness a named agent's session
// starts on: that of its pinned llm row, or of its first.
func (f *File) AgentLimitKey(a *NamedAgent) string {
	i := 0
	if a.Set != nil && a.Set.LLM != nil {
		i = *a.Set.LLM
	}
	if i >= len(a.LLM) {
		return ""
	}
	provider, command := a.LLM[i].Provider, a.LLM[i].Command
	if a.Set != nil && a.Set.Provider != nil {
		provider = *a.Set.Provider
	}
	if a.Set != nil && a.Set.Command != nil {
		command = a.Set.Command
	}
	extra := make(map[string][]string, len(f.Harnesses))
	for name, h := range f.Harnesses {
		extra[name] = h.Command
	}
	argv, err := harness.ResolveCommand(provider, command, extra)
	if err != nil || len(argv) == 0 {
		return ""
	}
	return "agent." + argv[0]
}

// ParseLimit parses a --limit argument, key=N.
func ParseLimit(arg string) (string, int, error) {
	key, value, ok := strings.Cut(arg, "=")
	if !ok {
		return "", 0, fmt.Errorf("--limit %s: write it as key=N, such as shell=4", arg)
	}
	if err := checkLimitKey(key); err != nil {
		return "", 0, fmt.Errorf("--limit %s: %w", arg, err)
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < 1 {
		return "", 0, fmt.Errorf("--limit %s: %q is not a whole number of at least 1", arg, value)
	}
	return key, n, nil
}

func checkLimitKey(key string) error {
	kind, rest, _ := strings.Cut(key, ".")
	switch {
	case key == "shell" || key == "script":
		return nil
	case kind == "agent" && rest != "":
		return nil
	case kind == "decision-model" && (slices.Contains(Providers, rest) || (rest != "" && !badName(rest))):
		return nil
	case kind == "decision-model":
		return errors.New(providerProblem(rest))
	}
	return fmt.Errorf("%q is not a limit key; use shell, script, agent.<command> or decision-model.<provider>", key)
}

// ResolveLimits works out the limits per key. A key the parent sets wins, a
// key it leaves unset takes the largest value any child sets, and the
// caller's overrides win over both.
func ResolveLimits(parent map[string]int, children []map[string]int, overrides map[string]int) map[string]int {
	out := map[string]int{}
	for _, child := range children {
		for k, n := range child {
			out[k] = max(out[k], n)
		}
	}
	for k, n := range parent {
		out[k] = n
	}
	for k, n := range overrides {
		out[k] = n
	}
	return out
}

// DecisionLimitKeys are the limits a decision-model step may count against:
// that of the provider of each llm row of its decision model it may try, in
// row order.
func (s *Step) DecisionLimitKeys() []string {
	if s.DecisionModel == nil || s.DecisionModel.Model == nil {
		return nil
	}
	var out []string
	m := s.DecisionModel.Model
	for _, i := range m.Rows() {
		l := m.LLM[i]
		if k := DecisionLimitKey(l.Provider); l.Provider != "" && !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	return out
}
