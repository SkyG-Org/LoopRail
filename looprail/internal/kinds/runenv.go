package kinds

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/SkyG-Org/LoopRail/looprail/internal/harness"
	"github.com/SkyG-Org/LoopRail/looprail/internal/looprail"
)

const (
	// ModelsEnv lists, comma separated, the only models agent steps may use.
	// A step without a model gets the first. Unset allows every model.
	ModelsEnv = "NBOT_LR_MODELS"
	// MCPServersEnv is a JSON array of stdio MCP servers every agent session
	// gets: {"name", "command", "args", "env"}, where env names variables of
	// looprail's environment the server is given.
	MCPServersEnv = "NBOT_LR_MCP_SERVERS"
)

// AllowedModel is the model an agent step runs on under ModelsEnv: the
// step's own when the list has it, the list's first when the step names
// none, and an error otherwise.
func AllowedModel(model string) (string, error) {
	list, ok := looprail.LookupEnv(ModelsEnv)
	if !ok {
		return model, nil
	}
	var allowed []string
	for m := range strings.SplitSeq(list, ",") {
		if m = strings.TrimSpace(m); m != "" {
			allowed = append(allowed, m)
		}
	}
	switch {
	case len(allowed) == 0:
		return "", fmt.Errorf("%s is set but empty, so this run may use no model", ModelsEnv)
	case model == "":
		return allowed[0], nil
	case slices.Contains(allowed, model):
		return model, nil
	}
	return "", fmt.Errorf("this run may not use the model %q, only %s", model, strings.Join(allowed, ", "))
}

// MCPServersFromEnv reads MCPServersEnv.
func MCPServersFromEnv() ([]harness.MCPServer, error) {
	raw := looprail.Getenv(MCPServersEnv)
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var list []struct {
		Name    string   `json:"name"`
		Command string   `json:"command"`
		Args    []string `json:"args"`
		Env     []string `json:"env"`
	}
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		return nil, fmt.Errorf("%s: %w", MCPServersEnv, err)
	}
	out := make([]harness.MCPServer, 0, len(list))
	for _, s := range list {
		if s.Name == "" || s.Command == "" {
			return nil, fmt.Errorf("%s: every server needs a name and a command", MCPServersEnv)
		}
		env := map[string]string{}
		for _, k := range s.Env {
			if v, ok := os.LookupEnv(k); ok {
				env[k] = v
			}
		}
		out = append(out, harness.MCPServer{Name: s.Name, Command: s.Command, Args: s.Args, Env: env})
	}
	return out, nil
}
