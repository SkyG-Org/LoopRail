package cli

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/term"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/tui"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/runner"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
)

func runTUI(ctx context.Context, opts runOptions, stdin io.Reader, stdout, stderr io.Writer) int {
	in, inOK := stdin.(*os.File)
	out, outOK := stdout.(*os.File)
	if !inOK || !outOK || !term.IsTerminal(in) || !term.IsTerminal(out) {
		recordError(telemetry.ClassInvalidInvocation, whereRun)
		fmt.Fprintln(stderr, "looprail: stdin and stdout are not a terminal; pass --std to run with JSON events instead")
		return 2
	}
	if runner.FromStdin(opts.path) {
		recordError(telemetry.ClassInvalidInvocation, whereRun)
		fmt.Fprintln(stderr, "looprail: the terminal UI needs a looprail file; pass its path, or pass --std to read it from stdin")
		return 2
	}
	return runFront(ctx, opts, tui.New(in, out, opts.path, version), stderr)
}

// runFront runs the looprail in the terminal UI front end t, after the
// telemetry notice. It is apart from runTUI so tests can drive t through
// pipes.
func runFront(ctx context.Context, opts runOptions, t *tui.TUI, stderr io.Writer) int {
	telemetry.Notice(stderr)
	var ran runner.Folder
	code, _ := runLooprail(ctx, opts, nil, t, stderr, t, &ran)
	t.Done(code)
	if ctx.Err() != nil && ran.Dir != "" && rundir.HasCheckpoint(ran.Dir) {
		fmt.Fprintf(stderr, "looprail: stopped; to continue, run:\n  %s\n", runner.ResumeCommand(ran))
	}
	return code
}
