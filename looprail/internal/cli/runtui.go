package cli

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"os"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/tui"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/runner"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
)

// statusTUI shows the run in dir on the terminal until a person leaves,
// and says the run goes on when they leave it running.
func statusTUI(ctx context.Context, dir string, in, out *os.File, stderr io.Writer, wrap frontWrap) int {
	followed, err := tui.Follow(ctx, dir, in, out, version, func(ctx context.Context, dir string, front attach.Front) error {
		return attachFront(ctx, followStatus, dir, front, wrap)
	})
	if err != nil {
		recordError(telemetry.ClassRunDirUnreadable, whereStatus)
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	if followed.Left {
		fmt.Fprintf(out, "looprail: left the run; it goes on. To follow it again, run:\n  looprail status %s\n", dir)
	}
	return 0
}

func runTUI(ctx context.Context, opts runOptions, stdin io.Reader, stdout, stderr io.Writer) int {
	in, out, ok := terminals(stdin, stdout)
	if !ok {
		recordError(telemetry.ClassInvalidInvocation, whereRun)
		fmt.Fprintln(stderr, "looprail: stdin and stdout are not a terminal; pass --std to run with JSON events instead")
		return 2
	}
	if runner.FromStdin(opts.path) {
		recordError(telemetry.ClassInvalidInvocation, whereRun)
		fmt.Fprintln(stderr, "looprail: the terminal UI needs a looprail file; pass its path, or pass --std to read it from stdin")
		return 2
	}
	return runFront(ctx, opts, in, out, stderr, os.Getenv("NO_COLOR") == "")
}

// runFront is run at a terminal, after the telemetry notice. The run goes
// in a runner, as run --std's does, and this process shows it on the
// terminal in and out until it is over, then writes how it ended there. A
// person who leaves with q or Ctrl-C is asked whether the run keeps going.
// A signal is passed on to the runner. It is apart from runTUI so tests can
// drive it through pipes; color paints the end.
func runFront(ctx context.Context, opts runOptions, in io.Reader, out, stderr io.Writer, color bool) int {
	telemetry.Notice(stderr)
	p, err := startRunner(opts, nil, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	stopForwarding := forwardSignals(ctx, p, nil, nil)
	// The screen ends with the run, not with ctx: a signal reaches the
	// runner, which stops the run, and the screen shows it stop.
	followed, err := tui.Run(context.WithoutCancel(ctx), p.Dir, in, out, version, func(ctx context.Context, dir string, front attach.Front) error {
		return attachFront(ctx, followRunTUI, dir, front, nil)
	})
	if err != nil {
		// A screen that cannot be drawn, as on a device that only looks
		// like a terminal, leaves the run going: it is followed a line per
		// change instead.
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		if err := tui.Print(context.WithoutCancel(ctx), p.Dir, out); err != nil {
			fmt.Fprintf(stderr, "looprail: reading the run's events: %v\n", err)
		}
	}
	if followed.Left && leaveRun(p, in, out) {
		stopForwarding()
		return 0
	}
	code := p.Wait()
	stopForwarding()
	run, err := tui.Ended(context.Background(), p.Dir)
	p.Remove()
	if err != nil {
		fmt.Fprintf(stderr, "looprail: reading the run's events: %v\n", err)
	}
	tui.End(out, run, code, color)
	if run.Resume != "" {
		fmt.Fprintf(stderr, "looprail: stopped; to continue, run:\n  %s\n", run.Resume)
	}
	return code
}

// leaveRun asks a person who left the screen of the run p runs whether it
// keeps going, reading the answer from in, and says whether it does.
func leaveRun(p *runner.Process, in io.Reader, out io.Writer) bool {
	answers := make(chan string, 1)
	go func() {
		line, err := readLine(in)
		if err != nil {
			close(answers)
			return
		}
		answers <- line
	}()
	reply := func(reply []byte) error {
		return rundir.AppendReply(cmp.Or(movedTo(p.Dir), p.Dir), tui.Mode, reply)
	}
	return leaving{dir: p.Dir, runDir: func() string { return movedTo(p.Dir) }, reply: reply, ended: p.Done(), answers: answers, out: out}.leave()
}
