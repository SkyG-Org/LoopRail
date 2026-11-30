// Package lrinfo is what another program reads about looprails without running
// looprail: the pages of the spec `looprail spec` prints and a file's static
// inputs. It sits outside internal/ so that program can import it, and it only
// passes on what looprail's own code produces, so the two can't drift apart.
package lrinfo

import (
	"maps"
	"slices"
	"sync"

	"github.com/SkyG-Org/Looprail/looprail/internal/docgen/specdoc"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/kinds"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/lrp"
)

// The variables looprail reads to limit a run: the only models its agent steps
// may use, and the MCP servers every agent session gets.
const (
	ModelsEnv     = kinds.ModelsEnv
	MCPServersEnv = kinds.MCPServersEnv
)

// SpecURI is the MCP resource of the spec's index, and SpecURI/<name> the
// resource of each other page, so a program that serves the spec uses the
// same URIs as looprail mcp.
const SpecURI = specdoc.ResourceURI

// SpecVersion is the spec version this looprail reads.
const SpecVersion = spec.Version

var pages = sync.OnceValues(specdoc.Pages)

// Migration is the guide that moves a file to a breaking spec version. From
// is the version it moves from, Page the
// spec page that holds it and Text that page, byte for byte what `looprail
// spec <page>` prints.
type Migration struct {
	From string
	To   string
	LRPs []int
	Page string
	Text []byte
}

// Migrations lists every guide, by the version it goes to.
func Migrations() ([]Migration, error) {
	all, err := lrp.Migrations()
	if err != nil {
		return nil, err
	}
	out := make([]Migration, 0, len(all))
	for _, m := range all {
		page := MigrationPage(m.To)
		text, err := SpecPageText(page)
		if err != nil {
			return nil, err
		}
		out = append(out, Migration{From: m.From, To: m.To, LRPs: m.LRPs, Page: page, Text: text})
	}
	return out, nil
}

// MigrationPage is the spec page of the guide to version to.
func MigrationPage(to string) string { return "migrations/" + to }

// SpecPage is one page of the looprail file format. Name is what `looprail
// spec <name>` takes, and Path where the page is in docs/spec of the repo.
type SpecPage struct {
	Name    string
	Path    string
	Title   string
	Summary string
}

// Spec is the index of the looprail file format, byte for byte what
// `looprail spec` prints. It names every page.
func Spec() ([]byte, error) { return SpecPageText(specdoc.IndexName) }

// SpecPages lists every page of the format, the index first, in the order
// the index lists them.
func SpecPages() []SpecPage {
	var out []SpecPage
	for _, p := range specdoc.List() {
		out = append(out, SpecPage{Name: p.Name, Path: p.Path, Title: p.Title, Summary: p.Summary})
	}
	return out
}

// SpecPageText is one page, byte for byte what `looprail spec <name>`
// prints. A name the format has no page for is an error that lists them.
func SpecPageText(name string) ([]byte, error) {
	all, err := pages()
	if err != nil {
		return nil, err
	}
	name = specdoc.PageName(name)
	for _, p := range all {
		if p.Name == name {
			return p.Text, nil
		}
	}
	return nil, specdoc.NoPageError{Name: name}
}

// SpecAll is every page as one document, what `looprail spec --all` prints.
func SpecAll() ([]byte, error) { return all() }

var all = sync.OnceValues(specdoc.All)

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
	// Schema is the input's JSON Schema. The fields above are the 0.x
	// spelling of it, which a later version removes.
	Schema map[string]any `json:"schema,omitempty"`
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
	f, err := spec.Load(path)
	if err != nil {
		return Looprail{}, err
	}
	w := Looprail{Name: f.Name, Description: f.Description, Inputs: []Input{}}
	for _, in := range f.Static {
		w.Inputs = append(w.Inputs, Input{
			Name: in.Name, Type: in.Type, Description: in.Description, Required: in.Default == nil, Default: in.Default, Values: in.Values,
			MinLength: intPtr(in.MinLength), MaxLength: intPtr(in.MaxLength), Min: in.Min, Max: in.Max, Schema: in.Schema.Table(),
		})
	}
	w.Limits = limits(f)
	return w, nil
}

// limits are the file's limit keys and those its own steps count against,
// sorted. The files its looprail steps name aren't loaded, so theirs are left
// out.
func limits(f *spec.File) []Limit {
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
func intPtr(n *spec.Int) *int {
	if n == nil {
		return nil
	}
	v := int(*n)
	return &v
}
