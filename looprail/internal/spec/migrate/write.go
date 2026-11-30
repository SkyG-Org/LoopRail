package migrate

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// Write writes each file r rewrites, whole or not at all, and records in r
// what it did. A file git tracks is left to git to undo, and r says when it
// had uncommitted changes; any other file is first copied beside itself to
// <file>.<its version>.bak. It fails when a file could not be written, and
// that file is as it was.
func Write(r *Result) error {
	var errs []error
	for i := range r.Files {
		f := &r.Files[i]
		if f.Status != Rewrite || f.After == f.Before {
			continue
		}
		if err := write(f); err != nil {
			f.WriteError = err.Error()
			errs = append(errs, fmt.Errorf("%s: %w", f.Path, err))
		}
	}
	return errors.Join(errs...)
}

func write(f *File) error {
	info, err := os.Stat(f.Path)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(f.Path)
	if err != nil {
		return err
	}
	if !bytes.Equal(data, []byte(f.Before)) {
		return errors.New("it changed since it was planned; plan it again")
	}
	f.Tracked, f.Uncommitted = gitState(f.Path)
	backup := ""
	if !f.Tracked {
		backup = f.Path + "." + f.From + ".bak"
		if err := replace(backup, data, info.Mode().Perm()); err != nil {
			return fmt.Errorf("cannot keep a copy in %s: %w", backup, err)
		}
	}
	if err := replace(f.Path, []byte(f.After), info.Mode().Perm()); err != nil {
		if backup != "" {
			_ = os.Remove(backup)
		}
		return err
	}
	f.Written, f.Backup = true, backup
	return nil
}

// replace writes data to path through a temporary file beside it and a
// rename, so path holds the old bytes or the new ones, never a part.
func replace(path string, data []byte, mode os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	_, err = tmp.Write(data)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(name, mode)
	}
	if err == nil {
		err = os.Rename(name, path)
	}
	if err != nil {
		_ = os.Remove(name)
	}
	return err
}

// gitState says whether git tracks path, and whether it has changes not yet
// committed. Without git, or outside a repository, it tracks nothing.
func gitState(path string) (tracked, uncommitted bool) {
	dir, base := filepath.Dir(path), filepath.Base(path)
	if exec.Command("git", "-C", dir, "ls-files", "--error-unmatch", "--", base).Run() != nil {
		return false, false
	}
	out, err := exec.Command("git", "-C", dir, "status", "--porcelain", "--", base).Output()
	return true, err == nil && len(bytes.TrimSpace(out)) > 0
}
