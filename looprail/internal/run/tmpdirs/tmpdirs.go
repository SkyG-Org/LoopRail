// Package tmpdirs makes the temp folders of a run, as [config.tmpdirs]
// asks: a new folder for each variable, which every step that starts a
// process sees, kept under its size and removed when the run ends.
//
// The folders stay on disk under the looprails cache folder, whose path can
// be too long to bind a Unix socket in. Steps see them through a short
// symlink to the run's folder, made in $XDG_RUNTIME_DIR or in /tmp. The
// kernel resolves the link when a socket is bound, so only the path a step
// passes has to be short.
package tmpdirs

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

const (
	lockName = ".lock"
	// staleAfter is how old a run's folder must be before the sweep may
	// remove it, so one a run is still making is left alone.
	staleAfter = time.Minute
	// maxSocket is the longest path a Unix socket can be bound at: sun_path
	// holds 108 bytes, with the NUL.
	maxSocket = 107
	// socketRoom is the room the path a step sees leaves, after its
	// separator, for a Unix socket made in it. Chromium, as browsertest
	// starts it, binds lr-chromium-<10 digits>/org.chromium.Chromium.XXXXXX/
	// SingletonSocket under its TMPDIR: 12+10+1+22+6+1+15 = 67 bytes after
	// the separator. 68 leaves one byte to spare.
	socketRoom = 68
	// linkPrefix starts the name of a run's short symlink.
	linkPrefix = "lr-"
	linkTries  = 100
)

// fallbackDir holds the short symlinks when $XDG_RUNTIME_DIR cannot.
const fallbackDir = "/tmp"

// Set is the temp folders one run sees: its own, and those of the runs
// above it that they share.
type Set struct {
	visible map[string]*folder
	shared  map[string]*folder
	root    string
	link    string
	lock    *os.File
}

type folder struct {
	name string
	// path is where the folder is, and env the path through the run's
	// short symlink, which steps see.
	path    string
	env     string
	maxSize string
	limit   int64
	fail    bool

	mu sync.Mutex
}

// Base is the folder every run's folders are made under: looprails in
// $XDG_CACHE_HOME, or in ~/.cache.
func Base() (string, error) {
	if dir := os.Getenv("XDG_CACHE_HOME"); filepath.IsAbs(dir) {
		return filepath.Join(dir, "looprails"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".cache", "looprails"), nil
}

// Open makes the folders the declared names ask for. A name the parent set
// shares uses the parent's folder, whatever decl says of it. A nil parent
// is a run no looprail step runs. The caller closes the set when the run
// ends.
func Open(parent *Set, decl map[string]spec.Tmpdir) (*Set, error) {
	s := &Set{visible: map[string]*folder{}, shared: map[string]*folder{}}
	if parent != nil {
		maps.Copy(s.visible, parent.shared)
		maps.Copy(s.shared, parent.shared)
	}
	var names []string
	for _, name := range slices.Sorted(maps.Keys(decl)) {
		if _, ok := s.visible[name]; !ok {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return s, nil
	}
	if err := s.make(names, decl); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

func (s *Set) make(names []string, decl map[string]spec.Tmpdir) error {
	base, err := Base()
	if err != nil {
		return fmt.Errorf("finding where the temp folders go: %w", err)
	}
	if err := os.MkdirAll(base, 0o700); err != nil {
		return err
	}
	sweep(base)
	if s.root, err = os.MkdirTemp(base, "r"); err != nil {
		return err
	}
	if s.lock, err = os.OpenFile(filepath.Join(s.root, lockName), os.O_CREATE|os.O_RDWR, 0o600); err != nil {
		return err
	}
	if err := syscall.Flock(int(s.lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	if s.link, err = makeLink(s.root); err != nil {
		return fmt.Errorf("making a short path to the temp folders: %w", err)
	}
	for i, name := range names {
		path := filepath.Join(s.root, strconv.Itoa(i))
		env := filepath.Join(s.link, strconv.Itoa(i))
		if len(env)+1+socketRoom > maxSocket {
			return fmt.Errorf("%s is too long to make a Unix socket in; set XDG_RUNTIME_DIR to a shorter folder", env)
		}
		if err := os.Mkdir(path, 0o700); err != nil {
			return err
		}
		t := decl[name]
		f := &folder{name: name, path: path, env: env, maxSize: t.MaxSize, limit: t.Bytes(), fail: !t.Evicts()}
		s.visible[name] = f
		if t.Shared() {
			s.shared[name] = f
		}
	}
	return nil
}

// Env maps each variable of the set to its folder, through the short link.
func (s *Set) Env() map[string]string {
	if s == nil || len(s.visible) == 0 {
		return nil
	}
	env := make(map[string]string, len(s.visible))
	for name, f := range s.visible {
		env[name] = f.env
	}
	return env
}

// Check keeps each folder of the set under its max_size, as a step that
// sees it ends. A folder that evicts loses the files changed least
// recently and never fails. A folder that fails gives the error of the step.
func (s *Set) Check() error {
	if s == nil {
		return nil
	}
	var errs []error
	for _, name := range slices.Sorted(maps.Keys(s.visible)) {
		if f := s.visible[name]; f.limit > 0 {
			if err := f.check(); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

// Close removes the folders the set made, and their link. A set that made
// none removes nothing, and the folders it shares are its parent's to
// remove.
func (s *Set) Close() error {
	if s == nil || s.root == "" {
		return nil
	}
	var linkErr error
	if s.link != "" && ownLink(s.link, s.root) {
		linkErr = os.Remove(s.link)
	}
	err := errors.Join(linkErr, removeAll(s.root))
	if s.lock != nil {
		s.lock.Close()
		s.lock = nil
	}
	s.root, s.link = "", ""
	return err
}

// linkDirs are the folders the short links go in: $XDG_RUNTIME_DIR when it
// is an absolute path to a folder the user owns, then fallbackDir.
func linkDirs() []string {
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if !filepath.IsAbs(dir) {
		return []string{fallbackDir}
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() || !ownedByUser(info) {
		return []string{fallbackDir}
	}
	return []string{dir, fallbackDir}
}

// makeLink makes a new symlink to root in the first of linkDirs, under a
// name no other file has.
func makeLink(root string) (string, error) {
	dir := linkDirs()[0]
	for range linkTries {
		link := filepath.Join(dir, linkPrefix+strings.ToLower(rand.Text()[:6]))
		err := os.Symlink(root, link)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		// In a folder others write to, check the file is the link just made.
		if !ownLink(link, root) {
			return "", fmt.Errorf("%s is not the symlink looprail made", link)
		}
		return link, nil
	}
	return "", fmt.Errorf("no free name for a symlink in %s after %d tries", dir, linkTries)
}

// ownLink reports whether link is a symlink of the user's to target.
func ownLink(link, target string) bool {
	info, err := os.Lstat(link)
	if err != nil || info.Mode()&fs.ModeSymlink == 0 || !ownedByUser(info) {
		return false
	}
	to, err := os.Readlink(link)
	return err == nil && to == target
}

func ownedByUser(info fs.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Getuid()
}

// sweep removes the folders of runs that died, which hold no lock or have
// none, then the links left pointing at a folder that is gone.
func sweep(base string) {
	entries, _ := os.ReadDir(base)
	for _, e := range entries {
		dir := filepath.Join(base, e.Name())
		info, err := e.Info()
		if err != nil || !e.IsDir() || time.Since(info.ModTime()) < staleAfter {
			continue
		}
		lock, err := os.OpenFile(filepath.Join(dir, lockName), os.O_RDWR, 0)
		if errors.Is(err, fs.ErrNotExist) && strings.HasPrefix(e.Name(), "r") {
			// A run killed between making its folder and its lock.
			removeAll(dir)
			continue
		}
		if err != nil {
			continue
		}
		if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) == nil {
			removeAll(dir)
		}
		lock.Close()
	}
	sweepLinks(base)
}

// sweepLinks removes the user's short links that point at a run's folder
// under base that is gone: one sweep removed, or one a crashed run's
// folder left. It never follows a link, and leaves every other file.
func sweepLinks(base string) {
	for _, dir := range linkDirs() {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if !strings.HasPrefix(e.Name(), linkPrefix) || e.Type()&fs.ModeSymlink == 0 {
				continue
			}
			link := filepath.Join(dir, e.Name())
			target, err := os.Readlink(link)
			if err != nil || !filepath.IsAbs(target) || filepath.Dir(target) != base {
				continue
			}
			if _, err := os.Lstat(target); !errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if ownLink(link, target) {
				os.Remove(link)
			}
		}
	}
}

// removeAll removes path and all it holds, without following a symlink out
// of it. A read-only folder, such as a Go module cache holds, is made
// writable first.
func removeAll(path string) error {
	if err := os.RemoveAll(path); err == nil {
		return nil
	}
	filepath.WalkDir(path, func(p string, d os.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			os.Chmod(p, 0o700)
		}
		return nil
	})
	return os.RemoveAll(path)
}
