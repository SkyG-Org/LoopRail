package kinds

import (
	"context"
	"fmt"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// NotImplemented fails every step it is given.
type NotImplemented struct {
	What string
}

func (n NotImplemented) Run(context.Context, *engine.Task) engine.Result {
	return engine.Result{Err: fmt.Errorf("%s is not implemented", n.What)}
}

// Runners returns the runner for every kind.
func Runners() map[string]engine.Runner {
	return map[string]engine.Runner{
		spec.KindShell:         Shell{},
		spec.KindShellGate:     Shell{},
		spec.KindHuman:         Human{},
		spec.KindAgent:         Agent{},
		spec.KindAgentGate:     Agent{},
		spec.KindDecisionModel: decisionModel{},
		spec.KindAPI:           API{},
		spec.KindMCP:           MCP{},
		spec.KindLooprail:      NotImplemented{What: "running another looprail"},
		spec.KindWait:          Wait{},
		spec.KindScript:        Script{},
	}
}
