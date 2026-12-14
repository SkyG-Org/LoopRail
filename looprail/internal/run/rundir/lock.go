package rundir

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
)

const (
	// RunLock is held by the looprail run that writes the record, from Open
	// to Finish, and holds that process's PID so Stop can reach it.
	RunLock = "run.lock"
	// ServerLock is held by an MCP server while a run's child lives, so
	// another server does not take the run for an interrupted one.
	ServerLock = "mcp.lock"
	// KeepFile, when a run folder holds it, keeps the run going after the
	// process that started its runner is gone.
	KeepFile = "keep"
)

// Hold takes the lock file name in dir, and keeps it until the file is
// closed or the process dies.
func Hold(dir, name string) (*os.File, error) {
	f, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, fmt.Errorf("another looprail process is running the run in %s", dir)
	}
	return f, nil
}

// Claim is RunLock held for this process before the run's record opens,
// as the runner holds it from its start. Open, in this process, records
// into the claimed folder without taking the lock again, and Finish leaves
// it held: Release gives it back.
type Claim struct {
	dir  string
	lock *os.File
}

// claims are the folders this process claimed, by absolute path.
var claims = struct {
	sync.Mutex
	dirs map[string]bool
}{dirs: map[string]bool{}}

// ClaimRun takes RunLock in dir, which it makes, and records this process's
// PID in it.
func ClaimRun(dir string) (*Claim, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return nil, err
	}
	lock, err := Hold(abs, RunLock)
	if err != nil {
		return nil, err
	}
	if err := recordPID(lock); err != nil {
		lock.Close()
		return nil, err
	}
	claims.Lock()
	claims.dirs[abs] = true
	claims.Unlock()
	return &Claim{dir: abs, lock: lock}, nil
}

// Release gives RunLock back, with the PID taken out of it.
func (c *Claim) Release() error {
	if c == nil {
		return nil
	}
	claims.Lock()
	delete(claims.dirs, c.dir)
	claims.Unlock()
	c.lock.Truncate(0)
	return c.lock.Close()
}

func claimed(dir string) bool {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return false
	}
	claims.Lock()
	defer claims.Unlock()
	return claims.dirs[abs]
}

// Running says a looprail process holds RunLock in dir.
func Running(dir string) bool {
	return held(dir, RunLock)
}

// Keep writes KeepFile into dir.
func Keep(dir string) error {
	return os.WriteFile(filepath.Join(dir, KeepFile), nil, 0o644)
}

// Kept says dir holds KeepFile.
func Kept(dir string) bool {
	return exists(filepath.Join(dir, KeepFile))
}

// held probes the lock file name in dir with a shared lock, which an owner's
// exclusive lock refuses and another probe's does not: a probe holds what it
// takes until it closes the file, so an exclusive one would show a second
// probe of the folder, from the same process or another, an owner that is
// not there.
func held(dir, name string) bool {
	f, err := os.Open(filepath.Join(dir, name))
	if err != nil {
		return false
	}
	defer f.Close()
	return syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB) != nil
}

// Owned says a live process holds the run folder: the looprail run writing
// it, or the MCP server whose child that is.
func Owned(dir string) bool {
	return held(dir, RunLock) || held(dir, ServerLock)
}

// Live says the run in dir is still live: its record holds no exit code,
// and a process owns its folder. A run whose process died is not live,
// whatever its record says; `looprail runs resume` continues it from its
// checkpoint.
func Live(dir string, exit *int) bool {
	return exit == nil && Owned(dir)
}

// ShownPause is the pause a run shows, from the exit code and the pause in
// the record of the run in dir: its pause while it is Live, and none once
// it ended or its process died. A run whose process died while paused
// sent no done event to clear its pause, and stays stopped until `looprail
// runs resume` continues it.
func ShownPause(dir string, exit *int, pause string) string {
	if pause == "" || !Live(dir, exit) {
		return ""
	}
	return pause
}

// Dead says the record never finished and no process holds it any more, so
// it never will.
func Dead(dir string, st State) bool {
	return st.Finished == nil && !Owned(dir)
}

// Interrupted says the run's process died before it finished and left a
// checkpoint to continue from.
func Interrupted(dir string, st State) bool {
	return Dead(dir, st) && HasCheckpoint(dir)
}

func recordPID(lock *os.File) error {
	if err := lock.Truncate(0); err != nil {
		return err
	}
	_, err := lock.WriteAt([]byte(strconv.Itoa(os.Getpid())), 0)
	return err
}

// Owner is the PID of the looprail process running the run in dir. It is
// an error unless that process holds RunLock, so a PID left behind is never
// named.
func Owner(dir string) (int, error) {
	if !held(dir, RunLock) {
		return 0, fmt.Errorf("no looprail process is running the run in %s", dir)
	}
	b, err := os.ReadFile(filepath.Join(dir, RunLock))
	if err != nil {
		return 0, err
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || pid <= 0 {
		return 0, fmt.Errorf("the process running the run in %s recorded no PID", dir)
	}
	return pid, nil
}

// Stop asks the process running the run in dir to stop, as Ctrl-C would, so
// the run keeps its checkpoint. It sends SIGINT only while that process
// holds RunLock, so a PID left behind is never signalled.
func Stop(dir string) error {
	pid, err := Owner(dir)
	if err != nil {
		return err
	}
	if err := syscall.Kill(pid, syscall.SIGINT); err != nil {
		return fmt.Errorf("stopping process %d: %w", pid, err)
	}
	return nil
}

// KillOwner kills the process running the run in dir with SIGKILL, only
// while it holds RunLock. The run's step processes outlive it.
func KillOwner(dir string) error {
	pid, err := Owner(dir)
	if err != nil {
		return err
	}
	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
		return fmt.Errorf("killing process %d: %w", pid, err)
	}
	return nil
}
