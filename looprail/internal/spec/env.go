package spec

import (
	"regexp"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec/tmpl"
)

// ReservedEnvPrefix starts the variables looprail sets for a step itself,
// LOOPRAIL_CURRENT_RUN_DIR and LOOPRAIL_OUTPUTS, and the ones it reads, such as
// LOOPRAIL_RUN_DIR.
const ReservedEnvPrefix = "LOOPRAIL_"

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
