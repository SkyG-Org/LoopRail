package spec

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// AllSteps is the --set step that stands for every agent and agent-gate
// step.
const AllSteps = "*"

// AgentSet is what one --set changes: on an agent step, its idle_limit and
// variables of its env, and on a named agent, @<agent>, its Command, Model,
// Provider, LLM, the index of the llm row to pin, and Config, options of the
// session. A nil field is left as the file has it, and Env replaces only the
// variables it names in the step's env.
type AgentSet struct {
	Command   []string
	Model     *string
	IdleLimit *string
	Env       map[string]string
	Provider  *string
	LLM       *int
	Config    map[string]string
}

// AgentPrefix starts a --set that names a named agent, as @coder.
const AgentPrefix = "@"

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
	if b.Provider != nil {
		a.Provider = b.Provider
	}
	if b.LLM != nil {
		a.LLM = b.LLM
	}
	if b.Config != nil {
		a.Config = mergeEnv(a.Config, b.Config)
	}
	return a
}

func (a AgentSet) empty() bool {
	return a.Command == nil && a.Model == nil && a.IdleLimit == nil && a.Env == nil &&
		a.Provider == nil && a.LLM == nil && a.Config == nil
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

// Agents returns the sets of named agents, @<agent>, alone, nil for none.
// They hold no env value, which only a step's set takes.
func (s Sets) Agents() Sets {
	var out Sets
	for name, a := range s {
		if strings.HasPrefix(name, AgentPrefix) {
			if out == nil {
				out = Sets{}
			}
			out[name] = a
		}
	}
	return out
}

// ParseSet parses the settings of one --set of a step or of AllSteps:
// idle_limit=<limit>, or env.<NAME>=<value> after it. The limit is a duration
// such as 10m, or unlimited. An env value runs to the end of the text, commas
// included, and may be empty, so a --set names one variable; the names a
// step's env may not set are refused. A step has no model or command: they
// belong to a named agent, which --set @<agent> changes, and so does the
// operator's, which runs on one.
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
	if step == "" || step == AgentPrefix {
		return a, wrap(errors.New("name a step, '*' for every agent step, or @<agent> for a named agent"))
	}
	if strings.HasPrefix(step, AgentPrefix) {
		a, err := parseAgentSet(text)
		if err != nil {
			return a, wrap(err)
		}
		return a, nil
	}
	if step == OperatorSet {
		return a, wrap(errOperator)
	}
	rest := text
	for more := true; more; {
		key, value, ok := strings.Cut(rest, "=")
		if !ok {
			return a, wrap(errors.New("write it as idle_limit=<limit> or env.<NAME>=<value>"))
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
		case "idle_limit":
			if a.IdleLimit != nil {
				return a, wrap(errors.New("idle_limit is given twice"))
			}
			value, rest, more = strings.Cut(value, ",")
			if _, err := parseIdleLimit(value); err != nil {
				return a, wrap(errors.New(ruleIdleLimit.Msg(value)))
			}
			a.IdleLimit = &value
		case "model", "command":
			return a, wrap(errModelCommand(key))
		default:
			return a, wrap(fmt.Errorf("%q is not a key; use idle_limit or env.<NAME>", key))
		}
	}
	return a, nil
}

// errModelCommand is the error of a --set of a step or of AllSteps that sets a
// model or a command: they belong to a named agent.
func errModelCommand(key string) error {
	return fmt.Errorf("a step has no %s: the named agent it uses holds it; set it with --set @<agent>", key)
}

// errOperator is the error of any --set of the operator, which runs on a
// named agent.
var errOperator = errors.New("the operator runs on a named agent; set its model, provider or command with --set @<agent>")

// ParseSetFile parses a --set-file: a JSON object of a step, '*',
// @<agent> or OperatorSet, to a list of settings, each one --set's as ParseSet takes them,
// applied in turn. It lets a caller pass an env value, such as a token,
// without putting it in the arguments, which other users can read. An
// error never shows the text, since it may hold a secret.
func ParseSetFile(data []byte) (Sets, error) {
	var raw map[string][]string
	if err := json.Unmarshal(data, &raw); err != nil {
		if syntax, ok := errors.AsType[*json.SyntaxError](err); ok {
			return nil, fmt.Errorf("not JSON, at byte %d", syntax.Offset)
		}
		return nil, errors.New(`write it as a JSON object of a step to a list of its settings, as {"code": ["model=opus", "env.TOKEN=…"]}`)
	}
	sets := Sets{}
	for _, step := range slices.Sorted(maps.Keys(raw)) {
		for _, text := range raw[step] {
			a, err := ParseSet(step, text)
			if err != nil {
				return nil, err
			}
			sets.Add(step, a)
		}
	}
	return sets, nil
}

// parseAgentSet parses the settings of a --set @<agent>:
// model=<model>,provider=<provider>,command=<command>,llm=<index> and
// config.<option>=<value>, any of them.
func parseAgentSet(text string) (AgentSet, error) {
	var a AgentSet
	twice := func(key string) error { return fmt.Errorf("%s is given twice", key) }
	for rest, more := text, true; more; {
		key, value, ok := strings.Cut(rest, "=")
		if !ok {
			return a, errors.New("write it as model=<model>,provider=<provider>,command=<command>,llm=<index> or config.<option>=<value>, any of them")
		}
		if key == "command" {
			if a.Command != nil {
				return a, twice(key)
			}
			cmd, after, comma, err := parseCommand(value)
			if err != nil {
				return a, err
			}
			a.Command, rest, more = cmd, after, comma
			continue
		}
		value, rest, more = strings.Cut(value, ",")
		if option, ok := strings.CutPrefix(key, "config."); ok {
			if option == "" {
				return a, errors.New("name the option, as config.effort=high")
			}
			if _, done := a.Config[option]; done {
				return a, twice(key)
			}
			a.Config = mergeEnv(a.Config, map[string]string{option: value})
			continue
		}
		switch key {
		case "model":
			if a.Model != nil {
				return a, twice(key)
			}
			a.Model = &value
		case "provider":
			if a.Provider != nil {
				return a, twice(key)
			}
			a.Provider = &value
		case "llm":
			if a.LLM != nil {
				return a, twice(key)
			}
			n, err := strconv.Atoi(value)
			if err != nil || n < 0 {
				return a, fmt.Errorf("llm is %q; give the index of an llm row, from 0", value)
			}
			a.LLM = &n
		default:
			return a, fmt.Errorf("%q is not a key of a named agent; use model, provider, command, llm or config.<option>", key)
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
// --set always has the last word. A step that does not exist, or is not an
// agent or agent-gate step, is an error, as is a model or a command for a
// step or AllSteps, or any setting of OperatorSet: they belong to a named
// agent. A @<name> that names a decision model takes only llm=<index>, which
// pins that llm row of it for the run; a decision model and a named agent
// never share a name.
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
	boxes := f.allNamedAgents()
	models := f.allDecisionModels()
	var errs []string
	for _, name := range sortedKeys(sets) {
		if box, ok := strings.CutPrefix(name, AgentPrefix); ok {
			if found := models[box]; len(found) > 0 {
				errs = append(errs, checkModelSet(name, sets[name], found)...)
				continue
			}
			errs = append(errs, checkAgentSet(name, sets[name], boxes[box], boxes, models)...)
			continue
		}
		if name == OperatorSet {
			errs = append(errs, fmt.Sprintf("--set %s: %s", name, errOperator))
			continue
		}
		if sets[name].Model != nil {
			errs = append(errs, fmt.Sprintf("--set %s: %s", name, errModelCommand("model")))
		}
		if sets[name].Command != nil {
			errs = append(errs, fmt.Sprintf("--set %s: %s", name, errModelCommand("command")))
		}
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
	for _, name := range sortedKeys(boxes) {
		if set, ok := sets[AgentPrefix+name]; ok {
			for _, a := range boxes[name] {
				a.Set = &set
			}
		}
	}
	for _, name := range sortedKeys(models) {
		if set, ok := sets[AgentPrefix+name]; ok {
			for _, m := range models[name] {
				m.Pin = set.LLM
			}
		}
	}
	for _, name := range agents {
		set := sets[AllSteps].over(sets[name])
		s := steps[name]
		if set.Env != nil {
			s.Env = mergeEnv(s.Env, set.Env)
		}
		if set.IdleLimit != nil {
			s.IdleLimit = *set.IdleLimit
		}
	}
	return nil
}

// Defined returns those of sets that name a named agent or a decision
// model the file, or a looprail it runs, still defines, nil for none. A
// run's record keeps the @<agent> sets the run started with, and the
// looprail may have lost one of those since.
func (f *File) Defined(sets Sets) Sets {
	boxes, models := f.allNamedAgents(), f.allDecisionModels()
	var out Sets
	for name, set := range sets {
		box, ok := strings.CutPrefix(name, AgentPrefix)
		if !ok || (len(boxes[box]) == 0 && len(models[box]) == 0) {
			continue
		}
		if out == nil {
			out = Sets{}
		}
		out[name] = set
	}
	return out
}

func checkAgentSet(key string, set AgentSet, found []*NamedAgent, boxes map[string][]*NamedAgent, models map[string][]*DecisionModel) []string {
	if len(found) == 0 {
		names := "the looprail has none"
		if len(boxes) > 0 {
			names = "the named agents are " + strings.Join(sortedKeys(boxes), ", ")
		}
		if len(models) > 0 {
			names += "; the decision models are " + strings.Join(sortedKeys(models), ", ")
		}
		return []string{fmt.Sprintf("--set %s: no named agent is named %q; %s", key, strings.TrimPrefix(key, AgentPrefix), names)}
	}
	if set.IdleLimit != nil || set.Env != nil {
		return []string{fmt.Sprintf("--set %s: a named agent takes model, provider, command, llm or config.<option>", key)}
	}
	if n := len(found[0].LLM); set.LLM != nil && *set.LLM >= n {
		return []string{fmt.Sprintf("--set %s: llm=%d, but the agent has %d llm rows, from 0 to %d", key, *set.LLM, n, n-1)}
	}
	return nil
}

// checkModelSet checks a --set @<name> of a decision model, which takes only
// llm=<index>: the row it pins for the run.
func checkModelSet(key string, set AgentSet, found []*DecisionModel) []string {
	if set.LLM == nil || set.Command != nil || set.Model != nil || set.Provider != nil || set.Config != nil || set.IdleLimit != nil || set.Env != nil {
		return []string{fmt.Sprintf("--set %s: a decision model takes only llm=<index>, the llm row to pin", key)}
	}
	if n := len(found[0].LLM); *set.LLM >= n {
		return []string{fmt.Sprintf("--set %s: llm=%d, but the decision model has %d llm rows, from 0 to %d", key, *set.LLM, n, n-1)}
	}
	return nil
}

// allDecisionModels lists the decision models the file and the looprails it
// runs define, by name. A looprail it runs may define one again, the same.
func (f *File) allDecisionModels() map[string][]*DecisionModel {
	out := map[string][]*DecisionModel{}
	var add func(*File)
	add = func(file *File) {
		for name, m := range file.DecisionModels {
			out[name] = append(out[name], m)
		}
		for _, s := range file.Steps {
			if s.Child != nil {
				add(s.Child)
			}
		}
	}
	add(f)
	return out
}

// allNamedAgents lists the named agents of the file and of the looprails it
// runs, by name. A looprail it runs may define one again, the same.
func (f *File) allNamedAgents() map[string][]*NamedAgent {
	out := map[string][]*NamedAgent{}
	var add func(*File)
	add = func(file *File) {
		for name, a := range file.NamedAgents {
			out[name] = append(out[name], a)
		}
		for _, s := range file.Steps {
			if s.Child != nil {
				add(s.Child)
			}
		}
	}
	add(f)
	return out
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
