package cli

import (
	"context"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
)

// The commands that follow a run through attachFront, as they name
// themselves to a frontWrap.
const (
	followRunTUI      = "run"
	followRunStd      = "run --std"
	followRunWeb      = "run --web"
	followRunWeb2     = "run --web2"
	followStatus      = "status"
	followStatusWeb   = "status --web"
	followStatusWeb2  = "status --web2"
	followStatusWatch = "status --watch"
)

// frontWrap wraps the front end of the command that follows a run, for a
// test that sees what each front end receives.
type frontWrap func(command string, front attach.Front) attach.Front

// attachFront hands front every event of the run in dir, as attach.Attach
// does. It is the one call by which run, which follows the runner it
// started, and status, which follows a run by its folder or id, reach
// their front end; command names the one that calls it. wrap, unless it
// is nil, wraps front first. opts go to attach.Attach.
func attachFront(ctx context.Context, command, dir string, front attach.Front, wrap frontWrap, opts ...attach.Option) error {
	if wrap != nil {
		front = wrap(command, front)
	}
	return attach.Attach(ctx, dir, front, opts...)
}
