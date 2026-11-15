package looprail

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// AllSteps is the --set step that stands for every agent and agent-gate
// step.
const AllSteps = "*"

// AgentSet is what one --set changes on an agent step: its command, its
// model, its idle_limit, variables of its env, or any of them. A nil field
// is left as the file has it, and Env replaces only the variables it names
// in the step's env.
type AgentSet struct {
	Command   []string
	Model     *string
	IdleLimit *string
	Env       map[string]string
}

func (a AgentSet) apply(to Agent) Agent {
	if a.Command != nil {
		to.Command = slices.Clone(a.Command)
	}
	if a.Model != nil {
		to.Model = *a.Model
	}
	return to
}

// over returns a with the keys b sets replacing a's.
func (a AgentSet) over(b AgentSet) AgentSet {
	if b.Command != nil {
		a.Command = b.Command
	}
	if b.Model != nil {
		a.Model = b.Model
	}
	if b.IdleLimit != nil {
		a.IdleLimit = b.IdleLimit
	}
	if b.Env != nil {
		a.Env = mergeEnv(a.Env, b.Env)
	}
	return a
}

func (a AgentSet) empty() bool {
	return a.Command == nil && a.Model == nil && a.IdleLimit == nil && a.Env == nil
}

// mergeEnv returns a new map with over's variables replacing env's.
func mergeEnv(env, over map[string]string) map[string]string {
	out := maps.Clone(env)
	if out == nil {
		out = map[string]string{}
	}
	maps.Copy(out, over)
	return out
}

// Sets maps a step, as doctor and the --std events name it (code, or
// run/fix for a step of a looprail step's looprail), or AllSteps, to what
// --set changes on it.
type Sets map[string]AgentSet

// Add records one --set. A key set again for the same step wins.
func (s Sets) Add(step string, a AgentSet) {
	s[step] = s[step].over(a)
}

// ParseSet parses the settings of one --set: model=<model>,command=<command>,
// idle_limit=<limit>, any of them, or env.<NAME>=<value> after them. The
// limit is a duration such as 10m, or unlimited. The command is its
// words split on spaces, or a JSON array of strings for arguments that hold
// a space or a comma. An empty model is the harness's default. An env value
// runs to the end of the text, commas included, and may be empty, so a
// --set names one variable; the names a step's env may not set are refused.
func ParseSet(step, text string) (AgentSet, error) {
	var a AgentSet
	// What follows env. may be a secret, so an error shows the text only up to it.
	shown := text
	if i := strings.Index(shown, "env."); i >= 0 {
		shown = shown[:i] + "env.…"
	}
	wrap := func(err error) error {
		return fmt.Errorf("--set %s %s: %w", step, shown, err)
	}
	if step == "" {
		return a, wrap(errors.New("name a step, or '*' for every agent step"))
	}
	rest := text
	for more := true; more; {
		key, value, ok := strings.Cut(rest, "=")
		if !ok {
			return a, wrap(errors.New("write it as model=<model>,command=<command>,idle_limit=<limit>, any of them, or env.<NAME>=<value>"))
		}
		if name, ok := strings.CutPrefix(key, "env."); ok {
			if err := setEnv(name, value); err != nil {
				// The value is left out, since it may be a secret.
				return a, fmt.Errorf("--set %s env.%s: %w", step, name, err)
			}
			a.Env = map[string]string{name: value}
			return a, nil
		}
		switch key {
		case "model":
			if a.Model != nil {
				return a, wrap(errors.New("model is given twice"))
			}
			value, rest, more = strings.Cut(value, ",")
			a.Model = &value
		case "idle_limit":
			if a.IdleLimit != nil {
				return a, wrap(errors.New("idle_limit is given twice"))
			}
			value, rest, more = strings.Cut(value, ",")
			if _, err := parseIdleLimit(value); err != nil {
				return a, wrap(errors.New(ruleIdleLimit.Msg(value)))
			}
			a.IdleLimit = &value
		case "command":
			if a.Command != nil {
				return a, wrap(errors.New("command is given twice"))
			}
			cmd, after, comma, err := parseCommand(value)
			if err != nil {
				return a, wrap(err)
			}
			a.Command, rest, more = cmd, after, comma
		default:
			return a, wrap(fmt.Errorf("%q is not a key; use model, command, idle_limit or env.<NAME>", key))
		}
	}
	return a, nil
}

func setEnv(name, value string) error {
	switch {
	case !envName.MatchString(name):
		return errors.New(ruleEnvName.Msg())
	case EnvReserved(name):
		return errors.New(ruleEnvReserved.Msg(name, "--set", strings.Join(ReservedEnv, ", "), ReservedEnvPrefix))
	case strings.ContainsRune(value, 0):
		return errors.New("the value " + ruleEnvNUL.Msg())
	}
	return nil
}

// parseCommand reads a command off the front of text, up to the next
// comma, and returns what follows the comma and whether there was one.
func parseCommand(text string) ([]string, string, bool, error) {
	var cmd []string
	rest, more := "", false
	if strings.HasPrefix(text, "[") {
		dec := json.NewDecoder(strings.NewReader(text))
		if err := dec.Decode(&cmd); err != nil {
			return nil, "", false, fmt.Errorf("command is not a JSON array of strings: %w", err)
		}
		after := text[dec.InputOffset():]
		if after != "" && !strings.HasPrefix(after, ",") {
			return nil, "", false, errors.New("command: a comma must follow the array")
		}
		rest, more = strings.CutPrefix(after, ",")
	} else {
		var value string
		value, rest, more = strings.Cut(text, ",")
		cmd = strings.Fields(value)
	}
	if len(cmd) == 0 {
		return nil, "", false, errors.New("command is empty")
	}
	if slices.Contains(cmd, "") {
		return nil, "", false, errors.New("command holds an empty argument")
	}
	return cmd, rest, more, nil
}

// ApplySets changes the agents of the steps the sets name: those of the
// file and of the looprails its looprail steps run. A step named in the sets
// wins over AllSteps, key by key. An override still replaces a looprail step's
// agents for the items it matches, and the sets then apply over it, so a
// --set always has the last word. A step that does not exist, or is not
// an agent or agent-gate step, is an error.
func (f *File) ApplySets(sets Sets) error {
	if len(sets) == 0 {
		return nil
	}
	steps := map[string]*Step{}
	var agents []string
	f.walk("", func(name string, s *Step) {
		steps[name] = s
		if isAgent(s) {
			agents = append(agents, name)
		}
	})
	var errs []string
	for _, name := range sortedKeys(sets) {
		s := steps[name]
		switch {
		case name == AllSteps && len(agents) == 0:
			errs = append(errs, "--set '*': the looprail has no agent or agent-gate step")
		case name == AllSteps:
		case s == nil:
			errs = append(errs, fmt.Sprintf("--set %s: no step is named %q; the agent steps are %s", name, name, strings.Join(agents, ", ")))
		case !isAgent(s):
			what := "a " + s.Kind + " step"
			if s.Kind == KindLooprail {
				what = "a looprail step; name its steps as " + name + "/<step>"
			}
			errs = append(errs, fmt.Sprintf("--set %s: %s is %s; only agent and agent-gate steps take --set", name, name, what))
		}
	}
	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "\n"))
	}
	for _, name := range agents {
		set := sets[AllSteps].over(sets[name])
		if set.empty() {
			continue
		}
		s := steps[name]
		s.Set = &set
		a := set.apply(*s.Agent)
		s.Agent = &a
		if set.Env != nil {
			s.Env = mergeEnv(s.Env, set.Env)
		}
		if set.IdleLimit != nil {
			s.IdleLimit = *set.IdleLimit
		}
	}
	return nil
}

// walk calls fn for each step of the file and of the looprails its
// looprail steps run, a looprail step's own steps named <step>/<its step>.
func (f *File) walk(prefix string, fn func(string, *Step)) {
	for _, s := range f.Steps {
		fn(prefix+s.Name, s)
		if s.Child != nil {
			s.Child.walk(prefix+s.Name+"/", fn)
		}
	}
}
