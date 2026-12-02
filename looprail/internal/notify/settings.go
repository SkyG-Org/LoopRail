package notify

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// EnvNotify is the environment variable that sets the events a run
// notifies, as --notify does, or turns notifications off.
const EnvNotify = "LOOPRAIL_NOTIFY"

// EnvTestSink names a file a test binary's run appends each notification
// to, as JSON lines, in place of the desktop. It is read in a test binary
// only, where notifications are otherwise off.
const EnvTestSink = "LOOPRAIL_NOTIFY_TEST_SINK"

// How the run was started, as a notification says it.
const (
	StartedDetached = "detached"
	StartedWeb      = "web"
	StartedTUI      = "tui"
	StartedStd      = "std"
)

// Settings are what the runner notifies with, resolved by the process that
// starts it, so the runner reads no configuration itself.
type Settings struct {
	// Events are the keys on. None is off.
	Events []string `json:"events,omitempty"`
	// Detail adds the first line of a question or an error to the body.
	Detail bool `json:"detail,omitempty"`
	// Started is how the run was started: detached, web, tui or std.
	Started string `json:"started,omitempty"`
	// WebURL is the page of a run started with --web, with its token. It
	// is only ever used to open the browser.
	WebURL string `json:"web_url,omitempty"`
	// Explicit is set when --notify named the events, so a run with no
	// session bus says so on stderr.
	Explicit bool `json:"explicit,omitempty"`
	// TestSink is EnvTestSink's file, in a test binary.
	TestSink string `json:"test_sink,omitempty"`
}

// On says whether the run notifies at all.
func (s Settings) On() bool { return len(s.Events) > 0 }

// Switch is what decided whether notifications are on, and which events.
type Switch string

// The switches.
const (
	SwitchDefault    Switch = "default"
	SwitchFlag       Switch = "flag"
	SwitchConfig     Switch = "config"
	SwitchEnv        Switch = EnvNotify
	SwitchTestBinary Switch = "test_binary"
)

// Flags are run's notification flags.
type Flags struct {
	// Off is --no-notify.
	Off bool
	// List is --notify's list, when Given.
	List  string
	Given bool
}

// Resolved is the outcome of Resolve.
type Resolved struct {
	Settings
	Switch Switch
}

// Resolve reads the flags, LOOPRAIL_NOTIFY and the config file, the first
// that says anything winning, else the default. An unknown key in the flag
// or the environment is an error. In a test binary it is off, unless
// EnvTestSink names a file.
func Resolve(f Flags) (Resolved, error) {
	r, err := resolve(f)
	if err != nil {
		return r, err
	}
	if testing.Testing() {
		sink := os.Getenv(EnvTestSink)
		if sink == "" {
			return Resolved{Switch: SwitchTestBinary, Settings: Settings{Detail: r.Detail}}, nil
		}
		r.TestSink = sink
	}
	return r, nil
}

func resolve(f Flags) (Resolved, error) {
	cfg, cfgErr := readConfig()
	r := Resolved{Settings: Settings{Detail: cfgErr == nil && cfg.Detail}}
	switch {
	case f.Off:
		r.Switch = SwitchFlag
		return r, nil
	case f.Given:
		events, err := ParseList(f.List)
		if err != nil {
			return r, fmt.Errorf("--notify: %w", err)
		}
		r.Switch, r.Events, r.Explicit = SwitchFlag, events, true
		return r, nil
	}
	if v, ok := os.LookupEnv(EnvNotify); ok && strings.TrimSpace(v) != "" {
		r.Switch = SwitchEnv
		if envOff(v) {
			return r, nil
		}
		events, err := ParseList(v)
		if err != nil {
			return r, fmt.Errorf("%s: %w", EnvNotify, err)
		}
		r.Events = events
		return r, nil
	}
	if cfgErr != nil || cfg.Off {
		r.Switch = SwitchConfig
		return r, nil
	}
	if cfg.Events != nil {
		r.Switch = SwitchConfig
		events, err := ParseList(*cfg.Events)
		if err == nil {
			r.Events = events
		}
		return r, nil
	}
	r.Switch, r.Events = SwitchDefault, DefaultEvents()
	return r, nil
}

func envOff(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "off", "0", "false":
		return true
	}
	return false
}

// config is ~/.looprail/notify/config.json.
type config struct {
	Off    bool    `json:"off,omitempty"`
	Events *string `json:"events,omitempty"`
	Detail bool    `json:"detail,omitempty"`
}

// Dir is the folder that holds the notifier's config file.
func Dir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	if fi, err := os.Stat(home); err != nil || !fi.IsDir() {
		return "", fmt.Errorf("home %s is not a folder", home)
	}
	return filepath.Join(home, ".looprail", "notify"), nil
}

// ConfigPath is the notifier's config file.
func ConfigPath() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.json"), nil
}

// readConfig reads the config file. No home folder and no file are the
// default; a file that cannot be read or parsed is an error, which keeps
// notifications off rather than guess.
func readConfig() (config, error) {
	var cfg config
	path, err := ConfigPath()
	if err != nil {
		return cfg, nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return config{}, err
	}
	return cfg, nil
}

func updateConfig(change func(*config)) error {
	path, err := ConfigPath()
	if err != nil {
		return fmt.Errorf("find the notifier's folder: %w", err)
	}
	cfg, _ := readConfig()
	change(&cfg)
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "config.json.*.tmp")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return nil
}

// SetOn writes the config file: on with list's events, the default when
// list is empty, or off. A list with an unknown key is an error, and
// writes nothing.
func SetOn(on bool, list string) error {
	if on && list != "" {
		if _, err := ParseList(list); err != nil {
			return err
		}
	}
	return updateConfig(func(c *config) {
		c.Off = !on
		c.Events = nil
		if on && list != "" {
			c.Events = &list
		}
	})
}

// SetDetail writes detail to the config file.
func SetDetail(on bool) error {
	return updateConfig(func(c *config) { c.Detail = on })
}
