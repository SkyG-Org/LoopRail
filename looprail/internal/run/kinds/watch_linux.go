package kinds

import (
	"os"
	"syscall"
)

// dirMask is what a change to a folder's entries, or to the folder itself,
// sends.
const dirMask = syscall.IN_CREATE | syscall.IN_MOVED_TO | syscall.IN_MOVED_FROM | syscall.IN_DELETE |
	syscall.IN_ATTRIB | syscall.IN_CLOSE_WRITE | syscall.IN_DELETE_SELF | syscall.IN_MOVE_SELF

// watcher wakes on each change inotify sees in the one folder it watches,
// and never when it cannot watch: the backstop looks then.
type watcher struct {
	changed chan struct{}
	fd      int
	f       *os.File
	wd      int
}

func newWatcher() *watcher {
	w := &watcher{changed: make(chan struct{}, 1), fd: -1, wd: -1}
	fd, err := syscall.InotifyInit1(syscall.IN_CLOEXEC | syscall.IN_NONBLOCK)
	if err != nil {
		return w
	}
	// A non-blocking fd goes to Go's poller, so Close ends a pending Read.
	w.fd, w.f = fd, os.NewFile(uintptr(fd), "inotify")
	go func() {
		buf := make([]byte, 4096)
		for {
			if _, err := w.f.Read(buf); err != nil {
				return
			}
			select {
			case w.changed <- struct{}{}:
			default:
			}
		}
	}()
	return w
}

// watch watches dir in place of the folder watched before.
func (w *watcher) watch(dir string) {
	if w.f == nil {
		return
	}
	if w.wd >= 0 {
		syscall.InotifyRmWatch(w.fd, uint32(w.wd))
		w.wd = -1
	}
	if wd, err := syscall.InotifyAddWatch(w.fd, dir, dirMask); err == nil {
		w.wd = wd
	}
}

func (w *watcher) close() {
	if w.f != nil {
		w.f.Close()
	}
}
