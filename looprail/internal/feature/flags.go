package feature

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Stage is where a flag is in its life.
type Stage string

// The stages.
const (
	// Preview is a live flag: its feature is off unless a person turns it
	// on.
	Preview Stage = "preview"
	// Retired is a flag that was removed: its feature is now always on, or
	// was taken out. A config file that still sets it loads, with a warning.
	Retired Stage = "retired"
)

// Flag is one feature flag. It has no default: every flag is off unless
// something turns it on, and a feature that should be on for everyone is
// no longer a flag.
type Flag struct {
	// Name is the key under [features], [a-z][a-z0-9_]*.
	Name string
	// Doc says what the flag turns on, in one line.
	Doc   string
	Stage Stage
	// Why says, for a retired flag, what became of its feature, such as
	// "the Gen view is always on".
	Why string
}

// Flags are every flag, live and retired. Adding a flag is one line here
// plus its feature's own gate, which asks userconfig.Feature; when it
// graduates, mark it Retired in the change that removes the gate.
var Flags = []Flag{
	{Name: Gen, Stage: Preview, Doc: "The Gen view: the operator writes a progress report on the run, drawn as a third page beside Simple and Expert."},
}

// The names of the live flags, which their gates ask userconfig.Feature.
const (
	// Gen turns on the operator's report turns and the page's Gen view.
	Gen = "gen"
)

// EnvPrefix starts the variable of every flag.
const EnvPrefix = "LOOPRAIL_FEATURE_"

// Env is the variable that outranks the config file for the flag name:
// LOOPRAIL_FEATURE_ and the name in upper case.
func Env(name string) string { return EnvPrefix + strings.ToUpper(name) }

// LookupFlag is the flag named name, live or retired.
func LookupFlag(name string) (Flag, bool) {
	i := slices.IndexFunc(Flags, func(f Flag) bool { return f.Name == name })
	if i < 0 {
		return Flag{}, false
	}
	return Flags[i], true
}

var flagName = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// Check says what is wrong with f as a line of the registry.
func (f Flag) Check() error {
	var errs []error
	if !flagName.MatchString(f.Name) {
		errs = append(errs, fmt.Errorf("flag %q: the name is not [a-z][a-z0-9_]*", f.Name))
	}
	if strings.TrimSpace(f.Doc) == "" {
		errs = append(errs, fmt.Errorf("flag %q has no doc", f.Name))
	}
	switch f.Stage {
	case Preview:
	case Retired:
		if strings.TrimSpace(f.Why) == "" {
			errs = append(errs, fmt.Errorf("flag %q is retired, and does not say why", f.Name))
		}
	default:
		errs = append(errs, fmt.Errorf("flag %q has the stage %q, not preview or retired", f.Name, f.Stage))
	}
	return errors.Join(errs...)
}

// CheckFlags says what is wrong with flags as a registry: each line, and a
// name given twice.
func CheckFlags(flags []Flag) error {
	var errs []error
	seen := map[string]bool{}
	for _, f := range flags {
		if err := f.Check(); err != nil {
			errs = append(errs, err)
		}
		if seen[f.Name] {
			errs = append(errs, fmt.Errorf("flag %q is registered twice", f.Name))
		}
		seen[f.Name] = true
	}
	return errors.Join(errs...)
}
