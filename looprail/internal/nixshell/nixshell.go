// Package nixshell decides how to enter a directory's Nix dev shell. It runs
// nothing itself.
package nixshell

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/SkyG-Org/LoopRail/looprail/internal/spec/tmpl"
)

const (
	insideEnv = "IN_NIX_SHELL"
	flakeFile = "flake.nix"
	shellFile = "shell.nix"
)

// MissingNixError says the tool the directory's shell needs is not on PATH.
type MissingNixError struct {
	Tool string
	Err  error
}

func (e *MissingNixError) Error() string { return "Missing Nix installation but enable_nix is on" }

func (e *MissingNixError) Unwrap() error { return e.Err }

// NoShellFileError says the directory has neither shell file.
type NoShellFileError struct {
	Dir string
}

func (e *NoShellFileError) Error() string {
	return fmt.Sprintf("enable_nix is on but %s has neither a flake.nix nor a shell.nix", e.Dir)
}

// InspectError says the directory could not be checked for shell files.
type InspectError struct {
	Dir string
	Err error
}

func (e *InspectError) Error() string {
	return fmt.Sprintf("enable_nix is on but %s could not be checked for a Nix shell: %v", e.Dir, e.Err)
}

func (e *InspectError) Unwrap() error { return e.Err }

// Entry is how to run a command inside the shell.
type Entry struct {
	// Inside is set when the process already runs in a Nix shell, and then
	// Prefix is empty.
	Inside bool
	Prefix []string
	// oneWord is set when the prefix takes the command as one shell string.
	oneWord bool
}

// Wrap returns the argv that runs argv inside the shell.
func (e Entry) Wrap(argv []string) []string {
	if !e.oneWord {
		return slices.Concat(e.Prefix, argv)
	}
	words := make([]string, len(argv))
	for i, word := range argv {
		words[i] = tmpl.Quote(word)
	}
	return slices.Concat(e.Prefix, []string{strings.Join(words, " ")})
}

// Resolve works out how to enter the shell of dir, and only of dir: parent
// directories are not searched. env is in the form of os.Environ and lookPath
// behaves like exec.LookPath.
func Resolve(dir string, env []string, lookPath func(string) (string, error)) (Entry, error) {
	if isInside(env) {
		return Entry{Inside: true}, nil
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return Entry{}, &InspectError{Dir: dir, Err: err}
	}
	flake, err := hasFile(abs, flakeFile)
	if err != nil {
		return Entry{}, err
	}
	if flake {
		return entry(lookPath, "nix", Entry{Prefix: []string{"nix", "develop", abs, "-c"}})
	}
	shell, err := hasFile(abs, shellFile)
	if err != nil {
		return Entry{}, err
	}
	if shell {
		prefix := []string{"nix-shell", filepath.Join(abs, shellFile), "--run"}
		return entry(lookPath, "nix-shell", Entry{Prefix: prefix, oneWord: true})
	}
	return Entry{}, &NoShellFileError{Dir: abs}
}

func entry(lookPath func(string) (string, error), tool string, e Entry) (Entry, error) {
	if _, err := lookPath(tool); err != nil {
		return Entry{}, &MissingNixError{Tool: tool, Err: err}
	}
	return e, nil
}

func isInside(env []string) bool {
	return slices.ContainsFunc(env, func(pair string) bool {
		return strings.HasPrefix(pair, insideEnv+"=")
	})
}

func hasFile(dir, name string) (bool, error) {
	info, err := os.Stat(filepath.Join(dir, name))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, &InspectError{Dir: dir, Err: err}
	}
	return !info.IsDir(), nil
}
