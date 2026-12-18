package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/harnessauth"
	"github.com/SkyG-Org/Looprail/looprail/internal/mcpauth"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
)

// environ is what a command reads of the process it runs in: its
// environment and its working directory. Run reads them once, and a command
// that takes an environ reads them there instead of from the process, so a
// test can give each command its own and run in parallel.
type environ struct {
	// vars are the variables as os.Environ gives them, KEY=value. A key
	// given twice takes its last value, as a child's environment does.
	vars []string
	// wd is the working directory. Empty is unknown, and a relative path is
	// then resolved as filepath.Abs resolves it.
	wd string
}

// processEnviron is this process's environment and working directory.
func processEnviron() environ {
	wd, _ := os.Getwd()
	return environ{vars: os.Environ(), wd: wd}
}

// get is the value of key, or "" when it is unset.
func (e environ) get(key string) string {
	v, _ := e.lookup(key)
	return v
}

// home is the home folder, $HOME as os.UserHomeDir gives it on Linux and
// macOS.
func (e environ) home() (string, error) {
	if h := e.get("HOME"); h != "" {
		return h, nil
	}
	return "", errors.New("$HOME is not defined")
}

// abs is path made absolute against the working directory.
func (e environ) abs(path string) (string, error) {
	if filepath.IsAbs(path) || e.wd == "" {
		return filepath.Abs(path)
	}
	return filepath.Join(e.wd, path), nil
}

// runsDir is the folder that holds the run folders: the one
// LOOPRAIL_RUN_DIR names, else the config file's run.dir, else
// rundir.DefaultRunDir, against the working directory.
func (e environ) runsDir() string {
	home, _ := e.home()
	return rundir.SharedRunsDirIn(rundir.ConfiguredRunDir(e.get(rundir.RunDirEnv), home), e.wd)
}

// lookup is the value of key, and whether it is set.
func (e environ) lookup(key string) (string, bool) {
	for i := len(e.vars) - 1; i >= 0; i-- {
		if k, v, ok := strings.Cut(e.vars[i], "="); ok && k == key {
			return v, true
		}
	}
	return "", false
}

// grants is the folder that keeps the grants of the MCP servers looprail
// signs in to (LRP-0046), beside the runs folder.
func (e environ) grants() mcpauth.Store {
	return mcpauth.Store{Dir: mcpauth.Dir(e.runsDir())}
}

// harnessRecords is the folder that keeps what looprail found of each
// agent harness's sign-in, in the same auth folder as the grants.
func (e environ) harnessRecords() harnessauth.Store {
	return harnessauth.StoreIn(mcpauth.Dir(e.runsDir()))
}
