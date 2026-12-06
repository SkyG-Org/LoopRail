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
	// rel is the file's path from the folder.
	rel     string
	size    int64
	changed time.Time
}

type inode struct{ dev, ino uint64 }

// measure lists the files under dir, with the size they hold. A symlink
// counts as the link, never what it points to. A file with several hard
// links counts once, and a sparse file counts for the space it takes. A
// file the filesystem reports no blocks for counts its whole size. It is a
// variable so a test can watch the checks that measure at once.
var measure = func(dir string) (int64, []file) {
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
		rel, err := filepath.Rel(dir, path)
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
			if st.Blocks > 0 {
				size = min(size, st.Blocks*512)
			}
		}
		total += size
		files = append(files, file{rel: rel, size: size, changed: info.ModTime()})
		return nil
	})
	return total, files
}

// remove unlinks rel in root. A read-only folder above it, as a Go module
// cache holds, is made writable first, as far up as root. root lets
// neither reach outside the folder, even through a symlink a step made.
func remove(root *os.Root, rel string) error {
	err := root.Remove(rel)
	if err == nil || errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	for dir := filepath.Dir(rel); ; dir = filepath.Dir(dir) {
		if info, statErr := root.Lstat(dir); statErr == nil && info.IsDir() && info.Mode().Perm()&0o700 != 0o700 {
			root.Chmod(dir, info.Mode().Perm()|0o700)
		}
		if dir == "." {
			break
		}
	}
	return root.Remove(rel)
}

// check measures the folder without its lock, so the steps that share it
// check at once. Only evicting takes the lock.
func (f *folder) check() error {
	total, _ := measure(f.path)
	if total <= f.limit {
		return nil
	}
	if f.fail {
		return fmt.Errorf("the temp folder %s holds %s, over its max_size of %s", f.name, formatSize(total), f.maxSize)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.evict()
	// Evict never fails a step. A file that stayed, or the other hard link
	// of one that went, is left for the next check.
	return nil
}

// evict measures the folder again, as another check may have evicted
// since, and removes the files changed least recently until the folder is
// under its limit, then the folders that emptied.
func (f *folder) evict() {
	total, files := measure(f.path)
	if total <= f.limit {
		return
	}
	root, err := os.OpenRoot(f.path)
	if err != nil {
		return
	}
	defer root.Close()
	slices.SortFunc(files, func(a, b file) int { return a.changed.Compare(b.changed) })
	lost := map[string]bool{}
	for _, x := range files {
		if total <= f.limit {
			break
		}
		if remove(root, x.rel) == nil {
			total -= x.size
			lost[filepath.Dir(x.rel)] = true
		}
	}
	pruneEmpty(root, lost)
}

// pruneEmpty removes each folder that lost a file, and the folders above
// it, while they hold nothing. It keeps root, and an empty folder that lost
// no file, which a step may have just made.
func pruneEmpty(root *os.Root, dirs map[string]bool) {
	for dir := range dirs {
		for ; dir != "."; dir = filepath.Dir(dir) {
			if root.Remove(dir) != nil {
				break
			}
		}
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
