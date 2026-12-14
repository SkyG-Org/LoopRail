package supervisor

import (
	"bufio"
	"cmp"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"reflect"
	"slices"
	"sync"
	"syscall"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/mcpserver"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/runner"
	"github.com/SkyG-Org/Looprail/looprail/internal/text"
)

const (
	keepOutput = 40
	keepErrors = 10
	lineMax    = 500
)

// Run is what the server knows of one run as the owner of its process, or
// as the reader of its run folder, and what no event of the run says: the
// MCP server's Facts, declared there so the server reaches no run package.
// A front end follows the run's events from Events for the rest.
type Run = mcpserver.Facts

// proc is a run's runner, which the supervisor started.
type proc struct {
	runner *runner.Process
	pid    int
	lock   *os.File
	// cancelled says cancel_looprail or Shutdown stopped it.
	cancelled bool
	exited    chan struct{}
	// state is how the runner exited, once it was reaped.
	state *os.ProcessState

	// kmu and reaped keep a signal to the runner's process group from
	// reaching another group that took its id after the runner was reaped.
	kmu    sync.Mutex
	reaped bool

	// waitUnreaped waits for the runner to exit without reaping it, and
	// says whether it could. Nil is waitExited.
	waitUnreaped func(pid int) bool
}

// signal sends sig to the runner's process group while the runner's id is
// still its own.
func (p *proc) signal(sig syscall.Signal) {
	p.kmu.Lock()
	defer p.kmu.Unlock()
	if !p.reaped {
		syscall.Kill(-p.pid, sig)
	}
}

// wait waits for the runner cmd to exit and kills what is left of its
// process group. Where it can wait without reaping (Linux), it kills the
// group while the unreaped runner still holds the group's id, then reaps
// it. Elsewhere it reaps the runner first and then kills the group, so
// what the runner left in its group still dies, though the group's id is
// free again for that moment.
func (p *proc) wait(cmd *exec.Cmd) error {
	pid := cmd.Process.Pid
	waitUnreaped := p.waitUnreaped
	if waitUnreaped == nil {
		waitUnreaped = waitExited
	}
	defer func() { p.state = cmd.ProcessState }()
	if waitUnreaped(pid) {
		p.kmu.Lock()
		syscall.Kill(-pid, syscall.SIGKILL)
		p.reaped = true
		p.kmu.Unlock()
		return cmd.Wait()
	}
	err := cmd.Wait()
	p.kmu.Lock()
	p.reaped = true
	syscall.Kill(-pid, syscall.SIGKILL)
	p.kmu.Unlock()
	return err
}

// run is one run the supervisor knows. Its fields are guarded by the
// supervisor's mutex.
type run struct {
	id, dir, file string
	// project is where the runner runs: the folder the run started in.
	project    string
	note       string
	discovered bool
	// foreign says a process this server did not start owns the run folder,
	// live that it runs the run, and pid is that process, 0 when unknown.
	foreign bool
	live    bool
	pid     int

	proc *proc
	// gen counts the runners started, and events is where the latest
	// one's events begin.
	gen      uint64
	events   string
	started  time.Time
	finished *time.Time
	exit     *int
	exitErr  string
	// cancelled says the latest runner was stopped by cancel_looprail, and
	// startErr why it could not start.
	cancelled bool
	startErr  string
	// given is the inputs the latest runner was started with, as JSON.
	given string

	output []string
	errors []string
}

func newRun(id, dir, file string) *run {
	return &run{id: id, dir: dir, file: file}
}

// reset clears what the last runner left, before the run continues.
func (r *run) reset() {
	*r = run{id: r.id, dir: r.dir, file: r.file, project: r.project, gen: r.gen, started: r.started}
}

// facts is what the server knows of r. It must be called with s.mu held.
func (r *run) facts() Run {
	f := Run{ID: r.id, Dir: r.dir, File: r.file, Note: r.note, Started: r.started, Finished: r.finished, Events: cmp.Or(r.events, r.dir),
		Gen: r.gen, Live: r.proc != nil || r.foreign && r.live, Foreign: r.foreign, Exit: r.exit, ExitErr: r.exitErr, Cancelled: r.cancelled, StartErr: r.startErr,
		Output: slices.Clone(r.output), Errors: slices.Clone(r.errors)}
	switch {
	case r.proc != nil:
		f.PID = r.proc.pid
	case r.foreign:
		f.PID = r.pid
	}
	if r.given != "" {
		json.Unmarshal([]byte(r.given), &f.Given)
	}
	f.Checkpoint = rundir.HasCheckpoint(r.dir)
	f.Resumable = r.proc == nil && !r.foreign && r.file != "" && f.Checkpoint
	return f
}

// same says a and b hold the same facts, but for the output, which changes
// with every line the runner writes.
func same(a, b Run) bool {
	a.Output, b.Output = nil, nil
	return reflect.DeepEqual(a, b)
}

// maxOutputLine is the longest line of the runner's stderr readOutput keeps.
const maxOutputLine = 16 << 20

func (s *Supervisor) readOutput(r *run, errOut io.Reader) {
	sc := bufio.NewScanner(errOut)
	sc.Buffer(make([]byte, 64<<10), maxOutputLine)
	for sc.Scan() {
		s.mu.Lock()
		r.addOutput(sc.Text())
		s.mu.Unlock()
	}
	io.Copy(io.Discard, errOut)
}

func (r *run) addOutput(line string) {
	line = text.ClipBytes(line, lineMax, nil)
	r.output = append(r.output, line)
	if len(r.output) > keepOutput {
		r.output = slices.Delete(r.output, 0, len(r.output)-keepOutput)
	}
}

func (r *run) addError(msg string) {
	r.errors = append(r.errors, msg)
	if len(r.errors) > keepErrors {
		r.errors = slices.Delete(r.errors, 0, len(r.errors)-keepErrors)
	}
}
