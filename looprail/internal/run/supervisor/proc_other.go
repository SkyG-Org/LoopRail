//go:build !linux

package supervisor

import (
	"os/exec"
	"syscall"
)

// childAttr puts the child in its own process group. Only Linux can have
// the kernel signal the child when this process dies; elsewhere the child
// sees its stdin end and stops itself (see EnvKillAfter).
func childAttr(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// waitExited cannot wait without reaping here, so it reports false and
// proc.wait reaps the child first and then kills its group.
func waitExited(int) bool { return false }
