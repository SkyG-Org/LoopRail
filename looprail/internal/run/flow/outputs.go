package flow

import (
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// declaredOutputs are the values of the [outputs] of the looprail f, which a
// looprail step reads as its own outputs and a run's front ends show when it
// ends, each taken from its step when that step passed. An output whose
// step was skipped, failed or never ran is left out, so a run that failed
// still hands back the outputs its passed steps set. An output from the
// state always has the value the run ended with.
func declaredOutputs(f *spec.File, steps []engine.StepState, state map[string]any) map[string]any {
	byName := map[string]engine.StepState{}
	for _, st := range steps {
		byName[st.Name] = st
	}
	out := map[string]any{}
	for _, o := range f.Outputs {
		p := o.Ref.Parts
		if p[0] == spec.StateNamespace {
			if v, ok := state[p[1]]; ok {
				out[o.Name] = v
			}
			continue
		}
		st, ok := byName[p[1]]
		if !ok || st.Status != engine.Passed {
			continue
		}
		if len(p) == 3 {
			if st.Entries != nil {
				out[o.Name] = st.Entries
			}
			continue
		}
		if v, ok := st.Outputs[p[3]]; ok {
			out[o.Name] = v
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
