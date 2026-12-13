package supervisor

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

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
			return "", noRunError(fmt.Sprintf("%s is not a run folder in %s; name a run by its id", arg, runs))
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

// look is what a run folder's record says of the run that the server
// needs to adopt it and its events do not say, read without holding s.mu:
// the project and the looprail file, when it started and ended, and the
// process that holds it. Everything a status shows of the run comes from
// its events.
type look struct {
	st    rundir.State
	live  bool
	owned bool
	pid   int
}

// readLook reads the run folder dir. owned is whether a process held it
// before the record was read, so a run that ends meanwhile is never taken
// for one that died. The record gives only the server facts no event
// carries: the run's project, file and checkpoint, when it started and
// ended, and whether it is resumable. What the run did is read from its
// events.
func readLook(dir string, owned bool) (look, bool) {
	var lk look
	// The process comes before the record, so a run that ends meanwhile
	// shows in the record, read last, and never as a live run with no
	// process.
	if owned {
		lk.pid, _ = rundir.Owner(dir)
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
	r.foreign, r.live, r.pid = false, false, 0
	r.note = fmt.Sprintf("started outside this server; its folder %s is gone", dir)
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
	var before Run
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
		before = r.facts()
	}
	r.fromLook(lk)
	switch {
	case lk.owned:
		r.foreign, r.live, r.pid = true, lk.live, lk.pid
		s.follow()
		r.note = foreignNote(lk.pid)
	default:
		r.foreign, r.live, r.pid = false, false, 0
		r.note = fmt.Sprintf("started outside this server and read from %s", dir)
	}
	// Only the process that runs a run can resume it, so the note offers
	// resume_looprail once that process has let go of its folder.
	if !lk.owned && rundir.HasCheckpoint(dir) && !(lk.st.Finished != nil && lk.st.End == rundir.EndPassed) {
		r.note += "; resume_looprail continues it"
	}
	// A rewrite that changes nothing the server knows wakes nobody.
	if !same(before, r.facts()) {
		s.notify()
	}
}

// fromLook takes what the run's record says that its events do not: when
// it started and ended. What a runner of this server said of an earlier
// attempt goes, as another process ran the run since.
func (r *run) fromLook(lk look) {
	r.started, r.finished = lk.st.Started, lk.st.Finished
	r.exit, r.exitErr, r.cancelled, r.startErr, r.output, r.errors, r.given = nil, "", false, "", nil, nil, ""
	r.events = r.dir
}

// foreignNote is the note of a run the process pid runs, which this server
// did not start. The server reports the run, answers it and sends it
// controls and signals, as a run takes those from any front end; only its
// process can cancel or resume it.
func foreignNote(pid int) string {
	return fmt.Sprintf("run by %s, which this server did not start: it reports and answers the run, and only that process can cancel or resume it", ownerText(pid))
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
	return fmt.Errorf("run %s is run by %s, which this server did not start, so it cannot %s it. Use the looprail command line in a terminal: looprail runs answer '%s' to answer it, or stop the process", r.id, ownerText(r.pid), action, r.dir)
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
