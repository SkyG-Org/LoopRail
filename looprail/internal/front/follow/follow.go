// Package follow is the one call by which a front end follows a run: run,
// which follows the runner it started, runs status, which follows a run by
// its folder or id, and the MCP server, which follows every run it
// reports, each hand their front end to Attach.
package follow

import (
	"context"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
)

// Wrap wraps the front end of the command that follows a run, for a test
// that sees what each front end receives.
type Wrap func(command string, front attach.Front) attach.Front

// Attach hands front every event of the run in dir, as attach.Attach does;
// command names the one that calls it. wrap, unless it is nil, wraps front
// first. opts go to attach.Attach.
func Attach(ctx context.Context, command, dir string, front attach.Front, wrap Wrap, opts ...attach.Option) error {
	if wrap != nil {
		front = wrap(command, front)
	}
	return attach.Attach(ctx, dir, front, opts...)
}

// Read hands front every event of the run in dir written so far, as
// attach.Read does; command names the one that calls it, and wrap, unless
// it is nil, wraps front first.
func Read(ctx context.Context, command, dir string, front attach.Front, wrap Wrap) error {
	if wrap != nil {
		front = wrap(command, front)
	}
	return attach.Read(ctx, dir, front)
}
