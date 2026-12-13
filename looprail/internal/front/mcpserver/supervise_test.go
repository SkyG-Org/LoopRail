package mcpserver_test

import (
	"context"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/mcpserver"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/supervisor"
)

func init() {
	mcpserver.Supervise = func(scope, cwd string, command []string) mcpserver.SupervisorRuns {
		return supervised{supervisor.New(supervisor.Config{Scope: scope, Cwd: cwd, Command: command})}
	}
}

// supervised is a real supervisor as the server reads it, as cli/mcp.go
// wires one in.
type supervised struct{ *supervisor.Supervisor }

func (r supervised) Start(ctx context.Context, file string, inputs map[string]any, mode mcpserver.Mode, unattended bool) (mcpserver.Facts, error) {
	return r.Supervisor.Start(ctx, file, inputs, supervisor.Mode(mode), unattended)
}

func (r supervised) Capacity() mcpserver.Capacity {
	c := r.Supervisor.Capacity()
	out := mcpserver.Capacity{Active: c.Active, Kinds: map[string]mcpserver.KindCapacity{}}
	for kind, k := range c.Kinds {
		out.Kinds[kind] = mcpserver.KindCapacity(k)
	}
	return out
}
