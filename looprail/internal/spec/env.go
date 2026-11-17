package spec

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/SkyG-Org/LoopRail/looprail/internal/spec/tmpl"
)

// ReservedEnvPrefix starts the variables looprail sets for a step itself,
// NBOT_LR_RUN_DIR and NBOT_LR_OUTPUTS, and any it adds later.
const ReservedEnvPrefix = "NBOT_LR_"

// ReservedEnv are the other variables a step's env may not set: looprail
// finds agent.command[0] on its own PATH, so a PATH for the harness would
// differ from the one it was found and checked on, and it starts the
// harness in the step's cwd, which PWD would contradict.
var ReservedEnv = []string{"PATH", "PWD"}

// EnvNamePattern is what a variable's name must match.
const EnvNamePattern = `^[A-Za-z_][A-Za-z0-9_]*$`

var envName = regexp.MustCompile(EnvNamePattern)

// EnvReserved reports whether a step's env may not set the variable.
func EnvReserved(name string) bool {
	return strings.HasPrefix(name, ReservedEnvPrefix) || slices.Contains(ReservedEnv, name)
}

func (v *validator) env(s *Step) {
	for _, name := range sortedKeys(s.Env) {
		field := s.Field + ".env." + tmpl.QuoteName(name)
		switch {
		case !envName.MatchString(name):
			v.add(field, ruleEnvName)
		case EnvReserved(name):
			v.add(field, ruleEnvReserved, name, "a step's env", strings.Join(ReservedEnv, ", "), ReservedEnvPrefix)
		}
		if strings.ContainsRune(s.Env[name], 0) {
			v.add(field, ruleEnvNUL)
		}
	}
}

// LegacyEnvPrefix starts the names the variables had before the rename to
// looprails. For one release looprail still reads them, warning once, and
// sets them for a step next to the new ones.
const LegacyEnvPrefix = "NBOT_WF_"

var warnedEnv sync.Map

// LegacyEnvName is the old name of a variable that starts with
// ReservedEnvPrefix, or "" for any other.
func LegacyEnvName(name string) string {
	rest, ok := strings.CutPrefix(name, ReservedEnvPrefix)
	if !ok {
		return ""
	}
	return LegacyEnvPrefix + rest
}

// LookupEnv reads the variable name, or else its old name, with a warning
// on stderr the first time only the old name is set.
func LookupEnv(name string) (string, bool) {
	if v, ok := os.LookupEnv(name); ok {
		return v, true
	}
	old := LegacyEnvName(name)
	if old == "" {
		return "", false
	}
	v, ok := os.LookupEnv(old)
	if ok {
		if _, warned := warnedEnv.LoadOrStore(old, true); !warned {
			fmt.Fprintf(os.Stderr, "looprail: %s is deprecated, set %s instead\n", old, name)
		}
	}
	return v, ok
}

// Getenv is LookupEnv's value.
func Getenv(name string) string {
	v, _ := LookupEnv(name)
	return v
}

// EnvPair is name=value for a step's environment, followed by the same
// value under the variable's old name.
func EnvPair(name, value string) []string {
	out := []string{name + "=" + value}
	if old := LegacyEnvName(name); old != "" {
		out = append(out, old+"="+value)
	}
	return out
}
