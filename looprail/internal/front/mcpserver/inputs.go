package mcpserver

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The inputs of a run's looprail steps' runs, which a status leaves out
// since a nested run repeats them under every prefix: the index of the
// prefixes, and the values under one.

// InputsOutput is the index of a run's inputs: each run's prefix with the
// names of its inputs and the size of each value.
type InputsOutput struct {
	RunID string           `json:"run_id"`
	Runs  []InputRunOutput `json:"runs" std:"run.inputs" jsonschema:"each run with inputs, by its prefix, the run itself first"`
}

// InputRunOutput is one run of InputsOutput.
type InputRunOutput struct {
	Prefix string         `json:"prefix" std:"run.inputs" jsonschema:"the prefix the run's steps show under, as checks[1]/, empty for the run itself"`
	Sizes  map[string]int `json:"sizes" std:"run.inputs" jsonschema:"each input's name, with the size of its value as JSON, in bytes"`
}

// PrefixInputsOutput is the input values of one run, by its prefix.
type PrefixInputsOutput struct {
	RunID  string         `json:"run_id"`
	Prefix string         `json:"prefix" std:"run.inputs" jsonschema:"the prefix the run's steps show under, as checks[1]/"`
	Inputs map[string]any `json:"inputs" std:"run.inputs" jsonschema:"the run's input values, each whole"`
}

// inputsOutput is the index of the inputs of the run rv.
func inputsOutput(rv runView) InputsOutput {
	out := InputsOutput{RunID: rv.facts.ID, Runs: []InputRunOutput{}}
	for _, prefix := range slices.Sorted(maps.Keys(rv.m.Inputs)) {
		in := rv.m.Inputs[prefix]
		r := InputRunOutput{Prefix: prefix, Sizes: map[string]int{}}
		for name, v := range in {
			b, _ := json.Marshal(v)
			r.Sizes[name] = len(b)
		}
		out.Runs = append(out.Runs, r)
	}
	return out
}

// prefixInputsOutput is the input values of the run of the run rv whose
// steps show under prefix, with or without its last slash.
func prefixInputsOutput(rv runView, prefix string) (PrefixInputsOutput, error) {
	if prefix != "" && !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}
	in, ok := rv.m.Inputs[prefix]
	if !ok {
		return PrefixInputsOutput{}, missing("run %s has no inputs under the prefix %q", rv.facts.ID, prefix)
	}
	return PrefixInputsOutput{RunID: rv.facts.ID, Prefix: prefix, Inputs: in}, nil
}

type inputsIn struct {
	RunID  string `json:"run_id" jsonschema:"the run's id, as start_looprail or get_looprail_status gave it"`
	Prefix string `json:"prefix,omitempty" jsonschema:"the prefix of a looprail step's run, as checks[1]/, for its input values whole; the index of every run's inputs and their sizes when left out"`
}

func (h *handlers) inputs(_ context.Context, _ *mcp.CallToolRequest, in inputsIn) (*mcp.CallToolResult, any, error) {
	return h.readPart(in.RunID, runRef{part: partInputs, arg: in.Prefix})
}
