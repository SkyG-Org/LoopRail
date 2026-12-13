package render

import (
	"encoding/json"
	"html/template"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/design"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// stateData is the part of a looprail's design event that the scripts
// drawing [state] read, as the live page gets it from the run: the state
// the looprail declares, and for each step, as the design names it, the
// entries it references, whether it reads the state's file, the outputs
// it takes and, on a looprail step, the state of the looprail it runs and
// the outputs that looprail hands back from it.
type stateData struct {
	Looprail string               `json:"looprail"`
	Path     string               `json:"path"`
	State    []events.DesignState `json:"state,omitempty"`
	Steps    []stateStep          `json:"steps"`
}

// stateStep is one step of stateData, its fields those of the design's.
type stateStep struct {
	Step      string              `json:"step"`
	State     []string            `json:"state,omitempty"`
	StateFile bool                `json:"state_file,omitempty"`
	Takes     []events.DesignTake `json:"takes,omitempty"`
	Runs      *events.DesignRuns  `json:"runs,omitempty"`
}

// stateOf is the state data of f from its design event, base what its
// looprail steps' paths are relative to, or nil when neither f nor a
// looprail it runs declares state.
func stateOf(f *spec.File, base string) *stateData {
	d := design.Of(f, base)
	out := &stateData{Looprail: d.Looprail, Path: d.Path, State: d.State, Steps: []stateStep{}}
	any := len(d.State) > 0
	for _, s := range d.Steps {
		out.Steps = append(out.Steps, stateStep{Step: s.Step, State: s.State, StateFile: s.StateFile, Takes: s.Takes, Runs: s.Runs})
		if s.Runs != nil && len(s.Runs.State) > 0 {
			any = true
		}
	}
	if !any {
		return nil
	}
	return out
}

// StateJSON is the state data as the page carries it, in a script element:
// json.Marshal escapes every <, so it holds no </script>.
func (s *stateData) StateJSON() (template.JS, error) {
	b, err := json.Marshal(s)
	if err != nil {
		return "", err
	}
	return template.JS(b), nil
}
