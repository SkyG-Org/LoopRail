// Package design builds the design event of a looprail file: its steps and
// those of the looprails its looprail steps run, its state, its named
// agents and its limits. The --std protocol sends it as a run starts, and
// the page looprail render writes draws the file's state from it.
package design

import (
	"maps"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// Of is the design event of f: its steps and those of the looprails its
// looprail steps run, its state, its named agents and its limits. base is
// the folder f's looprail steps name their files from.
func Of(f *spec.File, base string) events.Design {
	d := events.Design{Event: "design", Looprail: f.Name, Description: f.Description, Path: absPath(f.Path, "."),
		State: designState(f), Steps: []events.DesignStep{}}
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
		ds := events.DesignStep{Step: prefix + st.Name, Kind: st.Kind, Description: st.Description, ForEach: st.ForEach, Agents: stepAgents(st),
			State: stepState(f, st), StateFile: readsStateFile(st), Takes: stepTakes(f, st, prefix)}
		for _, n := range st.Needs {
			ds.Needs = append(ds.Needs, prefix+n)
		}
		if st.OnFail != "" {
			ds.OnFail = prefix + st.OnFail
		}
		if st.Brief != "" {
			ds.Brief = absPath(st.Brief, f.Dir)
		}
		ds.Wait = designWait(st)
		if st.Kind == spec.KindScript {
			ds.Runtime = st.Runtime
		}
		if st.MaxLoops != nil {
			ds.MaxLoops = int(*st.MaxLoops)
		}
		if st.Child != nil {
			ds.Runs = &events.DesignRuns{Looprail: st.Child.Name, Description: st.Child.Description, Path: absPath(st.Child.Path, base),
				State: designState(st.Child), StateOutputs: stateOutputs(st.Child)}
		}
		out = append(out, ds)
		if st.Child != nil {
			out = designSteps(out, st.Child, base, prefix+st.Name+"/")
		}
	}
	return out
}

// designState is the entries of f's [state], in file order.
func designState(f *spec.File) []events.DesignState {
	var out []events.DesignState
	for _, s := range f.State {
		out = append(out, events.DesignState{Name: s.Name, Description: s.Description, Default: s.Default, Schema: s.Schema.Table()})
	}
	return out
}

// stateOutputs maps each of f's [outputs] taken from its state to the
// entry it is taken from.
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

// stepState names the state entries st's text references, each once, in
// the order f's [state] declares them.
func stepState(f *spec.File, st *spec.Step) []string {
	refs := map[string]bool{}
	for _, r := range st.Refs() {
		if len(r.Parts) >= 2 && r.Parts[0] == spec.StateNamespace {
			refs[r.Parts[1]] = true
		}
	}
	var out []string
	for _, s := range f.State {
		if refs[s.Name] {
			out = append(out, s.Name)
		}
	}
	return out
}

// stateFileVar matches $LOOPRAIL_STATE or ${LOOPRAIL_STATE}, and not
// $LOOPRAIL_STATE_UPDATES.
var stateFileVar = regexp.MustCompile(`\$\{LOOPRAIL_STATE\}|\$LOOPRAIL_STATE(?:[^A-Za-z0-9_]|$)`)

// readsStateFile says a shell or shell-gate step's run names the file that
// holds the state.
func readsStateFile(st *spec.Step) bool {
	if st.Kind != spec.KindShell && st.Kind != spec.KindShellGate {
		return false
	}
	return slices.ContainsFunc(st.Run, stateFileVar.MatchString)
}

// stepTakes are the step outputs st's text references, each once, in the
// order of f's steps and then by output name, every step under prefix.
func stepTakes(f *spec.File, st *spec.Step, prefix string) []events.DesignTake {
	type take struct {
		at     int
		step   string
		output string
	}
	var takes []take
	for _, r := range st.Refs() {
		p := r.Parts
		if len(p) < 4 || p[0] != "steps" || p[2] != "outputs" {
			continue
		}
		at := slices.IndexFunc(f.Steps, func(s *spec.Step) bool { return s.Name == p[1] })
		t := take{at: at, step: p[1], output: p[3]}
		if !slices.Contains(takes, t) {
			takes = append(takes, t)
		}
	}
	slices.SortStableFunc(takes, func(a, b take) int {
		if a.at != b.at {
			return a.at - b.at
		}
		return strings.Compare(a.output, b.output)
	})
	var out []events.DesignTake
	for _, t := range takes {
		out = append(out, events.DesignTake{Step: prefix + t.step, Output: t.output})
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

// designWait is a wait step's condition and settings, as st writes them,
// nil for a step of any other kind. until.api's headers and body are left
// out, as they may hold a secret written as is.
func designWait(st *spec.Step) *events.DesignWait {
	if st.Kind != spec.KindWait || st.Until == nil {
		return nil
	}
	w := &events.DesignWait{Until: st.Until.Condition(), Timeout: st.Timeout, RetryDelay: st.RetryDelay, Retries: st.Attempts() - 1}
	u := st.Until
	switch {
	case u.File != nil:
		w.Path, w.DeleteFile = u.File.Path, u.File.DeleteFile
	case u.Command != nil:
		w.Command = u.Command
	case u.API != nil:
		method := u.API.Method
		if method == "" {
			method = "GET"
		}
		poll := u.API.Poll
		if poll == "" {
			poll = spec.DefaultPoll.String()
		}
		w.API = &events.DesignWaitAPI{URL: u.API.URL, Method: strings.ToUpper(method), Poll: poll, WaitStatus: u.API.WaitStatus,
			FailStatus: u.API.FailStatus, MaxUnanswered: u.API.Unanswered()}
	}
	return w
}
