package cli

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"os"

	"github.com/SkyG-Org/Looprail/looprail/internal/notify"
	"github.com/SkyG-Org/Looprail/looprail/internal/update"
	"github.com/SkyG-Org/Looprail/looprail/internal/userconfig"
)

// loadSettings opens the person's config file under home, for a command
// that loads settings: it moves the older files into it first, and says
// the file's warnings. A file that cannot be used is said on stderr, and
// the command stops with exit 2 rather than fall back to the defaults.
func loadSettings(home string, stderr io.Writer) (*userconfig.File, bool) {
	f, err := userconfig.Open(home, stderr)
	if err != nil {
		printSettingsError(stderr, err)
		return f, false
	}
	return f, true
}

// processSettings is loadSettings under this process's home.
func processSettings(stderr io.Writer) (*userconfig.File, bool) {
	home, _ := os.UserHomeDir()
	return loadSettings(home, stderr)
}

// settings is loadSettings under the environ's home.
func (e environ) settings(stderr io.Writer) (*userconfig.File, bool) {
	home, _ := e.home()
	return loadSettings(home, stderr)
}

// printSettingsError says why the config file could not be used or
// written, with its fix.
func printSettingsError(stderr io.Writer, err error) {
	var cerr *userconfig.Error
	if errors.As(err, &cerr) {
		fmt.Fprintf(stderr, "looprail: %s\n", cerr.Text())
		return
	}
	fmt.Fprintf(stderr, "looprail: %v\n", err)
}

// settingsExit is the exit code of a failed write of the config file: 2
// for a file that cannot be used or a value it refuses, 1 for a write that
// failed.
func settingsExit(err error) int {
	var cerr *userconfig.Error
	if errors.As(err, &cerr) || errors.Is(err, notify.ErrUnknownEvent) {
		return 2
	}
	return 1
}

// applySettings resolves the run's notifications over the config file,
// and merges --kind-limit over its global caps, kind by kind.
func (o *runOptions) applySettings(f *userconfig.File) error {
	r, err := notify.Resolve(o.notifyFlags, nil, f.Notify())
	if err != nil {
		return err
	}
	o.notify = r
	o.kinds = withKindLimits(f.KindLimits(), o.kinds)
	return nil
}

// withKindLimits is the config file's global caps with the --kind-limit
// flags over them.
func withKindLimits(file, flags map[string]int) map[string]int {
	out := maps.Clone(file)
	if out == nil {
		out = map[string]int{}
	}
	maps.Copy(out, flags)
	return out
}

// settingsEnvironment is what outranks the config file in env.
func settingsEnvironment(env environ) userconfig.Environment {
	return userconfig.Environment{Getenv: env.get, Release: update.Release(version)}
}
