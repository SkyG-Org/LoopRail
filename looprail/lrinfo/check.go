package lrinfo

import (
	"maps"
	"path/filepath"
	"slices"

	"github.com/BurntSushi/toml"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// Step is one step of a looprail, as a preview lists it.
type Step struct {
	Name        string
	Kind        string
	Description string
	// Looprail is the file a looprail step runs.
	Looprail string
}

// Checked is a looprail that loaded with every looprail it runs.
type Checked struct {
	Looprail
	Steps []Step
	// Reads is every file a run reads besides the looprail itself: its
	// briefs and the looprails its looprail steps name, with theirs, as
	// absolute paths with their symlinks resolved, as the checkpoint keys
	// the briefs, sorted.
	Reads []string
}

// Check loads and validates a looprail file as `looprail run` started in base
// does, with every looprail its looprail steps name, which are relative to
// base.
func Check(path, base string) (Checked, error) {
	f, err := spec.Load(path)
	if err != nil {
		return Checked{}, err
	}
	if err := f.LoadRuns(base); err != nil {
		return Checked{}, err
	}
	d, err := Describe(path)
	if err != nil {
		return Checked{}, err
	}
	c := Checked{Looprail: d}
	for _, s := range f.Steps {
		c.Steps = append(c.Steps, Step{Name: s.Name, Kind: s.Kind, Description: s.Description, Looprail: s.Looprail})
	}
	reads := map[string]bool{}
	for p := range f.Briefs() {
		reads[p] = true
	}
	for p := range f.Files() {
		if !filepath.IsAbs(p) {
			p = filepath.Join(base, p)
		}
		reads[spec.Resolved(p)] = true
	}
	c.Reads = slices.Sorted(maps.Keys(reads))
	return c, nil
}

// Outline lists the steps of a looprail file in file
// order, from its text alone. It checks nothing else: a brief isn't read and
// a step that wouldn't load is listed as it is written. It is for showing a
// file that is somewhere else, such as in a container's home.
func Outline(data []byte) ([]Step, error) {
	var raw struct {
		Step map[string][]struct {
			Kind        string `toml:"kind"`
			Description string `toml:"description"`
			Looprail    string `toml:"looprail"`
		} `toml:"step"`
	}
	md, err := toml.Decode(string(data), &raw)
	if err != nil {
		return nil, err
	}
	var out []Step
	seen := map[string]bool{}
	for _, k := range md.Keys() {
		if len(k) == 2 && k[0] == "step" && !seen[k[1]] {
			seen[k[1]] = true
			for _, s := range raw.Step[k[1]] {
				out = append(out, Step{Name: k[1], Kind: s.Kind, Description: s.Description, Looprail: s.Looprail})
			}
		}
	}
	return out, nil
}
