// Package supervisor starts looprails in runners, one per run, as its
// children, and keeps what only the owner of a run's process knows: its
// process, how it exited, what it wrote to stderr, and the runs other
// processes run in the runs folder. The runner is the authority on the
// run: a front end follows its events for everything else, through
// front/follow, as the MCP server does.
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

	"github.com/SkyG-Org/Looprail/looprail/internal/feature"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	"github.com/SkyG-Org/Looprail/looprail/internal/nixshell"
	"github.com/SkyG-Org/Looprail/looprail/internal/notify"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/flow"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/runner"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
	"github.com/SkyG-Org/Looprail/looprail/internal/userconfig"
)

type Mode string

const (
	Fresh    Mode = "fresh"
	Continue Mode = "continue"
)

const (
	killAfter = 10 * time.Second
	MaxWait   = 300 * time.Second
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
	// a kind (agent, shell, mcp, api or script) to N. A kind left out keeps its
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

	// pollEvery is how often the follower reads the folders of the foreign
	// runs, and a long poll of every run the runs folder.
	pollEvery time.Duration
}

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

// PollEvery is how often a long poll of every run reads the runs folder
// with Refresh while a foreign run is known.
func (s *Supervisor) PollEvery() time.Duration {
	return s.pollEvery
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

// notify wakes every caller of Changed. It must be called with s.mu held.
func (s *Supervisor) notify() {
	close(s.changed)
	s.changed = make(chan struct{})
}

// Changed returns a channel closed at the next change of what the server
// knows of a run: a run it starts, resumes or found, a runner that ends,
// or a foreign run whose folder changed.
func (s *Supervisor) Changed() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.changed
}

// Discover finds the runs under RunsDir that left a checkpoint. It runs
// once; every other method calls it first.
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
		r.fromLook(lk)
		r.note = fmt.Sprintf("found in %s when the server started; resume_looprail continues it", s.RunsDir())
		r.discovered = true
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
		s.logf("found %d stopped run(s) in %s", len(found), s.RunsDir())
		s.notify()
	}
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

// Start starts a run of the looprail file and returns once its runner
// holds its starting folder. inputs is nil when the caller gave none, and
// the child then asks for them. In Continue mode the latest run of the
// same file that stopped with a checkpoint, and whose inputs match when
// inputs are given, is resumed instead. unattended has the run ask nobody,
// as runner.Options.Unattended says.
func (s *Supervisor) Start(ctx context.Context, file string, inputs map[string]any, mode Mode, unattended bool) (Run, error) {
	s.Discover()
	if file == "" {
		return Run{}, errors.New("start_looprail needs the looprail file")
	}
	file = s.abs(file)
	if st, err := os.Stat(file); err != nil {
		return Run{}, fmt.Errorf("cannot read the looprail file: %w", err)
	} else if st.IsDir() {
		return Run{}, fmt.Errorf("%s is a folder, not a looprail file", file)
	}
	var given string
	if inputs != nil {
		b, err := json.Marshal(inputs)
		if err != nil {
			return Run{}, fmt.Errorf("the inputs are not JSON: %w", err)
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
	defer s.mu.Unlock()
	if err := s.claim(); err != nil {
		return Run{}, err
	}
	id := s.newID(file)
	r := newRun(id, filepath.Join(s.RunsDir(), id), file)
	r.note = note
	if err := s.spawn(r, Fresh, given, unattended); err != nil {
		return Run{}, err
	}
	s.add(r)
	s.notify()
	return r.facts(), nil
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
func (s *Supervisor) Resume(ctx context.Context, id string, unattended bool) (Run, error) {
	id, err := s.sync(id)
	if err != nil {
		return Run{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.runs[id]
	switch {
	case r == nil:
		return Run{}, fmt.Errorf("no run has the id %q", id)
	case r.foreign:
		return Run{}, r.foreignError("resume")
	case r.proc != nil:
		return Run{}, fmt.Errorf("run %s is still running", id)
	case r.file == "":
		return Run{}, fmt.Errorf("run %s does not record its looprail file, so it cannot be resumed", id)
	}
	cp, err := rundir.ReadCheckpoint(r.dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return Run{}, fmt.Errorf("run %s has no checkpoint to continue from; start the looprail again", id)
		}
		return Run{}, err
	}
	inputs, err := json.Marshal(cp.Inputs)
	if err != nil {
		return Run{}, err
	}
	if err := s.claim(); err != nil {
		return Run{}, err
	}
	r.reset()
	if err := s.spawn(r, Continue, string(inputs), unattended); err != nil {
		r.startErr = err.Error()
		r.addError(err.Error())
		s.notify()
		return Run{}, err
	}
	s.notify()
	return r.facts(), nil
}

// spawn starts r's runner. The runner is the server's child, in a process
// group of its own: it stops its run when the server goes away, which the
// next server then finds interrupted. It must be called with s.mu held.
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
	settings, gen, genSettings := s.runSettings(r)
	rp, err := start.Start(runner.Options{Path: r.file, Inputs: inputs, Dir: r.dir, Mode: flowMode, Kinds: s.cfg.KindLimits, Via: telemetry.ViaMCP, Command: "run", Unattended: unattended, Notify: settings, Gen: gen, GenSettings: &genSettings})
	if err != nil {
		errW.Close()
		lock.Close()
		return fmt.Errorf("starting looprail run: %w", err)
	}
	p.runner, p.pid = rp, rp.PID()
	r.proc, r.started, r.given, r.events = p, time.Now().UTC(), inputs, rp.Dir
	r.gen++
	s.logf("run %s started, pid %d, folder %s", r.id, p.pid, r.dir)
	var reader sync.WaitGroup
	reader.Go(func() { s.readOutput(r, errR) })
	s.wg.Go(func() {
		<-rp.Done()
		errW.Close()
		reader.Wait()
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

func (s *Supervisor) exited(r *run, p *proc, waitErr error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p.lock.Close()
	exit := -1
	if p.state != nil {
		exit = p.state.ExitCode()
	}
	now := time.Now().UTC()
	r.exit, r.finished, r.cancelled = &exit, &now, p.cancelled
	if waitErr != nil {
		r.exitErr = waitErr.Error()
	}
	// The runner ran from its starting folder, which goes once it ended:
	// the run folder holds every event it wrote.
	r.proc, r.events = nil, r.dir
	if p.cancelled {
		s.logf("run %s ended cancelled, exit %d", r.id, exit)
	} else {
		s.logf("run %s ended, exit %d", r.id, exit)
	}
	s.notify()
	close(p.exited)
}

// Cancel kills a run through a control reply, or interrupts its runner
// when the run refuses it, as one that takes no control yet does, waits
// for it to stop, and keeps its checkpoint.
func (s *Supervisor) Cancel(ctx context.Context, id string) (Run, error) {
	id, err := s.sync(id)
	if err != nil {
		return Run{}, err
	}
	s.mu.Lock()
	r := s.runs[id]
	if r == nil {
		s.mu.Unlock()
		return Run{}, fmt.Errorf("no run has the id %q", id)
	}
	if r.foreign {
		err := r.foreignError("cancel")
		s.mu.Unlock()
		return Run{}, err
	}
	p := r.proc
	if p == nil {
		f := r.facts()
		s.mu.Unlock()
		return f, ErrNotRunning
	}
	s.stop(r, true)
	s.mu.Unlock()
	select {
	case <-p.exited:
	case <-ctx.Done():
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return r.facts(), nil
}

// ErrNotRunning is what Cancel gives for a run no runner of the server
// runs.
var ErrNotRunning = errors.New("the run is not running")

// errRefused is the outcome of a kill the run refused.
var errRefused = errors.New("the run refused the kill")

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
	if kill {
		s.killReply(r, p)
	} else {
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

// killReply appends the control reply that kills the run, and interrupts
// the runner when the run refuses it or it cannot be appended.
func (s *Supervisor) killReply(r *run, p *proc) {
	id := attach.NewID()
	b, err := json.Marshal(events.ControlReply{ReplyMeta: events.ReplyMeta{ID: id}, Control: events.ControlKill})
	if err != nil {
		p.signal(syscall.SIGINT)
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.wg.Go(func() {
		defer cancel()
		go func() {
			select {
			case <-p.exited:
				cancel()
			case <-ctx.Done():
			}
		}()
		err := attach.Await(ctx, p.runner.Dir, replyMode, b, func(l events.Line) (bool, error) {
			if e, ok := l.Value.(*events.Error); ok && e.Reply == id {
				return true, errRefused
			}
			return false, nil
		})
		if ctx.Err() == nil && err != nil && !errors.Is(err, attach.ErrGone) {
			if !errors.Is(err, errRefused) {
				s.logf("run %s: sending the kill: %v", r.id, err)
			}
			p.signal(syscall.SIGINT)
		}
	})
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

// ErrNoRun is the error of a run id, or a path, that names no run the
// server knows.
var ErrNoRun = errors.New("no run has the id")

// noRunError is an error that names no run, which is ErrNoRun.
type noRunError string

func (e noRunError) Error() string        { return string(e) }
func (e noRunError) Is(target error) bool { return target == ErrNoRun }

// Runs reports the run id, or every run when id is empty, as an id or the
// path of a run folder in RunsDir names it: the runs the server started
// and those it found in RunsDir, oldest first, read again first.
func (s *Supervisor) Runs(id string) ([]Run, error) {
	id, err := s.sync(id)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if id != "" && s.runs[id] == nil {
		return nil, fmt.Errorf("%w %q", ErrNoRun, id)
	}
	var out []Run
	for _, rid := range s.order {
		if id == "" || rid == id {
			out = append(out, s.runs[rid].facts())
		}
	}
	return out, nil
}

// Known reports the runs the server knows, as Runs does with no id, but
// reads no run folder.
func (s *Supervisor) Known() []Run {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Run, 0, len(s.order))
	for _, rid := range s.order {
		out = append(out, s.runs[rid].facts())
	}
	return out
}

// Refresh reads the runs folder again, as a long poll of every run does
// every PollEvery while a foreign run is known: a run another process
// started or stopped since shows.
func (s *Supervisor) Refresh() {
	s.refresh("")
}

// Watching says some run is foreign, so a long poll of every run reads the
// runs folder meanwhile, which no event of this server wakes it for.
func (s *Supervisor) Watching() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.watching()
}

// runSettings are what r's run takes from the server's settings: Env, and
// the config file under Env's home, read again for each run and never from
// a tool call. A config file that cannot be used means no notifications
// and every feature flag off.
//
// The notifications are resolved as run resolves them with no flag: a run
// the MCP server starts notifies as one a person starts, and says it was
// started with --std, as the server drives it over the event stream. gen
// is the flag features.gen, with LOOPRAIL_FEATURE_GEN in Env over it, as
// run reads it: on, the run's operator writes reports, as the settings
// gen.* say.
func (s *Supervisor) runSettings(r *run) (settings notify.Settings, gen bool, genSettings userconfig.Gen) {
	f, err := userconfig.Load(lookupEnv(s.cfg.Env, "HOME"))
	if err != nil {
		s.logf("run %s: no notifications and no feature flags: %v", r.id, err)
		return notify.Settings{}, false, userconfig.DefaultGen()
	}
	for _, w := range f.Warnings {
		s.logf("run %s: %s", r.id, w)
	}
	env := userconfig.Environment{Getenv: func(key string) string { return lookupEnv(s.cfg.Env, key) }}
	if err := userconfig.CheckEnvironment(env); err != nil {
		s.logf("run %s: %v", r.id, err)
	}
	gen = userconfig.Feature(f, env, feature.Gen)
	genSettings = f.Gen()
	res, err := notify.Resolve(notify.Flags{}, s.cfg.Env, f.Notify())
	if err != nil {
		s.logf("run %s: no notifications: %v", r.id, err)
		return notify.Settings{}, gen, genSettings
	}
	res.Started = notify.StartedStd
	if !res.On() {
		res.Command = ""
	}
	return res.Settings, gen, genSettings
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
