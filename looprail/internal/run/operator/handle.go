package operator

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/harness"
)

// Handle is what a front end holds on a run's operator.
type Handle interface {
	// Ask puts a person's question to the operator, and returns the answer
	// and the path of the answers/<n>.md it was written to.
	Ask(ctx context.Context, question string) (answer, path string, err error)
	// Reflect has the operator look back at the run, and returns the
	// reflection and the path of reflection.md.
	Reflect(ctx context.Context) (reflection, path string, err error)
}

// ToolsCommand is the hidden looprail command that serves the operator's
// tools: looprail operator-tools <run folder>.
const ToolsCommand = "operator-tools"

// ToolsServerName is the name the operator's session knows its tool server
// by.
const ToolsServerName = "looprail-operator"

// SecretsEnv is the variable of the tool server's environment that names,
// comma-separated, the variables whose values it hides from what it writes.
const SecretsEnv = "LOOPRAIL_OPERATOR_SECRETS"

// SessionEnv is the variable of the tool server's environment that names
// the operator session it serves, whose turn marker its tools read: see
// Folder.Current.
const SessionEnv = "LOOPRAIL_OPERATOR_SESSION"

// ToolServer is the stdio MCP server the operator's harness starts for the
// run folder runDir. self is the command that starts looprail: the binary's
// own path, and any arguments before the command's name. secrets are the
// run's secret values by name, which the server is given, with SecretsEnv
// naming them, so it hides them from what it writes as the run does.
// session is the id of the session the server serves, given as SessionEnv
// when set.
func ToolServer(self []string, runDir string, secrets map[string]string, session string) harness.MCPServer {
	args := append(append([]string{}, self[1:]...), ToolsCommand, runDir)
	m := harness.MCPServer{Name: ToolsServerName, Command: self[0], Args: args}
	if len(secrets) > 0 {
		m.Env = maps.Clone(secrets)
		m.Env[SecretsEnv] = strings.Join(slices.Sorted(maps.Keys(secrets)), ",")
	}
	if session != "" {
		if m.Env == nil {
			m.Env = map[string]string{}
		}
		m.Env[SessionEnv] = session
	}
	return m
}

// SecretNames are the names SecretsEnv holds in env, as os.Getenv gives it.
func SecretNames(env string) []string {
	var out []string
	for n := range strings.SplitSeq(env, ",") {
		if n = strings.TrimSpace(n); n != "" {
			out = append(out, n)
		}
	}
	return out
}
