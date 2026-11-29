// Package tmpdirs makes the temp folders of a run, as [config.tmpdirs]
// asks: a new folder for each variable, which every step that starts a
// process sees, kept under its size and removed when the run ends.
package tmpdirs

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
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
	// socketRoom is the room a folder's path leaves for the name of a Unix
	// socket made in it, whose whole path is capped near 108 bytes.
	socketRoom = 30
	maxSocket  = 107
)

// Set is the temp folders one run sees: its own, and those of the runs
// above it that they share.
type Set struct {
	visible map[string]*folder
	shared  map[string]*folder
	root    string
	lock    *os.File
}

type folder struct {
	name    string
	path    string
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
	for i, name := range names {
		path := filepath.Join(s.root, strconv.Itoa(i))
		if len(path)+1+socketRoom > maxSocket {
			return fmt.Errorf("%s is too long to make a Unix socket in; set XDG_CACHE_HOME to a shorter folder", path)
		}
		if err := os.Mkdir(path, 0o700); err != nil {
			return err
		}
		t := decl[name]
		f := &folder{name: name, path: path, maxSize: t.MaxSize, limit: t.Bytes(), fail: !t.Evicts()}
		s.visible[name] = f
		if t.Shared() {
			s.shared[name] = f
		}
	}
	return nil
}

// Env maps each variable of the set to its folder.
func (s *Set) Env() map[string]string {
	if s == nil || len(s.visible) == 0 {
		return nil
	}
	env := make(map[string]string, len(s.visible))
	for name, f := range s.visible {
		env[name] = f.path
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

// Close removes the folders the set made. A set that made none removes
// nothing, and the folders it shares are its parent's to remove.
func (s *Set) Close() error {
	if s == nil || s.root == "" {
		return nil
	}
	err := removeAll(s.root)
	if s.lock != nil {
		s.lock.Close()
		s.lock = nil
	}
	s.root = ""
	return err
}

// sweep removes the folders of runs that died, which hold no lock.
func sweep(base string) {
	entries, _ := os.ReadDir(base)
	for _, e := range entries {
		dir := filepath.Join(base, e.Name())
		info, err := e.Info()
		if err != nil || !e.IsDir() || time.Since(info.ModTime()) < staleAfter {
			continue
		}
		lock, err := os.OpenFile(filepath.Join(dir, lockName), os.O_RDWR, 0)
		if err != nil {
			continue
		}
		if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) == nil {
			removeAll(dir)
		}
		lock.Close()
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
