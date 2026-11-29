package spec

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec/lrp"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/tmpl"
)

// Deprecated is why a field or kind is on its way out of the format: the
// spec version that deprecated it, the LRP that did, and what to use
// instead. It stays in the format until the next major.
type Deprecated struct {
	Version string
	LRP     int
	Use     string
	// Only says in the field tables where the field is deprecated, for a
	// field that is so only on some rows, such as an llm row of a non-ACP
	// provider. It is empty for a field deprecated wherever it is set.
	Only string
	// Row, when set, makes the field deprecated on the llm rows of the
	// file's named agents it reports on, and nowhere else: the generic
	// pass over a file's fields skips it, since it cannot see the row's
	// values. It reports whether the row sets the field deprecated, and a
	// detail to show after the field, such as the provider's name.
	Row func(f *File, l *LLM) (deprecated bool, detail string)
}

// The spec versions that deprecated the inline agent, by LRP-0030, and the
// non-ACP providers, by LRP-0035.
const (
	inlineAgentDeprecatedIn = "0.9.0"
	nonACPDeprecatedIn      = "0.10.0"
)

const (
	useNamedLLM    = "a row of the named agent's llm"
	useACPProvider = "an ACP harness: pi or goose, or a [harnesses.<name>] table"
	nonACPRow      = "an llm row of `ollama`, `openai`, `openrouter`, `openai-compatible`, `commandcode` or `goinfer`, with no `command`"
)

// nonACP reports whether the llm row runs a backend looprail calls itself:
// a provider of HTTPProviders that the file adds no harness of, on a row
// with no command.
func nonACP(f *File, l *LLM) bool {
	if l.Command != nil || !slices.Contains(HTTPProviders, l.Provider) {
		return false
	}
	_, extra := f.Harnesses[l.Provider]
	return !extra
}

// DeprecatedTable holds the deprecated fields and kinds, keyed by place as
// SinceTable is.
var DeprecatedTable = map[string]Deprecated{
	"agent.provider": {Version: inlineAgentDeprecatedIn, LRP: 30, Use: useNamedLLM},
	"agent.command":  {Version: inlineAgentDeprecatedIn, LRP: 30, Use: useNamedLLM},
	"agent.model":    {Version: inlineAgentDeprecatedIn, LRP: 30, Use: "`model` on a row of the named agent's llm"},
	"llm.provider": {Version: nonACPDeprecatedIn, LRP: 35, Only: nonACPRow, Use: useACPProvider,
		Row: func(f *File, l *LLM) (bool, string) {
			return nonACP(f, l), fmt.Sprintf(" %q", l.Provider)
		}},
	"llm.endpoint": {Version: nonACPDeprecatedIn, LRP: 35, Only: nonACPRow, Use: "an ACP harness, which takes no endpoint",
		Row: func(f *File, l *LLM) (bool, string) { return l.Endpoint != "" && nonACP(f, l), "" }},
	"llm.auth_env": {Version: nonACPDeprecatedIn, LRP: 35, Only: nonACPRow, Use: "an ACP harness, which takes no auth_env",
		Row: func(f *File, l *LLM) (bool, string) { return l.AuthEnv != "" && nonACP(f, l), "" }},
	"llm.model": {Version: nonACPDeprecatedIn, LRP: 35, Only: "the path to a `.gguf` file on a `goinfer` row", Use: "the model as the ACP harness names it",
		Row: func(f *File, l *LLM) (bool, string) {
			return l.Provider == ProviderGoinfer && nonACP(f, l) && strings.HasSuffix(strings.ToLower(l.Model), ".gguf"), ""
		}},
}

// rowPlaces are the places of an llm row that may be deprecated, in the order
// a row reports them.
var rowPlaces = []string{"llm.provider", "llm.endpoint", "llm.auth_env", "llm.model"}

// Deprecation is one deprecated field or kind a file sets: Field is where,
// as step.x.foo, and Place its key in DeprecatedTable.
type Deprecation struct {
	Field string
	Place string
	Deprecated
}

func (d Deprecation) String() string {
	s := fmt.Sprintf("%s is deprecated since %s (%s)", d.Field, d.Version, lrp.ID(d.LRP))
	if d.Use != "" {
		s += "; use " + d.Use
	}
	return s
}

// Deprecations lists the deprecated fields and kinds the file sets, in the
// order it sets them, and then those of its named agents' llm rows.
func (f *File) Deprecations() []Deprecation {
	var out []Deprecation
	add := func(field, place string) {
		if d, ok := DeprecatedTable[place]; ok && d.Row == nil {
			out = append(out, Deprecation{Field: field, Place: place, Deprecated: d})
		}
	}
	for _, u := range f.fields {
		add(u.field, u.place)
	}
	for _, s := range f.Steps {
		add(s.Field+".kind", KindPlace(s.Kind))
	}
	return append(out, f.rowDeprecations()...)
}

// rowDeprecations lists the deprecated fields of the llm rows of the file's
// named agents, as agents.<name>.llm[<i>].<key>, each row on its own.
func (f *File) rowDeprecations() []Deprecation {
	var places []string
	for _, p := range rowPlaces {
		if DeprecatedTable[p].Row != nil {
			places = append(places, p)
		}
	}
	var out []Deprecation
	for _, name := range slices.Sorted(maps.Keys(f.NamedAgents)) {
		for i, l := range f.NamedAgents[name].LLM {
			for _, place := range places {
				d := DeprecatedTable[place]
				if hit, detail := d.Row(f, l); hit {
					key := place[strings.LastIndex(place, ".")+1:]
					field := fmt.Sprintf("agents.%s.llm[%d].%s%s", tmpl.QuoteName(name), i, key, detail)
					out = append(out, Deprecation{Field: field, Place: place, Deprecated: d})
				}
			}
		}
	}
	return out
}

// DeprecationLines lists the warning of each deprecated field the file
// sets, and of each looprail it runs, those naming that looprail's file.
func (f *File) DeprecationLines() []string {
	var out []string
	seen := map[string]bool{}
	var walk func(f *File, prefix string)
	walk = func(f *File, prefix string) {
		for _, d := range f.Deprecations() {
			out = append(out, prefix+d.String())
		}
		for _, s := range f.Steps {
			if s.Child != nil && !seen[s.Child.Path] {
				seen[s.Child.Path] = true
				walk(s.Child, s.Child.Path+": ")
			}
		}
	}
	walk(f, "")
	return out
}

// fieldUses lists each field the keys of a file pass through, once.
func fieldUses(keys []toml.Key) []placeUse {
	var out []placeUse
	seen := map[string]bool{}
	for _, k := range keys {
		for _, u := range keyPlaces(k) {
			if !seen[u.field] {
				seen[u.field] = true
				out = append(out, u)
			}
		}
	}
	return out
}
