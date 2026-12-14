// Package feature holds what the features that run beside a command share:
// telemetry, the update check and the notifier, and what the config file,
// front/ui and front/tui read of them: their switch variables' values, the
// rule for a release build, and whether a writer reaches a person at a
// terminal. It also holds the registry of feature flags, Flags, which the
// config file's [features] table is built from. It imports nothing of
// looprail, so each of them can use it.
package feature

import (
	"io"
	"os"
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
