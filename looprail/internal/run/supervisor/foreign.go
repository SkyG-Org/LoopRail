package supervisor

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
)

// A foreign run is one in RunsDir that a looprail process other than this
// server's children runs, such as looprail run --detach, a terminal or
// another server. The server reports it from its run folder, as looprail
// status does, and never controls it: only the process that owns a run
// can answer or stop it from here. When that process ends, the run is
// an ordinary stopped one, which resume_looprail continues from its
// checkpoint.

// pollEvery is how often a long poll reads the folders of the foreign runs it
// waits on.
const pollEvery = time.Second

// resolve is the id of the run folder that arg names: an id, or the path of
// a run folder in RunsDir, absolute or relative to Cwd.
func (s *Supervisor) resolve(arg string) (string, error) {
	if arg == "" || !strings.ContainsRune(arg, filepath.Separator) {
		return arg, nil
	}
	dir := filepath.Clean(absIn(s.cfg.Cwd, arg))
	runs := filepath.Clean(s.RunsDir())
	if filepath.Dir(dir) != runs {
		real, err := filepath.EvalSymlinks(dir)
		realRuns, rerr := filepath.EvalSymlinks(runs)
		if err != nil || rerr != nil || filepath.Dir(real) != realRuns {
			return "", fmt.Errorf("%s is not a run folder in %s; name a run by its id", arg, runs)
		}
		return filepath.Base(real), nil
	}
	return filepath.Base(dir), nil
}

// sync finds the runs other processes started or stopped since the last
// call, for the run named arg, or every run when arg is empty. It returns
// the id arg names.
func (s *Supervisor) sync(arg string) (string, error) {
	s.Discover()
	id, err := s.resolve(arg)
	if err != nil {
		return "", err
	}
	s.refresh(id)
	return id, nil
}

// look is what a run folder says about a run, read without holding s.mu.
type look struct {
	st    rundir.State
	live  bool
	owned bool
	pid   int
	open  []rundir.Question
	mtime time.Time
}

// readLook reads the run folder dir. owned is whether a process held it
// before the record was read, so a run that ends meanwhile is never taken
// for one that died.
func readLook(dir string, owned bool) (look, bool) {
	var lk look
	// The process and its questions come before the record, so a run that
	// ends meanwhile shows in the record, read last, and never as a live run
	// with no process.
	if owned {
		lk.pid, _ = rundir.Owner(dir)
		if a, err := rundir.ReadNestedActivity(dir); err == nil {
			lk.open = a.Open
		}
	}
	if info, err := os.Stat(filepath.Join(dir, rundir.StateFile)); err == nil {
		lk.mtime = info.ModTime().UTC()
	}
	st, err := rundir.Read(dir)
	if err != nil {
		return look{}, false
	}
	lk.st, lk.live, lk.owned = st, owned && st.Finished == nil, owned
	return lk, true
}

// refresh reads the folders of the runs the server does not run itself: the
// run named id, or every folder of RunsDir when id is empty. It adopts the
// live runs of other processes and the stopped ones that left a checkpoint,
// and brings the ones it adopted up to date, so a run that was live and is
// now over shows how it ended.
func (s *Supervisor) refresh(id string) {
	names := []string{id}
	if id == "" {
		entries, err := os.ReadDir(s.RunsDir())
		if err != nil {
			return
		}
		names = names[:0]
		for _, e := range entries {
			if e.IsDir() {
				names = append(names, e.Name())
			}
		}
	}
	for _, name := range names {
		if name == "." || name == ".." {
			continue
		}
		s.mu.Lock()
		r := s.runs[name]
		skipped := s.skipped[name]
		known, ours, foreign := r != nil, r != nil && r.proc != nil, r != nil && r.foreign
		s.mu.Unlock()
		if ours || skipped && id == "" {
			continue
		}
		dir := filepath.Join(s.RunsDir(), name)
		owned := rundir.Owned(dir)
		if known && !owned && !foreign {
			continue
		}
		if lk, ok := readLook(dir, owned); ok {
			s.apply(name, dir, lk, id != "")
		}
	}
}

// apply takes what the folder of the run name says. byID says the run was
// asked for by its id, which reports a run that ended long ago too.
func (s *Supervisor) apply(name, dir string, lk look, byID bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.runs[name]
	if r != nil && r.proc != nil {
		return
	}
	// A run whose record says it finished may still be owned: the operator
	// writes its last notes and questions before the process lets go of the
	// folder. It stays foreign, and is read again, until the process ends.
	if r != nil && !lk.owned && !r.foreign {
		return
	}
	var before Status
	if r == nil {
		project, ok := s.projectOf(lk.st)
		switch {
		case !ok && byID:
			project = cmpProject(lk.st.Project, s.cfg.Cwd)
		case !ok:
			return
		case lk.owned || byID:
		case lk.st.Finished == nil && !rundir.HasCheckpoint(dir):
			// It died before it saved anything, or has only just started.
			return
		case lk.st.Finished != nil && !rundir.HasCheckpoint(dir):
			if s.skipped == nil {
				s.skipped = map[string]bool{}
			}
			s.skipped[name] = true
			return
		}
		r = newRun(name, dir, absIn(project, lk.st.File))
		r.project = project
		s.add(r)
	} else {
		before = r.status()
		before.LastEvent = nil
	}
	r.fromRecord(lk)
	switch {
	case lk.owned:
		r.foreign, r.pid = true, lk.pid
		r.note = fmt.Sprintf("run by %s, which this server did not start: it reports the run and cannot cancel, resume or answer it", ownerText(lk.pid))
	case r.foreign:
		r.foreign, r.pid = false, 0
		r.note = fmt.Sprintf("started outside this server and read from %s", dir)
	default:
		r.note = fmt.Sprintf("started outside this server and read from %s", dir)
	}
	if rundir.HasCheckpoint(dir) && r.state != Passed {
		r.note += "; resume_looprail continues it"
	}
	// A rewrite that changes nothing a status shows wakes no long poll.
	after := r.status()
	after.LastEvent = nil
	if !reflect.DeepEqual(before, after) {
		r.bump()
		s.notify()
	}
}

func cmpProject(project, cwd string) string {
	if project == "" {
		return cwd
	}
	return project
}

func ownerText(pid int) string {
	if pid > 0 {
		return fmt.Sprintf("process %d", pid)
	}
	return "another process"
}

// foreignError says why a call that changes the run r cannot go to it.
// It must be called with s.mu held.
func (r *run) foreignError(action string) error {
	return fmt.Errorf("run %s is run by %s, which this server did not start, so it cannot %s it; the server only reports such a run. Use the looprail command line in a terminal: looprail answer '%s' to answer it, or stop the process", r.id, ownerText(r.pid), action, r.dir)
}

// fromRecord sets what the run's record and open questions say: its steps,
// state, changes, outputs, operator and title.
func (r *run) fromRecord(lk look) {
	st := lk.st
	r.looprail, r.started, r.finished, r.exit, r.end = st.Looprail, st.Started, st.Finished, st.Exit, st.End
	r.changes, r.outputs = st.Changes, st.Outputs
	if lk.mtime != (time.Time{}) {
		t := lk.mtime
		r.lastEvent = &t
	}
	r.title, r.titleBy = st.ShownTitle()
	r.operator = nil
	if op := st.Operator; op != nil {
		r.operator = &Operator{State: op.State, Error: op.Error, Title: op.Title, Note: op.Note}
	}
	r.steps = nil
	for _, s := range st.Steps {
		step := recordStep(s)
		if op := st.Operator; op != nil {
			step.OperatorNote = op.Notes[s.Name]
		}
		r.steps = append(r.steps, step)
	}
	r.pending = nil
	for _, q := range lk.open {
		r.pending = append(r.pending, Request{ID: q.ID, Kind: KindQuestion, Step: q.Step, Item: q.Item, Ask: q.Ask, Choices: q.Choices, Failure: q.Failure})
	}
	switch {
	case lk.live && len(lk.open) > 0:
		r.state = NeedsInput
	case lk.live:
		r.state = Running
	default:
		r.state = recordState(r.dir, st)
	}
}

// recordState is the state of a run that nothing runs, as its record says.
func recordState(dir string, st rundir.State) State {
	if st.Finished != nil && (st.End == rundir.EndPassed || st.Exit != nil && *st.Exit == 0) {
		return Passed
	}
	return discoveredState(dir, st)
}

// recordStep is a step as the run's record has it.
func recordStep(s engine.StepState) *Step {
	accepted := s.Accepted
	step := &Step{
		Name: s.Name, Kind: s.Kind, Status: s.Status, Loops: s.Loops, Accepted: &accepted, Error: s.Error, Outcome: s.Outcome,
		Started: s.Started, Finished: s.Finished, Model: s.Model, Brief: s.Brief, Input: s.Input, Output: s.Output,
		Waiting: s.Waiting, Changes: s.Changes, Files: s.Files,
	}
	if t := s.Tokens; t != nil {
		step.Tokens = &Tokens{In: t.In, Out: t.Out, Context: t.Context}
	}
	if len(s.Items) > 0 {
		step.Items = map[string]int{}
		for _, item := range s.Items {
			step.Items[item.Status]++
		}
	}
	for i := range s.Retry {
		retry := ""
		if i == s.Retry-1 {
			retry = s.Feedback
		}
		step.Retries = append(step.Retries, retry)
	}
	return step
}

// watching says a long poll on id waits on a run of another process, which
// no event of this server wakes it for. It must be called with s.mu held.
func (s *Supervisor) watching(id string) bool {
	if id != "" {
		return s.runs[id].foreign
	}
	for _, r := range s.runs {
		if r.foreign {
			return true
		}
	}
	return false
}

// waitChange waits until ch closes, timer fires or ctx ends, and says
// whether ch closed. When poll is set it reads the folders of the foreign
// runs every pollEvery meanwhile, which closes ch if a run changed.
func (s *Supervisor) waitChange(ctx context.Context, ch <-chan struct{}, timer *time.Timer, poll bool, id string) bool {
	var tick <-chan time.Time
	if poll {
		t := time.NewTicker(s.pollEvery)
		defer t.Stop()
		tick = t.C
	}
	for {
		select {
		case <-ch:
			return true
		case <-timer.C:
			return false
		case <-ctx.Done():
			return false
		case <-tick:
			s.refresh(id)
			select {
			case <-ch:
				return true
			default:
			}
		}
	}
}
