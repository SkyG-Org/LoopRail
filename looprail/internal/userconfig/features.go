package userconfig

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/feature"
)

// FeaturesSection is the table of the feature flags, which the file has as
// soon as one flag is registered in feature.Flags.
const FeaturesSection = "features"

// featureKeys are the keys of the live flags: features.<name>, a boolean
// that is off by default, with LOOPRAIL_FEATURE_<NAME> over it.
func featureKeys() []Key {
	var keys []Key
	for _, f := range feature.Flags {
		if f.Stage != feature.Preview {
			continue
		}
		keys = append(keys, Key{Name: FeaturesSection + "." + f.Name, Type: Bool, Default: "false", Doc: f.Doc, Env: feature.Env(f.Name)})
	}
	return keys
}

// Feature says whether the flag name, as feature.Flags names it, is on:
// LOOPRAIL_FEATURE_<NAME> in e, then features.<name> in f, then off. f may
// be nil, for no file. It is the only way code asks whether a flag is on.
// A variable that is no boolean counts as unset here: a command that loads
// settings has already stopped on it, with CheckEnvironment. A name that is
// no live flag is a programming error, which panics in a test binary and is
// off otherwise.
func Feature(f *File, e Environment, name string) bool {
	k, ok := Lookup(FeaturesSection + "." + name)
	if !ok {
		if testing.Testing() {
			panic(fmt.Sprintf("userconfig.Feature(%q): there is no such flag in feature.Flags", name))
		}
		return false
	}
	if f == nil {
		f = &File{}
	}
	on, _ := f.Setting(k, e).Value.(bool)
	return on
}

// CheckEnvironment says what is wrong with the variables of e that outrank
// the file: a flag's variable that is not empty and no boolean.
func CheckEnvironment(e Environment) error {
	if e.Getenv == nil {
		return nil
	}
	for _, k := range Keys {
		if k.Section() != FeaturesSection {
			continue
		}
		v := strings.TrimSpace(e.Getenv(k.Env))
		if _, ok := ParseBool(v); v != "" && !ok {
			return fmt.Errorf("%s=%s: %s takes on, off, true, false, 1, 0, yes or no", k.Env, v, k.Name)
		}
	}
	return nil
}

// Retired is the line that says name, such as features.gen, is a flag that
// was removed, and how to take it out of the file, when it is one.
func Retired(name string) (string, bool) {
	field, ok := strings.CutPrefix(name, FeaturesSection+".")
	if !ok {
		return "", false
	}
	f, ok := feature.LookupFlag(field)
	if !ok || f.Stage != feature.Retired {
		return "", false
	}
	return fmt.Sprintf("%s is no longer a flag (%s); remove it with: looprail config unset %s", name, f.Why, name), true
}

// hasFlags says whether any flag is registered, live or retired, so the
// file has a [features] table.
func hasFlags() bool { return len(feature.Flags) > 0 }

// RegisterFlags adds flags to feature.Flags for the test t, and rebuilds
// Keys with them, until t ends. A test that calls it must not run in
// parallel with others, since both are package variables.
func RegisterFlags(t testing.TB, flags ...feature.Flag) {
	t.Helper()
	all := append(slices.Clone(feature.Flags), flags...)
	if err := feature.CheckFlags(all); err != nil {
		t.Fatal(err)
	}
	oldFlags, oldKeys := feature.Flags, Keys
	t.Cleanup(func() { feature.Flags, Keys = oldFlags, oldKeys })
	feature.Flags = all
	Keys = buildKeys()
}
