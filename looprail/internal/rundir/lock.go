package rundir

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

const (
	// RunLock is held by the looprail run that writes the record, from Open
	// to Finish.
	RunLock = "run.lock"
	// ServerLock is held by an MCP server while a run's child lives, so
	// another server does not take the run for an interrupted one.
	ServerLock = "mcp.lock"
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

func held(dir, name string) bool {
	f, err := os.Open(filepath.Join(dir, name))
	if err != nil {
		return false
	}
	defer f.Close()
	return syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil
}

// Owned says a live process holds the run folder: the looprail run writing
// it, or the MCP server whose child that is.
func Owned(dir string) bool {
	return held(dir, RunLock) || held(dir, ServerLock)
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
