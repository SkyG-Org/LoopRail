package kinds

import (
	"context"
	"os"
	"path/filepath"
	"time"
)

// backstop is how often a file wait looks at its path when nothing woke
// it, in case a change escapes the watch, as one behind a symlink or on a
// network file system does. A wait relies on the watch, not on this.
const backstop = 5 * time.Second

// exists tells whether a file or a folder is at path, once its symlinks are
// followed.
func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// nearest is the deepest folder of path's parents that exists, path's own
// folder when it does: the folder a change to path shows up in first.
func nearest(path string) string {
	dir := filepath.Dir(path)
	for {
		if fi, err := os.Stat(dir); err == nil && fi.IsDir() {
			return dir
		}
		up := filepath.Dir(dir)
		if up == dir {
			return dir
		}
		dir = up
	}
}

// awaitPath returns once a file or a folder is at path, with nil, or once
// ctx ends, with its error. It looks at once, then each time the watch of
// the nearest existing folder of path sees a change, and every backstop.
func awaitPath(ctx context.Context, path string) error {
	w := newWatcher()
	defer w.close()
	tick := time.NewTicker(backstop)
	defer tick.Stop()
	watched := ""
	for {
		if exists(path) {
			return nil
		}
		// A folder on the way to path that appeared moves the watch down to
		// it; one that went moves it up. Look again once it moved, for what
		// came before the watch did.
		if dir := nearest(path); dir != watched {
			w.watch(dir)
			watched = dir
			continue
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-w.changed:
		case <-tick.C:
		}
	}
}
