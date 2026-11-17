package supervisor

import (
	"os/exec"
	"syscall"
	"unsafe"
)

// childAttr puts the child in its own process group, so a signal to the
// group reaches whatever it started there, and has the kernel send it
// SIGTERM when this process dies, which the child handles like an
// interrupt.
func childAttr(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGTERM}
}

// waitExited blocks until the process pid has exited, and leaves it
// unreaped, so its id is not given to another process yet. It reports
// false when the wait fails.
func waitExited(pid int) bool {
	const pPID, wNoWait = 1, 0x01000000
	var info [128]byte
	for {
		_, _, errno := syscall.Syscall6(syscall.SYS_WAITID, pPID, uintptr(pid), uintptr(unsafe.Pointer(&info[0])), syscall.WEXITED|wNoWait, 0, 0)
		if errno != syscall.EINTR {
			return errno == 0
		}
	}
}
