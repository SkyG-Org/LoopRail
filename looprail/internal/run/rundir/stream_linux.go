package rundir

import (
	"os"
	"syscall"
)

const watchMask = syscall.IN_MODIFY | syscall.IN_CREATE | syscall.IN_MOVED_TO | syscall.IN_MOVED_FROM |
	syscall.IN_DELETE | syscall.IN_CLOSE_WRITE

// newWaker wakes on each change inotify sees in dir, and polls when it
// cannot watch dir. A runner that ends closes run.lock, which it holds open
// for writing, so its end is a change too.
func newWaker(dir string) *waker {
	fd, err := syscall.InotifyInit1(syscall.IN_CLOEXEC | syscall.IN_NONBLOCK)
	if err != nil {
		return pollWaker()
	}
	if _, err := syscall.InotifyAddWatch(fd, dir, watchMask); err != nil {
		syscall.Close(fd)
		return pollWaker()
	}
	// A non-blocking fd goes to Go's poller, so Close ends a pending Read.
	f := os.NewFile(uintptr(fd), "inotify")
	changed := make(chan struct{}, 1)
	go func() {
		buf := make([]byte, 4096)
		for {
			if _, err := f.Read(buf); err != nil {
				return
			}
			select {
			case changed <- struct{}{}:
			default:
			}
		}
	}()
	return &waker{every: aliveEvery, changed: changed, stop: f.Close}
}
