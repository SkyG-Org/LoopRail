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
	"github.com/SkyG-Org/Looprail/looprail/internal/userconfig"
)

func init() {
	register(&node{
		name: "notify", group: "Setup", position: 80, usage: "<on [events] | off | detail on|off | command set <command> | command clear | command show | status | test>",
		summary: "Turn notifications off or on, set the notify command, or see where they go", example: "looprail notify on needs-input,error",
		details: []string{
			"A run notifies when it needs a person, fails or ends: the desktop, on Linux over the freedesktop notification server, and the notify command when one is set. It is on by default.",
			"on writes notify.enabled to ~/.looprail/config.toml, with notify.events when a list names them, and off turns them off. detail on or off sets notify.detail, a question's or an error's first line.",
			"command set writes notify.command, which every run runs with sh -c per notification, the event as JSON on stdin; command clear removes it, and command show [--json] prints it and its source.",
			"They write the config file as looprail config set does, and stop with exit 2 on a file others can read or write, or a managed one.",
			"status [--json] prints whether they are on and which switch decided, the events, detail, the notification server and the command's source; test sends a sample, and runs the command once.",
			"run --notify, --no-notify and --notify-command, LOOPRAIL_NOTIFY and LOOPRAIL_NOTIFY_COMMAND win over the file.",
		},
		arguments: []argument{
			{name: "action", required: true, choices: []string{"on", "off", "detail", "command", "status", "test"}, complete: completeChoices, about: "on or off turns notifications on or off, detail on or off adds or takes away the first line of a question or an error, command sets, clears or shows the notify command, status says how they stand, and test sends a sample."},
			{name: "value", complete: completeNotifyEvent, about: "With on, the events: comma-separated event keys and the groups needs-input, error and done, with default, all and -key; the default events when left out. With detail, on or off. With command, set and the command, clear, or show."},
		},
		exits: []exitCode{
			{0, "Done."},
			{1, "It could not write its switch, or test sent nothing or the notify command failed."},
			{2, "The action, an event or a flag was missing or wrong, or the config file cannot be used."},
		},
		output: outputOf[notifyStatus],
		flags:  func(fs *flag.FlagSet) { notifyFlags(fs) },
		run:    func(c *call) int { return notifyCmd(c.env, c.args, c.stdout, c.stderr) },
	})
}

// notifyFlags registers the flags of notify on fs.
func notifyFlags(fs *flag.FlagSet) (asJSON *bool) {
	return fs.Bool("json", false, "with status, print the status as JSON")
}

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
	// File is the config file that holds the switch.
	File string `json:"file"`
	// Warning says why an older notify file was ignored.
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
// command, says how they stand, or sends a sample. Its switches are the
// notify keys of the config file, which it writes as config set does.
func notifyCmd(env environ, args []string, stdout, stderr io.Writer) int {
	fs := newFlags("notify", stderr)
	asJSON := notifyFlags(fs)
	pos := args
	if !isEventList(fs, args) {
		var err error
		if pos, err = parseFlags(fs, args); err != nil {
			return 2
		}
	}
	usage := func() int {
		return usageError(stderr, "notify")
	}
	if len(pos) == 0 || *asJSON && pos[0] != "status" && !slices.Equal(pos, []string{"command", "show"}) {
		return usage()
	}
	cfg, ok := env.settings(stderr)
	if !ok {
		return 2
	}
	n := notifier{env: env, cfg: cfg, stdout: stdout, stderr: stderr}
	switch sub, rest := pos[0], pos[1:]; {
	case sub == "on" && len(rest) <= 1:
		list := strings.Join(rest, "")
		if list != "" {
			if _, err := notify.ParseList(list); err != nil {
				return n.failed(err)
			}
		}
		return n.write(func(e *userconfig.Editor) error {
			if list == "" {
				if err := e.Unset("notify.events"); err != nil {
					return err
				}
			} else if err := e.Set("notify.events", list); err != nil {
				return err
			}
			return e.Set("notify.enabled", true)
		}, n.printState)
	case sub == "off" && len(rest) == 0:
		return n.write(func(e *userconfig.Editor) error { return e.Set("notify.enabled", false) }, n.printState)
	case sub == "detail" && len(rest) == 1 && (rest[0] == "on" || rest[0] == "off"):
		return n.write(func(e *userconfig.Editor) error { return e.Set("notify.detail", rest[0] == "on") }, func() int {
			fmt.Fprintf(stdout, "Notification detail is %s.\n", rest[0])
			return 0
		})
	case sub == "command":
		return n.commandCmd(rest, *asJSON, usage)
	case sub == "status" && len(rest) == 0:
		return n.status(*asJSON)
	case sub == "test" && len(rest) == 0:
		return n.test()
	}
	return usage()
}

// notifier is the notify command at work: its environment, the config file
// as last loaded or written, and its output.
type notifier struct {
	env            environ
	cfg            *userconfig.File
	stdout, stderr io.Writer
}

func (n *notifier) resolve() (notify.Resolved, error) {
	return notify.Resolve(notify.Flags{}, n.env.vars, n.cfg.Notify())
}

// write changes the config file with change, then runs then.
func (n *notifier) write(change func(*userconfig.Editor) error, then func() int) int {
	home, _ := n.env.home()
	cfg, err := userconfig.Update(home, change)
	if err != nil {
		printSettingsError(n.stderr, err)
		return settingsExit(err)
	}
	n.cfg = cfg
	return then()
}

// failed prints err: an unknown event is an invocation error, any other a
// setting that could not be read.
func (n *notifier) failed(err error) int {
	fmt.Fprintf(n.stderr, "looprail: %v\n", err)
	if errors.Is(err, notify.ErrUnknownEvent) {
		return 2
	}
	return 1
}

// commandCmd sets, clears or shows the notify command of the config file.
func (n *notifier) commandCmd(args []string, asJSON bool, usage func() int) int {
	switch {
	case len(args) == 2 && args[0] == "set":
		if strings.TrimSpace(args[1]) == "" {
			fmt.Fprintln(n.stderr, "looprail: notify command set: the command is empty; use notify command clear to take it away")
			return 2
		}
		return n.write(func(e *userconfig.Editor) error { return e.Set("notify.command", args[1]) }, func() int {
			fmt.Fprintln(n.stdout, "The notify command is set.")
			return n.printCommandOverride()
		})
	case len(args) == 1 && args[0] == "clear":
		return n.write(func(e *userconfig.Editor) error { return e.Unset("notify.command") }, func() int {
			fmt.Fprintln(n.stdout, "The notify command is cleared.")
			return n.printCommandOverride()
		})
	case len(args) == 1 && args[0] == "show":
		r, err := n.resolve()
		if err != nil {
			return n.failed(err)
		}
		if asJSON {
			return printNotifyJSON(n.stdout, n.stderr, notifyCommandShow{Command: r.Command, Source: string(r.CommandSwitch)})
		}
		fmt.Fprintln(n.stdout, commandText(r))
		return 0
	}
	return usage()
}

// printCommandOverride says when LOOPRAIL_NOTIFY_COMMAND wins over the
// command the config file now holds.
func (n *notifier) printCommandOverride() int {
	if r, err := n.resolve(); err == nil && r.CommandSwitch == notify.SwitchEnvCommand {
		fmt.Fprintf(n.stdout, "%s is set, and wins over it.\n", notify.EnvNotifyCommand)
	}
	return 0
}

// commandText is the notify command and where it came from.
func commandText(r notify.Resolved) string {
	if r.Command == "" {
		return "Command: none"
	}
	return fmt.Sprintf("Command: %s (from %s)", r.Command, commandSource(r.CommandSwitch))
}

// commandSource names where the command came from, the config file by its
// path.
func commandSource(sw notify.Switch) string {
	if sw == notify.SwitchConfig {
		return userconfig.ShownPath
	}
	return string(sw)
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

// test sends a sample notification to the desktop, and runs the notify
// command once with a sample event. It fails when the command fails, or
// with no command when the desktop took nothing.
func (n *notifier) test() int {
	r, err := n.resolve()
	if err != nil {
		return n.failed(err)
	}
	srv, desktopErr := notify.SendTest(r.Settings)
	if desktopErr != nil {
		fmt.Fprintf(n.stdout, "No notification was sent: %v.\n", desktopErr)
	} else {
		fmt.Fprintf(n.stdout, "Sent a notification to %s.\n", serverText(srv))
	}
	if r.Command == "" {
		if desktopErr != nil {
			return 1
		}
		return 0
	}
	if err := notify.RunTestCommand(r.Command); err != nil {
		fmt.Fprintf(n.stdout, "The notify command failed: %v.\n", err)
		return 1
	}
	fmt.Fprintln(n.stdout, "Ran the notify command: exit status 0.")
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

func (n *notifier) printState() int {
	r, err := n.resolve()
	if err != nil {
		fmt.Fprintf(n.stdout, "The setting is written, and %v.\n", err)
		return 0
	}
	fmt.Fprintln(n.stdout, notifyStateLine(r))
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

// notifySwitchText says what a switch is, the config file by its path.
func notifySwitchText(sw notify.Switch) string {
	if sw == notify.SwitchConfig {
		return string(sw) + " (" + userconfig.ShownPath + ")"
	}
	return string(sw)
}

func (n *notifier) status(asJSON bool) int {
	r, err := n.resolve()
	if err != nil {
		return n.failed(err)
	}
	st := notifyStatus{On: r.On(), Switch: string(r.Switch), Events: r.Events, Detail: r.Detail, Supported: notify.Supported,
		Command: r.Command, CommandSource: string(r.CommandSwitch), File: userconfig.ShownPath, Warning: strings.Join(n.cfg.Warnings, "; ")}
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
		return printNotifyJSON(n.stdout, n.stderr, st)
	}
	fmt.Fprintln(n.stdout, notifyStateLine(r))
	fmt.Fprintf(n.stdout, "Switch: %s\n", notifySwitchText(r.Switch))
	events := strings.Join(st.Events, ", ")
	if events == "" {
		events = "none"
	}
	fmt.Fprintf(n.stdout, "Events: %s\n", events)
	detail := "off"
	if st.Detail {
		detail = "on"
	}
	fmt.Fprintf(n.stdout, "Detail: %s\n", detail)
	switch {
	case st.Server != nil:
		fmt.Fprintf(n.stdout, "Server: %s\n", serverText(*st.Server))
	default:
		fmt.Fprintf(n.stdout, "Server: none found: %s\n", st.Problem)
	}
	fmt.Fprintln(n.stdout, commandText(r))
	fmt.Fprintf(n.stdout, "File: %s\n", userconfig.ShownPath)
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
