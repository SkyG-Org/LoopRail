package std

import (
	"maps"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/kinds"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// Design is the design event of f: its steps and those of the looprails its
// looprail steps run, its named agents, its limits and its [state]. What
// the steps read of the state, and the outputs they take, it gives only
// when one of the looprails declares a [state].
func Design(f *spec.File, base string) events.Design {
	d := events.Design{Event: "design", Looprail: f.Name, Description: f.Description, Path: absPath(f.Path, "."), Steps: []events.DesignStep{}}
	stateful := slices.ContainsFunc(looprails(f), func(l *spec.File) bool { return len(l.State) > 0 })
	d.Steps = designSteps(d.Steps, f, base, "", stateful)
	d.State = designState(f)
	d.Agents = designAgents(f, base)
	if l := spec.ResolveLimits(f.Limits, f.ChildLimits(), nil); len(l) > 0 {
		d.Limits = l
	}
	return d
}

// designSteps appends f's steps to out, each looprail step followed by the
// steps of the looprail it runs, every name and reference under prefix.
func designSteps(out []events.DesignStep, f *spec.File, base, prefix string, stateful bool) []events.DesignStep {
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
		if stateful {
			ds.State, ds.Takes = stepRefs(st, prefix)
			ds.StateFile = readsStateFile(st)
		}
		if st.Child != nil {
			ds.Runs = &events.DesignRuns{Looprail: st.Child.Name, Description: st.Child.Description, Path: absPath(st.Child.Path, base),
				State: designState(st.Child), StateOutputs: stateOutputs(st.Child)}
		}
		out = append(out, ds)
		if st.Child != nil {
			out = designSteps(out, st.Child, base, prefix+st.Name+"/", stateful)
		}
	}
	return out
}

// designState is f's [state], in file order, nil when it declares none.
func designState(f *spec.File) []events.DesignState {
	var out []events.DesignState
	for _, sv := range f.State {
		ds := events.DesignState{Name: sv.Name, Type: sv.Type, Description: sv.Description, Default: sv.Initial()}
		if sv.Type == "enum" {
			ds.Values = sv.Values
		}
		if sv.Type == "list" {
			for _, name := range slices.Sorted(maps.Keys(sv.Items)) {
				it := sv.Items[name]
				di := events.DesignStateItem{Name: name, Type: it.Type, Description: it.Description}
				if it.Type == "enum" {
					di.Values = it.Values
				}
				ds.Items = append(ds.Items, di)
			}
		}
		out = append(out, ds)
	}
	return out
}

// stateOutputs maps each of f's [outputs] whose from is the state to the
// entry it names, nil when none is.
func stateOutputs(f *spec.File) map[string]string {
	var out map[string]string
	for _, o := range f.Outputs {
		if p := o.Ref.Parts; len(p) == 2 && p[0] == spec.StateNamespace {
			if out == nil {
				out = map[string]string{}
			}
			out[o.Name] = p[1]
		}
	}
	return out
}

// stepRefs are the state entries and the outputs of other steps st's text
// references, each once, the steps under prefix.
func stepRefs(st *spec.Step, prefix string) (state []string, takes []events.DesignTake) {
	for _, r := range st.Refs() {
		p := r.Parts
		switch {
		case len(p) == 2 && p[0] == spec.StateNamespace:
			if !slices.Contains(state, p[1]) {
				state = append(state, p[1])
			}
		case len(p) >= 4 && p[0] == "steps" && p[2] == "outputs":
			if t := (events.DesignTake{Step: prefix + p[1], Output: p[3]}); !slices.Contains(takes, t) {
				takes = append(takes, t)
			}
		}
	}
	return state, takes
}

// stateEnv matches the name of the state file's variable, and not that of
// the updates file, which it begins.
var stateEnv = regexp.MustCompile(`\b` + kinds.StateEnv + `\b`)

// readsStateFile says st is a shell or shell-gate step whose run names the
// state file's variable.
func readsStateFile(st *spec.Step) bool {
	if st.Kind != spec.KindShell && st.Kind != spec.KindShellGate {
		return false
	}
	return slices.ContainsFunc(st.Run, stateEnv.MatchString)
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
