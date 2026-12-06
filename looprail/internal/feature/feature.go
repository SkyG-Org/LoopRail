// Package feature holds what the features that run beside a command share:
// telemetry, the update check and the notifier. Their switch variables, the
// rule for a release build, whether a writer reaches a person at a
// terminal, and replacing a small state file whole. It imports nothing of
// looprail, so each of them can use it.
package feature

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// EnvOff says whether a switch variable's value turns its feature off:
// off, 0 or false, in any case.
func EnvOff(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "off", "0", "false":
		return true
	}
	return false
}

// DoNotTrack says whether DO_NOT_TRACK's value asks for no tracking.
func DoNotTrack(v string) bool {
	v = strings.ToLower(strings.TrimSpace(v))
	return v == "1" || v == "true"
}

// Release says whether version is a release build's. dev, a -dev
// pre-release such as 2026.12.2-dev+e67c989 and a build of a -dirty tree
// are not.
func Release(version string) bool {
	v := strings.TrimSpace(version)
	core, _, _ := strings.Cut(v, "+")
	return v != "" && v != "dev" && !strings.HasSuffix(core, "-dev") && !strings.HasSuffix(v, "-dirty")
}

// Terminal says whether w is a terminal a person reads.
func Terminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	fi, err := f.Stat()
	if err != nil || fi.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	// /dev/null is a character device too, and a notice must reach a person.
	null, err := os.Stat(os.DevNull)
	return err != nil || !os.SameFile(fi, null)
}

// WriteFile replaces path whole, making its folder at mode 0700, so a
// reader never sees half a file.
func WriteFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := WriteTemp(dir, filepath.Base(path)+".*.tmp", data)
	if err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// WriteTemp writes data to a new temp file in dir named after pattern, as
// os.CreateTemp names it, and returns its path. A failed write leaves no
// file.
func WriteTemp(dir, pattern string, data []byte) (string, error) {
	f, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return "", err
	}
	_, werr := f.Write(data)
	cerr := f.Close()
	if err := errors.Join(werr, cerr); err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}
