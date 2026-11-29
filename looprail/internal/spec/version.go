package spec

import (
	"fmt"
	"strconv"
	"strings"
)

// Version is the spec version this looprail reads. It loads any file of the
// same major whose version is no higher.
const Version = "0.10.0"

// SpecVersion is a MAJOR.MINOR.PATCH spec version.
type SpecVersion struct {
	Major, Minor, Patch int
}

// ParseVersion reads a strict MAJOR.MINOR.PATCH: no leading v, no pre-release
// or build, no missing part and no leading zero.
func ParseVersion(s string) (SpecVersion, error) {
	bad := ruleSpecFormat.Err(s, Version)
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return SpecVersion{}, bad
	}
	var n [3]int
	for i, p := range parts {
		if p == "" || strings.Trim(p, "0123456789") != "" || (len(p) > 1 && p[0] == '0') {
			return SpecVersion{}, bad
		}
		v, err := strconv.Atoi(p)
		if err != nil {
			return SpecVersion{}, bad
		}
		n[i] = v
	}
	return SpecVersion{Major: n[0], Minor: n[1], Patch: n[2]}, nil
}

func (v SpecVersion) String() string {
	return fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch)
}

// Compare returns -1, 0 or 1 as v is lower than, equal to or higher than w.
func (v SpecVersion) Compare(w SpecVersion) int {
	for _, d := range [...]int{v.Major - w.Major, v.Minor - w.Minor, v.Patch - w.Patch} {
		switch {
		case d < 0:
			return -1
		case d > 0:
			return 1
		}
	}
	return 0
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
