package spec

import (
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec/tmpl"
)

// LoadRuns loads and validates the looprail every looprail step names, and
// the ones those name in turn. A path is relative to base, the directory
// looprail was started in.
func (f *File) LoadRuns(base string) error {
	abs, err := filepath.Abs(f.Path)
	if err != nil || f.Path == "" {
		abs = ""
	}
	errs := f.loadRuns(base, []string{abs})
	if len(errs) > 0 {
		return errs
	}
	return nil
}

func (f *File) loadRuns(base string, chain []string) Errors {
	var errs Errors
	for _, s := range f.Steps {
		if s.Kind != KindLooprail {
			continue
		}
		field := s.Field + ".looprail"
		path := s.Looprail
		if !filepath.IsAbs(path) {
			path = filepath.Join(base, path)
		}
		abs, err := filepath.Abs(path)
		if err != nil {
			errs = append(errs, at(field, ruleRunPath, err))
			continue
		}
		if slices.Contains(chain, abs) {
			through := ""
			if len(chain) > 1 {
				through = ", through " + strings.Join(chain[1:], " -> ")
			}
			errs = append(errs, at(field, ruleRunSelf, s.Looprail, through))
			continue
		}
		child, err := loadWith(path, inheritedNames{agents: f.passedAgents(), models: f.passedDecisionModels(), continuing: f.inherited.continuing})
		if err != nil {
			fe := at(field, ruleRunInvalid, s.Looprail, err)
			fe.Looprail = s.Looprail
			errors.As(err, &fe.Nested)
			errs = append(errs, fe)
			continue
		}
		child.Path = s.Looprail
		if cerrs := child.loadRuns(base, append(slices.Clone(chain), abs)); len(cerrs) > 0 {
			fe := at(field, ruleRunNested, s.Looprail, cerrs)
			fe.Looprail, fe.Nested = s.Looprail, cerrs
			errs = append(errs, fe)
			continue
		}
		if len(s.Override) > 0 && !slices.ContainsFunc(child.Steps, isAgent) {
			errs = append(errs, at(s.Field+".override", ruleRunNoAgents, s.Looprail))
		}
		errs = append(errs, f.childAgents(s, child)...)
		errs = append(errs, f.childDecisionModels(s, child)...)
		s.Child = child
	}
	if len(errs) == 0 && f.runsLooprails() {
		errs = append(f.childRefs(), f.unusedAgents()...)
		errs = append(errs, f.unusedDecisionModels(f.decisionModelNames())...)
	}
	return errs
}

// childRefs checks again, now that the looprails the file runs have
// loaded, what refers to their outputs: the references of the steps that
// name a looprail step, or a human step whose answer comes from one, the
// state_update of each looprail step, and the entries of [outputs].
func (f *File) childRefs() Errors {
	v := &validator{f: f, byName: map[string]*Step{}}
	for _, s := range f.Steps {
		v.byName[s.Name] = s
		if s.Child != nil {
			s.Out = s.Child.outputDecls()
		}
	}
	v.graph()
	v.optionOutputs()
	fromChild := v.fromChild()
	namesChild := func(r tmpl.Ref) bool {
		return r.Parts[0] == "steps" && len(r.Parts) >= 2 && fromChild[r.Parts[1]]
	}
	for _, s := range f.Steps {
		if slices.ContainsFunc(s.Refs(), namesChild) {
			v.refs(s)
		}
		if s.Child != nil {
			v.stateUpdate(s)
		}
	}
	v.fileOutputs()
	return v.errs
}

// fromChild names the steps whose outputs the looprails the file runs
// decide: each looprail step, and each human step whose options reference
// the outputs of one of these, directly or through another human step.
func (v *validator) fromChild() map[string]bool {
	out := map[string]bool{}
	for _, s := range v.upstreamFirst() {
		switch {
		case s.Kind == KindLooprail:
			out[s.Name] = true
		case s.Kind == KindHuman && s.Input != nil && s.Input.OptionsRef != nil:
			r := s.Input.OptionsRef
			out[s.Name] = r.Parts[0] == "steps" && len(r.Parts) >= 2 && out[r.Parts[1]]
		}
	}
	return out
}

func (f *File) runsLooprails() bool {
	return slices.ContainsFunc(f.Steps, func(s *Step) bool { return s.Kind == KindLooprail })
}

// PassedInputs names the inputs of the looprail the looprail step s runs that
// it takes from parent's own inputs, static or derived, of the same names.
// A step with for_each takes them from each item instead, and passes none.
func (s *Step) PassedInputs(parent *File) []string {
	if s.Child == nil || s.ForEach != "" {
		return nil
	}
	var out []string
	for _, in := range s.Child.Static {
		if parent.hasInput(in.Name) {
			out = append(out, in.Name)
		}
	}
	return out
}

func (f *File) hasInput(name string) bool {
	return slices.ContainsFunc(f.Static, func(in Input) bool { return in.Name == name }) ||
		slices.ContainsFunc(f.Derived, func(d Derived) bool { return d.Name == name })
}

func isAgent(s *Step) bool {
	return s.Kind == KindAgent || s.Kind == KindAgentGate
}

// Briefs lists the hash of every brief the file and the looprails it runs
// read, by its Resolved path, so neither how the looprail path was typed
// nor a symlink on the way to it matters.
func (f *File) Briefs() map[string]string {
	out := maps.Clone(f.briefs)
	if out == nil {
		out = map[string]string{}
	}
	for _, s := range f.Steps {
		if s.Child != nil {
			maps.Copy(out, s.Child.Briefs())
		}
	}
	return out
}

// Files lists the hash of every looprail the file runs, directly or through
// others, by the path the looprail step names it with.
func (f *File) Files() map[string]string {
	out := map[string]string{}
	for _, s := range f.Steps {
		if s.Child != nil {
			out[s.Looprail] = s.Child.Hash
			maps.Copy(out, s.Child.Files())
		}
	}
	return out
}

// ChildLimits lists the limits of each looprail the file runs, each
// already resolved against the looprails it runs in turn.
func (f *File) ChildLimits() []map[string]int {
	var out []map[string]int
	for _, s := range f.Steps {
		if s.Child != nil {
			out = append(out, ResolveLimits(s.Child.Limits, s.Child.ChildLimits(), nil))
		}
	}
	return out
}

// WithOverrides returns the looprail a looprail step runs for one item: every
// override whose match holds for the item replaces the agent of each agent
// and agent-gate step, a later override winning. The file itself is not
// changed.
func (s *Step) WithOverrides(item any) *File {
	child := s.Child
	var agent *Agent
	fields, _ := item.(map[string]any)
	for _, o := range s.Override {
		if matches(o.Match, fields) {
			agent = o.Agent
		}
	}
	if agent == nil {
		return child
	}
	c := *child
	c.Steps = make([]*Step, len(child.Steps))
	for i, st := range child.Steps {
		cp := *st
		if isAgent(st) {
			a := *agent
			cp.Agent = &a
		}
		c.Steps[i] = &cp
	}
	return &c
}

func matches(match, fields map[string]any) bool {
	for k, want := range match {
		got, ok := fields[k]
		if !ok || !tmpl.Equal(got, want) {
			return false
		}
	}
	return true
}
