package spec

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// The kind limits cap the steps of each kind running at once across every
// run of one user, whichever run or server started them. They count load,
// where a looprail's own [limits] cap one run.
const (
	KindLimitAgent  = "agent"
	KindLimitShell  = "shell"
	KindLimitMCP    = "mcp"
	KindLimitAPI    = "api"
	KindLimitScript = "script"
)

var KindLimitKeys = []string{KindLimitAgent, KindLimitShell, KindLimitMCP, KindLimitAPI, KindLimitScript}

// DefaultKindLimits are the kind limits when nothing overrides them: 30
// agents, 10 shells per CPU, 50 MCP calls, 50 API calls and 4 script steps
// per CPU.
func DefaultKindLimits(cpus int) map[string]int {
	return map[string]int{KindLimitAgent: 30, KindLimitShell: max(cpus, 1) * 10, KindLimitMCP: 50, KindLimitAPI: 50, KindLimitScript: max(cpus, 1) * 4}
}

// KindLimit is the kind limit a step counts against, or "" for one that
// takes no slot: a human step, or a looprail step, whose own steps count.
// A decision-model step is an API call to its provider.
func (s *Step) KindLimit() string {
	switch s.Kind {
	case KindAgent, KindAgentGate:
		return KindLimitAgent
	case KindShell, KindShellGate:
		return KindLimitShell
	case KindMCP:
		return KindLimitMCP
	case KindAPI, KindDecisionModel:
		return KindLimitAPI
	case KindScript:
		return KindLimitScript
	}
	return ""
}

// ParseKindLimit parses a --kind-limit argument, kind=N.
func ParseKindLimit(arg string) (string, int, error) {
	key, value, ok := strings.Cut(arg, "=")
	if !ok {
		return "", 0, fmt.Errorf("--kind-limit %s: write it as kind=N, such as agent=10", arg)
	}
	if !slices.Contains(KindLimitKeys, key) {
		return "", 0, fmt.Errorf("--kind-limit %s: %q is not a kind limit; use one of %s", arg, key, strings.Join(KindLimitKeys, ", "))
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < 1 {
		return "", 0, fmt.Errorf("--kind-limit %s: %q is not a whole number of at least 1", arg, value)
	}
	return key, n, nil
}

// StartsProcess tells whether the step starts a process that may use a temp
// folder of the run: its shell commands, its harness, its MCP server or
// the command of its external runtime.
func (s *Step) StartsProcess() bool {
	switch s.Kind {
	case KindShell, KindShellGate, KindAgent, KindAgentGate, KindMCP:
		return true
	case KindScript:
		return !BuiltinRuntime(s.Runtime)
	}
	return false
}
