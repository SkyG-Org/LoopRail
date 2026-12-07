package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/ui"
	"github.com/SkyG-Org/Looprail/looprail/internal/notify"
	"github.com/SkyG-Org/Looprail/looprail/internal/userconfig"
)

// notifyMovesUntil is the last day notify detail and notify command, which
// config's notify.detail and notify.command keys replace, still work: 90
// days from the change that moved them.
const notifyMovesUntil = "2027-03-06"

// notifyWrites is the detail of every notify action that writes the
// config file.
const notifyWrites = "It writes ~/.looprail/config.toml as looprail config set does, and stops with exit 2 on a file others can read or write, or a managed one."

// notifyMoved is the detail of an old notify spelling: what replaces it,
// and until when it works.
func notifyMoved(replacement string) string {
	return "Use " + replacement + " instead: this spelling still works, and does what it did, until " + notifyMovesUntil + "."
}

var exitsNotifyWrite = []exitCode{
	{0, "Done."},
	{1, "It could not write its switch."},
	{2, "An argument or a flag was missing or wrong, or the config file cannot be used."},
}

func init() {
	register(&node{
		name: "notify", group: "Setup", position: 80, usage: "on [events] | off | status | test",
		summary: "Turn notifications off or on, or see where they go", example: "looprail notify on needs-input,error",
		details: []string{
			"A run notifies when it needs a person, fails or ends: the desktop, on Linux over the freedesktop notification server, and the notify command when one is set. It is on by default.",
			"on and off turn them on or off, status says how they stand, and test sends a sample.",
			"looprail config set notify.detail true adds a question's or an error's first line, and looprail config set notify.command sets the command every run runs with sh -c per notification, the event as JSON on stdin.",
			"run --notify, --no-notify and --notify-command, LOOPRAIL_NOTIFY and LOOPRAIL_NOTIFY_COMMAND win over the config file.",
		},
		exits: []exitCode{{2, "No action, or one that is not one of them, was named."}},
	})
	register(&node{
		name: "on", parent: "notify", position: 10, usage: "[events]",
		summary: "Turn notifications on, for the default events or the ones named", example: "looprail notify on needs-input,error",
		details: []string{
			"Writes notify.enabled = true, with notify.events when events are named; with none, it takes notify.events away, so the default events notify.",
			notifyWrites,
			"It then says whether notifications are on, and names LOOPRAIL_NOTIFY when it keeps them off.",
		},
		arguments: []argument{{name: "events", complete: completeNotifyEvent, about: "Comma-separated event keys and the groups needs-input, error and done, with default, all and -key. The default events when left out."}},
		exits: []exitCode{
			{0, "Done."},
			{1, "It could not write its switch."},
			{2, "An event or a flag was wrong, or the config file cannot be used."},
		},
		run: notifyOnCmd,
	})
	register(&node{
		name: "off", parent: "notify", position: 20,
		summary: "Turn notifications off", example: "looprail notify off",
		details: []string{
			"Writes notify.enabled = false, so no run notifies the desktop or runs the notify command until notify on, run --notify or LOOPRAIL_NOTIFY turns them on.",
			notifyWrites,
		},
		exits: exitsNotifyWrite,
		run: notifyAction("notify off", 0, 0, nil, func(n *notifier, _ []string, _ bool) int {
			return n.write(func(e *userconfig.Editor) error { return e.Set("notify.enabled", false) }, n.printState)
		}),
	})
	register(&node{
		name: "status", parent: "notify", position: 30,
		summary: "Say whether notifications are on, and where they go", example: "looprail notify status --json",
		details: []string{
			"Prints whether they are on and which switch decided, the events, detail, the notification server, the notify command and its source, and the config file.",
			"It asks the notification server its name, which a run never does while notifications are off.",
		},
		exits: []exitCode{
			{0, "Done."},
			{1, "A setting could not be read."},
			{2, "An argument or a flag was wrong, or the config file cannot be used."},
		},
		output: outputOf[notifyStatus],
		flags:  func(fs *flag.FlagSet) { notifyStatusFlags(fs) },
		run: notifyAction("notify status", 0, 0, notifyStatusFlags, func(n *notifier, _ []string, asJSON bool) int {
			return n.status(asJSON)
		}),
	})
	register(&node{
		name: "test", parent: "notify", position: 40,
		summary: "Send a sample notification, and run the notify command once", example: "looprail notify test",
		details: []string{
			"Sends a sample notification to the desktop, and runs the notify command once with a sample event on stdin, as a run would.",
			"It says where the notification went, or why none was sent, and how the command ended.",
		},
		exits: []exitCode{
			{0, "Done."},
			{1, "It sent nothing with no notify command, or the notify command failed."},
			{2, "An argument or a flag was wrong, or the config file cannot be used."},
		},
		run: notifyAction("notify test", 0, 0, nil, func(n *notifier, _ []string, _ bool) int { return n.test() }),
	})

	// The old spellings, hidden, that config's keys replace.
	register(&node{
		name: "detail", parent: "notify", hidden: true, usage: "<on|off>", replacedBy: "config set",
		summary: "Add or take away a question's or an error's first line", example: "looprail notify detail on",
		details: []string{
			"Writes notify.detail, as looprail config set notify.detail true or false does.",
			notifyMoved("looprail config set notify.detail true|false"),
		},
		arguments: []argument{{name: "switch", required: true, choices: []string{"on", "off"}, complete: completeChoices, about: "on adds the first line, off takes it away."}},
		exits:     exitsNotifyWrite,
		run: notifyAction("notify detail", 1, 1, nil, func(n *notifier, args []string, _ bool) int {
			if args[0] != "on" && args[0] != "off" {
				return usageOf(n.errs, "notify detail")
			}
			return n.write(func(e *userconfig.Editor) error { return e.Set("notify.detail", args[0] == "on") }, func() int {
				n.out.Line("Notification detail is " + args[0] + ".")
				return 0
			})
		}),
	})
	register(&node{
		name: "command", parent: "notify", hidden: true, usage: "set <command> | clear | show",
		summary: "Set, clear or show the notify command", example: "looprail notify command show",
		details: []string{
			"Holds the old spellings of looprail config set, unset and get notify.command.",
			notifyMoved("looprail config set|unset|get notify.command"),
		},
		exits: []exitCode{{2, "No action, or one that is not one of them, was named."}},
	})
	register(&node{
		name: "set", parent: "notify command", hidden: true, usage: "<command>", replacedBy: "config set",
		summary: "Set the notify command", example: "looprail notify command set 'cat >> ~/notifications.jsonl'",
		details: []string{
			"Writes notify.command, which every run runs with sh -c per notification, the event as JSON on stdin.",
			notifyMoved("looprail config set notify.command <command>"),
		},
		arguments: []argument{{name: "command", required: true, complete: completeNone, about: "The command, for sh -c. It may not be empty."}},
		exits:     exitsNotifyWrite,
		run: notifyAction("notify command set", 1, 1, nil, func(n *notifier, args []string, _ bool) int {
			if strings.TrimSpace(args[0]) == "" {
				n.errs.Error("notify command set: the command is empty; use notify command clear to take it away")
				return 2
			}
			return n.write(func(e *userconfig.Editor) error { return e.Set("notify.command", args[0]) }, func() int {
				n.out.Line("The notify command is set.")
				return n.printCommandOverride()
			})
		}),
	})
	register(&node{
		name: "clear", parent: "notify command", hidden: true, replacedBy: "config unset",
		summary: "Take the notify command away", example: "looprail notify command clear",
		details: []string{
			"Takes notify.command out of the config file.",
			notifyMoved("looprail config unset notify.command"),
		},
		exits: exitsNotifyWrite,
		run: notifyAction("notify command clear", 0, 0, nil, func(n *notifier, _ []string, _ bool) int {
			return n.write(func(e *userconfig.Editor) error { return e.Unset("notify.command") }, func() int {
				n.out.Line("The notify command is cleared.")
				return n.printCommandOverride()
			})
		}),
	})
	register(&node{
		name: "show", parent: "notify command", hidden: true, replacedBy: "config get",
		summary: "Print the notify command and where it came from", example: "looprail notify command show --json",
		details: []string{
			"Prints the notify command and its source: LOOPRAIL_NOTIFY_COMMAND or the config file.",
			notifyMoved("looprail config get notify.command, or looprail config get --json notify.command"),
		},
		exits: []exitCode{
			{0, "Done."},
			{1, "A setting could not be read."},
			{2, "An argument or a flag was wrong, or the config file cannot be used."},
		},
		output: outputOf[notifyCommandShow],
		flags:  func(fs *flag.FlagSet) { notifyCommandShowFlags(fs) },
		run: notifyAction("notify command show", 0, 0, notifyCommandShowFlags, func(n *notifier, _ []string, asJSON bool) int {
			return n.showCommand(asJSON)
		}),
	})
}

// notifyStatusFlags registers the flags of notify status on fs.
func notifyStatusFlags(fs *flag.FlagSet) (asJSON *bool) {
	return fs.Bool("json", false, "print the status as JSON")
}

// notifyCommandShowFlags registers the flags of notify command show on fs.
func notifyCommandShowFlags(fs *flag.FlagSet) (asJSON *bool) {
	return fs.Bool("json", false, "print the command and its source as JSON")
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
		ui.New(stderr, os.Getenv).Warning(fmt.Sprintf("--notify: %v; the run notifies through the notify command only", err))
	default:
		ui.New(stderr, os.Getenv).Warning(fmt.Sprintf("--notify: %v; the run goes on without notifications", err))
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

// notifyCommandShow is what notify command show --json prints, until
// notifyMovesUntil.
type notifyCommandShow struct {
	Command string `json:"command"`
	// Source is where the command came from: LOOPRAIL_NOTIFY_COMMAND or
	// config, or empty with no command.
	Source string `json:"source"`
}

// usageOf prints the usage line of the command path names on errs, and is
// the exit code of a wrong invocation.
func usageOf(errs *ui.Out, path string) int {
	if n := commandNode(path); n != nil {
		errs.Usage(usageLine(n, stylesFor(io.Discard).faint))
	}
	return 2
}

// parseAction parses c's arguments with fs, the flags of the command path
// names, and wants from lo to hi positional arguments. On a wrong
// invocation it says what is wrong, and is false.
func parseAction(c *call, fs *flag.FlagSet, path string, lo, hi int) ([]string, bool) {
	pos, err := parseFlags(fs, c.args)
	if err != nil {
		return nil, false
	}
	if len(pos) < lo || len(pos) > hi {
		usageOf(ui.New(c.stderr, c.env.get), path)
		return nil, false
	}
	return pos, true
}

// notifyAction is the run function of the notify action path names: it
// parses its flags, which flags registers when it is not nil, and from lo
// to hi arguments, loads the config file and runs act.
func notifyAction(path string, lo, hi int, flags func(*flag.FlagSet) *bool, act func(n *notifier, args []string, asJSON bool) int) func(*call) int {
	return func(c *call) int {
		fs := newFlags(path, c.stderr)
		asJSON := new(bool)
		if flags != nil {
			asJSON = flags(fs)
		}
		pos, ok := parseAction(c, fs, path, lo, hi)
		if !ok {
			return 2
		}
		n, ok := newNotifier(c)
		if !ok {
			return 2
		}
		return act(n, pos, *asJSON)
	}
}

// notifyOnCmd turns notifications on, writing the events it names, or
// taking them away when it names none.
func notifyOnCmd(c *call) int {
	fs := newFlags("notify on", c.stderr)
	pos := c.args
	if !isEventList(fs, c.args) {
		var ok bool
		if pos, ok = parseAction(c, fs, "notify on", 0, 1); !ok {
			return 2
		}
	}
	n, ok := newNotifier(c)
	if !ok {
		return 2
	}
	list := strings.Join(pos, "")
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
}

// notifier is a notify action at work: its environment, the config file
// as last loaded or written, and its output.
type notifier struct {
	env            environ
	cfg            *userconfig.File
	stdout, stderr io.Writer
	// out draws on stdout, and errs on stderr.
	out, errs *ui.Out
}

// newNotifier loads the config file for c. It says why on stderr, and is
// false, when the file cannot be used.
func newNotifier(c *call) (*notifier, bool) {
	cfg, ok := c.env.settings(c.stderr)
	if !ok {
		return nil, false
	}
	return &notifier{env: c.env, cfg: cfg, stdout: c.stdout, stderr: c.stderr,
		out: ui.New(c.stdout, c.env.get), errs: ui.New(c.stderr, c.env.get)}, true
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
	n.errs.Error(err.Error())
	if errors.Is(err, notify.ErrUnknownEvent) {
		return 2
	}
	return 1
}

// showCommand prints the notify command and where it came from.
func (n *notifier) showCommand(asJSON bool) int {
	r, err := n.resolve()
	if err != nil {
		return n.failed(err)
	}
	if asJSON {
		return n.printJSON(notifyCommandShow{Command: r.Command, Source: string(r.CommandSwitch)})
	}
	n.out.Line(commandText(r))
	return 0
}

// printCommandOverride says when LOOPRAIL_NOTIFY_COMMAND wins over the
// command the config file now holds.
func (n *notifier) printCommandOverride() int {
	if r, err := n.resolve(); err == nil && r.CommandSwitch == notify.SwitchEnvCommand {
		n.out.Line(notify.EnvNotifyCommand + " is set, and wins over it.")
	}
	return 0
}

// commandText is the notify command and where it came from.
func commandText(r notify.Resolved) string {
	return "Command: " + commandValue(r)
}

// commandValue is the notify command and where it came from, or none.
func commandValue(r notify.Resolved) string {
	if r.Command == "" {
		return "none"
	}
	return fmt.Sprintf("%s (from %s)", r.Command, commandSource(r.CommandSwitch))
}

// commandSource names where the command came from, the config file by its
// path.
func commandSource(sw notify.Switch) string {
	if sw == notify.SwitchConfig {
		return userconfig.ShownPath
	}
	return string(sw)
}

func (n *notifier) printJSON(v any) int {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		n.errs.Error(err.Error())
		return 1
	}
	n.out.Line(string(b))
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
		n.out.Line(fmt.Sprintf("No notification was sent: %v.", desktopErr))
	} else {
		n.out.Line("Sent a notification to " + serverText(srv) + ".")
	}
	if r.Command == "" {
		if desktopErr != nil {
			return 1
		}
		return 0
	}
	if err := notify.RunTestCommand(r.Command); err != nil {
		n.out.Line(fmt.Sprintf("The notify command failed: %v.", err))
		return 1
	}
	n.out.Line("Ran the notify command: exit status 0.")
	return 0
}

// isEventList says whether args, the arguments of notify on, are an event
// list that starts with -key, such as -done.passed, which is no flag: a
// list that starts with -key starts from the default set.
func isEventList(fs *flag.FlagSet, args []string) bool {
	if len(args) != 1 {
		return false
	}
	name, _, _ := strings.Cut(strings.TrimLeft(args[0], "-"), "=")
	return strings.HasPrefix(args[0], "-") && !strings.HasPrefix(args[0], "--") &&
		name != "" && name != "h" && name != "help" && fs.Lookup(name) == nil
}

func (n *notifier) printState() int {
	r, err := n.resolve()
	if err != nil {
		n.out.Line(fmt.Sprintf("The setting is written, and %v.", err))
		return 0
	}
	n.out.Line(notifyStateLine(r))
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
		return n.printJSON(st)
	}
	events := strings.Join(st.Events, ", ")
	if events == "" {
		events = "none"
	}
	detail := "off"
	if st.Detail {
		detail = "on"
	}
	server := "none found: " + st.Problem
	if st.Server != nil {
		server = serverText(*st.Server)
	}
	n.out.Line(notifyStateLine(r))
	n.out.KeyValues(
		ui.KV{Key: "Switch", Value: notifySwitchText(r.Switch)},
		ui.KV{Key: "Events", Value: events},
		ui.KV{Key: "Detail", Value: detail},
		ui.KV{Key: "Server", Value: server},
		ui.KV{Key: "Command", Value: commandValue(r)},
		ui.KV{Key: "File", Value: userconfig.ShownPath},
	)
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
