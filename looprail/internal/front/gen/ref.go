package gen

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// The prefixes of the references that name no step.
const (
	RefRequest = "request:"
	RefInput   = "input:"
	RefOutput  = "output:"
	RefState   = "state:"
)

// seg is one step of a reference: a step's own name, the item it goes
// into, from 0, or -1 for none.
type seg struct {
	name string
	item int
}

// stepRef is a reference to a step, an item or a round: outer/inner for a
// step of a looprail step's run, step[2] for an item, step@2 for a round.
type stepRef struct {
	segs  []seg
	round int
}

var segText = regexp.MustCompile(`^(.+?)(?:\[(\d+)\])?(?:@(\d+))?$`)

// parseStep reads a reference to a step, false when it is none: a round
// only on its last step.
func parseStep(ref string) (stepRef, bool) {
	if ref == "" || strings.Contains(ref, ":") {
		return stepRef{}, false
	}
	parts := strings.Split(ref, "/")
	var r stepRef
	for i, p := range parts {
		m := segText.FindStringSubmatch(p)
		if m == nil {
			return stepRef{}, false
		}
		s := seg{name: m[1], item: -1}
		if m[2] != "" {
			s.item, _ = strconv.Atoi(m[2])
		}
		if m[3] != "" {
			if i != len(parts)-1 {
				return stepRef{}, false
			}
			r.round, _ = strconv.Atoi(m[3])
			if r.round < 1 {
				return stepRef{}, false
			}
		}
		r.segs = append(r.segs, s)
	}
	return r, true
}

// shape is what a report is checked against: the steps of the run's
// design, by their design names, its inputs, outputs and state, and its
// open requests.
type shape struct {
	designs  map[string]events.DesignStep
	kids     map[string][]string
	inputs   map[string]bool
	outputs  map[string]bool
	states   map[string]bool
	requests map[string]bool
}

func shapeOf(run *model.Run) *shape {
	s := &shape{designs: map[string]events.DesignStep{}, kids: map[string][]string{}, inputs: map[string]bool{}, outputs: map[string]bool{}, states: map[string]bool{}, requests: map[string]bool{}}
	if d := run.Design; d != nil {
		for _, st := range d.Steps {
			s.designs[st.Step] = st
			parent, name := "", st.Step
			if i := strings.LastIndex(st.Step, "/"); i >= 0 {
				parent, name = st.Step[:i], st.Step[i+1:]
			}
			s.kids[parent] = append(s.kids[parent], name)
		}
		for _, st := range d.State {
			s.states[st.Name] = true
		}
	}
	for name := range run.Inputs[""] {
		s.inputs[name] = true
	}
	for name := range run.Outputs {
		s.outputs[name] = true
	}
	for _, st := range run.States {
		if st.Key == "" {
			for k := range st.Values {
				s.states[k] = true
			}
		}
	}
	for _, r := range run.Requests {
		s.requests[r.ID] = true
	}
	return s
}

// design is the design of the step ref names, false when the run has no
// such step, or an item of a step with no for_each.
func (s *shape) design(ref string) (events.DesignStep, bool) {
	r, ok := parseStep(ref)
	if !ok {
		return events.DesignStep{}, false
	}
	key := ""
	var d events.DesignStep
	for _, sg := range r.segs {
		if key != "" {
			key += "/"
		}
		key += sg.name
		d, ok = s.designs[key]
		if !ok || sg.item >= 0 && d.ForEach == "" {
			return events.DesignStep{}, false
		}
	}
	if r.round > 0 && d.OnFail == "" && d.Kind != spec.KindLooprail {
		return events.DesignStep{}, false
	}
	return d, true
}

// has says ref names a part of the run: a step, an item or a round, an
// open request, an input, a state entry, or an output, which a run has
// only once it ended, so any name is one until then.
func (s *shape) has(ref string) bool {
	switch {
	case strings.HasPrefix(ref, RefRequest):
		return s.requests[strings.TrimPrefix(ref, RefRequest)]
	case strings.HasPrefix(ref, RefInput):
		return s.inputs[strings.TrimPrefix(ref, RefInput)]
	case strings.HasPrefix(ref, RefState):
		return s.states[strings.TrimPrefix(ref, RefState)]
	case strings.HasPrefix(ref, RefOutput):
		name := strings.TrimPrefix(ref, RefOutput)
		if step, out, ok := StepOutput(name); ok {
			_, found := s.design(step)
			return found && out != ""
		}
		return name != "" && (len(s.outputs) == 0 || s.outputs[name])
	}
	_, ok := s.design(ref)
	return ok
}

// StepOutput splits the name of an output: reference that names one
// output of one step, as step/name or outer/inner/name, which the run has
// while it goes, before the run's own outputs: false for a name of the
// run's own outputs.
func StepOutput(name string) (step, output string, ok bool) {
	i := strings.LastIndex(name, "/")
	if i <= 0 {
		return "", "", false
	}
	return name[:i], name[i+1:], true
}

// frameOf is the design key of the looprail of of: the run's for "", a
// looprail step's or an item's of one; false when of names none.
func (s *shape) frameOf(of string) (string, bool) {
	if of == "" {
		return "", true
	}
	d, ok := s.design(of)
	if !ok || d.Kind != spec.KindLooprail || strings.Contains(of, "@") {
		return "", false
	}
	return d.Step, true
}

// inFrame says name is a step, by its own name, of the looprail whose
// design key is key.
func (s *shape) inFrame(key, name string) bool {
	return slices.Contains(s.kids[key], name)
}
