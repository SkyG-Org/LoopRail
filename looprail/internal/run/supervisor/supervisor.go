// Package supervisor starts looprails in runners, one per run, as its
// children, and keeps what each one said: its state, its steps, the
// requests it is waiting on and its last output. The runner is the
// authority on the run; the supervisor attaches to the run folder as any
// front end does, reads its events and appends the answers it is given to
// its replies.
package supervisor

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/askhuman"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/content"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/nixshell"
	"github.com/SkyG-Org/Looprail/looprail/internal/notify"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/flow"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/runner"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
	"github.com/SkyG-Org/Looprail/looprail/internal/userconfig"
)

type State string

const (
	AwaitingInputs State = "awaiting_inputs"
	Running        State = "running"
	NeedsInput     State = "needs_input"
	// Waiting is a live run that asks nothing and whose steps at work all
	// wait on their condition (LRP-0041).
	Waiting     State = "waiting"
	Passed      State = "passed"
	Failed      State = "failed"
	Cancelled   State = "cancelled"
	Interrupted State = "interrupted"
)

// Live says the state belongs to a run whose child is running.
func (s State) Live() bool {
	return s == AwaitingInputs || s == Running || s == NeedsInput || s == Waiting
}

// going says the run goes on with no answer: its steps are at work, or
// wait on their condition.
func (s State) going() bool {
	return s == Running || s == Waiting
}

type Mode string

const (
	Fresh    Mode = "fresh"
	Continue Mode = "continue"
)

const (
	settleWait = 3 * time.Second
	answerWait = 2 * time.Second
	killAfter  = 10 * time.Second
	MaxWait    = 300 * time.Second
)

type Config struct {
	// Scope is the project or the home the supervisor serves. The run
	// folders are in Runs, not under it.
	Scope string
	// Cwd is where each child runs, and what a relative looprail path is
	// relative to.
	Cwd string
	// Command starts looprail; the runner's command and its folder follow
	// it.
	Command []string
	// KindLimits override the kind limits each child caps its steps with,
	// a kind (agent, shell, mcp or api) to N. A kind left out keeps its
	// default.
	KindLimits map[string]int
	// Log receives the supervisor's own lines. Nil discards them.
	Log io.Writer
	// KillAfter is how long a child has to stop after SIGINT before its
	// process group is killed. The child is told it too, so it kills its
	// own process group that long after its server goes away.
	KillAfter time.Duration
	// SlotsDir is where the runs of the home share the kind limits, read
	// for the capacity. Empty reports none running.
	SlotsDir string
	// Runs is the folder that holds the run folders. Empty is the one
	// rundir.RunsDir gives for Scope from this process's environment.
	Runs string
	// Env is the environment each child starts with, before the variables
	// the supervisor adds, the one the Nix shell is looked up in, and the
	// one a run's notifications are resolved in, with the config file under
	// its HOME. Nil is this process's.
	Env []string
}

// EnvKillAfter tells a run's runner how long after its server goes away it
// kills its own process group if it has not stopped by then.
const EnvKillAfter = runner.EnvKillAfter

// replyMode names the server in the replies it appends.
const replyMode = "mcp"

type Supervisor struct {
	cfg      Config
	discover sync.Once

	mu   sync.Mutex
	runs map[string]*run
	// stamps are what each run folder's files looked like when refresh last
	// read it, so it reads again only a folder that changed. It holds only
	// the folders still in the runs folder.
	stamps  map[string]seen
	order   []string
	changed chan struct{}
	closed  bool
	wg      sync.WaitGroup
	// done closes at Shutdown, which stops the follower.
	done chan struct{}
	// following says the follower goroutine reads the foreign runs.
	following bool

	// refreshing lets one refresh read the run folders at a time, so a
	// stamp is never stored over a newer one.
	refreshing sync.Mutex
	// counts are what refresh did, for the tests.
	counts struct{ refreshes, reads, probes atomic.Int64 }

	// changes logs the runs' state changes, oldest first, for the Tasks
	// layer's status notifications; seq numbers them.
	changes []Change
	seq     uint64

	// pollEvery is how often the follower reads the folders of the foreign
	// runs, and a long poll of every run the runs folder.
	pollEvery time.Duration
}

// Change is one run entering a state.
type Change struct {
	Seq   uint64
	Run   string
	State State
	At    time.Time
}

const keepChanges = 1000

func New(cfg Config) *Supervisor {
	if cfg.KillAfter <= 0 {
		cfg.KillAfter = killAfter
	}
	if cfg.Log == nil {
		cfg.Log = io.Discard
	}
	return &Supervisor{cfg: cfg, runs: map[string]*run{}, stamps: map[string]seen{}, changed: make(chan struct{}), done: make(chan struct{}), pollEvery: pollEvery}
}

// Command is the command that starts looprail, which the children run.
func (s *Supervisor) Command() []string {
	return slices.Clone(s.cfg.Command)
}

// RunsDir is the folder that holds the run folders.
func (s *Supervisor) RunsDir() string {
	return cmp.Or(s.cfg.Runs, rundir.RunsDir(s.cfg.Scope))
}

// env is the environment a child starts with, before the supervisor's own
// variables.
func (s *Supervisor) env() []string {
	if s.cfg.Env == nil {
		return os.Environ()
	}
	return s.cfg.Env
}

func (s *Supervisor) logf(format string, args ...any) {
	fmt.Fprintf(s.cfg.Log, "looprail mcp: "+format+"\n", args...)
}

// notify logs the runs' state changes and wakes every long poll. It must
// be called with s.mu held.
func (s *Supervisor) notify() {
	now := time.Now().UTC()
	for _, id := range s.order {
		r := s.runs[id]
		if r.state == r.reported {
			continue
		}
		r.reported = r.state
		r.changed = now
		s.seq++
		s.changes = append(s.changes, Change{Seq: s.seq, Run: id, State: r.state, At: now})
	}
	if len(s.changes) > keepChanges {
		s.changes = slices.Delete(s.changes, 0, len(s.changes)-keepChanges)
	}
	close(s.changed)
	s.changed = make(chan struct{})
}

// Changes returns the state changes numbered after since, the number of
// the latest one, and a channel closed at the next change.
func (s *Supervisor) Changes(since uint64) ([]Change, uint64, <-chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i, _ := slices.BinarySearchFunc(s.changes, since+1, func(c Change, seq uint64) int { return cmp.Compare(c.Seq, seq) })
	return slices.Clone(s.changes[i:]), s.seq, s.changed
}

// Changed returns a channel closed at the next change, without the change
// log Changes copies.
func (s *Supervisor) Changed() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.changed
}

// Discover finds the runs under RunsDir that left a checkpoint, and reports
// each as its record says it ended: passed, failed, cancelled or interrupted.
// It runs once; every other method calls it first.
func (s *Supervisor) Discover() {
	s.discover.Do(s.scan)
}

func (s *Supervisor) scan() {
	entries, err := os.ReadDir(s.RunsDir())
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			s.logf("reading %s: %v", s.RunsDir(), err)
		}
		return
	}
	var found []*run
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(s.RunsDir(), e.Name())
		if !rundir.HasCheckpoint(dir) || rundir.Owned(dir) {
			continue
		}
		lk, ok := readLook(dir, false)
		if !ok {
			continue
		}
		// A run whose server stopped it, as when the harness that started the
		// server exits, ends failed but keeps its checkpoint, so it can go on.
		project, ok := s.projectOf(lk.st)
		if !ok {
			continue
		}
		r := newRun(e.Name(), dir, absIn(project, lk.st.File))
		r.project = project
		r.fromRecord(lk)
		r.note = fmt.Sprintf("found in %s when the server started; resume_looprail continues it", s.RunsDir())
		r.discovered = true
		r.reported = r.state
		r.changed = lk.st.Started
		if lk.st.Finished != nil {
			r.changed = *lk.st.Finished
		}
		r.seen = r.mark()
		found = append(found, r)
	}
	slices.SortFunc(found, func(a, b *run) int { return a.started.Compare(b.started) })
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range found {
		if s.runs[r.id] == nil {
			s.add(r)
		}
	}
	if len(found) > 0 {
		s.logf("found %d interrupted run(s) in %s", len(found), s.RunsDir())
	}
}

// discoveredState is the state of a run found in dir with the record st:
// interrupted when its process died before it finished, else as the record
// says it ended, and failed for a record an older looprail wrote.
func discoveredState(dir string, st rundir.State) State {
	switch {
	case rundir.Interrupted(dir, st) || st.End == rundir.EndInterrupted:
		return Interrupted
	case st.End == rundir.EndCancelled:
		return Cancelled
	}
	return Failed
}

func (s *Supervisor) add(r *run) {
	s.runs[r.id] = r
	s.order = append(s.order, r.id)
}

func (s *Supervisor) abs(path string) string {
	return absIn(s.cfg.Cwd, path)
}

func absIn(dir, path string) string {
	if path == "" || filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(dir, path)
}

// projectOf is the folder a discovered run continues in: the project it
// recorded while that folder is still there, else Cwd. A shared runs folder
// holds other projects' runs too, and a server for one project adopts only
// its own, whether it or the run reached the project through a symlink.
func (s *Supervisor) projectOf(st rundir.State) (string, bool) {
	if st.Project == "" {
		return s.cfg.Cwd, true
	}
	if s.cfg.Scope == s.cfg.Cwd && spec.Resolved(st.Project) != spec.Resolved(s.cfg.Cwd) {
		return "", false
	}
	if info, err := os.Stat(st.Project); err != nil || !info.IsDir() {
		return s.cfg.Cwd, true
	}
	return st.Project, true
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

func (s *Supervisor) newID(file string) string {
	base := strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
	base = strings.Trim(unsafeName.ReplaceAllString(base, "-"), "-.")
	if base == "" {
		base = "run"
	}
	for {
		b := make([]byte, 4)
		rand.Read(b)
		id := base + "-" + hex.EncodeToString(b)
		if _, taken := s.runs[id]; !taken && !exists(filepath.Join(s.RunsDir(), id)) {
			return id
		}
	}
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// active counts the runs whose child is running. It must be called with
// s.mu held.
func (s *Supervisor) active() int {
	n := 0
	for _, r := range s.runs {
		if r.proc != nil {
			n++
		}
	}
	return n
}

// claim makes room for one more run. Runs are never refused for their
// count: their steps wait for the kind limits instead. It must be called
// with s.mu held.
func (s *Supervisor) claim() error {
	if s.closed {
		return errors.New("the server is shutting down")
	}
	return nil
}

// Start starts a run of the looprail file and returns once the runner has
// said what it is doing, or after a few seconds. inputs is nil when the
// caller gave none, and the child then asks for them. In Continue mode the
// latest run of the same file that stopped with a checkpoint, and whose
// inputs match when inputs are given, is resumed instead. unattended has
// the run ask nobody, as runner.Options.Unattended says.
func (s *Supervisor) Start(ctx context.Context, file string, inputs map[string]any, mode Mode, unattended bool) (Status, error) {
	s.Discover()
	if file == "" {
		return Status{}, errors.New("start_looprail needs the looprail file")
	}
	file = s.abs(file)
	if st, err := os.Stat(file); err != nil {
		return Status{}, fmt.Errorf("cannot read the looprail file: %w", err)
	} else if st.IsDir() {
		return Status{}, fmt.Errorf("%s is a folder, not a looprail file", file)
	}
	var given string
	if inputs != nil {
		b, err := json.Marshal(inputs)
		if err != nil {
			return Status{}, fmt.Errorf("the inputs are not JSON: %w", err)
		}
		given = string(b)
	}
	note := ""
	if mode == Continue {
		// Read the runs folder again: another process may have stopped a run
		// of file since the first scan, or be running one it found.
		s.sync("")
		if id := s.latestResumable(file, inputs); id != "" {
			return s.Resume(ctx, id, unattended)
		}
		note = "no earlier run of this looprail left a checkpoint to continue from, so this run starts from the first step"
	}
	s.mu.Lock()
	if err := s.claim(); err != nil {
		s.mu.Unlock()
		return Status{}, err
	}
	id := s.newID(file)
	r := newRun(id, filepath.Join(s.RunsDir(), id), file)
	r.note = note
	if err := s.spawn(r, Fresh, given, unattended); err != nil {
		s.mu.Unlock()
		return Status{}, err
	}
	s.add(r)
	s.notify()
	s.mu.Unlock()
	return s.settle(ctx, r, 0, settleWait), nil
}

// latestResumable is the id of the latest run of file that is stopped and
// has a checkpoint, with the given inputs when inputs is not nil.
func (s *Supervisor) latestResumable(file string, inputs map[string]any) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var best *run
	for _, r := range s.runs {
		if r.proc != nil || r.foreign || r.file != file || !rundir.HasCheckpoint(r.dir) {
			continue
		}
		if inputs != nil && !sameInputs(r.dir, inputs) {
			continue
		}
		if best == nil || r.started.After(best.started) {
			best = r
		}
	}
	if best == nil {
		return ""
	}
	return best.id
}

func sameInputs(dir string, inputs map[string]any) bool {
	cp, err := rundir.ReadCheckpoint(dir)
	if err != nil {
		return false
	}
	a, _ := json.Marshal(cp.Inputs)
	b, _ := json.Marshal(inputs)
	var x, y any
	json.Unmarshal(a, &x)
	json.Unmarshal(b, &y)
	return fmt.Sprint(x) == fmt.Sprint(y)
}

// Resume continues a stopped run from its checkpoint, in its own folder.
// unattended has it ask nobody this time, as runner.Options.Unattended says.
func (s *Supervisor) Resume(ctx context.Context, id string, unattended bool) (Status, error) {
	id, err := s.sync(id)
	if err != nil {
		return Status{}, err
	}
	s.mu.Lock()
	r := s.runs[id]
	switch {
	case r == nil:
		s.mu.Unlock()
		return Status{}, fmt.Errorf("no run has the id %q", id)
	case r.foreign:
		err := r.foreignError("resume")
		s.mu.Unlock()
		return Status{}, err
	case r.proc != nil:
		s.mu.Unlock()
		return Status{}, fmt.Errorf("run %s is still %s", id, r.state)
	case r.file == "":
		s.mu.Unlock()
		return Status{}, fmt.Errorf("run %s does not record its looprail file, so it cannot be resumed", id)
	}
	cp, err := rundir.ReadCheckpoint(r.dir)
	if err != nil {
		s.mu.Unlock()
		if errors.Is(err, fs.ErrNotExist) {
			return Status{}, fmt.Errorf("run %s has no checkpoint to continue from; start the looprail again", id)
		}
		return Status{}, err
	}
	inputs, err := json.Marshal(cp.Inputs)
	if err != nil {
		s.mu.Unlock()
		return Status{}, err
	}
	if err := s.claim(); err != nil {
		s.mu.Unlock()
		return Status{}, err
	}
	r.reset()
	if err := s.spawn(r, Continue, string(inputs), unattended); err != nil {
		r.state = Failed
		r.errors = append(r.errors, err.Error())
		r.bump()
		s.notify()
		s.mu.Unlock()
		return Status{}, err
	}
	r.bump()
	s.notify()
	since := r.version
	s.mu.Unlock()
	return s.settle(ctx, r, since, settleWait), nil
}

// spawn starts r's runner and attaches to its run. The runner is the
// server's child, in a process group of its own: it stops its run when the
// server goes away, which the next server then finds interrupted. It must
// be called with s.mu held.
func (s *Supervisor) spawn(r *run, mode Mode, inputs string, unattended bool) error {
	if err := os.MkdirAll(r.dir, 0o755); err != nil {
		return err
	}
	lock, err := rundir.Hold(r.dir, rundir.ServerLock)
	if err != nil {
		return err
	}
	project := cmp.Or(r.project, s.cfg.Cwd)
	wrap, err := nixWrap(r.file, project, s.env())
	if err != nil {
		lock.Close()
		return err
	}
	flowMode := flow.Fresh
	if mode == Continue {
		flowMode = flow.Continue
	}
	errR, errW := io.Pipe()
	p := &proc{lock: lock, exited: make(chan struct{})}
	start := runner.Spawn{
		Command: s.cfg.Command, Wrap: wrap, Runs: s.RunsDir(), Dir: project,
		Env:  slices.Concat(s.env(), []string{EnvKillAfter + "=" + s.cfg.KillAfter.String(), telemetry.EnvVia + "=" + string(telemetry.ViaMCP)}),
		Attr: childAttr(), Wait: p.wait, Stderr: errW,
	}
	rp, err := start.Start(runner.Options{Path: r.file, Inputs: inputs, Dir: r.dir, Mode: flowMode, Kinds: s.cfg.KindLimits, Via: telemetry.ViaMCP, Command: "run", Unattended: unattended, Notify: s.notifySettings(r)})
	if err != nil {
		errW.Close()
		lock.Close()
		return fmt.Errorf("starting looprail run: %w", err)
	}
	p.runner, p.pid = rp, rp.PID()
	r.proc, r.state, r.started, r.given = p, Running, time.Now().UTC(), inputs
	s.logf("run %s started, pid %d, folder %s", r.id, p.pid, r.dir)
	var readers sync.WaitGroup
	readers.Go(func() { s.readOutput(r, errR) })
	readers.Go(func() {
		if err := attach.Attach(context.Background(), rp.Dir, &follower{s: s, r: r, p: p}); err != nil {
			s.logf("run %s: reading its events: %v", r.id, err)
		}
	})
	s.wg.Go(func() {
		<-rp.Done()
		errW.Close()
		readers.Wait()
		s.exited(r, p, rp.Err())
		rp.Remove()
	})
	return nil
}

// nixWrap is the Nix shell's entry the runner of the looprail file goes
// through, as run enters it, when the file sets enable_nix and the server
// runs in no Nix shell; nil when it needs none. A file that does not read
// or parse is left for the run to report. env is the environment the
// server looks for the Nix shell in.
func nixWrap(file, project string, env []string) (func([]string) []string, error) {
	data, src, err := runner.ReadLooprail(file, nil)
	if err != nil {
		return nil, nil
	}
	f, err := spec.Parse(data, src)
	if err != nil || !f.Config.EnableNix {
		return nil, nil
	}
	entry, err := nixshell.Resolve(project, env, exec.LookPath)
	if err != nil || entry.Inside {
		return nil, err
	}
	return entry.Wrap, nil
}

// follower is the front end the supervisor attaches to a run with.
type follower struct {
	s *Supervisor
	r *run
	p *proc
}

func (f *follower) Mode() string { return replyMode }

func (f *follower) Attached(reply func([]byte) error, _ *content.Reader) {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()
	f.p.reply = reply
}

// Event applies one line of the run's events. A line that is no event
// shows in the run's output.
func (f *follower) Event(raw []byte, line events.Line, err error) {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()
	switch {
	case err != nil:
		f.r.addOutput(string(raw))
		return
	case line.Direction != events.DirEvent:
		return
	}
	f.r.handle(line.Value, slices.Clone(raw))
	if !waitedFor(line.Value) {
		return
	}
	f.r.bump()
	f.s.notify()
}

// waitedFor says whether an event is a change a caller waits for. The
// design and the first run event, starting with no folder, come before
// anything a run does or asks, and the limits come with every step.
func waitedFor(ev any) bool {
	switch v := ev.(type) {
	case *events.Limits, *events.Design:
		return false
	case *events.Run:
		return v.State != events.RunStarting || v.Dir != ""
	}
	return true
}

func (s *Supervisor) exited(r *run, p *proc, waitErr error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p.lock.Close()
	exit := -1
	if p.state != nil {
		exit = p.state.ExitCode()
	}
	if r.exit != nil {
		exit = *r.exit
	} else {
		r.exit = &exit
	}
	now := time.Now().UTC()
	r.finished = &now
	r.pending, r.waits = nil, nil
	switch {
	case exit == 0:
		r.state = Passed
	case p.cancelled || r.end == rundir.EndCancelled:
		r.state = Cancelled
	case r.end == rundir.EndInterrupted || !r.sawDone && rundir.HasCheckpoint(r.dir):
		r.state = Interrupted
	default:
		r.state = Failed
	}
	if !r.sawDone && waitErr != nil {
		r.errors = append(r.errors, fmt.Sprintf("looprail run ended without a done event: %v", waitErr))
	}
	r.proc = nil
	r.bump()
	s.logf("run %s ended %s, exit %d", r.id, r.state, exit)
	s.notify()
	close(p.exited)
}

// Cancel kills a run through a control reply, or interrupts its runner
// when the run takes no control yet, waits for it to stop, and keeps its
// checkpoint.
func (s *Supervisor) Cancel(ctx context.Context, id string) (Status, error) {
	id, err := s.sync(id)
	if err != nil {
		return Status{}, err
	}
	s.mu.Lock()
	r := s.runs[id]
	if r == nil {
		s.mu.Unlock()
		return Status{}, fmt.Errorf("no run has the id %q", id)
	}
	if r.foreign {
		err := r.foreignError("cancel")
		s.mu.Unlock()
		return Status{}, err
	}
	p := r.proc
	if p == nil {
		st := r.status()
		s.mu.Unlock()
		return st, fmt.Errorf("run %s is not running; it is %s", id, st.State)
	}
	s.stop(r, true)
	s.mu.Unlock()
	select {
	case <-p.exited:
	case <-ctx.Done():
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return r.status(), nil
}

// stop stops r's runner: with kill through a control reply, which the
// run refuses until it takes controls and is then sent SIGINT, else with
// SIGINT to its process group. SIGKILL follows after KillAfter if it has
// not stopped. It must be called with s.mu held.
func (s *Supervisor) stop(r *run, kill bool) {
	p := r.proc
	if p.cancelled {
		return
	}
	p.cancelled = true
	if !kill || !s.killReply(r, p) {
		p.signal(syscall.SIGINT)
	}
	go func() {
		select {
		case <-p.exited:
		case <-time.After(s.cfg.KillAfter):
			s.logf("run %s did not stop %s after it was cancelled; killing it", r.id, s.cfg.KillAfter)
			p.signal(syscall.SIGKILL)
		}
	}()
}

// killReply appends the control reply that kills the run, and says whether
// it could. It must be called with s.mu held.
func (s *Supervisor) killReply(r *run, p *proc) bool {
	if p.reply == nil {
		return false
	}
	id := attach.NewID()
	b, err := json.Marshal(events.ControlReply{ReplyMeta: events.ReplyMeta{ID: id}, Control: events.ControlKill})
	if err != nil {
		return false
	}
	// The kill's refusal may come before the append returns.
	p.kill = id
	if err := p.reply(b); err != nil {
		p.kill = ""
		s.logf("run %s: sending the kill: %v", r.id, err)
		return false
	}
	return true
}

// Shutdown interrupts every run the server owns and waits for their
// runners, and the follower of the foreign runs, to stop. No run starts
// after it.
func (s *Supervisor) Shutdown() {
	s.mu.Lock()
	if !s.closed {
		close(s.done)
	}
	s.closed = true
	for _, r := range s.runs {
		if r.proc != nil {
			s.stop(r, false)
		}
	}
	s.mu.Unlock()
	s.wg.Wait()
}

// Answer is what Provide gives a pending request: Inputs for the input
// form; Text, Action, or for an agent's question Values and Files as well
// or alone, for a question; Continue for a checkpoint. Files are paths of
// files to give the agent, which Provide stores in the run folder first.
type Answer struct {
	Inputs   map[string]any
	Text     *string
	Action   *string
	Values   any
	Files    []string
	Continue *bool
}

// kind is the kind of request the answer is for.
func (a Answer) kind() (string, error) {
	question := a.Text != nil || a.Action != nil || a.Values != nil || len(a.Files) > 0
	given := 0
	for _, set := range []bool{a.Inputs != nil, question, a.Continue != nil} {
		if set {
			given++
		}
	}
	switch {
	case given != 1:
		return "", errors.New("give exactly one of inputs (for the input form), text, action, values or files (for a question) or continue (for a checkpoint)")
	case a.Inputs != nil:
		return KindInputs, nil
	case a.Continue != nil:
		return KindCheckpoint, nil
	}
	return KindQuestion, nil
}

// check says what is wrong with a as the answer to the question q before
// it is sent: an action q does not offer, decline aside for an agent's
// question, values or files for a question that is not typed, or files for
// a human step's typed question. The run checks the value itself.
func (a Answer) check(q Request) error {
	if !q.Typed() && (a.Values != nil || len(a.Files) > 0) {
		return fmt.Errorf("question %s is not an agent's question or a human step's typed one, and takes no values or files; answer it with text or action", q.ID)
	}
	if q.Typed() && !q.Agent() && len(a.Files) > 0 {
		return fmt.Errorf("%s question %s is a human step's and takes no files; answer it with values", q.KindName(), q.ID)
	}
	if a.Action == nil || slices.Contains(q.Choices, *a.Action) || q.Agent() && *a.Action == engine.ActionDecline {
		return nil
	}
	if q.Agent() {
		if len(q.Choices) == 0 {
			return fmt.Errorf("%s question %s offers no action but decline; answer it with values or text", q.KindName(), q.ID)
		}
		return fmt.Errorf("%q is not a choice of %s question %s; choose %s, or decline", *a.Action, q.KindName(), q.ID, strings.Join(q.Choices, ", "))
	}
	if len(q.Choices) == 0 {
		return fmt.Errorf("question %s offers no choices; answer it with text", q.ID)
	}
	return fmt.Errorf("%q is not a choice of question %s; choose %s", *a.Action, q.ID, strings.Join(q.Choices, ", "))
}

// Provide answers a pending request of a run, as a says. id names the
// request, and may be left out when only one of that kind is open. An
// answer to a question waits for the run to take it: one the run refuses,
// as when values do not fit the question's kind, is an error that says
// why, and the question still waits.
func (s *Supervisor) Provide(ctx context.Context, runID, id string, a Answer) (Status, error) {
	runID, err := s.sync(runID)
	if err != nil {
		return Status{}, err
	}
	kind, err := a.kind()
	if err != nil {
		return Status{}, err
	}
	s.mu.Lock()
	r, req, err := s.pendingRequest(runID, kind, id)
	if err == nil && kind == KindQuestion {
		err = a.check(r.pending[req])
	}
	if err != nil {
		s.mu.Unlock()
		return Status{}, err
	}
	dir, qid := r.dir, r.pending[req].ID
	s.mu.Unlock()
	files, err := storeFiles(dir, qid, a.Files)
	if err != nil {
		return Status{}, err
	}
	st, err := s.send(ctx, r, kind, qid, a, files)
	if err != nil {
		removeFiles(files)
	}
	return st, err
}

// pendingRequest finds the run runID and the index of its open request of
// kind named id. It must be called with s.mu held.
func (s *Supervisor) pendingRequest(runID, kind, id string) (*run, int, error) {
	r := s.runs[runID]
	switch {
	case r == nil:
		return nil, 0, fmt.Errorf("no run has the id %q", runID)
	case r.foreign:
		return nil, 0, r.foreignError("answer")
	case r.proc == nil:
		return nil, 0, fmt.Errorf("run %s is not running; it is %s", runID, r.state)
	}
	req, err := r.request(kind, id)
	return r, req, err
}

// send appends the reply that answers r's open request of kind named id
// with a, and files in place of a's, and waits for the run to take it.
func (s *Supervisor) send(ctx context.Context, r *run, kind, id string, a Answer, files []string) (Status, error) {
	s.mu.Lock()
	if r.proc == nil {
		s.mu.Unlock()
		return Status{}, fmt.Errorf("run %s is not running; it is %s", r.id, r.state)
	}
	req, err := r.request(kind, id)
	if err != nil {
		s.mu.Unlock()
		return Status{}, err
	}
	taken := r.pending[req]
	// The reply carries an id, so the run closes the question it answers.
	var line any
	meta := events.ReplyMeta{ID: attach.NewID()}
	switch kind {
	case KindInputs:
		line = events.InputsReply{ReplyMeta: meta, Inputs: a.Inputs}
	case KindCheckpoint:
		// The request's id is the question it asks, checkpoint or proceed.
		line = events.ContinueReply{ReplyMeta: meta, Continue: a.Continue, Question: taken.ID}
	default:
		answer := map[string]any{"id": meta.ID, "answer": taken.ID}
		if a.Text != nil {
			answer["text"] = *a.Text
		}
		if a.Action != nil {
			answer["action"] = *a.Action
		}
		if a.Values != nil {
			answer["values"] = a.Values
		}
		if len(files) > 0 {
			answer["files"] = files
		}
		line = answer
	}
	b, err := json.Marshal(line)
	if err != nil {
		s.mu.Unlock()
		return Status{}, err
	}
	var wait *answerOutcome
	if kind == KindInputs {
		r.pending[req].Errors = nil
	} else {
		r.pending = slices.Delete(r.pending, req, req+1)
	}
	if kind == KindQuestion {
		wait = &answerOutcome{done: make(chan struct{})}
		if r.answers == nil {
			r.answers = map[string]*answerOutcome{}
		}
		r.answers[meta.ID] = wait
	}
	r.settleState()
	s.notify()
	p := r.proc
	reply := p.reply
	since := r.version
	s.mu.Unlock()
	err = errors.New("the run takes no reply yet")
	if reply != nil {
		err = reply(b)
	}
	if err != nil {
		s.mu.Lock()
		delete(r.answers, meta.ID)
		if r.proc == p {
			r.restore(req, taken)
			s.notify()
		}
		s.mu.Unlock()
		return Status{}, fmt.Errorf("writing to the run: %w", err)
	}
	if wait != nil {
		if refused := s.awaitAnswer(ctx, r, p, meta.ID, wait); refused != "" {
			s.mu.Lock()
			if r.proc == p {
				r.restore(req, taken)
				r.bump()
				s.notify()
			}
			s.mu.Unlock()
			return Status{}, fmt.Errorf("the run refused the answer to question %s, which still waits: %s", taken.ID, refused)
		}
	}
	return s.settle(ctx, r, since, answerWait), nil
}

// awaitAnswer waits up to answerWait for the run to take or refuse the
// answer sent in the reply named reply, and says why it refused it, empty
// when it took it or said nothing in time.
func (s *Supervisor) awaitAnswer(ctx context.Context, r *run, p *proc, reply string, w *answerOutcome) string {
	timer := time.NewTimer(answerWait)
	defer timer.Stop()
	select {
	case <-w.done:
	case <-timer.C:
	case <-ctx.Done():
	case <-p.exited:
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(r.answers, reply)
	select {
	case <-w.done:
		return w.refused
	default:
		return ""
	}
}

// storeFiles stores the files an answer gives question id under the run
// folder dir, and returns the stored paths, which the agent reads.
func storeFiles(dir, id string, paths []string) ([]string, error) {
	var stored []string
	for _, path := range paths {
		got, err := storeFile(dir, id, path)
		if err != nil {
			removeFiles(stored)
			return nil, err
		}
		stored = append(stored, got)
	}
	return stored, nil
}

func storeFile(dir, id, path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("the answer's file: %w", err)
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		return "", fmt.Errorf("the answer's file %s is not a regular file", path)
	}
	return askhuman.StoreUpload(dir, id, filepath.Base(path), f)
}

func removeFiles(paths []string) {
	for _, p := range paths {
		os.Remove(p)
	}
}

// settle waits until r has changed since version since, or has ended, or
// wait has passed, and returns its status.
func (s *Supervisor) settle(ctx context.Context, r *run, since uint64, wait time.Duration) Status {
	timer := time.NewTimer(wait)
	defer timer.Stop()
	for {
		s.mu.Lock()
		if r.version != since || r.proc == nil {
			st := r.status()
			s.mu.Unlock()
			return st
		}
		ch := s.changed
		s.mu.Unlock()
		select {
		case <-ch:
		case <-timer.C:
			s.mu.Lock()
			defer s.mu.Unlock()
			return r.status()
		case <-ctx.Done():
			s.mu.Lock()
			defer s.mu.Unlock()
			return r.status()
		}
	}
}

// Status reports one run, or every run when id is empty. With wait, when
// nothing needs an answer, it waits up to wait for something to change.
// A run needs no wait when it asks for something or has ended, except a run
// another process runs, which this server cannot answer; with no id, the wait
// ends early when any live run of this server asks for something, or none is
// live.
func (s *Supervisor) Status(ctx context.Context, id string, wait time.Duration) ([]Status, error) {
	return s.StatusUntil(ctx, id, wait, WaitAny)
}

// StatusUntil is Status whose wait ends only at the change until names:
// one of the run id alone, which no other run's change wakes, or of any
// run when id is empty.
func (s *Supervisor) StatusUntil(ctx context.Context, id string, wait time.Duration, until WaitFor) ([]Status, error) {
	id, err := s.sync(id)
	if err != nil {
		return nil, err
	}
	wait = min(wait, MaxWait)
	timer := time.NewTimer(wait)
	defer timer.Stop()
	s.mu.Lock()
	if id != "" && s.runs[id] == nil {
		s.mu.Unlock()
		return nil, fmt.Errorf("no run has the id %q", id)
	}
	if wait > 0 && !s.settled(id) {
		from, poll := s.marks(id), id == "" && s.watching()
		for {
			ch := s.changed
			s.mu.Unlock()
			woke := s.waitChange(ctx, ch, timer, poll)
			s.mu.Lock()
			if !woke || s.woken(id, from, until) {
				break
			}
		}
	}
	defer s.mu.Unlock()
	var out []Status
	for _, rid := range s.order {
		if id == "" || rid == id {
			out = append(out, s.runs[rid].status())
		}
	}
	return out, nil
}

func (s *Supervisor) settled(id string) bool {
	if id != "" {
		// A run another process runs waits even when it asks for something:
		// this server cannot answer it, so only a change of its folder ends the wait.
		r := s.runs[id]
		return !r.state.going() && !r.foreign
	}
	live := false
	for _, r := range s.runs {
		if r.proc == nil && !r.foreign {
			continue
		}
		live = true
		if !r.state.going() && !r.foreign {
			return true
		}
	}
	return !live
}

// Detail is a run's status with what started it and what it said last.
type Detail struct {
	Status
	// Inputs are the run's static inputs: its checkpoint's, or those its
	// child was started with.
	Inputs map[string]any `json:"inputs,omitempty"`
	// Updated is when the run entered its state.
	Updated time.Time `json:"updated"`
	// Events are the run's last events, oldest first.
	Events []json.RawMessage `json:"events"`
	// Cursor is the number of the last event given, which Events takes as
	// after to give the events after it.
	Cursor int `json:"cursor"`
	// Dropped counts the events after the one asked for that the server no
	// longer keeps.
	Dropped int `json:"dropped,omitempty"`
}

// Detail reports one run with its inputs and its last n events.
func (s *Supervisor) Detail(id string, n int) (Detail, error) {
	return s.Events(id, nil, n)
}

// detail is r's Detail with no events. It must be called with s.mu held.
func (r *run) detail() Detail {
	d := Detail{Status: r.status(), Updated: r.changed}
	if d.Updated.IsZero() {
		d.Updated = r.started
	}
	if cp, err := rundir.ReadCheckpoint(r.dir); err == nil && cp.Inputs != nil {
		d.Inputs = cp.Inputs
	} else if r.given != "" {
		json.Unmarshal([]byte(r.given), &d.Inputs)
	}
	return d
}

// notifySettings are the notifications of r's run, resolved as run resolves
// them with no flag: a run the MCP server starts notifies as one a person
// starts, and says it was started with --std, as the server drives it over
// the event stream. Its notify command is the server's, from Env or the
// config file under Env's home, read again for each run, and never a tool
// call's. A config file that cannot be used means no notifications.
func (s *Supervisor) notifySettings(r *run) notify.Settings {
	f, err := userconfig.Load(lookupEnv(s.cfg.Env, "HOME"))
	if err != nil {
		s.logf("run %s: no notifications: %v", r.id, err)
		return notify.Settings{}
	}
	for _, w := range f.Warnings {
		s.logf("run %s: %s", r.id, w)
	}
	res, err := notify.Resolve(notify.Flags{}, s.cfg.Env, f.Notify())
	if err != nil {
		s.logf("run %s: no notifications: %v", r.id, err)
		return notify.Settings{}
	}
	res.Started = notify.StartedStd
	if !res.On() {
		res.Command = ""
	}
	return res.Settings
}

// lookupEnv is key's value in env, KEY=value with the last one winning, or
// the process's for a nil env.
func lookupEnv(env []string, key string) string {
	if env == nil {
		return os.Getenv(key)
	}
	for i := len(env) - 1; i >= 0; i-- {
		if k, v, ok := strings.Cut(env[i], "="); ok && k == key {
			return v
		}
	}
	return ""
}
