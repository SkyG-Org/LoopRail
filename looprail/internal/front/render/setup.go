package render

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/SkyG-Org/LoopRail/looprail/internal/agent/harness"
	"github.com/SkyG-Org/LoopRail/looprail/internal/spec"
)

// RunLimits is what a live run uses beyond its files: the --limit
// overrides, which win over every file, and the home's kind limits. Both
// may be nil.
type RunLimits struct {
	Overrides map[string]int
	Kinds     map[string]int
}

// setup is a looprail's Setup view: the named agents, decision models and
// inline agents it and the looprails it runs use, and the limits a run of
// it counts against.
type setup struct {
	Agents []*namedAgentInfo
	Models []*modelInfo
	Inline []*inlineAgent
	Limits []*limitRow
	// Kinds are the home's kind limits, on a live page only.
	Kinds []pair
	Live  bool
}

// definedIn names the file that defines an agent or a decision model: the
// looprail itself, or one it runs.
type definedIn struct {
	Own  bool
	Name string
	Path string
}

type namedAgentInfo struct {
	Name     string
	Lifetime string
	Where    []definedIn
	LLM      []*llmRow
	Key      string
	Steps    []link
	// Pins are what --set @<name> pins for the run.
	Pins []string

	agent *spec.NamedAgent
}

type llmRow struct {
	Index  int
	Pinned bool
	Rows   []*row
}

type modelInfo struct {
	Name  string
	Where []definedIn
	LLM   []pair
	Key   string
	Steps []link

	model *spec.DecisionModel
}

type inlineAgent struct {
	Step     link
	Kind     string
	Provider string
	Command  string
	Model    string
	Key      string
}

type limitRow struct {
	Key string
	// Max is the max_parallel the run uses, 0 when nothing sets the key.
	Max    int
	Source string
	// From is the looprail step whose looprail sets the key, when it comes
	// from there, and After the words after it.
	From  *link
	After string
	Steps []link
}

// setupOf works out the Setup view of f from the cards of it and of the
// looprails it runs, u's, in the order they show.
func (b *builder) setupOf(f *spec.File, u *unit) *setup {
	st := &setup{Live: b.live}
	b.agentsOf(st, f, u.cards)
	b.modelsOf(st, f, u.cards)
	for _, c := range u.cards {
		if (c.Kind == spec.KindAgent || c.Kind == spec.KindAgentGate) && c.step.Agent != nil && c.step.Agent.Name == "" {
			a := c.step.Agent
			model := a.Model
			if model == "" {
				model = "the harness's default"
			}
			st.Inline = append(st.Inline, &inlineAgent{
				Step: c.at(), Kind: c.Kind, Provider: a.Provider, Command: strings.Join(a.Command, " "), Model: model, Key: c.step.LimitKey(),
			})
		}
	}
	st.Limits = limitRows(f, u.cards, b.run.Overrides)
	for _, k := range slices.Sorted(maps.Keys(b.run.Kinds)) {
		st.Kinds = append(st.Kinds, pair{Name: k, Value: strconv.Itoa(b.run.Kinds[k])})
	}
	return st
}

// at links to the card by the step's path within the looprail shown, as
// docs/stale.
func (c *card) at() link { return link{ID: c.ID, Name: c.where} }

// files lists f and every looprail it runs, each once, in the order their
// steps show.
func files(f *spec.File) []*spec.File {
	out := []*spec.File{f}
	for _, s := range f.Steps {
		if s.Child != nil {
			for _, c := range files(s.Child) {
				if !slices.Contains(out, c) {
					out = append(out, c)
				}
			}
		}
	}
	return out
}

func (b *builder) where(root, f *spec.File) definedIn {
	return definedIn{Own: f == root, Name: f.Name, Path: b.paths[f]}
}

// agentsOf lists the named agents. A looprail it runs may define one
// again, the same, which shows once with both files.
func (b *builder) agentsOf(st *setup, root *spec.File, cards []*card) {
	by := map[*spec.NamedAgent]*namedAgentInfo{}
	for _, f := range files(root) {
		for _, name := range slices.Sorted(maps.Keys(f.NamedAgents)) {
			a := f.NamedAgents[name]
			i := slices.IndexFunc(st.Agents, func(n *namedAgentInfo) bool {
				return n.Name == name && n.agent.Lifetime == a.Lifetime && reflect.DeepEqual(n.agent.LLM, a.LLM)
			})
			if i >= 0 {
				st.Agents[i].Where = append(st.Agents[i].Where, b.where(root, f))
				by[a] = st.Agents[i]
				continue
			}
			info := &namedAgentInfo{Name: name, Lifetime: a.Lifetime, Where: []definedIn{b.where(root, f)}, Key: f.AgentLimitKey(a), Pins: pins(a.Set), agent: a}
			for j, l := range a.LLM {
				info.LLM = append(info.LLM, &llmRow{Index: j, Pinned: a.Set != nil && a.Set.LLM != nil && *a.Set.LLM == j, Rows: llmRows(l, f)})
			}
			st.Agents = append(st.Agents, info)
			by[a] = info
		}
	}
	for _, c := range cards {
		for _, name := range agentNames(c.step) {
			if info := by[c.file.NamedAgent(name)]; info != nil && !slices.Contains(info.Steps, c.at()) {
				info.Steps = append(info.Steps, c.at())
			}
		}
	}
}

// agentNames are the named agents a step names: its own, and those its
// overrides put in place of its looprail's.
func agentNames(s *spec.Step) []string {
	var out []string
	if s.Agent != nil && s.Agent.Name != "" {
		out = append(out, s.Agent.Name)
	}
	for _, o := range s.Override {
		if o.Agent != nil && o.Agent.Name != "" && !slices.Contains(out, o.Agent.Name) {
			out = append(out, o.Agent.Name)
		}
	}
	return out
}

// llmRows shows one llm row. auth_env is the variable's name: the file
// never holds the key, and the page never shows its value.
func llmRows(l *spec.LLM, f *spec.File) []*row {
	r := &rowList{}
	r.text("provider", l.Provider)
	r.text("model", l.Model)
	r.text("endpoint", l.Endpoint)
	if l.AuthEnv != "" {
		r.add(&row{Label: "auth_env", Style: styleText, Text: l.AuthEnv, Note: "the variable's name; its value is never shown"})
	}
	r.code("command", strings.Join(l.Command, " "))
	var config []string
	for _, k := range slices.Sorted(maps.Keys(l.Config)) {
		config = append(config, fmt.Sprintf("%s = %v", k, l.Config[k]))
	}
	r.items("config", config)
	if h := harnessOf(l, f); h != nil {
		r.add(h)
	}
	return r.rows
}

// harnessOf is the harness a row starts: its own command, a
// [harnesses.<name>] of the file, a built-in one, or none for a backend
// looprail calls itself.
func harnessOf(l *spec.LLM, f *spec.File) *row {
	switch {
	case len(l.Command) > 0:
		return &row{Label: "harness", Style: styleText, Text: l.Command[0], Note: "the row's own command"}
	case f.Harnesses[l.Provider] != nil:
		return &row{Label: "harness", Style: styleText, Text: strings.Join(f.Harnesses[l.Provider].Command, " "), Note: "[harnesses." + l.Provider + "] of " + f.Name}
	case slices.Contains(spec.HTTPProviders, l.Provider):
		return &row{Label: "harness", Style: styleText, Text: "none", Note: "looprail calls " + l.Provider + " itself"}
	}
	for _, r := range harness.Recipes() {
		if r.Provider == l.Provider {
			return &row{Label: "harness", Style: styleText, Text: strings.Join(r.Command, " "), Note: "the built-in " + l.Provider + " harness"}
		}
	}
	return nil
}

// pins shows what --set @<name> pins.
func pins(s *spec.AgentSet) []string {
	if s == nil {
		return nil
	}
	var out []string
	if s.LLM != nil {
		out = append(out, "llm="+strconv.Itoa(*s.LLM))
	}
	if s.Provider != nil {
		out = append(out, "provider="+*s.Provider)
	}
	if s.Command != nil {
		out = append(out, "command="+strings.Join(s.Command, " "))
	}
	if s.Model != nil {
		out = append(out, "model="+*s.Model)
	}
	for _, k := range slices.Sorted(maps.Keys(s.Config)) {
		out = append(out, "config."+k+"="+s.Config[k])
	}
	return out
}

func (b *builder) modelsOf(st *setup, root *spec.File, cards []*card) {
	by := map[*spec.DecisionModel]*modelInfo{}
	for _, f := range files(root) {
		for _, name := range slices.Sorted(maps.Keys(f.DecisionModels)) {
			m := f.DecisionModels[name]
			i := slices.IndexFunc(st.Models, func(n *modelInfo) bool { return n.Name == name && reflect.DeepEqual(n.model.LLM, m.LLM) })
			if i >= 0 {
				st.Models[i].Where = append(st.Models[i].Where, b.where(root, f))
				by[m] = st.Models[i]
				continue
			}
			info := &modelInfo{Name: name, Where: []definedIn{b.where(root, f)}, model: m}
			for _, l := range m.LLM {
				model := l.Model
				if model == "" {
					model = spec.DefaultDecisionLLM
				}
				info.LLM = append(info.LLM, pair{Name: l.Provider, Value: model})
			}
			if len(m.LLM) > 0 {
				info.Key = "decision-model." + m.LLM[0].Provider
			}
			st.Models = append(st.Models, info)
			by[m] = info
		}
	}
	for _, c := range cards {
		if d := c.step.DecisionModel; d != nil && by[d.Model] != nil {
			by[d.Model].Steps = append(by[d.Model].Steps, c.at())
		}
	}
}

// limitKey is the limit the card's step counts against: its named agent's
// harness for a step that names one.
func (c *card) limitKey() string {
	if c.step.Agent != nil && c.step.Agent.Name != "" {
		if a := c.file.NamedAgent(c.step.Agent.Name); a != nil {
			return c.file.AgentLimitKey(a)
		}
	}
	return c.step.LimitKey()
}

// limitRows are the limits a run of f uses, resolved as the run resolves
// them, and every key a step counts against that nothing caps.
func limitRows(f *spec.File, cards []*card, overrides map[string]int) []*limitRow {
	resolved := spec.ResolveLimits(f.Limits, f.ChildLimits(), overrides)
	users := map[string][]link{}
	for _, c := range cards {
		if k := c.limitKey(); k != "" {
			users[k] = append(users[k], c.at())
		}
	}
	keys := slices.Sorted(maps.Keys(resolved))
	for k := range users {
		if _, ok := resolved[k]; !ok {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	var out []*limitRow
	for _, k := range keys {
		r := &limitRow{Key: k, Max: resolved[k], Steps: users[k]}
		_, over := overrides[k]
		_, own := f.Limits[k]
		switch {
		case r.Max == 0:
			r.Source = "nothing sets it: no cap"
		case over:
			r.Source = "from --limit"
		case own:
			r.Source = "from this file"
		default:
			r.Source, r.From, r.After = fromChild(f, cards, k, r.Max)
		}
		out = append(out, r)
	}
	return out
}

// fromChild finds the looprail step of f whose looprail sets key to n, the
// largest any sets.
func fromChild(f *spec.File, cards []*card, key string, n int) (string, *link, string) {
	for _, s := range f.Steps {
		if s.Child == nil || spec.ResolveLimits(s.Child.Limits, s.Child.ChildLimits(), nil)[key] != n {
			continue
		}
		if i := slices.IndexFunc(cards, func(c *card) bool { return c.step == s }); i >= 0 {
			return "from the looprail step", &link{ID: cards[i].ID, Name: s.Name}, ", whose looprail " + s.Child.Name + " sets the largest"
		}
	}
	return "from a looprail it runs", nil, ""
}
