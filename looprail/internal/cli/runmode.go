package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"syscall"
	"unsafe"

	"github.com/SkyG-Org/Looprail/looprail/internal/runner"
)

// The flags of the modes the prompt offers. With --std, they are the flags
// that pick how run follows the run, of which a call passes at most one.
const (
	modeWeb    = "web"
	modeTUI    = "tui"
	modeDetach = "detach"
	modeWeb2   = "web2"
)

var errModeConflict = errors.New("pass one of --web, --web2, --tui, --std and --detach, not two")

// modeConflict says whether more than one of the mode flags is set.
func modeConflict(set ...bool) error {
	n := 0
	for _, s := range set {
		if s {
			n++
		}
	}
	if n > 1 {
		return errModeConflict
	}
	return nil
}

// modeChoices are the modes the prompt offers, by number, web first: Enter
// alone picks it. A new mode goes last, so the numbers do not change.
var modeChoices = []struct{ flag, label string }{
	{modeWeb, "web, in the browser (default)"},
	{modeTUI, "terminal UI"},
	{modeDetach, "detach, in the background"},
	{modeWeb2, "web2, new browser UI (preview)"},
}

// pickMode asks how to follow the run when no mode flag picked one and
// both stdin and stdout are terminals. With CI set, at no terminal, or
// with the looprail read from stdin, it prints and reads nothing, and the
// run goes on to the terminal UI as before.
func pickMode(ctx context.Context, opts *runOptions, stdin io.Reader, stdout io.Writer) error {
	if opts.std || opts.web || opts.web2 || opts.tui || opts.detach || os.Getenv("CI") != "" || runner.FromStdin(opts.path) {
		return nil
	}
	if !promptTerminals(stdin, stdout) {
		return nil
	}
	return askMode(ctx, opts, stdin, stdout)
}

// promptTerminals says whether stdin and stdout are both terminals a person
// types at and reads. A character device that is no terminal, as /dev/null,
// is not one, so a run started with them goes on as before. Tests replace
// it.
var promptTerminals = func(stdin io.Reader, stdout io.Writer) bool {
	in, out, ok := terminals(stdin, stdout)
	return ok && isTTY(in) && isTTY(out)
}

// isTTY is whether f is a terminal: whether it has a terminal's settings.
func isTTY(f *os.File) bool {
	var t syscall.Termios
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), getTermios, uintptr(unsafe.Pointer(&t)))
	return errno == 0
}

// askMode prints the numbered modes, reads the person's pick and sets it
// in opts, with chosen naming its flag for a run started again. EOF, an
// answer that is no choice or ctx ending, as on Ctrl-C, picks nothing.
func askMode(ctx context.Context, opts *runOptions, stdin io.Reader, stdout io.Writer) error {
	for i, c := range modeChoices {
		fmt.Fprintf(stdout, "%2d  %s\n", i+1, c.label)
	}
	fmt.Fprintf(stdout, "Follow the run how [1-%d, Enter for web]? ", len(modeChoices))
	line, err := readLineCtx(ctx, stdin)
	if err != nil {
		fmt.Fprintln(stdout)
		switch {
		case ctx.Err() != nil:
			return errors.New("no mode picked: interrupted; pass --web, --web2, --tui or --detach to pick one")
		case errors.Is(err, io.EOF):
			return errors.New("no mode picked: stdin ended; pass --web, --web2, --tui or --detach to pick one")
		}
		return fmt.Errorf("no mode picked: %w", err)
	}
	answer := strings.TrimSpace(line)
	n := 1
	if answer != "" {
		n, err = strconv.Atoi(answer)
	}
	if err != nil || n < 1 || n > len(modeChoices) {
		return fmt.Errorf("%q is not a number from 1 to %d; pass --web, --web2, --tui or --detach to pick a mode", answer, len(modeChoices))
	}
	opts.chosen = modeChoices[n-1].flag
	switch opts.chosen {
	case modeWeb:
		opts.web = true
	case modeTUI:
		opts.tui = true
	case modeDetach:
		opts.detach = true
	case modeWeb2:
		opts.web, opts.web2 = true, true
	}
	return nil
}

// readLineCtx is readLine, which gives up when ctx ends. The read it gives
// up on goes on until stdin has a line or ends; the run exits before it
// matters.
func readLineCtx(ctx context.Context, r io.Reader) (string, error) {
	type read struct {
		line string
		err  error
	}
	got := make(chan read, 1)
	go func() {
		line, err := readLine(r)
		got <- read{line, err}
	}()
	select {
	case g := <-got:
		return g.line, g.err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// withMode puts the mode the person picked in front of args, so the run
// started again inside the Nix shell does not ask again.
func withMode(args []string, opts runOptions) []string {
	if opts.chosen == "" {
		return args
	}
	return append([]string{"--" + opts.chosen}, args...)
}
