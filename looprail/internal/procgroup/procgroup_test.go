package procgroup

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

func gone(pid int) bool {
	return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH)
}

// started starts a sh in g that leaves a sleep running in the background
// and exits, and answers the sleep's pid.
func started(t *testing.T, g *Group) int {
	t.Helper()
	pidFile := filepath.Join(t.TempDir(), "pid")
	cmd := exec.Command("sh", "-c", fmt.Sprintf("sleep 300 >/dev/null 2>&1 & echo $! > %s", pidFile))
	g.Join(cmd)
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { syscall.Kill(pid, syscall.SIGKILL) })
	if pgid, err := syscall.Getpgid(pid); err != nil || pgid != g.ID() {
		t.Fatalf("the sleep is in group %d (%v), not the guard's %d", pgid, err, g.ID())
	}
	return pid
}

func newGroup(t *testing.T) *Group {
	t.Helper()
	g, err := New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(g.Release)
	return g
}

func TestTheGroupDiesWhenLooprailDies(t *testing.T) {
	g := newGroup(t)
	pid := started(t, g)
	// Closing the write end with no line is what looprail's death does.
	g.w.Close()
	waitfor.WaitFor(t, "the guard to kill the sleep", func() bool { return gone(pid) })
}

func TestReleaseLeavesTheGroupBe(t *testing.T) {
	g := newGroup(t)
	pid := started(t, g)
	g.Release()
	if gone(pid) {
		t.Fatal("Release killed the group")
	}
	if g.Kill() != nil || gone(pid) {
		t.Fatal("Kill after Release signalled the group")
	}
}

func TestKillKillsTheGroup(t *testing.T) {
	g := newGroup(t)
	pid := started(t, g)
	if err := g.Kill(); err != nil {
		t.Fatal(err)
	}
	waitfor.WaitFor(t, "the sleep to die", func() bool { return gone(pid) })
}

func TestTermReachesTheGroupButNotItsGuard(t *testing.T) {
	g := newGroup(t)
	pid := started(t, g)
	if err := g.Term(); err != nil {
		t.Fatal(err)
	}
	waitfor.WaitFor(t, "the sleep to die of SIGTERM", func() bool { return gone(pid) })
	// The guard still stands: looprail's death still kills the group.
	other := started(t, g)
	g.w.Close()
	waitfor.WaitFor(t, "the guard to kill the group", func() bool { return gone(other) })
}

func TestTermAfterReleaseLeavesTheGroupBe(t *testing.T) {
	g := newGroup(t)
	pid := started(t, g)
	g.Release()
	if g.Term() != nil || gone(pid) {
		t.Fatal("Term after Release signalled the group")
	}
}
