// Package cli holds the looprail commands.
package cli

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/render"
	"github.com/SkyG-Org/Looprail/looprail/internal/runner"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
	"github.com/SkyG-Org/Looprail/looprail/internal/update"
)

var version = "dev"

// SetVersion sets the version the commands report.
func SetVersion(v string) {
	version = v
	render.Version = v
	telemetry.SetVersion(v)
	update.SetVersion(v)
}

// The command names telemetry records for no argument and for a word that
// is no command. The word typed is never recorded.
const (
	commandNone    = "none"
	commandUnknown = "unknown"
)

// Run runs the command args name. Around it, telemetry starts its sender
// and records the command when it returns. That never changes the exit
// code, writes nothing, and does not wait for the sender. The runner is
// part of the run command that started it, so it records no command of its
// own, only the run's events; the runner an MCP server starts records the
// run command its options name.
func Run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	return run(ctx, processEnviron(), args, stdin, stdout, stderr)
}

// run is Run in the environment and working directory env, which the
// commands that take an environ read instead of the process's.
func run(ctx context.Context, env environ, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == runner.Command {
		ownSession()
		return runner.Main(ctx, args[1:], stdin, stderr)
	}
	return recorded(args, func(ev *telemetry.CommandEvent) int {
		return dispatch(ctx, env, args, stdin, stdout, stderr, ev)
	})
}

// recorded runs cmd, which names its command and fills in its page in ev.
// A panic is recorded as it unwinds, without recovering it, so the process
// dies exactly as it does without telemetry.
func recorded(args []string, cmd func(ev *telemetry.CommandEvent) int) int {
	if n, _, _ := lookup(args); n != nil && n.isQuiet() {
		return cmd(&telemetry.CommandEvent{})
	}
	telemetry.Start()
	start := time.Now()
	ev := telemetry.CommandEvent{Command: commandNone}
	returned := false
	defer func() {
		if !returned {
			telemetry.Record(telemetry.ErrorEvent{Class: telemetry.ClassPanic, Where: ev.Command})
		}
	}()
	code := cmd(&ev)
	returned = true
	ev.Exit = code
	ev.Ms = time.Since(start).Milliseconds()
	telemetry.Record(ev)
	return code
}

// dispatch runs the command the first words of args call, walking the
// tree, and names it in ev by its first word.
func dispatch(ctx context.Context, env environ, args []string, stdin io.Reader, stdout, stderr io.Writer, ev *telemetry.CommandEvent) int {
	if len(args) == 0 {
		ev.Command = commandNone
		printUsage(stderr)
		return 2
	}
	if isHelpFlag(args[0]) {
		ev.Command = "help"
		printUsage(stdout)
		return 0
	}
	ev.Command = args[0]
	installNotice(env, args, stderr)
	n, depth, typed := lookup(args)
	if n == nil {
		ev.Command = commandUnknown
		telemetry.Record(telemetry.ErrorEvent{Class: telemetry.ClassInvalidInvocation, Where: commandUnknown})
		fmt.Fprintf(stderr, "looprail: %q is not a command\n\n", args[0])
		printUsage(stderr)
		return 2
	}
	if typed != nil && !aliasNotice(n, typed, stderr) {
		return 2
	}
	rest := args[depth:]
	if wantsHelp(n, rest) {
		printCommandHelp(stdout, n)
		return 0
	}
	if n.run == nil {
		return usageError(stderr, n.path)
	}
	return n.run(&call{ctx: ctx, env: env, args: rest, stdin: stdin, stdout: stdout, stderr: stderr, ev: ev, alias: typed})
}

// aliasNotice says on stderr that the alias typed is an old path of n, and
// whether it still calls n.
func aliasNotice(n *node, typed *alias, stderr io.Writer) bool {
	if typed.removed {
		fmt.Fprintf(stderr, "looprail: looprail %s was removed: use looprail %s\n", typed.path, n.path)
		return false
	}
	fmt.Fprintf(stderr, "looprail: looprail %s is now looprail %s, and the old name works until %s\n", typed.path, n.path, typed.until)
	return true
}
