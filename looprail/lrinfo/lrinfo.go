// Package lrinfo is what nbot reads about looprails without running looprail:
// the spec `looprail spec` prints and a file's static inputs. It is the one
// package of looprail outside internal/, so nbot can import it, and it only
// passes on what looprail's own code produces, so the two can't drift apart.
package lrinfo

import (
	"maps"
	"slices"
	"sync"

	"github.com/SkyG-Org/LoopRail/looprail/internal/kinds"
	"github.com/SkyG-Org/LoopRail/looprail/internal/looprail"
	"github.com/SkyG-Org/LoopRail/looprail/internal/spec"
)

// The variables looprail reads to limit a run: the only models its agent steps
// may use, and the MCP servers every agent session gets.
const (
	ModelsEnv     = kinds.ModelsEnv
	MCPServersEnv = kinds.MCPServersEnv
)

// The same variables under their names from before the rename to looprails,
// which a looprail older than the rename, in a container that has not
// restarted yet, reads instead. Set both until the next release.
var (
	LegacyModelsEnv     = looprail.LegacyEnvName(ModelsEnv)
	LegacyMCPServersEnv = looprail.LegacyEnvName(MCPServersEnv)
)

var markdown = sync.OnceValues(spec.Markdown)

// Spec is the looprail file format, byte for byte what `looprail spec` prints.
func Spec() ([]byte, error) { return markdown() }

// Input is one static input. Required is true when it has no default.
type Input struct {
	Name        string   `json:"name"`
	Type        string   `json:"type"`
	Description string   `json:"description,omitempty"`
	Required    bool     `json:"required"`
	Default     any      `json:"default,omitempty"`
	Values      []string `json:"values,omitempty"`
	MinLength   *int     `json:"min_length,omitempty"`
	MaxLength   *int     `json:"max_length,omitempty"`
	Min         *float64 `json:"min,omitempty"`
	Max         *float64 `json:"max,omitempty"`
}

// Limit is a limit key the file sets or one of its steps counts against,
// with its max_parallel, or 0 when the file sets none.
type Limit struct {
	Key string `json:"key"`
	Max int    `json:"max,omitempty"`
}

// Looprail is what a looprail file says about itself.
type Looprail struct {
	Name        string
	Description string
	Inputs      []Input
	Limits      []Limit
}

// Describe loads and validates a looprail file as looprail does, without the
// files its looprail steps name, which looprail finds from where it runs.
func Describe(path string) (Looprail, error) {
	f, err := looprail.Load(path)
	if err != nil {
		return Looprail{}, err
	}
	w := Looprail{Name: f.Name, Description: f.Description, Inputs: []Input{}}
	for _, in := range f.Static {
		w.Inputs = append(w.Inputs, Input{
			Name: in.Name, Type: in.Type, Description: in.Description, Required: in.Default == nil, Default: in.Default, Values: in.Values,
			MinLength: intPtr(in.MinLength), MaxLength: intPtr(in.MaxLength), Min: in.Min, Max: in.Max,
		})
	}
	w.Limits = limits(f)
	return w, nil
}

// limits are the file's limit keys and those its own steps count against,
// sorted. The files its looprail steps name aren't loaded, so theirs are left
// out.
func limits(f *looprail.File) []Limit {
	keys := map[string]bool{}
	for k := range f.Limits {
		keys[k] = true
	}
	for _, s := range f.Steps {
		if k := s.LimitKey(); k != "" {
			keys[k] = true
		}
	}
	out := []Limit{}
	for _, k := range slices.Sorted(maps.Keys(keys)) {
		out = append(out, Limit{Key: k, Max: f.Limits[k]})
	}
	return out
}

// intPtr turns the loader's whole-number type into a plain *int, so callers
// outside looprail don't see looprail's internal types.
func intPtr(n *looprail.Int) *int {
	if n == nil {
		return nil
	}
	v := int(*n)
	return &v
}
