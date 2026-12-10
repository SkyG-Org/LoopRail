package supervisor

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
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

// pollEvery is how often the server reads the folders of the foreign runs it
// knows, and a long poll of every run the whole runs folder.
const pollEvery = time.Second

// settleAfter is how long after a run folder's files last changed refresh
// trusts their stamp. A file system keeps coarse times, so two writes close
// together can leave the same stamp. That races a probe with a claim: refresh
// can find run.lock free just before ClaimRun or a resume takes it and
// rewrites it, in the same tick. So a folder read before it settled is read
// once more after it settles, even when its stamp did not change.
const settleAfter = 2 * time.Second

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

// fileStamp is what a file looked like: its time, size and inode. A file
// that is not there has the zero stamp.
type fileStamp struct {
	mtime time.Time
	size  int64
	ino   uint64
}

func fileStampOf(path string) fileStamp {
	info, err := os.Stat(path)
	if err != nil {
		return fileStamp{}
	}
	fs := fileStamp{mtime: info.ModTime(), size: info.Size()}
	if sys, ok := info.Sys().(*syscall.Stat_t); ok {
		fs.ino = uint64(sys.Ino)
	}
	return fs
}

// stamp is what a run folder's record and run lock looked like. A start,
// resume, claim or release of the run rewrites one of them, so a folder whose
// stamp is the same as at the last read has nothing new to say, unless its
// process died meanwhile.
type stamp struct{ state, lock fileStamp }

// stampOf is the stamp of the run folder dir, and whether it is settled:
// whether its files changed long enough ago that a later write changes it.
func stampOf(dir string) (stamp, bool) {
	st := stamp{fileStampOf(filepath.Join(dir, rundir.StateFile)), fileStampOf(filepath.Join(dir, rundir.RunLock))}
	latest := st.state.mtime
	if st.lock.mtime.After(latest) {
		latest = st.lock.mtime
	}
	return st, time.Since(latest) >= settleAfter
}

// seen is a run folder's stamp when refresh last read it, and whether the
// folder had settled then.
type seen struct {
	stamp
	settled bool
}

// unchanged says a folder whose stamp is now has nothing new since it was
// seen: its stamp is the same, and it did not settle since a read made
// before it settled, which a write in the same tick could have missed.
func (l seen) unchanged(now stamp, settled bool) bool {
	return now == l.stamp && (l.settled || !settled)
}

// gone says the run folder dir is not there, as its stamp now says.
func gone(dir string, now stamp) bool {
	if now != (stamp{}) {
		return false
	}
	_, err := os.Stat(dir)
	return errors.Is(err, fs.ErrNotExist)
}

// refresh reads the folders of the runs the server does not run itself: the
// run named id, or every folder of RunsDir when id is empty. It adopts the
// live runs of other processes and the stopped ones that left a checkpoint,
// and brings the ones it adopted up to date, so a run that was live and is
// now over shows how it ended.
//
// It reads a folder only when the folder's stamp changed since it last read
// it, or the folder is a foreign run, whose process can die or ask without
// its record changing. It probes the folder's locks only then too, so a
// stopped run nothing touched is never probed while another process claims
// it. A run asked for by an id the server does not know is always read, as a
// listing may leave it out. A foreign run whose folder is gone stops being
// foreign.
func (s *Supervisor) refresh(id string) {
	s.refreshing.Lock()
	defer s.refreshing.Unlock()
	s.counts.refreshes.Add(1)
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
		s.prune(names)
	}
	for _, name := range names {
		if name == "." || name == ".." {
			continue
		}
		s.mu.Lock()
		r := s.runs[name]
		last, read := s.stamps[name]
		known, ours, foreign := r != nil, r != nil && r.proc != nil, r != nil && r.foreign
		s.mu.Unlock()
		if ours {
			continue
		}
		dir := filepath.Join(s.RunsDir(), name)
		now, settled := stampOf(dir)
		if gone(dir, now) {
			s.drop(name, dir)
			continue
		}
		if !foreign && read && last.unchanged(now, settled) && (known || id == "") {
			continue
		}
		s.counts.probes.Add(1)
		owned := rundir.Owned(dir)
		if !known || owned || foreign {
			s.counts.reads.Add(1)
			if lk, ok := readLook(dir, owned); ok {
				s.apply(name, dir, lk, id != "")
			}
		}
		s.mu.Lock()
		s.stamps[name] = seen{now, settled}
		s.mu.Unlock()
	}
}

// prune forgets the stamps of the folders no longer in the runs folder,
// whose names are the ones still there.
func (s *Supervisor) prune(names []string) {
	there := make(map[string]bool, len(names))
	for _, name := range names {
		there[name] = true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for name := range s.stamps {
		if !there[name] {
			delete(s.stamps, name)
		}
	}
}

// drop forgets the stamp of the run folder dir, which is gone. A foreign run
// in it stops being one, so the follower stops reading it: no process runs it
// from a folder that is not there.
func (s *Supervisor) drop(name, dir string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.stamps, name)
	r := s.runs[name]
	if r == nil || r.proc != nil || !r.foreign {
		return
	}
	r.foreign, r.pid, r.pending, r.waits = false, 0, nil, nil
	if r.state.Live() {
		r.state = Interrupted
	}
	r.note = fmt.Sprintf("started outside this server; its folder %s is gone", dir)
	r.bump()
	s.notify()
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
			project = cmp.Or(lk.st.Project, s.cfg.Cwd)
		case !ok:
			return
		case lk.owned || byID:
		case !rundir.HasCheckpoint(dir):
			// It died before it saved anything, or ended with nothing to
			// continue. Its stamp keeps refresh from reading it again.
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
		s.follow()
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

func ownerText(pid int) string {
	if pid > 0 {
		return fmt.Sprintf("process %d", pid)
	}
	return "another process"
}

// foreignError says why a call that changes the run r cannot go to it.
// It must be called with s.mu held.
func (r *run) foreignError(action string) error {
	return fmt.Errorf("run %s is run by %s, which this server did not start, so it cannot %s it; the server only reports such a run. Use the looprail command line in a terminal: looprail runs answer '%s' to answer it, or stop the process", r.id, ownerText(r.pid), action, r.dir)
}

// fromRecord sets what the run's record and open questions say: its steps,
// state, errors, limited steps, changes, outputs, operator and title. It is
// the one way a run is read from its folder, whether the server found it at
// start or later. What the server's own child said of an earlier attempt, its
// events, output and errors, goes, as the record is now all there is to say.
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
		r.operator = &Operator{State: op.State, Error: op.Error, Title: op.Title, Note: op.Note, Status: op.Status}
	}
	r.steps, r.limited = nil, nil
	for _, s := range st.Steps {
		step := recordStep(s)
		if op := st.Operator; op != nil {
			step.OperatorNote = op.Notes[s.Name]
		}
		r.steps = append(r.steps, step)
		if s.Outcome == engine.Limited {
			r.limited = append(r.limited, s.Name)
		}
	}
	r.events, r.nEvents, r.output = nil, 0, nil
	r.pending, r.waits = nil, nil
	for _, q := range lk.open {
		if q.Waits() {
			r.waits = append(r.waits, Wait{ID: q.ID, Step: q.Step, Item: q.Item, Description: q.Description, Until: q.Until, Since: q.Since,
				Attempt: q.Attempt, Attempts: q.Attempts, Timeout: q.Timeout, TimeoutAt: q.TimeoutAt, RetryAt: q.RetryAt,
				TakesSignal: q.Signal, Runs: q.Command, API: q.API})
			continue
		}
		r.pending = append(r.pending, Request{ID: q.ID, Kind: KindQuestion, Step: q.Step, Item: q.Item, Ask: q.Ask, Choices: q.Choices, Failure: q.Failure})
	}
	switch {
	case lk.live && len(r.pending) > 0:
		r.state = NeedsInput
	case lk.live && onlyWaits(recordAtWork(st.Steps), r.waits):
		r.state = Waiting
	case lk.live:
		r.state = Running
	default:
		r.state = recordState(r.dir, st)
	}
	r.errors = nil
	if r.state == Failed && st.Exit != nil {
		r.errors = []string{fmt.Sprintf("looprail run exited %d", *st.Exit)}
	}
}

// recordAtWork is the running steps and items of a run's record.
func recordAtWork(steps []engine.StepState) []place {
	var out []place
	for _, s := range steps {
		if s.Status != engine.Running {
			continue
		}
		out = append(out, place{step: s.Name})
		for _, it := range s.Items {
			if it.Status == engine.Running {
				out = append(out, place{step: s.Name, item: &it.Index})
			}
		}
	}
	return out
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
		step.Tokens = &Tokens{In: t.In, Out: t.Out, Context: t.Context, Unknown: t.Unknown}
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

// watching says some run is foreign, so a long poll of every run reads the
// runs folder meanwhile, which no event of this server wakes it for. It must
// be called with s.mu held.
func (s *Supervisor) watching() bool {
	for _, r := range s.runs {
		if r.foreign {
			return true
		}
	}
	return false
}

// follow starts the follower, unless it runs or the server shuts down. It
// must be called with s.mu held.
func (s *Supervisor) follow() {
	if s.following || s.closed {
		return
	}
	s.following = true
	s.wg.Go(s.follower)
}

// follower reads the folders of the foreign runs every pollEvery, so a change
// of one closes Changed and logs its state in Changes with no call to the
// server. It stops when no run is foreign, or at Shutdown.
func (s *Supervisor) follower() {
	t := time.NewTicker(s.pollEvery)
	defer t.Stop()
	for {
		select {
		case <-t.C:
		case <-s.done:
		}
		s.mu.Lock()
		var ids []string
		for _, id := range s.order {
			if !s.closed && s.runs[id].foreign {
				ids = append(ids, id)
			}
		}
		if len(ids) == 0 {
			s.following = false
			s.mu.Unlock()
			return
		}
		s.mu.Unlock()
		for _, id := range ids {
			s.refresh(id)
		}
	}
}

// waitChange waits until ch closes, timer fires or ctx ends, and says
// whether ch closed. When poll is set it reads the runs folder every
// pollEvery meanwhile, which closes ch if a run changed or another process
// started one. The follower reads the foreign runs already known.
func (s *Supervisor) waitChange(ctx context.Context, ch <-chan struct{}, timer *time.Timer, poll bool) bool {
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
			s.refresh("")
			select {
			case <-ch:
				return true
			default:
			}
		}
	}
}
