package waitfor

import (
	"errors"
	"syscall"
)

// Gone says the system has no process with the id pid. A process that has
// exited but is not reaped yet, a zombie, still has its id, so Gone stays
// false for it until its parent reaps it. For a negative pid it says no
// process is left in the group -pid. To wait for a process the caller cannot
// reap, such as a grandchild, use Exited.
func Gone(pid int) bool {
	return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH)
}
