package spec

import (
	"github.com/SkyG-Org/Looprail/looprail/lrp"
)

// Version is the spec version this looprail reads. It loads any file of the
// same major whose version is no higher.
const Version = "1.2.5"

// SpecVersion is a MAJOR.MINOR.PATCH spec version. It has the fields of
// lrp.Version, which parses and orders it.
type SpecVersion struct {
	Major, Minor, Patch int
}

// ParseVersion reads a strict MAJOR.MINOR.PATCH, as lrp.ParseVersion does,
// and fails with the rule a bad spec_version breaks.
func ParseVersion(s string) (SpecVersion, error) {
	v, err := lrp.ParseVersion(s)
	if err != nil {
		return SpecVersion{}, ruleSpecFormat.Err(s, Version)
	}
	return SpecVersion(v), nil
}

func (v SpecVersion) String() string {
	return lrp.Version(v).String()
}

// Compare returns -1, 0 or 1 as v is lower than, equal to or higher than w.
func (v SpecVersion) Compare(w SpecVersion) int {
	return lrp.Version(v).Compare(lrp.Version(w))
}

// SupportedBy tells whether a looprail that reads spec r loads a file of
// spec v: the same major, and no higher.
func (v SpecVersion) SupportedBy(r SpecVersion) bool {
	return v.Major == r.Major && v.Compare(r) <= 0
}

// Supports tells whether this looprail loads a file of spec v.
func Supports(v SpecVersion) bool {
	return v.SupportedBy(current)
}

// Current is Version, parsed.
func Current() SpecVersion {
	return current
}

var current = mustParseVersion(Version)

func mustParseVersion(s string) SpecVersion {
	v, err := ParseVersion(s)
	if err != nil {
		panic(err)
	}
	return v
}
