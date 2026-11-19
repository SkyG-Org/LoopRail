package spec

import (
	"fmt"

	"github.com/BurntSushi/toml"

	"github.com/SkyG-Org/LoopRail/looprail/internal/spec/lrp"
)

// Deprecated is why a field or kind is on its way out of the format: the
// spec version that deprecated it, the LRP that did, and what to use
// instead. It stays in the format until the next major.
type Deprecated struct {
	Version string
	LRP     int
	Use     string
}

// DeprecatedTable holds the deprecated fields and kinds, keyed by place as
// SinceTable is.
var DeprecatedTable = map[string]Deprecated{}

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
// order it sets them.
func (f *File) Deprecations() []Deprecation {
	var out []Deprecation
	add := func(field, place string) {
		if d, ok := DeprecatedTable[place]; ok {
			out = append(out, Deprecation{Field: field, Place: place, Deprecated: d})
		}
	}
	for _, u := range f.fields {
		add(u.field, u.place)
	}
	for _, s := range f.Steps {
		add(s.Field+".kind", KindPlace(s.Kind))
	}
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
