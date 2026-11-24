package cli

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	"github.com/SkyG-Org/Looprail/looprail/internal/runner"
)

// runStd is run --std. The run goes in a runner, a second looprail
// process, and this one only attaches: it prints the events the runner
// appends, as they are, and copies each line of stdin to its replies. A
// signal is passed on to the runner, and the end of stdin ends the
// runner's, which it takes as a run in this process took the end of stdin.
func runStd(ctx context.Context, opts runOptions, stdin io.Reader, stdout, stderr io.Writer) int {
	self, err := os.Executable()
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	if opts.loaded == nil {
		data, src, err := runner.ReadLooprail(opts.path, stdin)
		opts.loaded = &runner.Loaded{Data: data, Src: src, Err: err}
	}
	p, err := runner.Start(self, opts.run(), stderr)
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	defer p.Remove()
	stopForwarding := forwardSignals(ctx, p)
	defer stopForwarding()
	pass := attach.NewPassThrough(stdout, runner.StdMode)
	if !runner.FromStdin(opts.path) {
		go copyReplies(stdin, pass, p)
	}
	if err := attach.Attach(context.Background(), p.Dir, pass); err != nil {
		fmt.Fprintf(stderr, "looprail: reading the run's events: %v\n", err)
	}
	return p.Wait()
}

// copyReplies appends each line of stdin to the run's replies, or hands it
// to the runner when the replies do not take it, and ends the runner's
// stdin with the end of stdin.
func copyReplies(stdin io.Reader, pass *attach.PassThrough, p *runner.Process) {
	sc := bufio.NewScanner(stdin)
	sc.Buffer(make([]byte, 64<<10), 16<<20)
	for sc.Scan() {
		line := sc.Bytes()
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		if pass.Reply(line) != nil {
			p.Send(line)
		}
	}
	p.CloseInput()
}

// forwardSignals passes SIGINT and SIGTERM on to the runner, and SIGINT
// when ctx ends with no signal, until the function it returns is called.
func forwardSignals(ctx context.Context, p *runner.Process) func() {
	signals := make(chan os.Signal, 4)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		cancelled := ctx.Done()
		for {
			select {
			case <-stop:
				return
			case sig := <-signals:
				p.Signal(sig)
				cancelled = nil
			case <-cancelled:
				cancelled = nil
				select {
				case sig := <-signals:
					p.Signal(sig)
				default:
					p.Signal(os.Interrupt)
				}
			}
		}
	}()
	return func() {
		signal.Stop(signals)
		close(stop)
		<-done
	}
}
