//go:build !linux

package supervisor

import "syscall"

// childAttr puts the runner in its own process group. Only Linux can have
// the kernel signal the runner when this process dies; elsewhere the
// runner sees this process gone and stops itself (see EnvKillAfter).
func childAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setpgid: true}
}

// waitExited cannot wait without reaping here, so it reports false and
// proc.wait reaps the child first and then kills its group.
func waitExited(int) bool { return false }
