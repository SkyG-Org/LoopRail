// Package cli holds the looprail commands.
package cli

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/render"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/kinds"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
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

// quietCommands start no sender and record nothing. Claude Code runs hook
// and statusline every few seconds, telemetry show must not change the
// queue it prints, and the operator's tool server and an agent step's state
// and ask tool servers write nothing but MCP, a shell's startup file
// sources completion in every new shell, and a shell calls __complete on
// every Tab. None of them starts the update
// check either: only run at a terminal or with --web, doctor, install and
// mcp do.
var quietCommands = []string{"hook", "statusline", "telemetry", "completion", completeCommand, operator.ToolsCommand, kinds.StateToolsCommand, kinds.AskToolsCommand}

// quiet says whether the command a flag set or argument names is one of
// quietCommands.
func quiet(name string) bool {
	first, _, _ := strings.Cut(name, " ")
	return slices.Contains(quietCommands, first)
}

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
	if len(args) > 0 && quiet(args[0]) {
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

// dispatch runs the command args name, and names it in ev.
func dispatch(ctx context.Context, env environ, args []string, stdin io.Reader, stdout, stderr io.Writer, ev *telemetry.CommandEvent) int {
	if len(args) == 0 {
		ev.Command = commandNone
		printUsage(stderr)
		return 2
	}
	ev.Command = args[0]
	installNotice(env, args, stderr)
	switch args[0] {
	case "run":
		return runCmd(ctx, args[1:], stdin, stdout, stderr)
	case "doctor":
		return doctorAt(ctx, args[1:], stdin, stdout, stderr)
	case "validate":
		return validateCmd(ctx, args[1:], stdin, stdout, stderr)
	case "render":
		return renderCmd(ctx, args[1:], stdout, stderr, renderHooks{stdin: stdin})
	case "migrate":
		return migrateCmd(args[1:], stdout, stderr)
	case "list":
		return listCmd(ctx, env, args[1:], stdin, stdout, stderr)
	case "status":
		return statusCmd(ctx, args[1:], stdin, stdout, stderr)
	case "answer":
		return answerCmd(ctx, args[1:], stdout, stderr)
	case "ask":
		return askCmd(ctx, args[1:], stdout, stderr)
	case "reflect":
		return reflectCmd(ctx, args[1:], stdout, stderr)
	case "runs":
		return runsCmd(ctx, args[1:], stdin, stdout, stderr)
	case "mcp":
		return mcpCmd(ctx, env, args[1:], stdin, stdout, stderr)
	case "install":
		return installCmd(args[1:], stdout, stderr)
	case "statusline":
		return statuslineCmd(args[1:], stdin, stdout, stderr)
	case "hook":
		return hookCmd(args[1:], stdin, stdout, stderr)
	case "spec":
		return specCmd(args[1:], stdout, stderr, &ev.Page)
	case "telemetry":
		return telemetryCmd(args[1:], stdout, stderr)
	case "notify":
		return notifyCmd(env, args[1:], stdout, stderr)
	case "config":
		return configCmd(env, args[1:], stdin, stdout, stderr)
	case "completion":
		return completionCmd(args[1:], stdout, stderr)
	case completeCommand:
		return completeCmd(args[1:], stdout)
	case operator.ToolsCommand:
		return operatorToolsCmd(ctx, args[1:], stdin, stdout, stderr)
	case kinds.AskToolsCommand:
		return askToolsCmd(ctx, args[1:], stdin, stdout, stderr)
	case kinds.StateToolsCommand:
		return stateToolsCmd(ctx, args[1:], stdin, stdout, stderr)
	case "version":
		return versionCmd(ctx, args[1:], stdout, stderr)
	case "help":
		return helpCmd(ctx, args[1:], stdout, stderr)
	case "-h", "-help", "--help":
		ev.Command = "help"
		printUsage(stdout)
		return 0
	}
	ev.Command = commandUnknown
	telemetry.Record(telemetry.ErrorEvent{Class: telemetry.ClassInvalidInvocation, Where: commandUnknown})
	fmt.Fprintf(stderr, "looprail: %q is not a command\n\n", args[0])
	printUsage(stderr)
	return 2
}
