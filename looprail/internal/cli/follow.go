package cli

import (
	"context"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	followfront "github.com/SkyG-Org/Looprail/looprail/internal/front/follow"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/mcpserver"
)

// The commands that follow a run through attachFront, and looprail mcp,
// which follows each run it reports through the same front/follow call,
// as they name themselves to a frontWrap.
const (
	followRunTUI      = "run"
	followRunStd      = "run --std"
	followRunWeb      = "run --web"
	followStatus      = "status"
	followStatusWeb   = "status --web"
	followStatusWatch = "status --watch"
	followMCP         = mcpserver.FollowMode
)

// frontWrap wraps the front end of the command that follows a run, for a
// test that sees what each front end receives.
type frontWrap = followfront.Wrap

// attachFront hands front every event of the run in dir through
// follow.Attach, the one call by which run, which follows the runner it
// started, status, which follows a run by its folder or id, and the MCP
// server reach their front end; command names the one that calls it. wrap,
// unless it is nil, wraps front first. opts go to attach.Attach.
func attachFront(ctx context.Context, command, dir string, front attach.Front, wrap frontWrap, opts ...attach.Option) error {
	return followfront.Attach(ctx, command, dir, front, wrap, opts...)
}
