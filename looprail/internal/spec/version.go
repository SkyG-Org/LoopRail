package spec

import (
	"github.com/SkyG-Org/Looprail/looprail/lrp"
)

// Version is the spec version this looprail reads. It loads any file of the
// same major whose version is no higher.
const Version = "1.2.5"

// SpecVersion is a MAJOR.MINOR.PATCH spec version, which lrp.Version
// parses and orders.
type SpecVersion = lrp.Version

// ParseVersion reads a strict MAJOR.MINOR.PATCH, as lrp.ParseVersion does,
// and fails with the rule a bad spec_version breaks.
func ParseVersion(s string) (SpecVersion, error) {
	v, err := lrp.ParseVersion(s)
	if err != nil {
		return SpecVersion{}, ruleSpecFormat.Err(s, Version)
	}
	return v, nil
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
