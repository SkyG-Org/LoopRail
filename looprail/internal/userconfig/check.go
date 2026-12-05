package userconfig

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// Error is a config file that cannot be used: a file other users could
// read or write, one that does not parse, or a value the schema refuses.
// Every command that loads settings stops on it with exit 2, and none falls
// back to the defaults.
type Error struct {
	// Path is the file, as a person reads it.
	Path string
	// Line and Col are where in the file, 1-based, or 0 when it is the file
	// as a whole.
	Line, Col int
	Problem   string
	// Fix is what to do about it, empty when the problem says.
	Fix string
}

func (e *Error) Error() string {
	if e.Line > 0 {
		return fmt.Sprintf("%s:%d:%d: %s", e.Path, e.Line, e.Col, e.Problem)
	}
	return e.Path + " " + e.Problem
}

// Text is the error with its fix, as a command prints it.
func (e *Error) Text() string {
	if e.Fix == "" {
		return e.Error()
	}
	return e.Error() + "; fix it with: " + e.Fix
}

// owner is the user id of the file fi describes.
func owner(fi fs.FileInfo) int {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return int(st.Uid)
	}
	return os.Getuid()
}

// checkFile says whether a file of owner and mode, read by the user me, may
// be used: one that is the user's alone, or one that is managed and
// read-only, owned by root and writable by nobody else, as a file in the
// nix store is. For root, its own file is managed when others can read it
// but not write it.
func checkFile(shown string, regular bool, fileOwner, me int, mode fs.FileMode) (managed bool, err *Error) {
	perm := mode.Perm()
	if !regular {
		return false, &Error{Path: shown, Problem: "is not a regular file", Fix: "rm " + shown + ", then looprail config set what it held"}
	}
	if fileOwner == me && perm&0o077 == 0 {
		return false, nil
	}
	if fileOwner == 0 && perm&0o022 == 0 {
		return true, nil
	}
	if fileOwner == me {
		if perm&0o022 != 0 {
			return false, &Error{Path: shown, Problem: fmt.Sprintf("has mode %04o, so other users can write it", perm), Fix: "chmod 600 " + shown}
		}
		return false, &Error{Path: shown, Problem: fmt.Sprintf("has mode %04o, so other users can read it", perm), Fix: "chmod 600 " + shown}
	}
	if fileOwner == 0 {
		if perm&0o022 == 0 {
			return true, nil
		}
		return false, &Error{Path: shown, Problem: fmt.Sprintf("is owned by root and has mode %04o, so other users can write it", perm), Fix: "change it where it is managed, so only root can write it"}
	}
	return false, &Error{Path: shown, Problem: fmt.Sprintf("is owned by user id %d, not by you (%d)", fileOwner, me), Fix: "rm " + shown + ", then looprail config set what it held"}
}

// checkFolder says whether the folder that holds the config file lets only
// its owner change what is in it, unless root owns it.
func checkFolder(shown string, dirOwner int, mode fs.FileMode) *Error {
	if mode.Perm()&0o022 == 0 || dirOwner == 0 {
		return nil
	}
	return &Error{Path: shown, Problem: fmt.Sprintf("is in a folder other users can write (mode %04o)", mode.Perm()), Fix: "chmod go-w " + filepath.Dir(shown)}
}

// located is where the config file is.
type located struct {
	// path is ~/.looprail/config.toml under the home, and resolved the file
	// its links lead to, path itself when there are none.
	path, resolved string
	exists         bool
	managed        bool
	// shown is resolved as a person reads it, with ~ for the home.
	shown string
}

// locate finds the file at path and checks its owner and mode, and its
// folder's.
func locate(home, path string) (located, error) {
	l := located{path: path, resolved: path, shown: tilde(home, path)}
	resolved, err := filepath.EvalSymlinks(path)
	if errors.Is(err, fs.ErrNotExist) {
		if fi, lerr := os.Lstat(path); lerr == nil && fi.Mode()&fs.ModeSymlink != 0 {
			target, _ := os.Readlink(path)
			return l, &Error{Path: l.shown, Problem: "is a symbolic link to " + target + ", which does not exist", Fix: "rm " + l.shown + ", or make the file it points to"}
		}
		// With no file, there is nothing to load; a write checks the folder
		// it would make the file in, with checkNew.
		return l, nil
	}
	if err != nil {
		return l, &Error{Path: l.shown, Problem: "cannot be read: " + err.Error()}
	}
	l.resolved, l.shown, l.exists = resolved, tilde(home, resolved), true
	fi, err := os.Stat(resolved)
	if err != nil {
		return l, &Error{Path: l.shown, Problem: "cannot be read: " + err.Error()}
	}
	return l, l.check(fi)
}

// check checks fi, the file as it was opened or found.
func (l *located) check(fi fs.FileInfo) error {
	managed, cerr := checkFile(l.shown, fi.Mode().IsRegular(), owner(fi), os.Getuid(), fi.Mode())
	if cerr != nil {
		return cerr
	}
	l.managed = managed
	return l.checkDir()
}

// checkNew checks the folder a write would make f in, when f is not there
// yet, so a file is never made where others could swap it.
func checkNew(f *File) error {
	if f.Exists {
		return nil
	}
	l := located{resolved: f.Resolved, shown: f.Shown}
	return l.checkDir()
}

// checkDir checks the folder that holds the resolved file.
func (l *located) checkDir() error {
	dir, err := os.Stat(filepath.Dir(l.resolved))
	if err != nil {
		return &Error{Path: l.shown, Problem: "cannot be read: " + err.Error()}
	}
	if ferr := checkFolder(l.shown, owner(dir), dir.Mode()); ferr != nil {
		return ferr
	}
	return nil
}

// tilde is path with the home written as ~.
func tilde(home, path string) string {
	if home == "" {
		return path
	}
	homes := []string{filepath.Clean(home)}
	if real, err := filepath.EvalSymlinks(home); err == nil {
		homes = append(homes, real)
	}
	for _, h := range homes {
		if rest, ok := strings.CutPrefix(path, h+string(filepath.Separator)); ok {
			return "~/" + rest
		}
	}
	return path
}
