package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/notify"
)

const notifyUsage = "looprail notify <on [events] | off | detail on|off | status [--json] | test>"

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
		s.WebURL = ""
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
	if err := notify.BusAvailable(); errors.Is(err, notify.ErrNoBus) {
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
}

// notifyCmd turns desktop notifications on or off, sets detail, says how
// they stand, or sends a sample.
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
	if len(pos) == 0 || *asJSON && pos[0] != "status" {
		return usage()
	}
	switch sub, rest := pos[0], pos[1:]; {
	case sub == "on" && len(rest) <= 1:
		list := strings.Join(rest, "")
		if err := notify.SetOn(true, list); err != nil {
			return notifyFailed(stderr, err)
		}
		return printNotifyState(stdout)
	case sub == "off" && len(rest) == 0:
		if err := notify.SetOn(false, ""); err != nil {
			return notifyFailed(stderr, err)
		}
		return printNotifyState(stdout)
	case sub == "detail" && len(rest) == 1 && (rest[0] == "on" || rest[0] == "off"):
		if err := notify.SetDetail(rest[0] == "on"); err != nil {
			return notifyFailed(stderr, err)
		}
		fmt.Fprintf(stdout, "Notification detail is %s.\n", rest[0])
		return 0
	case sub == "status" && len(rest) == 0:
		return notifyStatusCmd(stdout, stderr, *asJSON)
	case sub == "test" && len(rest) == 0:
		r, err := notify.Resolve(notify.Flags{})
		if err != nil {
			return notifyFailed(stderr, err)
		}
		srv, err := notify.SendTest(r.Settings)
		if err != nil {
			fmt.Fprintf(stdout, "No notification was sent: %v.\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "Sent a notification to %s.\n", serverText(srv))
		return 0
	}
	return usage()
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
	st := notifyStatus{On: r.On(), Switch: string(r.Switch), Events: r.Events, Detail: r.Detail, Supported: notify.Supported}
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
		b, err := json.MarshalIndent(st, "", "  ")
		if err != nil {
			fmt.Fprintf(stderr, "looprail: %v\n", err)
			return 1
		}
		fmt.Fprintln(stdout, string(b))
		return 0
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
