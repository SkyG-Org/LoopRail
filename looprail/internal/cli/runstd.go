package cli

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/content"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/runner"
)

// stdStatusFlag is the flag of status that follows a run as run --std
// showed it.
const stdStatusFlag = "--watch"

// startRunner reads the looprail, unless it was read already, and starts a
// runner on it.
func startRunner(opts runOptions, stdin io.Reader, stderr io.Writer) (*runner.Process, error) {
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	if opts.loaded == nil {
		data, src, err := runner.ReadLooprail(opts.path, stdin)
		opts.loaded = &runner.Loaded{Data: data, Src: src, Err: err}
	}
	return runner.Start(self, opts.run(), stderr)
}

// runStd is run --std. The run goes in a runner, a second looprail
// process, and this one only attaches: it prints every event the runner
// appends, as it is, so stdout is the run's events.jsonl byte for byte,
// and copies each line of stdin to its replies. A
// signal is passed on to the runner, and the end of stdin ends the
// runner's, which it takes as a run in this process took the end of stdin.
// With a terminal on stdin and stderr, a person is there: Ctrl-C asks
// whether the run keeps going instead.
func runStd(ctx context.Context, opts runOptions, stdin io.Reader, stdout, stderr io.Writer) int {
	opts.offer = opts.offerMigrate && opts.migrates()
	p, err := startRunner(opts, stdin, stderr)
	if err != nil {
		drawOn(stderr).Error(err.Error())
		return 2
	}
	if opts.stopWithParent > 0 {
		defer watchParent(p)()
	}
	front := attach.NewPassThrough(stdout, runner.StdMode)
	var leave func() bool
	if !runner.FromStdin(opts.path) {
		lines := &replyLines{pass: front, p: p}
		if _, tty, ok := terminals(stdin, stderr); ok {
			leave = func() bool {
				answers, stop := lines.ask()
				defer stop()
				return leaving{dir: p.Dir, runDir: func() string { return movedTo(p.Dir) }, flag: stdStatusFlag,
					reply: front.Reply, ended: p.Done(), answers: answers, out: tty}.leave()
			}
		}
		go lines.copy(stdin)
	}
	kept := make(chan struct{})
	stopForwarding := forwardSignals(ctx, p, leave, kept)
	attached := make(chan struct{})
	go func() {
		defer close(attached)
		if err := attachFront(context.Background(), followRunStd, p.Dir, front, nil); err != nil {
			drawOn(stderr).Error("reading the run's events: " + err.Error())
		}
	}()
	select {
	case <-kept:
		stopForwarding()
		return 0
	case <-attached:
	}
	code := p.Wait()
	stopForwarding()
	p.Remove()
	return code
}

// startParent is the process that started this one, read as early as this
// process can. A parent that died before then cannot be told from the
// process that took this one over, which is a real parent when a
// container's first process starts looprail; the end of stdin, which that
// parent held, still stops the run.
var startParent = os.Getppid()

// watchParent sends the runner p SIGTERM once the process that started this
// one is gone, without waiting for a write to stdout to fail, until the
// function it returns is called. A runner run with --stop-with-parent takes
// it as its starter gone: it interrupts the run, and kills it if it has not
// stopped within the grace period.
func watchParent(p *runner.Process) func() {
	ctx, cancel := context.WithCancel(context.Background())
	wait := runner.WhenGone(ctx, func() bool { return os.Getppid() != startParent }, func() { p.Signal(syscall.SIGTERM) })
	return func() {
		cancel()
		wait()
	}
}

// movedTo is the run folder the runner that started in start went on in,
// "" while it is in none.
func movedTo(start string) string {
	moved, ok, err := rundir.ReadMoved(start)
	if err != nil || !ok {
		return ""
	}
	return moved.Dir
}

// replyLines copies the lines of stdin to the run's replies, but hands one
// to the question of leaving while it waits.
type replyLines struct {
	pass *attach.PassThrough
	p    *runner.Process

	mu    sync.Mutex
	asked chan string
	ended bool
}

// copy appends each line of stdin to the run's replies, or hands it to the
// runner when the replies do not take it, and ends the runner's stdin with
// the end of stdin.
func (r *replyLines) copy(stdin io.Reader) {
	sc := events.NewScanner(stdin)
	for sc.Scan() {
		if r.answer(sc.Text()) {
			continue
		}
		line := sc.Bytes()
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		if r.pass.Reply(line) != nil {
			r.p.Send(line)
		}
	}
	r.mu.Lock()
	r.ended = true
	if r.asked != nil {
		close(r.asked)
		r.asked = nil
	}
	r.mu.Unlock()
	r.p.CloseInput()
}

// ask hands the next line of stdin to the channel it returns, until stop is
// called. The channel is closed once stdin ended.
func (r *replyLines) ask() (answers <-chan string, stop func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	ch := make(chan string, 1)
	if r.ended {
		close(ch)
		return ch, func() {}
	}
	r.asked = ch
	return ch, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.asked == ch {
			r.asked = nil
		}
	}
}

func (r *replyLines) answer(line string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.asked == nil {
		return false
	}
	r.asked <- line
	r.asked = nil
	return true
}

// signalLag is how long a cancelled ctx waits for the signal that cancelled
// it, which reaches this process's handlers in no set order.
const signalLag = time.Second

// forwardSignals passes SIGINT and SIGTERM on to the runner, and SIGINT
// when ctx ends with no signal, until the function it returns is called.
// With leave, the first SIGINT calls leave instead, and kept is closed when
// leave keeps the run; a later SIGINT goes to the runner.
func forwardSignals(ctx context.Context, p *runner.Process, leave func() bool, kept chan<- struct{}) func() {
	signals := make(chan os.Signal, 4)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		cancelled := ctx.Done()
		asking := false
		left := make(chan bool, 1)
		handle := func(sig os.Signal) {
			if sig == os.Interrupt && leave != nil && !asking {
				asking = true
				go func() { left <- leave() }()
				return
			}
			p.Signal(sig)
		}
		for {
			select {
			case <-stop:
				return
			case sig := <-signals:
				handle(sig)
				cancelled = nil
			case k := <-left:
				if k {
					close(kept)
				}
			case <-cancelled:
				cancelled = nil
				sig := os.Signal(os.Interrupt)
				if leave != nil || bySignal(ctx) {
					select {
					case sig = <-signals:
					case <-time.After(signalLag):
					}
				} else {
					select {
					case sig = <-signals:
					default:
					}
				}
				handle(sig)
			}
		}
	}()
	return func() {
		signal.Stop(signals)
		close(stop)
		<-done
	}
}

// bySignal says whether ended ctx was cancelled with a cause, as
// signal.NotifyContext cancels it, so its signal is on the way to this
// process's handlers. A plain cancel has none, and needs no wait.
func bySignal(ctx context.Context) bool {
	return context.Cause(ctx) != ctx.Err()
}

// runDetach is run --detach: it starts the runner, keeps the run, and once
// the run has its folder prints the run's id and returns, while the run
// goes on with nothing attached. A run that needs inputs it was not given,
// asks whether to continue from a checkpoint, or ends before it has a
// folder, is exit 2.
func runDetach(opts runOptions, stdin io.Reader, stdout, stderr io.Writer) int {
	early := &heldBack{w: stderr}
	p, err := startRunner(opts, stdin, early)
	if err != nil {
		drawOn(stderr).Error(err.Error())
		return 2
	}
	if err := rundir.Keep(p.Dir); err != nil {
		drawOn(stderr).Error("keeping the run: " + err.Error())
		p.Signal(os.Interrupt)
		p.Wait()
		early.release(true)
		p.Remove()
		return 2
	}
	front := &detachFront{p: p, stderr: stderr}
	dir := waitForFolder(p, front)
	if dir == "" {
		code := p.Wait()
		early.release(!front.explained)
		p.Remove()
		return max(code, 2)
	}
	early.release(false)
	fmt.Fprintln(stdout, runRef(dir))
	return 0
}

// folderEvery is how often run --detach looks whether the run has its
// folder yet.
const folderEvery = 50 * time.Millisecond

// waitForFolder follows the run p runs until it goes on in its run folder,
// and returns that folder, or "" when the runner ended in none, with front
// following it.
func waitForFolder(p *runner.Process, front *detachFront) string {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	followed := make(chan struct{})
	go func() {
		defer close(followed)
		attach.Attach(ctx, p.Dir, front)
	}()
	tick := time.NewTicker(folderEvery)
	defer tick.Stop()
	for {
		if dir := movedTo(p.Dir); dir != "" {
			cancel()
			<-followed
			return dir
		}
		select {
		case <-followed:
			return movedTo(p.Dir)
		case <-tick.C:
		}
	}
}

// detachFront is the front end of run --detach until the run has its
// folder: it says what went wrong, and ends the runner's input when the run
// asks what nothing can answer, which ends the run.
type detachFront struct {
	p      *runner.Process
	stderr io.Writer
	asked  bool
	// explained is set once the front said why the run ends, so the
	// runner's own error, which only says no answer came, is not shown.
	explained bool
}

func (f *detachFront) Mode() string { return "detach" }

func (f *detachFront) Attached(func([]byte) error, *content.Reader) {}

func (f *detachFront) Event(_ []byte, line events.Line, _ error) {
	switch v := line.Value.(type) {
	case *events.Inputs:
		if !f.asked {
			f.asked = true
			drawOn(f.stderr).Error("the run needs inputs it was not given, and with --detach nothing can give them; pass them as the argument after the looprail")
			f.p.CloseInput()
		}
	case *events.Checkpoint:
		f.refuse(v.Dir + " has a checkpoint from an earlier run, and --detach can't ask whether to continue from it: add --fresh to start over, or --continue to pick up from the checkpoint")
	case *events.Proceed:
		f.refuse("the checkpoint in " + v.Dir + " no longer matches: " + v.Why + "; --detach can't ask whether to continue from it anyway: add --fresh to start over, or --force to continue anyway")
	case *events.Authorize:
		names := make([]string, len(v.Servers))
		for i, s := range v.Servers {
			names[i] = s.Name + " (" + s.URL + ")"
		}
		f.refuse("the run must sign in to " + strings.Join(names, ", ") + ", and --detach can't ask anyone to: sign in from looprail list, or run it attended")
	case *events.Error:
		drawOn(f.stderr).Error(errorText(v))
	}
}

// refuse says, once, why the run cannot go on with nothing attached, and
// ends the runner's input, so the question waiting on it ends the run.
func (f *detachFront) refuse(why string) {
	if f.explained {
		return
	}
	f.explained = true
	drawOn(f.stderr).Error(why)
	f.p.CloseInput()
}

func errorText(e *events.Error) string {
	text := e.Error
	if e.Field != "" {
		text += " (" + e.Field + ")"
	}
	if e.Message != "" {
		text += ": " + e.Message
	}
	return text
}

// heldBack keeps what the runner of run --detach writes to its stderr
// until release, which shows it when the run could not be detached. It
// drops what comes after.
type heldBack struct {
	mu   sync.Mutex
	w    io.Writer
	buf  bytes.Buffer
	done bool
}

func (h *heldBack) Write(b []byte) (int, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.done {
		h.buf.Write(b)
	}
	return len(b), nil
}

func (h *heldBack) release(show bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if show {
		h.w.Write(h.buf.Bytes())
	}
	h.done = true
	h.buf = bytes.Buffer{}
}
