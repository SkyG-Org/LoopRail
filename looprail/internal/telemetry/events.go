package telemetry

import (
	"encoding/json"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"time"
)

// Event is one of the five events telemetry sends.
type Event interface{ event() string }

// Via is how a run was driven.
type Via string

const (
	ViaMCP Via = "mcp"
	ViaTUI Via = "tui"
	ViaWeb Via = "web"
	ViaStd Via = "std"
)

// Mode says whether a run started fresh or continued a checkpoint.
type Mode string

const (
	ModeFresh    Mode = "fresh"
	ModeContinue Mode = "continue"
)

// Outcome is how a run ended.
type Outcome string

const (
	OutcomePassed      Outcome = "passed"
	OutcomeFailed      Outcome = "failed"
	OutcomeCancelled   Outcome = "cancelled"
	OutcomeInterrupted Outcome = "interrupted"
	OutcomeNotStarted  Outcome = "not_started"
)

// ErrorClass is the kind of an error. The message itself is never sent.
type ErrorClass string

const (
	ClassInvalidInvocation ErrorClass = "invalid_invocation"
	ClassInvalidFile       ErrorClass = "invalid_file"
	ClassStepFailed        ErrorClass = "step_failed"
	ClassMCPToolError      ErrorClass = "mcp_tool_error"
	ClassRunDirUnreadable  ErrorClass = "run_dir_unreadable"
	ClassPanic             ErrorClass = "panic"
	ClassOther             ErrorClass = "other"
)

// Scope is where install wrote its files.
type Scope string

const (
	ScopeProject Scope = "project"
	ScopeGlobal  Scope = "global"
)

func (v Via) valid() bool {
	return slices.Contains([]Via{ViaMCP, ViaTUI, ViaWeb, ViaStd}, v)
}

func (m Mode) valid() bool { return m == ModeFresh || m == ModeContinue }

func (o Outcome) valid() bool {
	return slices.Contains([]Outcome{OutcomePassed, OutcomeFailed, OutcomeCancelled, OutcomeInterrupted, OutcomeNotStarted}, o)
}

func (c ErrorClass) valid() bool {
	return slices.ContainsFunc(ErrorClasses(), func(i ErrorClassInfo) bool { return i.Class == c })
}

// ErrorClassInfo describes one error class for the docs.
type ErrorClassInfo struct {
	Class ErrorClass
	When  string
}

// ErrorClasses lists the classes an error event can carry.
func ErrorClasses() []ErrorClassInfo {
	return []ErrorClassInfo{
		{Class: ClassInvalidInvocation, When: "A command, flag, argument, --set or inputs were wrong, the looprail file could not be read, or run had no terminal for its UI."},
		{Class: ClassInvalidFile, When: "run or validate found a looprail file not valid, with each spec rule it breaks in rule."},
		{Class: ClassStepFailed, When: "A step failed the run, with its kind in kind."},
		{Class: ClassMCPToolError, When: "An MCP tool call failed, once per tool and session, with the tool in where."},
		{Class: ClassRunDirUnreadable, When: "runs status could not find or read a run folder."},
		{Class: ClassPanic, When: "A command panicked."},
		{Class: ClassOther, When: "Any other error, such as run's front end failing to start."},
	}
}

func (s Scope) valid() bool { return s == ScopeProject || s == ScopeGlobal }

type enum interface{ valid() bool }

// CommandEvent is sent when a command exits.
type CommandEvent struct {
	Command string `json:"command" desc:"The first word of the command's current name, such as run, validate or spec, even when an old name called it."`
	Exit    int    `json:"exit" desc:"Its exit code."`
	Ms      int64  `json:"ms" desc:"How long it ran, in milliseconds."`
	Page    string `json:"page,omitempty" desc:"The spec page it printed, only for spec."`
	Alias   string `json:"alias,omitempty" desc:"The old name it was called by, such as ask for runs ask, from the alias table, only when it was called by one."`
}

// RunEndEvent is sent when a top-level run ends.
type RunEndEvent struct {
	Via            Via            `json:"via" desc:"How the run was driven: mcp, tui, web or std."`
	Mode           Mode           `json:"mode" desc:"fresh, or continue for a run resumed from its checkpoint."`
	Outcome        Outcome        `json:"outcome" desc:"passed, failed, cancelled, interrupted or not_started."`
	Exit           int            `json:"exit" desc:"The run's exit code."`
	Ms             int64          `json:"ms" desc:"How long the run took, in milliseconds."`
	Steps          map[string]int `json:"steps,omitempty" desc:"How many steps of each kind the top-level file has."`
	FailedKind     string         `json:"failed_kind,omitempty" desc:"The kind of the step that failed the run, only when outcome is failed."`
	GateRejects    int            `json:"gate_rejects" desc:"How many times a gate rejected in this invocation, a gate that crashed not counting."`
	LoopsUsed      int            `json:"loops_used" desc:"How many on_fail loops ran in this invocation."`
	LoopsExhausted bool           `json:"loops_exhausted" desc:"Whether the run failed with a step that had used all its max_loops."`
	Questions      int            `json:"questions" desc:"How many questions a person answered."`
	WaitMs         int64          `json:"wait_ms" desc:"How long the run's wait steps waited on their condition, in milliseconds, summed over the steps: neither time a person was waited on nor time a step worked."`
	Nested         int            `json:"nested" desc:"How many looprail steps the top-level file has."`
	Harnesses      []string       `json:"harnesses,omitempty" desc:"The harnesses the file's agents start."`
}

// ErrorEvent is sent when something goes wrong that is worth counting.
type ErrorEvent struct {
	Class ErrorClass `json:"class" desc:"The kind of error, from a fixed list."`
	Where string     `json:"where" desc:"The command or MCP tool it happened in."`
	Rule  string     `json:"rule,omitempty" desc:"The spec rule ID, for invalid_file."`
	Kind  string     `json:"kind,omitempty" desc:"The step kind, for step_failed."`
}

// MCPEvent is sent when an MCP session ends, and every 10 minutes while it
// runs.
type MCPEvent struct {
	Client string         `json:"client" desc:"The client name from initialize, such as claude-code."`
	Calls  map[string]int `json:"calls,omitempty" desc:"How many times each tool was called."`
	Errors map[string]int `json:"errors,omitempty" desc:"How many calls of each tool failed."`
	Pages  map[string]int `json:"pages,omitempty" desc:"How many times each spec page was read."`
}

// InstallEvent is sent when looprail install ends.
type InstallEvent struct {
	Scope     Scope    `json:"scope" desc:"project or global."`
	Harnesses []string `json:"harnesses,omitempty" desc:"The harnesses install wrote files for, or found already right."`
	Failed    int      `json:"failed" desc:"How many files it failed to write."`
}

func (CommandEvent) event() string { return "command" }
func (RunEndEvent) event() string  { return "run_end" }
func (ErrorEvent) event() string   { return "error" }
func (MCPEvent) event() string     { return "mcp" }
func (InstallEvent) event() string { return "install" }

// EventInfo describes one event for the docs: its name, when it is sent,
// and its struct, whose fields carry json and desc tags.
type EventInfo struct {
	Name string
	When string
	Type reflect.Type
}

// Events lists the events telemetry sends.
func Events() []EventInfo {
	return []EventInfo{
		{Name: CommandEvent{}.event(), When: "A command exits.", Type: reflect.TypeFor[CommandEvent]()},
		{Name: RunEndEvent{}.event(), When: "A top-level run ends.", Type: reflect.TypeFor[RunEndEvent]()},
		{Name: ErrorEvent{}.event(), When: "Something goes wrong that is worth counting.", Type: reflect.TypeFor[ErrorEvent]()},
		{Name: MCPEvent{}.event(), When: "An MCP session ends, and every 10 minutes while it runs.", Type: reflect.TypeFor[MCPEvent]()},
		{Name: InstallEvent{}.event(), When: "looprail install ends.", Type: reflect.TypeFor[InstallEvent]()},
	}
}

func knownEvent(name string) bool {
	return slices.ContainsFunc(Events(), func(e EventInfo) bool { return e.Name == name })
}

const invalid = "invalid"

// clean is the last line of defence against content reaching an event: a
// string is a name the product defines, or it becomes "invalid". It allows
// "_" as well, which MCP tool names hold, and "<" and ">", which the one
// key every looprail's own MCP tool counts under, looprail_<file>, holds.
func clean(s string) string {
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || strings.ContainsRune("._/-_<>", r)) {
			return invalid
		}
	}
	if len(s) > 64 {
		return s[:64]
	}
	return s
}

// Envelope is the fields every event carries besides its own.
type Envelope struct {
	V       int    `json:"v" desc:"The event format's version, 1."`
	ID      string `json:"id" desc:"The install's random ID, from the id file."`
	At      string `json:"at" desc:"When the event was recorded, in UTC, to the second."`
	Version string `json:"version" desc:"The looprail release that recorded it."`
	OS      string `json:"os" desc:"The operating system, such as linux or darwin."`
	Arch    string `json:"arch" desc:"The processor architecture, such as amd64 or arm64."`
	Event   string `json:"event" desc:"The event's name."`
}

func encodeEvent(e Event, id, version string, now time.Time) ([]byte, error) {
	fields := eventFields(e)
	env := reflect.ValueOf(Envelope{
		V: 1, ID: id, At: now.UTC().Format(time.RFC3339), Version: version,
		OS: runtime.GOOS, Arch: runtime.GOARCH, Event: e.event(),
	})
	for i := range env.NumField() {
		name, _, _ := strings.Cut(env.Type().Field(i).Tag.Get("json"), ",")
		fields[name] = env.Field(i).Interface()
	}
	return json.Marshal(fields)
}

func eventFields(e Event) map[string]any {
	out := map[string]any{}
	v := reflect.ValueOf(e)
	if v.Kind() == reflect.Pointer {
		v = v.Elem()
	}
	t := v.Type()
	for i := range t.NumField() {
		name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
		if name == "" || name == "-" {
			continue
		}
		if val, ok := fieldValue(v.Field(i)); ok {
			out[name] = val
		}
	}
	return out
}

func fieldValue(f reflect.Value) (any, bool) {
	switch f.Kind() {
	case reflect.String:
		s := f.String()
		if en, ok := reflect.TypeAssert[enum](f); ok && s != "" && !en.valid() {
			s = invalid
		} else if !ok {
			s = clean(s)
		}
		return s, s != ""
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return f.Int(), true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return f.Uint(), true
	case reflect.Bool:
		return f.Bool(), true
	case reflect.Map:
		counts := map[string]int64{}
		iter := f.MapRange()
		for iter.Next() {
			k := clean(iter.Key().String())
			if k != "" {
				counts[k] += iter.Value().Int()
			}
		}
		return counts, len(counts) > 0
	case reflect.Slice:
		var items []string
		for i := range f.Len() {
			if s := clean(f.Index(i).String()); s != "" && !slices.Contains(items, s) {
				items = append(items, s)
			}
		}
		slices.Sort(items)
		return items, len(items) > 0
	}
	return nil, false
}
