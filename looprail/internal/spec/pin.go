package spec

import (
	"fmt"
	"slices"
	"strings"
)

// Label names the row's model as a person chooses it, its provider and its
// model, never its command.
func (l LLM) Label() string {
	who := l.Provider
	if who == "" && len(l.Command) > 0 {
		who = l.Command[0]
	}
	switch {
	case l.Model == "":
		return strings.TrimSpace(who + " (default model)")
	case who == "":
		return l.Model
	}
	return who + " " + l.Model
}

// AgentChoice is a named agent and its llm rows, which a person chooses from
// for one run when there is more than one.
type AgentChoice struct {
	Name string
	// Models label each row, in order.
	Models []string
	// Pinned is the row the run is pinned to, nil when the agent uses its
	// rows in order.
	Pinned *int
}

// AgentChoices lists the named agents of the file, and of the looprails it
// runs, by name.
func (f *File) AgentChoices() []AgentChoice {
	boxes := f.allNamedAgents()
	var out []AgentChoice
	for _, name := range sortedKeys(boxes) {
		a := boxes[name][0]
		c := AgentChoice{Name: name}
		for _, l := range a.LLM {
			c.Models = append(c.Models, l.Label())
		}
		if a.Pinned() {
			row := *a.Set.LLM
			c.Pinned = &row
		}
		out = append(out, c)
	}
	return out
}

// PinAgent pins the named agent to llm row row, as --set @<name> llm=<row>
// does, or with a nil row leaves it to use its rows in order. What else
// --set @<name> set stays.
func (f *File) PinAgent(name string, row *int) error {
	found := f.allNamedAgents()[name]
	if len(found) == 0 {
		return fmt.Errorf("no named agent is named %q", name)
	}
	if row != nil && (*row < 0 || *row >= len(found[0].LLM)) {
		return fmt.Errorf("llm=%d, but the agent has %d llm rows, from 0 to %d", *row, len(found[0].LLM), len(found[0].LLM)-1)
	}
	for _, a := range found {
		var set AgentSet
		if a.Set != nil {
			set = *a.Set
		}
		set.LLM = row
		if set.empty() {
			a.Set = nil
		} else {
			a.Set = &set
		}
	}
	return nil
}

// LimitKeys are the limit keys the steps of the file, and of the looprails
// it runs, count against, sorted.
func (f *File) LimitKeys() []string {
	var keys []string
	f.walk("", func(_ string, s *Step) {
		for _, k := range append(s.DecisionLimitKeys(), s.LimitKey()) {
			if k != "" && !slices.Contains(keys, k) {
				keys = append(keys, k)
			}
		}
	})
	for _, a := range f.allNamedAgents() {
		if k := f.AgentLimitKey(a[0]); k != "" && !slices.Contains(keys, k) {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	return keys
}

// DecisionModelChoices lists the decision models of the file, and of the
// looprails it runs, by name, with a label for each llm row, which a person
// may pin one of for one run with --set @<name> llm=<row>.
func (f *File) DecisionModelChoices() []AgentChoice {
	models := f.allDecisionModels()
	var out []AgentChoice
	for _, name := range sortedKeys(models) {
		m := models[name][0]
		c := AgentChoice{Name: name, Pinned: m.Pin}
		for _, l := range m.LLM {
			c.Models = append(c.Models, strings.TrimSpace(l.Provider+" "+l.Model))
		}
		out = append(out, c)
	}
	return out
}

// AgentSteps names the steps --set takes, the agent and agent-gate steps of
// the file and of the looprails it runs, a looprail step's own as
// <step>/<its step>, in file order.
func (f *File) AgentSteps() []string {
	var out []string
	f.walk("", func(name string, s *Step) {
		if isAgent(s) {
			out = append(out, name)
		}
	})
	return out
}
