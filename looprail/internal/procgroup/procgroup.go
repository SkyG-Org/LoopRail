// Package procgroup runs a step's processes, each shell command, MCP server
// and harness, in a process group that dies with looprail, also when looprail is killed with SIGKILL. The guard's kill
// reaches the process group only, so a descendant that leaves the group with
// setsid or setpgid, such as a tool that daemonizes, is not killed.
package procgroup

import (
	"fmt"
	"os"
	"os/exec"
	"sync"
	"syscall"
)

// guardScript is the group's guard. A line on its stdin says looprail is
// done with the group, and the guard exits. The end of its stdin with no
// line says looprail died, since only looprail holds the pipe's write end,
// and the guard kills its whole group, itself included. It ignores SIGTERM,
// so Term reaches only the group's other processes, and writes a line on its
// stdout once it does, so New returns only after a Term can no longer kill it.
const guardScript = `trap '' TERM; echo; exec >/dev/null; read -r line || kill -9 0`

// Group is a process group whose leader is a guard, a sh process that
// waits on a pipe from looprail. The guard is not in looprail's own group,
// so a kill of that group leaves it to kill this one.
//
// The guard stays unreaped until Release, so the group's id is not given
// to another process while Kill may still signal it.
type Group struct {
	guard *exec.Cmd
	w     *os.File

	mu       sync.Mutex
	released bool
}

// New starts a group's guard, and returns once the guard ignores SIGTERM.
func New() (*Group, error) {
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	readyR, readyW, err := os.Pipe()
	if err != nil {
		r.Close()
		w.Close()
		return nil, err
	}
	guard := exec.Command(shell(), "-c", guardScript)
	guard.Stdin, guard.Stdout, guard.Dir = r, readyW, "/"
	guard.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	err = guard.Start()
	r.Close()
	readyW.Close()
	if err != nil {
		readyR.Close()
		w.Close()
		return nil, fmt.Errorf("starting the guard of a process group: %w", err)
	}
	// The guard writes its line once its trap is set. Until then a SIGTERM
	// to the group would kill it, and leave the group with no guard.
	_, err = readyR.Read(make([]byte, 1))
	readyR.Close()
	if err != nil {
		w.Close()
		guard.Process.Kill()
		guard.Wait()
		return nil, fmt.Errorf("waiting for the guard of a process group: %w", err)
	}
	return &Group{guard: guard, w: w}, nil
}

// Join puts cmd in the group when it starts.
func (g *Group) Join(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
	cmd.SysProcAttr.Pgid = g.guard.Process.Pid
}

// ID is the group's process group id.
func (g *Group) ID() int { return g.guard.Process.Pid }

// Kill sends SIGKILL to every process of the group, the guard included. It
// does nothing once the group is released.
func (g *Group) Kill() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.released {
		return nil
	}
	return syscall.Kill(-g.guard.Process.Pid, syscall.SIGKILL)
}

// Term sends SIGTERM to every process of the group but the guard, which
// ignores it. It does nothing once the group is released.
func (g *Group) Term() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.released {
		return nil
	}
	return syscall.Kill(-g.guard.Process.Pid, syscall.SIGTERM)
}

// Release lets the guard exit and reaps it, and leaves the group's other
// processes be. Call it once looprail is done with the group.
func (g *Group) Release() {
	g.mu.Lock()
	if g.released {
		g.mu.Unlock()
		return
	}
	g.released = true
	g.mu.Unlock()
	g.w.Write([]byte("\n"))
	g.w.Close()
	g.guard.Wait()
}

// shell is the guard's sh: /bin/sh, so a PATH that holds no sh, as a step
// or a test may set, still starts it, and sh from PATH where there is none.
func shell() string {
	if _, err := os.Stat("/bin/sh"); err == nil {
		return "/bin/sh"
	}
	return "sh"
}
