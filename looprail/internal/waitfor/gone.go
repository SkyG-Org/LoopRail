package waitfor

import (
	"errors"
	"syscall"
)

// Gone says no process has the id pid, an unreaped zombie included. For a
// negative pid it says no process is left in the group -pid.
func Gone(pid int) bool {
	return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH)
}
