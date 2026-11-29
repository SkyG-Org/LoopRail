package tmpdirs

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"syscall"
	"time"
)

type file struct {
	path    string
	size    int64
	changed time.Time
}

type inode struct{ dev, ino uint64 }

// measure lists the files under dir, with the size they hold. A symlink
// counts as the link, never what it points to. A file with several hard
// links counts once, and a sparse file counts for the space it takes.
func measure(dir string) (int64, []file) {
	var total int64
	var files []file
	seen := map[inode]bool{}
	filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		size := info.Size()
		if st, ok := info.Sys().(*syscall.Stat_t); ok {
			if st.Nlink > 1 {
				key := inode{uint64(st.Dev), uint64(st.Ino)}
				if seen[key] {
					return nil
				}
				seen[key] = true
			}
			size = min(size, st.Blocks*512)
		}
		total += size
		files = append(files, file{path: path, size: size, changed: info.ModTime()})
		return nil
	})
	return total, files
}

// remove unlinks path. A read-only folder above it, as a Go module cache
// holds, is made writable first, as far up as root.
func remove(root, path string) error {
	err := os.Remove(path)
	if err == nil || errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	for dir := filepath.Dir(path); len(dir) >= len(root); dir = filepath.Dir(dir) {
		if info, statErr := os.Lstat(dir); statErr == nil && info.IsDir() && info.Mode().Perm()&0o700 != 0o700 {
			os.Chmod(dir, info.Mode().Perm()|0o700)
		}
		if dir == root {
			break
		}
	}
	return os.Remove(path)
}

func (f *folder) check() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	total, files := measure(f.path)
	if total <= f.limit {
		return nil
	}
	if f.fail {
		return fmt.Errorf("the temp folder %s holds %s, over its max_size of %s", f.name, formatSize(total), f.maxSize)
	}
	slices.SortFunc(files, func(a, b file) int { return a.changed.Compare(b.changed) })
	for _, x := range files {
		if total <= f.limit {
			break
		}
		if remove(f.path, x.path) == nil {
			total -= x.size
		}
	}
	pruneEmpty(f.path)
	// Evict never fails a step. A file that stayed, or the other hard link
	// of one that went, is left for the next check.
	return nil
}

// pruneEmpty removes the folders under root that hold nothing, and keeps root.
func pruneEmpty(root string) {
	var dirs []string
	filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() && path != root {
			dirs = append(dirs, path)
		}
		return nil
	})
	for i := len(dirs) - 1; i >= 0; i-- {
		os.Remove(dirs[i])
	}
}

// formatSize writes n in the largest decimal unit it reaches.
func formatSize(n int64) string {
	v, unit := float64(n), "B"
	for _, u := range []string{"KB", "MB", "GB", "TB"} {
		if v < 1000 {
			break
		}
		v, unit = v/1000, u
	}
	return strconv.FormatFloat(float64(int64(v*10+0.5))/10, 'f', -1, 64) + unit
}
