package cli

import (
	"github.com/SkyG-Org/Looprail/looprail/internal/runner"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
)

// The commands an error event names in where.
const (
	whereRun    = runner.WhereRun
	whereStatus = "runs_status"
)

// via is how the run is driven: mcp for a --std run the MCP server's
// supervisor started, else the front end its flags pick.
func (o runOptions) via() telemetry.Via {
	switch {
	case o.std && o.viaMCP:
		return telemetry.ViaMCP
	case o.std:
		return telemetry.ViaStd
	case o.web:
		return telemetry.ViaWeb
	}
	return telemetry.ViaTUI
}

// recordError records an error event of a command outside a run.
func recordError(class telemetry.ErrorClass, where string) {
	telemetry.Record(telemetry.ErrorEvent{Class: class, Where: where})
}
