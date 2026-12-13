package runner

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/std"
	"github.com/SkyG-Org/Looprail/looprail/internal/notify"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
)

// Command is the hidden command that is the runner: looprail runner
// <folder>. Its stdin holds the run's Options as one JSON line, the
// looprail already read in them. When the looprail came on the caller's
// stdin, nothing follows. Otherwise each later line is lineMsg and a line of
// the caller's stdin that replies.jsonl does not take, or endMsg once the
// caller's stdin ended. Its end with no endMsg says only that the process
// that started it is gone. Its file readyFD is a pipe it closes once it
// holds its folder; only Start starts it.
const Command = "runner"

const (
	lineMsg = "L "
	endMsg  = "E"
)

// StdMode is the mode the replies of a --std run name.
const StdMode = "std"

// startPrefix begins the name of a folder a runner starts in, under the
// runs folder. It holds no state.json, so no listing of runs shows it.
const startPrefix = ".start-"

// staleAfter is how old a starting folder no runner holds is before Start
// removes it: a runner killed with the process that started it leaves one.
const staleAfter = time.Minute

// readyFD is the runner's file it closes once it holds its starting folder.
const readyFD = 3

// Process is a runner this process started.
type Process struct {
	// Dir is the folder the runner started in, where its events begin.
	Dir string

	cmd  *exec.Cmd
	mu   sync.Mutex
	in   io.WriteCloser
	done chan struct{}
	code int
	err  error
}

// Start starts a runner, the looprail binary self as a child, in a new
// folder under the runs folder. It returns once the runner holds that
// folder, or has exited. opts.Loaded is the looprail as this process read
// it. What the runner writes to stderr before its log opens goes to stderr.
func Start(self string, opts Options, stderr io.Writer) (*Process, error) {
	// The runner stays in this process's group, so a signal to the group or
	// a kill of it reaches the runner as it reached a run in this process.
	return Spawn{Command: []string{self}, Stderr: stderr}.Start(opts)
}

// Spawn is how a runner is started.
type Spawn struct {
	// Command starts looprail; the runner's command and its folder follow
	// it.
	Command []string
	// Wrap, when set, gives the argv that runs the runner's argv, as a Nix
	// shell's entry does.
	Wrap func(argv []string) []string
	// Runs is the runs folder the runner starts in, by default the one of
	// the current folder.
	Runs string
	// Dir is the folder the runner works in, by default the current one.
	Dir string
	// Env is the runner's environment, by default this process's.
	Env []string
	// Attr is the runner's process attributes, as a process group of its
	// own.
	Attr *syscall.SysProcAttr
	// Wait waits for the runner to exit and reaps it, by default with
	// cmd.Wait.
	Wait func(cmd *exec.Cmd) error
	// Stderr takes what the runner writes to stderr before its log opens.
	Stderr io.Writer
}

// Start starts a runner as s says, in a new folder under the runs folder,
// and returns once the runner holds that folder, or has exited.
func (s Spawn) Start(opts Options) (*Process, error) {
	runs := cmp.Or(s.Runs, rundir.RunsDir("."))
	if err := os.MkdirAll(runs, 0o755); err != nil {
		return nil, err
	}
	removeStale(runs)
	dir, err := os.MkdirTemp(runs, startPrefix)
	if err != nil {
		return nil, err
	}
	opts.Parent, opts.Version = os.Getpid(), telemetry.Version()
	if s.Wrap != nil {
		// The wrapper may stay the runner's parent: the end of its stdin
		// says this process is gone.
		opts.Parent = 0
	}
	head, err := json.Marshal(opts)
	if err != nil {
		os.RemoveAll(dir)
		return nil, err
	}
	readyR, readyW, err := os.Pipe()
	if err != nil {
		os.RemoveAll(dir)
		return nil, err
	}
	defer readyR.Close()
	argv := slices.Concat(s.Command, []string{Command, dir})
	if s.Wrap != nil {
		argv = s.Wrap(argv)
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir, cmd.Env, cmd.SysProcAttr, cmd.Stderr = s.Dir, s.Env, s.Attr, s.Stderr
	cmd.ExtraFiles = []*os.File{readyW}
	cmd.WaitDelay = 5 * time.Second
	in, err := cmd.StdinPipe()
	if err != nil {
		readyW.Close()
		os.RemoveAll(dir)
		return nil, err
	}
	err = cmd.Start()
	readyW.Close()
	if err != nil {
		os.RemoveAll(dir)
		return nil, fmt.Errorf("starting the runner: %w", err)
	}
	wait := s.Wait
	if wait == nil {
		wait = (*exec.Cmd).Wait
	}
	p := &Process{Dir: dir, cmd: cmd, in: in, done: make(chan struct{})}
	go p.wait(wait)
	in.Write(append(head, '\n'))
	if FromStdin(opts.Path) {
		p.mu.Lock()
		p.closeIn()
		p.mu.Unlock()
	}
	io.Copy(io.Discard, readyR)
	return p, nil
}

// removeStale removes the starting folders under runs that no runner holds
// and that are older than staleAfter, so one just made is left to its
// runner.
func removeStale(runs string) {
	dirs, _ := filepath.Glob(filepath.Join(runs, startPrefix+"*"))
	for _, dir := range dirs {
		info, err := os.Stat(dir)
		if err != nil || time.Since(info.ModTime()) < staleAfter || rundir.Running(dir) {
			continue
		}
		os.RemoveAll(dir)
	}
}

func (p *Process) wait(wait func(*exec.Cmd) error) {
	err := wait(p.cmd)
	p.err = err
	var exit *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &exit) && exit.ExitCode() >= 0:
		p.code = exit.ExitCode()
	default:
		p.code = 1
	}
	close(p.done)
}

// Send hands the runner one line of the caller's stdin on its stdin, for a
// line replies.jsonl does not take, so the runner refuses it as --std does.
func (p *Process) Send(line []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.in != nil {
		io.WriteString(p.in, lineMsg+string(bytes.TrimSuffix(line, []byte{'\n'}))+"\n")
	}
}

// CloseInput tells the runner the caller's stdin ended, and ends its stdin.
func (p *Process) CloseInput() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.in != nil {
		io.WriteString(p.in, endMsg+"\n")
		p.closeIn()
	}
}

func (p *Process) closeIn() {
	p.in.Close()
	p.in = nil
}

// Signal sends sig to the runner while it runs.
func (p *Process) Signal(sig os.Signal) {
	select {
	case <-p.done:
	default:
		p.cmd.Process.Signal(sig)
	}
}

// PID is the runner's process id.
func (p *Process) PID() int { return p.cmd.Process.Pid }

// Err is the error waiting for the runner gave, once Done is closed.
func (p *Process) Err() error {
	<-p.done
	return p.err
}

// Done is closed once the runner exited.
func (p *Process) Done() <-chan struct{} { return p.done }

// Wait waits for the runner to exit and returns its exit code, 1 when a
// signal ended it.
func (p *Process) Wait() int {
	<-p.done
	return p.code
}

// Remove removes the starting folder, once the runner is done with it.
func (p *Process) Remove() error { return os.RemoveAll(p.Dir) }

// killGrace is the grace period Supervised gives the run, 0 to watch
// nothing. A run with its looprail on stdin takes only opts.KillAfter, which
// run --std --stop-with-parent sets, and ignores EnvKillAfter, so one an
// MCP server started keeps going as it did. Any other run takes
// EnvKillAfter first. KillAfter unsets EnvKillAfter either way, so no step
// inherits it.
func killGrace(opts Options) time.Duration {
	env := KillAfter()
	if FromStdin(opts.Path) {
		return opts.KillAfter
	}
	return cmp.Or(env, opts.KillAfter)
}

// Main is the runner: the hidden command Command, with args its arguments.
// It holds RunLock in the folder it starts in, and in the run folder once
// it knows it, writes the run's events to their events.jsonl and takes the
// replies appended to their replies.jsonl. It asks nothing itself.
func Main(ctx context.Context, args []string, stdin io.Reader, stderr io.Writer) (code int) {
	if len(args) != 1 {
		fmt.Fprintf(stderr, "looprail: usage: looprail %s <folder>\n", Command)
		return 2
	}
	start := args[0]
	in := bufio.NewReaderSize(stdin, 64<<10)
	head, err := in.ReadBytes('\n')
	var opts Options
	if err == nil {
		err = json.Unmarshal(head, &opts)
	}
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %s: reading the options: %v\n", Command, err)
		return 2
	}
	telemetry.SetVersion(opts.Version)
	// The options say how the run is driven, so no step inherits the word
	// the MCP server's environment gives.
	os.Unsetenv(telemetry.EnvVia)
	if opts.Command != "" {
		telemetry.Start()
		began := time.Now()
		defer func() {
			telemetry.Record(telemetry.CommandEvent{Command: opts.Command, Exit: code, Ms: time.Since(began).Milliseconds()})
		}()
	}
	// A write to a stderr whose reader is gone fails, and kills no runner.
	signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE)
	r, err := open(start)
	if ready := os.NewFile(readyFD, "ready"); ready != nil {
		ready.Close()
	}
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %s: %v\n", Command, err)
		return 2
	}
	looprail := io.Reader(strings.NewReader(""))
	var answers io.Reader = r.replies
	// The parent's watch comes first, so a run its starter left is killed
	// after the grace period too, as Supervised kills one it interrupts.
	ctx, gone := r.watchParent(ctx, opts.Parent)
	// The end of the caller's stdin interrupts a supervised run, but for the
	// looprail on stdin, which uses stdin up. A run with its looprail on
	// stdin is supervised only for run --std --stop-with-parent, which still
	// watches its parent; one an MCP server started keeps going as it did.
	var ends io.Reader
	if FromStdin(opts.Path) {
		r.replies.end()
	} else {
		go func() {
			if !r.replies.lines(in) {
				r.left.Store(true)
			}
		}()
		ends = answers
	}
	ctx, ends, stop := Supervised(ctx, killGrace(opts), ends, stderr, r.kill)
	defer stop()
	if ends != nil {
		answers = ends
	}
	// The notifier reads the event lines as they are written, so it is one
	// per run, sees no replay, and goes on whoever is attached.
	nlog := &notifyLog{}
	notifier := notify.Start(notify.Config{Settings: opts.Notify, Looprail: notify.LooprailName(opts.Path),
		Since: time.Now(), Unattended: opts.Unattended, Log: nlog.line})
	// An attached front end follows the run, its controls and its operator
	// through the run, operator_work and operator_turn events.
	front := std.New(answers, eventsOut{w: r.events, notifier: notifier}, std.WithRunEvents())
	r.setFront(front)
	out := &switched{w: stderr}
	opts.claim = r.claim
	opts.opened = func(dir string, rec *rundir.Record) {
		r.opened(dir, out)
		r.setRecord(rec)
		out.toLog(rec.Log())
		nlog.open(dir, rec.Log())
	}
	opts.closed = func() {
		nlog.close()
		out.back()
	}
	var ran Folder
	code, end := Run(ctx, opts, looprail, front, out, out, &ran)
	if s, ok := any(front).(stopper); ok && ran.Stopped(ctx) {
		s.Stopped(ResumeCommand(ran))
	}
	r.done(func() { front.Done(code, end, ran.Outputs) })
	// The notifier sends the run's end after its log closed: what it logs
	// then, such as a notify command that failed or timed out, goes in once
	// it closed, before the runner lets the run folder go.
	notifier.Close()
	nlog.finish()
	r.close()
	if gone() {
		os.RemoveAll(start)
	}
	return code
}

// runnerState is what the runner holds while it runs: the folder it
// started in, the run folder once it knows it, the events it writes and
// the replies it takes.
type runnerState struct {
	start   string
	claims  []*rundir.Claim
	events  *rundir.EventsWriter
	replies *replies

	mu  sync.Mutex
	dir string
	// left is set when the runner's stdin ended with no endMsg: the process
	// that started it is gone, whoever its parent is now.
	left atomic.Bool

	// emu guards the run's end: the front end the done event goes to, the
	// record once it is open, and whether the done event went.
	emu   sync.Mutex
	front *std.Std
	rec   *rundir.Record
	ended bool
}

func (r *runnerState) setFront(front *std.Std) {
	r.emu.Lock()
	defer r.emu.Unlock()
	r.front = front
}

func (r *runnerState) setRecord(rec *rundir.Record) {
	r.emu.Lock()
	defer r.emu.Unlock()
	r.rec = rec
}

// done sends the done event with send, unless kill sent one.
func (r *runnerState) done(send func()) {
	r.emu.Lock()
	defer r.emu.Unlock()
	if !r.ended {
		r.ended = true
		send()
	}
}

// killEndWithin is how long kill waits for the run's end to be written
// before it kills the runner's process group anyway.
const killEndWithin = time.Second

// kill is for a run that did not stop within its grace period once it was
// interrupted or cancelled, which end says. It writes the run's end,
// waiting at most killEndWithin so a stuck step holding a lock the end
// needs cannot keep the group alive, then kills the runner's process group.
func (r *runnerState) kill(end string) {
	r.endWithin(killEndWithin, end)
	KillOwnGroup()
}

// endWithin writes the run's end as end does and waits for it at most d.
// It says whether the end was written.
func (r *runnerState) endWithin(d time.Duration, end string) bool {
	finished := make(chan struct{})
	go func() {
		r.end(end)
		close(finished)
	}()
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-finished:
		return true
	case <-t.C:
		return false
	}
}

// end records that the run ended as end says, with the exit code of a
// stopped run, then sends the done event, unless the run did either
// already, so the run folder never shows a run with no end. The done event
// says what the record holds, which is the run's own end when it recorded
// one before. The front end sends no event after it.
func (r *runnerState) end(end string) {
	r.emu.Lock()
	defer r.emu.Unlock()
	exit := engine.StoppedExit
	if r.rec != nil {
		exit, end, _ = r.rec.Abandon(exit, end)
	}
	if !r.ended && r.front != nil {
		r.ended = true
		r.front.Done(exit, end, nil)
	}
	r.events.Close()
}

func open(start string) (*runnerState, error) {
	claim, err := rundir.ClaimRun(start)
	if err != nil {
		return nil, err
	}
	r := &runnerState{start: start, claims: []*rundir.Claim{claim}, replies: newReplies()}
	if r.events, err = rundir.OpenEvents(start); err != nil {
		claim.Release()
		return nil, err
	}
	f, err := rundir.FollowReplies(start)
	if err != nil {
		r.events.Close()
		claim.Release()
		return nil, err
	}
	r.replies.follow(f)
	return r, nil
}

// claim holds RunLock in the run folder dir.
func (r *runnerState) claim(dir string) error {
	c, err := rundir.ClaimRun(dir)
	if err != nil {
		return err
	}
	r.mu.Lock()
	r.claims, r.dir = append(r.claims, c), dir
	r.mu.Unlock()
	return nil
}

// opened goes on in the run folder dir, whose record is open: it takes the
// replies appended there from now on, and writes the events there.
func (r *runnerState) opened(dir string, stderr io.Writer) {
	if f, err := rundir.FollowReplies(dir); err != nil {
		fmt.Fprintf(stderr, "looprail: following the replies of %s: %v\n", dir, err)
	} else {
		r.replies.follow(f)
	}
	if err := r.events.Move(dir); err != nil {
		fmt.Fprintf(stderr, "looprail: writing the events to %s: %v\n", dir, err)
	}
}

// kept says a run folder the runner holds has rundir.KeepFile.
func (r *runnerState) kept() bool {
	r.mu.Lock()
	dir := r.dir
	r.mu.Unlock()
	return rundir.Kept(r.start) || dir != "" && rundir.Kept(dir)
}

// watchParent stops the run, as the end of a server does, once the process
// that started it is gone, unless the run is kept: once the process parent
// is no longer its parent, or its stdin ended with no endMsg. A parent of 0
// is not watched, as for a runner a Nix shell's entry starts, whose parent
// is the shell. gone says whether it went.
func (r *runnerState) watchParent(ctx context.Context, parent int) (context.Context, func() bool) {
	left := func() bool { return parent > 0 && os.Getppid() != parent || r.left.Load() }
	ctx, flag := withGone(ctx)
	ctx, cancel := context.WithCancel(ctx)
	WhenGone(ctx, func() bool { return left() && !r.kept() }, func() {
		flag.Store(true)
		cancel()
	})
	return ctx, left
}

// close ends the events, stops taking replies and gives back the folders,
// the run folder first, so a reader of the run folder has read every line
// when it sees the runner gone.
func (r *runnerState) close() {
	r.events.Close()
	r.replies.close()
	for _, c := range slices.Backward(r.claims) {
		c.Release()
	}
}

// eventsOut writes each line std writes as one event line, and hands it to
// the notifier, which never blocks.
type eventsOut struct {
	w        *rundir.EventsWriter
	notifier *notify.Notifier
}

func (e eventsOut) Write(p []byte) (int, error) {
	if err := e.w.Write(p); err != nil {
		return 0, err
	}
	e.notifier.Write(p)
	return len(p), nil
}

// notifyLog writes the notifier's lines to the run's log, and nowhere else:
// a run with no notification server prints nothing. What comes before the
// log opens waits for it, and so does what comes after it closed, such as a
// notify command that failed on the run's end, until finish.
type notifyLog struct {
	mu      sync.Mutex
	w       *logs.Writer
	dir     string
	pending []string
}

func (l *notifyLog) line(text string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.w != nil {
		l.w.Write(logs.Entry{Source: logs.SourceLooprail, Kind: logs.KindStderr, Text: text})
		return
	}
	l.pending = append(l.pending, text)
}

func (l *notifyLog) open(dir string, log *logs.Log) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.w, l.dir = log.Run(nil), dir
	l.flush()
}

// close stops writing to the run's log, which closes with the run.
func (l *notifyLog) close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.w.Close()
	l.w = nil
}

// finish writes what came after close into the run's latest log session,
// once the notifier closed and while the runner still holds RunLock, so no
// other process writes that session. A run whose log never opened drops it.
func (l *notifyLog) finish() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.pending) == 0 || l.dir == "" {
		return
	}
	log, err := logs.Reopen(l.dir, nil)
	if err != nil {
		return
	}
	l.w = log.Run(nil)
	l.flush()
	l.w.Close()
	l.w = nil
	log.Close()
}

func (l *notifyLog) flush() {
	for _, text := range l.pending {
		l.w.Write(logs.Entry{Source: logs.SourceLooprail, Kind: logs.KindStderr, Text: text})
	}
	l.pending = nil
}

// replies is the stream of reply lines std reads: those appended to the
// replies files the runner follows, and the lines on its stdin, until its
// stdin ends.
type replies struct {
	pr *io.PipeReader
	pw *io.PipeWriter

	mu   sync.Mutex
	stop context.CancelFunc
	ctx  context.Context
	wg   sync.WaitGroup

	fmu     sync.Mutex
	follows []*rundir.RepliesFollower
}

func newReplies() *replies {
	pr, pw := io.Pipe()
	ctx, stop := context.WithCancel(context.Background())
	return &replies{pr: pr, pw: pw, ctx: ctx, stop: stop}
}

func (r *replies) Read(p []byte) (int, error) { return r.pr.Read(p) }

func (r *replies) put(line []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pw.Write(append(bytes.TrimSuffix(line, []byte{'\n'}), '\n'))
}

// follow takes each reply f gives.
func (r *replies) follow(f *rundir.RepliesFollower) {
	r.fmu.Lock()
	defer r.fmu.Unlock()
	r.follows = append(r.follows, f)
	if r.ctx.Err() != nil {
		return
	}
	r.wg.Go(func() {
		for {
			line, err := f.Next(r.ctx)
			if err != nil {
				return
			}
			r.put(line)
		}
	})
}

// lines takes each line in hands on, and ends the stream when in says the
// caller's stdin ended, once the replies appended before are taken: the
// caller appends a reply before its stdin can end. An end of in with no
// such word leaves the stream to the replies files. It says whether in
// ended with the word.
func (r *replies) lines(in io.Reader) bool {
	sc := events.NewScanner(in)
	for sc.Scan() {
		switch line := sc.Text(); {
		case line == endMsg:
			r.drain()
			r.end()
			return true
		case strings.HasPrefix(line, lineMsg):
			r.put([]byte(strings.TrimPrefix(line, lineMsg)))
		}
	}
	return false
}

// drain stops following, and takes what the replies files hold by now.
func (r *replies) drain() {
	r.fmu.Lock()
	r.stop()
	follows := slices.Clone(r.follows)
	r.fmu.Unlock()
	r.wg.Wait()
	for _, f := range follows {
		for {
			line, err := f.Next(r.ctx)
			if err != nil {
				break
			}
			r.put(line)
		}
	}
}

// end ends the stream std reads.
func (r *replies) end() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pw.Close()
}

func (r *replies) close() {
	r.pr.Close()
	r.fmu.Lock()
	r.stop()
	follows := r.follows
	r.fmu.Unlock()
	r.wg.Wait()
	r.end()
	for _, f := range follows {
		f.Close()
	}
}

// switched is the runner's stderr: the caller's, and while the run's log is
// open, stderr records of that log too.
type switched struct {
	mu      sync.Mutex
	w       io.Writer
	log     *logs.Writer
	pending []byte
}

func (s *switched) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.w.Write(p)
	if s.log == nil {
		return len(p), nil
	}
	s.pending = append(s.pending, p...)
	for {
		i := bytes.IndexByte(s.pending, '\n')
		if i < 0 {
			break
		}
		s.log.Write(logs.Entry{Source: logs.SourceLooprail, Kind: logs.KindStderr, Text: string(s.pending[:i])})
		s.pending = s.pending[i+1:]
	}
	return len(p), nil
}

func (s *switched) toLog(log *logs.Log) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.log = log.Run(nil)
}

func (s *switched) back() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.log == nil {
		return
	}
	if len(s.pending) > 0 {
		s.log.Write(logs.Entry{Source: logs.SourceLooprail, Kind: logs.KindStderr, Text: string(s.pending)})
		s.pending = nil
	}
	s.log.Close()
	s.log = nil
}
