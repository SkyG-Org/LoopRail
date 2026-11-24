package std

import (
	"maps"
	"path/filepath"
	"reflect"
	"slices"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// Begin sends the design event, before the run asks anything and before
// its first step. base is the folder f's path is relative to.
func (s *Std) Begin(f *spec.File, base string) error {
	s.emit(design(f, base))
	return nil
}

// design is the design event of f: its steps and those of the looprails its
// looprail steps run, its named agents and its limits.
func design(f *spec.File, base string) events.Design {
	d := events.Design{Event: "design", Looprail: f.Name, Description: f.Description, Path: absPath(f.Path, "."), Steps: []events.DesignStep{}}
	d.Steps = designSteps(d.Steps, f, base, "")
	d.Agents = designAgents(f, base)
	if l := spec.ResolveLimits(f.Limits, f.ChildLimits(), nil); len(l) > 0 {
		d.Limits = l
	}
	return d
}

// designSteps appends f's steps to out, each looprail step followed by the
// steps of the looprail it runs, every name and reference under prefix.
func designSteps(out []events.DesignStep, f *spec.File, base, prefix string) []events.DesignStep {
	for _, st := range f.Steps {
		ds := events.DesignStep{Step: prefix + st.Name, Kind: st.Kind, Description: st.Description, ForEach: st.ForEach, Agents: stepAgents(st)}
		for _, n := range st.Needs {
			ds.Needs = append(ds.Needs, prefix+n)
		}
		if st.OnFail != "" {
			ds.OnFail = prefix + st.OnFail
		}
		if st.Brief != "" {
			ds.Brief = absPath(st.Brief, f.Dir)
		}
		if st.Child != nil {
			ds.Runs = &events.DesignRuns{Looprail: st.Child.Name, Description: st.Child.Description, Path: absPath(st.Child.Path, base)}
		}
		out = append(out, ds)
		if st.Child != nil {
			out = designSteps(out, st.Child, base, prefix+st.Name+"/")
		}
	}
	return out
}

// stepAgents are the named agents a step and its overrides name.
func stepAgents(st *spec.Step) []string {
	var out []string
	if st.Agent != nil && st.Agent.Name != "" {
		out = append(out, st.Agent.Name)
	}
	for _, o := range st.Override {
		if o.Agent != nil && o.Agent.Name != "" && !slices.Contains(out, o.Agent.Name) {
			out = append(out, o.Agent.Name)
		}
	}
	return out
}

// designAgents are the named agents f and the looprails it runs define. An
// agent a looprail it runs defines again, the same, is listed once with
// both files.
func designAgents(f *spec.File, base string) []events.DesignAgent {
	var out []events.DesignAgent
	var defs []*spec.NamedAgent
	for n, file := range looprails(f) {
		path := absPath(file.Path, base)
		if n == 0 {
			path = absPath(file.Path, ".")
		}
		for _, name := range slices.Sorted(maps.Keys(file.NamedAgents)) {
			a := file.NamedAgents[name]
			i := -1
			for j, o := range defs {
				if out[j].Name == name && o.Lifetime == a.Lifetime && reflect.DeepEqual(o.LLM, a.LLM) {
					i = j
					break
				}
			}
			if i >= 0 {
				if !slices.Contains(out[i].Files, path) {
					out[i].Files = append(out[i].Files, path)
				}
				continue
			}
			da := events.DesignAgent{Name: name, Lifetime: a.Lifetime, LLM: []events.DesignLLM{}, Files: []string{path}}
			for _, l := range a.LLM {
				da.LLM = append(da.LLM, events.DesignLLM{Provider: l.Provider, Model: l.Model, Command: l.Command})
			}
			defs = append(defs, a)
			out = append(out, da)
		}
	}
	return out
}

// looprails lists f and every looprail it runs, each once, in the order
// their steps show.
func looprails(f *spec.File) []*spec.File {
	out := []*spec.File{f}
	for _, st := range f.Steps {
		if st.Child == nil {
			continue
		}
		for _, c := range looprails(st.Child) {
			if !slices.Contains(out, c) {
				out = append(out, c)
			}
		}
	}
	return out
}

// absPath is path made absolute, a relative one taken from dir.
func absPath(path, dir string) string {
	if path == "" {
		return ""
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(dir, path)
	}
	if abs, err := filepath.Abs(path); err == nil {
		return abs
	}
	return path
}
