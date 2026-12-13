// Package cli holds the looprail commands: the registry, registry.go, and a
// file per command.
//
// # Commands
//
// Each command is a node of the registry, declared in a file of its own,
// which adds it with register from its init. A subcommand names its
// parent's path in parent. Dispatch, the help, help --json, the usage
// errors, the completions and the command line's pages of the guide all
// read that tree, so a new command edits no shared table.
//
// TestEveryNodeIsComplete asks each node, hidden ones included, for a
// summary, details, an example that calls it and exit codes, and a
// top-level one for a group and a position of its own. It also asks for a
// completion kind for each argument and each flag that takes a value, flag
// rules that name only its own flags, and a --json flag exactly when it has
// an output schema.
//
// Every command prints through front/ui: an Out made for its writer from the
// call's environment, and its helpers. A command writes no escape code,
// imports no lipgloss and writes no usage line by hand, since usageError
// builds it from the node. TestSourceDrawsOnTheOutputPackage, which the
// generated check runs, holds the rule: no non-test file here writes an ANSI
// escape, imports lipgloss, or writes a usage line of its own outside
// help.go.
//
// looprail's own completions come from looprail completion
// bash|zsh|fish|nushell, in completion.go, whose scripts ask the binary and
// walk its registry to complete commands, flags and values.
//
// # Old names
//
// To rename a command, give its node the new name, and add the old path to
// its aliases with until, the date the hint says it works until. Nothing
// expires by the clock, and an alias marked removed runs nothing, names the
// new command and exits 2. A command replaced by another path (replacedBy
// on its node) can carry until too, which its hint prints the same way an
// alias's does, as notify detail and notify command set, clear and show do
// with notifyMovesUntil.
//
// A call by an alias runs the command, and records the old name as alias on
// its telemetry command event. At a terminal it prints `looprail: "ask" is
// now "runs ask"; the old name works until <date>.` at most once a day,
// never for a quiet command. help <old name> shows the command's help.
// TestOldNamesGuideGivesTheCLIsDates holds the "Old names" table of
// site/mds/configuration.md to every old name the CLI still takes, with its
// date or "no date".
//
// An alias works for at least 90 days and two releases. status and answer,
// now runs status and runs answer, keep theirs for 180 days, and until the
// alias field shows them in under about 5% of those commands' calls.
//
// # Runs
//
// cli runs no looprail in its own process: every mode of run starts the
// runner with runner.Start and attaches to it, and a command that follows a
// run reaches its front end through attachFront, in follow.go, which calls
// front/follow. looprail-dev check parity fails on a call of runner.Run here.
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
// tree, and names it in ev by the first word of its current name, with the
// old name when one called it. An old name hints at the new one, and a
// removed one runs nothing.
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
	if d, ok := deprecationOf(n, typed); ok {
		ev.Command, ev.Alias = d.command(), d.old
		if d.removed {
			fmt.Fprintln(stderr, d.line())
			return 2
		}
		deprecationHint(env, n, d, stderr)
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
