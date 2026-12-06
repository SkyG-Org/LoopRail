package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/mcpserver"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/supervisor"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
	"github.com/SkyG-Org/Looprail/looprail/internal/update"
)

func mcpCmd(ctx context.Context, env environ, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	self, err := os.Executable()
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	return serveMCP(ctx, env, args, stdin, stdout, stderr, []string{self})
}

type nopWriteCloser struct{ io.Writer }

func (nopWriteCloser) Close() error { return nil }

// toolServerArg is the one argument of the hidden tool server command cmd,
// named what in its usage. It writes the usage to stderr, and says false,
// for anything else.
func toolServerArg(cmd, what string, args []string, stderr io.Writer) (string, bool) {
	if len(args) != 1 || args[0] == "" || args[0][0] == '-' {
		fmt.Fprintf(stderr, "looprail: usage: looprail %s <%s>\n", cmd, what)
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
		fmt.Fprintf(stderr, "looprail: %s: %v\n", cmd, err)
		return 1
	}
	return 0
}

// serveMCP serves the MCP server on stdin and stdout until stdin ends, then
// starts sending the session's telemetry and cancels every run it owns.
// self is the command that starts looprail, for the runs' children. env is
// the environment and working directory the server and its runs read.
func serveMCP(ctx context.Context, env environ, args []string, stdin io.Reader, stdout, stderr io.Writer, self []string) int {
	fs := newFlags("mcp", stderr)
	dir := fs.String("dir", ".", "`path` the project, where runs work")
	global := fs.Bool("global", false, "use your home as the scope instead of the project")
	kinds := map[string]int{}
	fs.Func("kind-limit", "`kind=N` cap the steps of a kind (agent, shell, mcp or api) running at once across every run in your home; merges kind by kind over [global_limits] in ~/.looprail/config.toml (repeatable)", func(s string) error {
		kind, n, err := spec.ParseKindLimit(s)
		kinds[kind] = n
		return err
	})
	maxRuns := fs.Int("max-concurrent-runs", 0, "`N` ignored: runs are no longer capped by count, see --kind-limit")
	pos, err := parseFlags(fs, args)
	if err != nil {
		return 2
	}
	if len(pos) > 0 {
		fmt.Fprintln(stderr, "looprail: mcp takes no arguments: looprail mcp [--dir path] [--global] [--kind-limit kind=N]...")
		return 2
	}
	if *maxRuns != 0 {
		fmt.Fprintln(stderr, "looprail: mcp: --max-concurrent-runs is ignored: runs are no longer capped by count, and --kind-limit caps their steps per kind")
	}
	project, err := env.abs(*dir)
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	home, err := env.home()
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	cfg, ok := loadSettings(home, stderr)
	if !ok {
		return 2
	}
	scope := project
	if *global {
		scope = home
	}
	update.Start()
	sup := supervisor.New(supervisor.Config{Scope: scope, Cwd: project, Command: self, KindLimits: withKindLimits(cfg.KindLimits(), kinds), SlotsDir: rundir.SlotsDir(home), Runs: env.runsDir(), Env: env.vars, Log: stderr})
	notice := startMCPNotice(env, project)
	server := mcpserver.New(mcpserver.Options{Version: version, Dir: project, Home: home, Global: *global, Supervisor: sup, CLI: cliSchema, Log: stderr, UpdateNotice: notice.text})
	err = server.Run(ctx, &mcp.IOTransport{Reader: io.NopCloser(stdin), Writer: nopWriteCloser{stdout}})
	telemetry.Flush()
	sup.Shutdown()
	if err != nil && ctx.Err() == nil && !errors.Is(err, io.EOF) {
		fmt.Fprintf(stderr, "looprail: mcp: %v\n", err)
		return 1
	}
	return 0
}
