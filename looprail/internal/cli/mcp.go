package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/mcpserver"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/ui"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/supervisor"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
	"github.com/SkyG-Org/Looprail/looprail/internal/update"
)

func init() {
	register(&node{
		name: "mcp", group: "Setup", position: 20,
		summary: "Serve the MCP tools on stdin and stdout", example: "looprail mcp --kind-limit agent=4",
		details: []string{
			"Each run is a child looprail run --std.",
			"When a newer looprail release is out, the update field of the first start_looprail or get_looprail_status answer says so.",
			"When the install is outdated, or was updated, the update field of the first answer after the session's install check finishes says so. No answer waits for the check.",
			"When stdin ends, the server waits up to 5 seconds for an install update the check started to finish.",
		},
		values:     map[string]value{"project": {complete: completeFolder}, "dir": {complete: completeFolder}, "kind-limit": {complete: completeNone}, "max-concurrent-runs": {complete: completeNone}},
		deprecated: []string{"dir", "max-concurrent-runs"},
		exits: []exitCode{
			{0, "Stdin ended."},
			{1, "The session failed."},
			{2, "The invocation was wrong."},
		},
		flags: func(fs *flag.FlagSet) { mcpFlags(fs) },
		run:   func(c *call) int { return mcpCmd(c.ctx, c.env, c.args, c.stdin, c.stdout, c.stderr) },
	})
}

// mcpOptions are the flags of mcp.
type mcpOptions struct {
	dir     string
	global  bool
	kinds   map[string]int
	maxRuns int
}

// mcpFlags registers the flags of mcp on fs.
func mcpFlags(fs *flag.FlagSet) *mcpOptions {
	o := &mcpOptions{kinds: map[string]int{}}
	fs.StringVar(&o.dir, "project", ".", "`path` the project, where runs work")
	fs.StringVar(&o.dir, "dir", ".", "`path` deprecated: the old name of --project")
	fs.BoolVar(&o.global, "global", false, "use your home as the scope instead of the project")
	fs.Func("kind-limit", "`kind=N` cap the steps of a kind (agent, shell, mcp or api) running at once across every run in your home; merges kind by kind over [global_limits] in ~/.looprail/config.toml (repeatable)", func(s string) error {
		kind, n, err := spec.ParseKindLimit(s)
		o.kinds[kind] = n
		return err
	})
	fs.IntVar(&o.maxRuns, "max-concurrent-runs", 0, "`N` ignored: runs are no longer capped by count, see --kind-limit")
	return o
}

func mcpCmd(ctx context.Context, env environ, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	self, err := os.Executable()
	if err != nil {
		ui.New(stderr, env.get).Error(err.Error())
		return 2
	}
	return serveMCP(ctx, env, args, stdin, stdout, stderr, []string{self})
}

type nopWriteCloser struct{ io.Writer }

func (nopWriteCloser) Close() error { return nil }

// toolServerArg is the one argument of the hidden tool server command cmd.
// It writes cmd's usage to stderr, and says false, for anything else.
func toolServerArg(cmd string, args []string, stderr io.Writer) (string, bool) {
	if len(args) != 1 || args[0] == "" || args[0][0] == '-' {
		usageOn(ui.New(stderr, os.Getenv), cmd)
		return "", false
	}
	return args[0], true
}

// serveTools serves the tools register adds, as the MCP server name, on
// stdin and stdout until stdin ends, for the hidden command cmd. It exits 1
// on any other end, which it writes to stderr.
func serveTools(ctx context.Context, cmd, name string, register func(*mcp.Server), stdin io.Reader, stdout, stderr io.Writer) int {
	server := mcp.NewServer(&mcp.Implementation{Name: name, Version: version}, &mcp.ServerOptions{
		Capabilities: &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}},
	})
	register(server)
	err := server.Run(ctx, &mcp.IOTransport{Reader: io.NopCloser(stdin), Writer: nopWriteCloser{stdout}})
	if err != nil && ctx.Err() == nil && !errors.Is(err, io.EOF) {
		ui.New(stderr, os.Getenv).Error(fmt.Sprintf("%s: %v", cmd, err))
		return 1
	}
	return 0
}

// serveMCP serves the MCP server on stdin and stdout until stdin ends, then
// waits up to mcpNoticeWait for the install check, so no update it writes
// is cut off, starts sending the session's telemetry and cancels every run
// it owns.
// self is the command that starts looprail, for the runs' children. env is
// the environment and working directory the server and its runs read.
func serveMCP(ctx context.Context, env environ, args []string, stdin io.Reader, stdout, stderr io.Writer, self []string) int {
	errs := ui.New(stderr, env.get)
	fs := newFlags("mcp", stderr)
	o := mcpFlags(fs)
	pos, err := parseFlags(fs, args)
	if err != nil {
		return 2
	}
	if len(pos) > 0 {
		errs.Error("mcp takes no arguments")
		return usageOn(errs, "mcp")
	}
	warnOldDir(errs, fs)
	if o.maxRuns != 0 {
		errs.Warning("mcp: --max-concurrent-runs is ignored: runs are no longer capped by count, and --kind-limit caps their steps per kind")
	}
	project, err := env.abs(o.dir)
	if err != nil {
		errs.Error(err.Error())
		return 2
	}
	home, err := env.home()
	if err != nil {
		errs.Error(err.Error())
		return 2
	}
	cfg, ok := loadSettings(home, stderr)
	if !ok {
		return 2
	}
	scope := project
	if o.global {
		scope = home
	}
	update.Start()
	sup := supervisor.New(supervisor.Config{Scope: scope, Cwd: project, Command: self, KindLimits: withKindLimits(cfg.KindLimits(), o.kinds), SlotsDir: rundir.SlotsDir(home), Runs: env.runsDir(), Env: env.vars, Log: stderr})
	notice := startMCPNotice(ctx, env, project)
	server := mcpserver.New(mcpserver.Options{Version: version, Dir: project, Home: home, Global: o.global, Runs: sup, CLI: cliSchema, Log: stderr, UpdateNotice: notice.text})
	err = server.Run(ctx, &mcp.IOTransport{Reader: io.NopCloser(stdin), Writer: nopWriteCloser{stdout}})
	notice.stop(mcpNoticeWait)
	telemetry.Flush()
	sup.Shutdown()
	server.Close()
	if err != nil && ctx.Err() == nil && !errors.Is(err, io.EOF) {
		errs.Error("mcp: " + err.Error())
		return 1
	}
	return 0
}
