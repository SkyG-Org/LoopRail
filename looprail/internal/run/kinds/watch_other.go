//go:build !linux

package kinds

import "time"

// watcher wakes every second, with no watch of its own.
type watcher struct {
	changed <-chan time.Time
	t       *time.Ticker
}

func newWatcher() *watcher {
	t := time.NewTicker(time.Second)
	return &watcher{changed: t.C, t: t}
}

func (w *watcher) watch(string) {}

func (w *watcher) close() { w.t.Stop() }
