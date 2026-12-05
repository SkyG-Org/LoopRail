package notify

import (
	"fmt"
	"os"
	"strings"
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

// File is the notifier's settings in the person's config file, which the
// caller reads: unset fields are the defaults.
type File struct {
	// Enabled is notify.enabled; nil is on.
	Enabled *bool
	// Events is notify.events; nil is the default events.
	Events  *string
	Detail  bool
	Command string
}

// Resolved is the outcome of Resolve.
type Resolved struct {
	Settings
	Switch Switch
	// CommandSwitch is where Command came from: the flag, the environment
	// or the config file. It is empty with no command.
	CommandSwitch Switch
}

// Resolve reads the flags, LOOPRAIL_NOTIFY and the config file's settings,
// the first that says anything winning, else the default; and the
// command from --notify-command, LOOPRAIL_NOTIFY_COMMAND and the config
// file, in that order. env is the environment, KEY=value as os.Environ
// gives it, and nil for this process's. An unknown key in the flag or the
// environment is an error. In a test binary it is off, with no command,
// unless EnvTestSink names a file.
func Resolve(f Flags, env []string, file File) (Resolved, error) {
	r, err := resolve(f, env, file)
	if err != nil {
		return r, err
	}
	if testing.Testing() {
		sink, _ := lookupIn(env, EnvTestSink)
		if sink == "" {
			return Resolved{Switch: SwitchTestBinary, Settings: Settings{Detail: r.Detail}}, nil
		}
		r.TestSink = sink
	}
	return r, nil
}

func resolve(f Flags, env []string, file File) (Resolved, error) {
	r := Resolved{}
	r.Detail = file.Detail
	r.Command, r.CommandSwitch = resolveCommand(f, env, file)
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
	if file.Enabled != nil && !*file.Enabled {
		r.Switch = SwitchConfig
		return r, nil
	}
	if file.Events != nil {
		events, err := ParseList(*file.Events)
		if err != nil {
			return r, fmt.Errorf("notify.events: %w", err)
		}
		r.Switch, r.Events = SwitchConfig, events
		return r, nil
	}
	r.Switch, r.Events = SwitchDefault, DefaultEvents()
	if file.Enabled != nil {
		r.Switch = SwitchConfig
	}
	return r, nil
}

// resolveCommand is the command and where it came from: the flag, which
// given empty means none, then the environment, then the config file.
func resolveCommand(f Flags, env []string, file File) (string, Switch) {
	if f.CommandGiven {
		if strings.TrimSpace(f.Command) == "" {
			return "", ""
		}
		return f.Command, SwitchFlag
	}
	if v, _ := lookupIn(env, EnvNotifyCommand); strings.TrimSpace(v) != "" {
		return v, SwitchEnvCommand
	}
	if strings.TrimSpace(file.Command) != "" {
		return file.Command, SwitchConfig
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
