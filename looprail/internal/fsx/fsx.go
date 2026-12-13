// Package fsx replaces a file whole, so a reader sees the old file or the
// new one, never part of it. Each write goes through a temp file of its own
// beside the target, named .<base>.*.tmp, so two writers to one path never
// share one. Replace's Options set the file's mode, make its folder, fsync
// it, and run a last check before the rename. Every writer that replaces a
// file goes through Replace. It imports nothing of looprail.
package fsx

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// ErrChanged is what Replace returns when Options.Before says no.
var ErrChanged = errors.New("it changed while looprail was writing it")

// Options says how Replace writes.
type Options struct {
	// Mode is the new file's mode; 0 means 0600.
	Mode fs.FileMode
	// DirMode, when not 0, makes the file's folder with this mode first.
	DirMode fs.FileMode
	// Sync flushes the file to disk before the rename.
	Sync bool
	// Before, when set, runs just before the rename. When it returns false,
	// Replace removes the temp file and returns ErrChanged.
	Before func() bool
}

// Replace writes data to path through a temp file beside it and a rename.
// On any error it leaves no temp file.
func Replace(path string, data []byte, opts Options) error {
	dir := filepath.Dir(path)
	if opts.DirMode != 0 {
		if err := os.MkdirAll(dir, opts.DirMode); err != nil {
			return err
		}
	}
	tmp, err := write(dir, filepath.Base(path), data, opts.Mode, opts.Sync)
	if err != nil {
		return err
	}
	if opts.Before != nil && !opts.Before() {
		os.Remove(tmp)
		return ErrChanged
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// CreateTemp writes data to a new temp file in dir named .<base>.*.tmp, at
// mode (0 means 0600), and returns its path, for a caller that links it into
// place rather than renaming it. A failed write leaves no file.
func CreateTemp(dir, base string, data []byte, mode fs.FileMode) (string, error) {
	return write(dir, base, data, mode, false)
}

func write(dir, base string, data []byte, mode fs.FileMode, sync bool) (string, error) {
	if mode == 0 {
		mode = 0o600
	}
	f, err := os.CreateTemp(dir, "."+base+".*.tmp")
	if err != nil {
		return "", err
	}
	err = f.Chmod(mode)
	if err == nil {
		_, err = f.Write(data)
	}
	if err == nil && sync {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}
