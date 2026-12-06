package waitfor

import (
	"os/exec"
	"testing"
)

// TestExitedCountsAZombieThatGoneDoesNot starts a child and leaves it
// unreaped, so it turns into a zombie: Exited holds for it and Gone does not,
// until the child is reaped.
func TestExitedCountsAZombieThatGoneDoesNot(t *testing.T) {
	cmd := exec.Command("sh", "-c", "exit 0")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := cmd.Process.Pid
	WaitFor(t, "the unreaped child to exit", func() bool { return Exited(pid) })
	if Gone(pid) {
		t.Errorf("Gone(%d) for an unreaped zombie", pid)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	if !Gone(pid) {
		t.Errorf("not Gone(%d) after the child was reaped", pid)
	}
}
