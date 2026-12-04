package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/notify"
)

const notifyUsage = "looprail notify <on [events] | off | detail on|off | command set <command> | command clear | command show [--json] | status [--json] | test>"

// started is how the run was started, as its notifications say: detached
// for --detach, else the front end, and std for an MCP server's run, which
// drives it as a program over the event stream.
func (o runOptions) started() string {
	switch {
	case o.detach:
		return notify.StartedDetached
	case o.std:
		return notify.StartedStd
	case o.web:
		return notify.StartedWeb
	}
	return notify.StartedTUI
}

// notifySettings are the notifier's settings the runner takes.
func (o runOptions) notifySettings() notify.Settings {
	s := o.notify.Settings
	s.Started = o.started()
	if !s.On() {
		s.WebURL, s.Command = "", ""
	}
	return s
}

// warnNotifyConfig says, on stderr, why the notifier's config file was
// ignored and how to fix it.
func warnNotifyConfig(r notify.Resolved, stderr io.Writer) {
	if r.Warning != "" {
		fmt.Fprintf(stderr, "looprail: warning: %s\n", r.Warning)
	}
}

// warnReplaced returns a function that says, on stderr, that a write of the
// config file replaced one it ignored, and passes the write's error on.
func warnReplaced(stderr io.Writer) func(warning string, err error) error {
	return func(warning string, err error) error {
		if err == nil && warning != "" {
			fmt.Fprintf(stderr, "looprail: warning: %s\n", warning)
		}
		return err
	}
}

// warnNoBus says once, on stderr, that a run whose --notify named its
// events has no session bus to send them on. The default, the config file
// and LOOPRAIL_NOTIFY stay silent.
func warnNoBus(opts runOptions, stderr io.Writer) {
	if !opts.notify.Explicit || !opts.notify.On() {
		return
	}
	err := notify.BusAvailable()
	switch {
	case !errors.Is(err, notify.ErrNoBus):
	case opts.notify.Command != "":
		fmt.Fprintf(stderr, "looprail: --notify: %v; the run notifies through the notify command only\n", err)
	default:
		fmt.Fprintf(stderr, "looprail: --notify: %v; the run goes on without notifications\n", err)
	}
}

// notifyStatus is what notify status --json prints.
type notifyStatus struct {
	On        bool           `json:"on"`
	Switch    string         `json:"switch"`
	Events    []string       `json:"events"`
	Detail    bool           `json:"detail"`
	Supported bool           `json:"supported"`
	Bus       bool           `json:"bus"`
	Server    *notify.Server `json:"server,omitempty"`
	// Problem says why no server was found.
	Problem string `json:"problem,omitempty"`
	// Command is the notify command, and CommandSource where it came from:
	// flag, LOOPRAIL_NOTIFY_COMMAND or config.
	Command       string `json:"command,omitempty"`
	CommandSource string `json:"command_source,omitempty"`
	// Warning says why the config file was ignored.
	Warning string `json:"warning,omitempty"`
}

// notifyCommandShow is what notify command show --json prints.
type notifyCommandShow struct {
	Command string `json:"command"`
	// Source is where the command came from: LOOPRAIL_NOTIFY_COMMAND or
	// config, or empty with no command.
	Source string `json:"source"`
}

// notifyCmd turns notifications on or off, sets detail and the notify
// command, says how they stand, or sends a sample.
func notifyCmd(args []string, stdout, stderr io.Writer) int {
	fs := newFlags("notify", stderr)
	asJSON := fs.Bool("json", false, "with status, print the status as JSON")
	pos := args
	if !isEventList(fs, args) {
		var err error
		if pos, err = parseFlags(fs, args); err != nil {
			return 2
		}
	}
	usage := func() int {
		fmt.Fprintf(stderr, "looprail: usage: %s\n", notifyUsage)
		return 2
	}
	if len(pos) == 0 || *asJSON && pos[0] != "status" && !slices.Equal(pos, []string{"command", "show"}) {
		return usage()
	}
	switch sub, rest := pos[0], pos[1:]; {
	case sub == "on" && len(rest) <= 1:
		list := strings.Join(rest, "")
		if err := warnReplaced(stderr)(notify.SetOn(true, list)); err != nil {
			return notifyFailed(stderr, err)
		}
		return printNotifyState(stdout)
	case sub == "off" && len(rest) == 0:
		if err := warnReplaced(stderr)(notify.SetOn(false, "")); err != nil {
			return notifyFailed(stderr, err)
		}
		return printNotifyState(stdout)
	case sub == "detail" && len(rest) == 1 && (rest[0] == "on" || rest[0] == "off"):
		if err := warnReplaced(stderr)(notify.SetDetail(rest[0] == "on")); err != nil {
			return notifyFailed(stderr, err)
		}
		fmt.Fprintf(stdout, "Notification detail is %s.\n", rest[0])
		return 0
	case sub == "command":
		return notifyCommandCmd(rest, stdout, stderr, *asJSON, usage)
	case sub == "status" && len(rest) == 0:
		return notifyStatusCmd(stdout, stderr, *asJSON)
	case sub == "test" && len(rest) == 0:
		return notifyTestCmd(stdout, stderr)
	}
	return usage()
}

// notifyCommandCmd sets, clears or shows the notify command of the config
// file.
func notifyCommandCmd(args []string, stdout, stderr io.Writer, asJSON bool, usage func() int) int {
	switch {
	case len(args) == 2 && args[0] == "set":
		if strings.TrimSpace(args[1]) == "" {
			fmt.Fprintln(stderr, "looprail: notify command set: the command is empty; use notify command clear to take it away")
			return 2
		}
		if err := warnReplaced(stderr)(notify.SetCommand(args[1])); err != nil {
			return notifyFailed(stderr, err)
		}
		fmt.Fprintln(stdout, "The notify command is set.")
		return printCommandOverride(stdout)
	case len(args) == 1 && args[0] == "clear":
		if err := warnReplaced(stderr)(notify.SetCommand("")); err != nil {
			return notifyFailed(stderr, err)
		}
		fmt.Fprintln(stdout, "The notify command is cleared.")
		return printCommandOverride(stdout)
	case len(args) == 1 && args[0] == "show":
		r, err := notify.Resolve(notify.Flags{})
		if err != nil {
			fmt.Fprintf(stderr, "looprail: %v\n", err)
			return 2
		}
		warnNotifyConfig(r, stderr)
		if asJSON {
			return printNotifyJSON(stdout, stderr, notifyCommandShow{Command: r.Command, Source: string(r.CommandSwitch)})
		}
		fmt.Fprintln(stdout, commandText(r))
		return 0
	}
	return usage()
}

// printCommandOverride says when LOOPRAIL_NOTIFY_COMMAND wins over the
// command the config file now holds.
func printCommandOverride(stdout io.Writer) int {
	if r, err := notify.Resolve(notify.Flags{}); err == nil && r.CommandSwitch == notify.SwitchEnvCommand {
		fmt.Fprintf(stdout, "%s is set, and wins over it.\n", notify.EnvNotifyCommand)
	}
	return 0
}

// commandText is the notify command and where it came from.
func commandText(r notify.Resolved) string {
	if r.Command == "" {
		return "Command: none"
	}
	return fmt.Sprintf("Command: %s (from %s)", r.Command, r.CommandSwitch)
}

func printNotifyJSON(stdout, stderr io.Writer, v any) int {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, string(b))
	return 0
}

// notifyTestCmd sends a sample notification to the desktop, and runs the
// notify command once with a sample event. It fails when the command
// fails, or with no command when the desktop took nothing.
func notifyTestCmd(stdout, stderr io.Writer) int {
	r, err := notify.Resolve(notify.Flags{})
	if err != nil {
		return notifyFailed(stderr, err)
	}
	warnNotifyConfig(r, stderr)
	srv, desktopErr := notify.SendTest(r.Settings)
	if desktopErr != nil {
		fmt.Fprintf(stdout, "No notification was sent: %v.\n", desktopErr)
	} else {
		fmt.Fprintf(stdout, "Sent a notification to %s.\n", serverText(srv))
	}
	if r.Command == "" {
		if desktopErr != nil {
			return 1
		}
		return 0
	}
	if err := notify.RunTestCommand(r.Command); err != nil {
		fmt.Fprintf(stdout, "The notify command failed: %v.\n", err)
		return 1
	}
	fmt.Fprintln(stdout, "Ran the notify command: exit status 0.")
	return 0
}

// isEventList says whether args are notify on with an event list that
// starts with -key, such as -done.passed, which is no flag: a list that
// starts with -key starts from the default set.
func isEventList(fs *flag.FlagSet, args []string) bool {
	if len(args) != 2 || args[0] != "on" {
		return false
	}
	name, _, _ := strings.Cut(strings.TrimLeft(args[1], "-"), "=")
	return strings.HasPrefix(args[1], "-") && !strings.HasPrefix(args[1], "--") &&
		name != "" && name != "h" && name != "help" && fs.Lookup(name) == nil
}

// notifyFailed prints err: an unknown event is an invocation error, any
// other a switch that could not be written.
func notifyFailed(stderr io.Writer, err error) int {
	fmt.Fprintf(stderr, "looprail: %v\n", err)
	if errors.Is(err, notify.ErrUnknownEvent) {
		return 2
	}
	return 1
}

func printNotifyState(stdout io.Writer) int {
	r, err := notify.Resolve(notify.Flags{})
	if err != nil {
		fmt.Fprintf(stdout, "The setting is written, and %v.\n", err)
		return 0
	}
	fmt.Fprintln(stdout, notifyStateLine(r))
	return 0
}

func notifyStateLine(r notify.Resolved) string {
	if !r.On() {
		return "Notifications are off" + switchSuffix(r.Switch) + "."
	}
	return "Notifications are on" + switchSuffix(r.Switch) + "."
}

// switchSuffix says what decided, when it is not the config file the
// command just wrote or the default.
func switchSuffix(sw notify.Switch) string {
	switch sw {
	case notify.SwitchEnv:
		return ", as " + notify.EnvNotify + " says"
	case notify.SwitchTestBinary:
		return ": this is a test binary"
	}
	return ""
}

func notifyStatusCmd(stdout, stderr io.Writer, asJSON bool) int {
	r, err := notify.Resolve(notify.Flags{})
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	warnNotifyConfig(r, stderr)
	st := notifyStatus{On: r.On(), Switch: string(r.Switch), Events: r.Events, Detail: r.Detail, Supported: notify.Supported,
		Command: r.Command, CommandSource: string(r.CommandSwitch), Warning: r.Warning}
	if st.Events == nil {
		st.Events = []string{}
	}
	if !st.Supported {
		st.Problem = notify.ErrUnsupported.Error()
	} else if err := notify.BusAvailable(); err != nil {
		st.Problem = err.Error()
	} else {
		st.Bus = true
		// Asking the server opens a connection, which notify off promises
		// not to do for a run; status asks only when a person runs it.
		if srv, err := notify.Probe(); err != nil {
			st.Problem = err.Error()
		} else {
			st.Server = &srv
		}
	}
	if asJSON {
		return printNotifyJSON(stdout, stderr, st)
	}
	fmt.Fprintln(stdout, notifyStateLine(r))
	fmt.Fprintf(stdout, "Switch: %s\n", st.Switch)
	events := strings.Join(st.Events, ", ")
	if events == "" {
		events = "none"
	}
	fmt.Fprintf(stdout, "Events: %s\n", events)
	detail := "off"
	if st.Detail {
		detail = "on"
	}
	fmt.Fprintf(stdout, "Detail: %s\n", detail)
	switch {
	case st.Server != nil:
		fmt.Fprintf(stdout, "Server: %s\n", serverText(*st.Server))
	default:
		fmt.Fprintf(stdout, "Server: none found: %s\n", st.Problem)
	}
	fmt.Fprintln(stdout, commandText(r))
	return 0
}

func serverText(s notify.Server) string {
	text := s.Name
	if s.Version != "" {
		text += " " + s.Version
	}
	if len(s.Capabilities) > 0 {
		text += " (" + strings.Join(s.Capabilities, ", ") + ")"
	}
	return text
}

// notifyList is --notify: its list, and that it was given.
type notifyList notify.Flags

func (l *notifyList) String() string {
	if l == nil {
		return ""
	}
	return l.List
}

func (l *notifyList) Set(s string) error {
	l.List, l.Given = s, true
	return nil
}

// Get makes --notify a flag.Getter, a flag given once.
func (l *notifyList) Get() any { return l.List }

// notifyCommand is --notify-command: its command, and that it was given,
// even empty.
type notifyCommand notify.Flags

func (c *notifyCommand) String() string {
	if c == nil {
		return ""
	}
	return c.Command
}

func (c *notifyCommand) Set(s string) error {
	c.Command, c.CommandGiven = s, true
	return nil
}

// Get makes --notify-command a flag.Getter, a flag given once.
func (c *notifyCommand) Get() any { return c.Command }
