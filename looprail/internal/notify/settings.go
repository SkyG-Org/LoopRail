package notify

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// EnvNotify is the environment variable that sets the events a run
// notifies, as --notify does, or turns notifications off.
const EnvNotify = "LOOPRAIL_NOTIFY"

// EnvNotifyCommand is the environment variable that sets the command each
// notification runs, as --notify-command does.
const EnvNotifyCommand = "LOOPRAIL_NOTIFY_COMMAND"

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
	// Command is the person's notify command, run with sh -c for each
	// notification with the event as JSON on stdin. It reaches the runner
	// in its options on stdin, never on its command line.
	Command string `json:"command,omitempty"`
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
	// SwitchEnvCommand is where a command LOOPRAIL_NOTIFY_COMMAND set came
	// from.
	SwitchEnvCommand Switch = EnvNotifyCommand
)

// Flags are run's notification flags.
type Flags struct {
	// Off is --no-notify.
	Off bool
	// List is --notify's list, when Given.
	List  string
	Given bool
	// Command is --notify-command's command, when CommandGiven.
	Command      string
	CommandGiven bool
}

// Resolved is the outcome of Resolve.
type Resolved struct {
	Settings
	Switch Switch
	// CommandSwitch is where Command came from: the flag, the environment
	// or the config file. It is empty with no command.
	CommandSwitch Switch
	// Warning says why the config file was ignored, and how to fix it.
	Warning string
}

// Resolve reads the flags, LOOPRAIL_NOTIFY and the config file, the first
// that says anything winning, else the default; and the command from
// --notify-command, LOOPRAIL_NOTIFY_COMMAND and the config file, in that
// order. An unknown key in the flag or the environment is an error. In a
// test binary it is off, with no command, unless EnvTestSink names a file.
func Resolve(f Flags) (Resolved, error) {
	return ResolveIn(f, nil)
}

// ResolveIn is Resolve in the environment env, KEY=value as os.Environ gives
// it, for a caller that holds its own: it reads the variables there, and the
// config file under env's HOME. A nil env is this process's.
func ResolveIn(f Flags, env []string) (Resolved, error) {
	r, err := resolve(f, env)
	if err != nil {
		return r, err
	}
	if testing.Testing() {
		sink, _ := lookupIn(env, EnvTestSink)
		if sink == "" {
			return Resolved{Switch: SwitchTestBinary, Settings: Settings{Detail: r.Detail}, Warning: r.Warning}, nil
		}
		r.TestSink = sink
	}
	return r, nil
}

func resolve(f Flags, env []string) (Resolved, error) {
	cfg, cfgErr := readConfig(env)
	var r Resolved
	var insecure *insecureConfigError
	if errors.As(cfgErr, &insecure) {
		r.Warning = insecure.Error()
		cfg, cfgErr = config{}, nil
	}
	r.Detail = cfgErr == nil && cfg.Detail
	r.Command, r.CommandSwitch = resolveCommand(f, env, cfg, cfgErr)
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
	if v, ok := lookupIn(env, EnvNotify); ok && strings.TrimSpace(v) != "" {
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

// resolveCommand is the command and where it came from: the flag, which
// given empty means none, then the environment, then the config file.
func resolveCommand(f Flags, env []string, cfg config, cfgErr error) (string, Switch) {
	if f.CommandGiven {
		if strings.TrimSpace(f.Command) == "" {
			return "", ""
		}
		return f.Command, SwitchFlag
	}
	if v, _ := lookupIn(env, EnvNotifyCommand); strings.TrimSpace(v) != "" {
		return v, SwitchEnvCommand
	}
	if cfgErr == nil && strings.TrimSpace(cfg.Command) != "" {
		return cfg.Command, SwitchConfig
	}
	return "", ""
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
	Off     bool    `json:"off,omitempty"`
	Events  *string `json:"events,omitempty"`
	Detail  bool    `json:"detail,omitempty"`
	Command string  `json:"command,omitempty"`
}

// lookupIn is key's value in env, as os.LookupEnv gives it; a key given
// twice takes its last value. A nil env is this process's.
func lookupIn(env []string, key string) (string, bool) {
	if env == nil {
		return os.LookupEnv(key)
	}
	for i := len(env) - 1; i >= 0; i-- {
		if k, v, ok := strings.Cut(env[i], "="); ok && k == key {
			return v, true
		}
	}
	return "", false
}

// homeIn is env's home folder: its HOME, or os.UserHomeDir's for a nil env.
func homeIn(env []string) (string, error) {
	if env == nil {
		return os.UserHomeDir()
	}
	if home, _ := lookupIn(env, "HOME"); home != "" {
		return home, nil
	}
	return "", errors.New("$HOME is not defined")
}

// Dir is the folder that holds the notifier's config file.
func Dir() (string, error) {
	return dirIn(nil)
}

// dirIn is Dir under env's home.
func dirIn(env []string) (string, error) {
	home, err := homeIn(env)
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
	return configPathIn(nil)
}

// configPathIn is ConfigPath under env's home.
func configPathIn(env []string) (string, error) {
	dir, err := dirIn(env)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.json"), nil
}

// readConfig reads the config file. No home folder and no file are the
// default; a file that cannot be read or parsed is an error, which keeps
// notifications off rather than guess. The file has every later run start
// a program, so one that someone else could have written is an
// insecureConfigError, and the defaults apply in its place. The file is
// under env's home, this process's for a nil env.
func readConfig(env []string) (config, error) {
	var cfg config
	path, err := configPathIn(env)
	if err != nil {
		return cfg, nil
	}
	data, err := readOwnFile(path)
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

// insecureConfigError is a config file that is ignored: why, and how to
// fix it.
type insecureConfigError struct {
	path, why, fix string
}

func (e *insecureConfigError) Error() string {
	return fmt.Sprintf("ignoring %s, so the default notification settings apply: it %s; %s", e.path, e.why, e.fix)
}

// readOwnFile reads path when it is a regular file, not a symbolic link,
// owned by this user and open to nobody else.
func readOwnFile(path string) ([]byte, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if fi.Mode()&fs.ModeSymlink != 0 {
		return nil, &insecureConfigError{path, "is a symbolic link", "remove it, and set it again with looprail notify"}
	}
	// O_NOFOLLOW and the checks on the open file leave no gap for the file
	// to be swapped between the check and the read; O_NONBLOCK keeps a
	// FIFO from blocking the open.
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if fi, err = f.Stat(); err != nil {
		return nil, err
	}
	if err := ownFile(path, fi); err != nil {
		return nil, err
	}
	return io.ReadAll(f)
}

// ownFile says why fi is not a file only this user could have written.
func ownFile(path string, fi fs.FileInfo) error {
	if !fi.Mode().IsRegular() {
		return &insecureConfigError{path, "is not a regular file", "remove it, and set it again with looprail notify"}
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Getuid() {
		return &insecureConfigError{path, fmt.Sprintf("is owned by user id %d, not by you", st.Uid), "remove it, and set it again with looprail notify"}
	}
	if perm := fi.Mode().Perm(); perm&0o077 != 0 {
		return &insecureConfigError{path, fmt.Sprintf("has mode %04o, open to other users", perm), "run chmod 600 " + path}
	}
	return nil
}

// updateConfig changes the config file, which it writes at mode 0600 in a
// folder at 0700. A file it could not use, such as one open to other users,
// is replaced by one with change alone: the warning says so, and is ""
// otherwise.
func updateConfig(change func(*config)) (warning string, err error) {
	path, err := ConfigPath()
	if err != nil {
		return "", fmt.Errorf("find the notifier's folder: %w", err)
	}
	cfg, readErr := readConfig(nil)
	if readErr != nil {
		cfg = config{}
		why := readErr.Error()
		var insecure *insecureConfigError
		if errors.As(readErr, &insecure) {
			why = "it " + insecure.why
		}
		warning = fmt.Sprintf("replaced %s, which was ignored (%s): the settings it held are gone, and it holds only this one", path, why)
	}
	change(&cfg)
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return "", err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(dir, "config.json.*.tmp")
	if err != nil {
		return "", err
	}
	if err := writeTemp(tmp, data); err != nil {
		os.Remove(tmp.Name())
		return "", err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		os.Remove(tmp.Name())
		return "", err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return "", err
	}
	return warning, nil
}

func writeTemp(tmp *os.File, data []byte) error {
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		return err
	}
	return tmp.Close()
}

// SetOn writes the config file: on with list's events, the default when
// list is empty, or off. A list with an unknown key is an error, and
// writes nothing. Each setter returns updateConfig's warning.
func SetOn(on bool, list string) (warning string, err error) {
	if on && list != "" {
		if _, err := ParseList(list); err != nil {
			return "", err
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
func SetDetail(on bool) (warning string, err error) {
	return updateConfig(func(c *config) { c.Detail = on })
}

// SetCommand writes the notify command to the config file, or takes it
// away when command is empty.
func SetCommand(command string) (warning string, err error) {
	return updateConfig(func(c *config) { c.Command = command })
}
