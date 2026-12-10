package spec

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec/rules"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/tmpl"
)

// The conditions a wait step's until may hold (LRP-0041). Each has an LRP
// of its own, and a condition that is not implemented is no key of until.
const (
	UntilFile    = "file"
	UntilCommand = "command"
	UntilSignal  = "signal"
	UntilAPI     = "api"
)

// UntilConditions are the conditions until may hold.
var UntilConditions = []string{UntilFile, UntilCommand, UntilSignal, UntilAPI}

// When a file wait removes its file (LRP-0042): each time it starts to
// wait, each time it starts to wait again after an earlier pass, and once
// the file is there, before the step passes.
const (
	DeleteOnWaitStart = "on_wait_start"
	DeleteOnRetry     = "on_retry"
	DeleteOnSuccess   = "on_success"
)

// DeleteFileWhens are the values delete_file may hold.
var DeleteFileWhens = []string{DeleteOnWaitStart, DeleteOnRetry, DeleteOnSuccess}

// waitFileKeys are the fields of until.file's table.
var waitFileKeys = []string{"path", "delete_file"}

// WaitUntil is a wait step's until: the one condition it waits on. It
// decodes itself, so that what is wrong with it breaks the rules of
// LRP-0041 to LRP-0045 rather than the decoder's.
type WaitUntil struct {
	File *WaitFile `toml:"file"`
	// Command is until.command (LRP-0043): the shell commands the step runs
	// in order, as a shell step runs its run, each of which blocks until
	// what the step waits for has happened. It is not nil once until holds
	// the key, even when what it holds does not load.
	Command []string `toml:"command"`
	// Signal is until.signal (LRP-0044): a wait that only a signal from
	// outside the run ends.
	Signal *bool    `toml:"signal"`
	API    *WaitAPI `toml:"api"`

	// Commands are the commands, parsed, once the step is validated.
	Commands []tmpl.Template `toml:"-"`

	// notTable is the type until has when it is no table, unknown the keys
	// it holds that are no condition, sorted, and commandProblems what is
	// wrong with until.command, each keyed by the entry it is about, "" for
	// the list. signalType is the type until.signal has when it is no
	// boolean.
	notTable        string
	unknown         []string
	commandProblems []waitProblem
	signalType      string
}

// UnmarshalTOML decodes until, keeping what does not fit for validation.
func (u *WaitUntil) UnmarshalTOML(v any) error {
	m, ok := v.(map[string]any)
	if !ok {
		u.notTable = valueType(v)
		return nil
	}
	for _, k := range sortedKeys(m) {
		switch k {
		case UntilFile:
			u.File = &WaitFile{}
			u.File.decode(m[k])
		case UntilCommand:
			u.decodeCommand(m[k])
		case UntilSignal:
			b, ok := m[k].(bool)
			if !ok {
				u.signalType = valueType(m[k])
			}
			u.Signal = &b
		case UntilAPI:
			u.API = &WaitAPI{}
			u.API.decode(m[k])
		default:
			u.unknown = append(u.unknown, k)
		}
	}
	return nil
}

// decodeCommand decodes until.command, a list of commands that are not
// blank, as a shell step's run is.
func (u *WaitUntil) decodeCommand(v any) {
	u.Command = []string{}
	list, ok := v.([]any)
	if !ok {
		u.commandProblems = append(u.commandProblems, waitProblem{msg: "is " + valueType(v) + ", not a list; until.command is a list of commands, as run is, such as [\"sh ci-wait.sh\"]"})
		return
	}
	if len(list) == 0 {
		u.commandProblems = append(u.commandProblems, waitProblem{msg: "is empty; a wait on until.command needs at least one command"})
	}
	for i, x := range list {
		key := fmt.Sprintf("[%d]", i)
		s, ok := x.(string)
		switch {
		case !ok:
			u.commandProblems = append(u.commandProblems, waitProblem{key: key, msg: "is " + valueType(x) + ", not a string"})
		case strings.TrimSpace(s) == "":
			u.commandProblems = append(u.commandProblems, waitProblem{key: key, msg: "is blank; each entry is a command"})
		default:
			u.Command = append(u.Command, s)
		}
	}
	if len(u.commandProblems) > 0 {
		u.Command = []string{}
	}
}

// Condition is the condition until holds, as a run shows it, or "" when it
// holds none.
func (u *WaitUntil) Condition() string {
	switch {
	case u == nil:
		return ""
	case u.File != nil:
		return UntilFile
	case u.Command != nil:
		return UntilCommand
	case u.Signal != nil:
		return UntilSignal
	case u.API != nil:
		return UntilAPI
	}
	return ""
}

// conditions counts the conditions until holds.
func (u *WaitUntil) conditions() int {
	n := 0
	for _, set := range []bool{u.File != nil, u.Command != nil, u.Signal != nil, u.API != nil} {
		if set {
			n++
		}
	}
	return n
}

// WaitFile is until.file: the path whose file a step waits for, and when
// the step removes it. A string is the same as a table with path alone.
type WaitFile struct {
	Path       string   `toml:"path"`
	DeleteFile []string `toml:"delete_file"`

	// PathT is the path, parsed, once the file is validated.
	PathT tmpl.Template `toml:"-"`

	// table is set when until.file is a table, and problems holds what is
	// wrong with its shape, found as it decoded.
	table    bool
	problems []waitProblem
}

// waitProblem is what is wrong with the shape of a condition, found as it
// decoded: the key it is at, "" for the condition itself, the rule it
// breaks, nil for the condition's own rule, and the message.
type waitProblem struct {
	key  string
	rule *rules.Rule
	msg  string
}

func (f *WaitFile) decode(v any) {
	switch t := v.(type) {
	case string:
		f.Path = t
	case map[string]any:
		f.table = true
		for _, k := range sortedKeys(t) {
			switch k {
			case "path":
				s, ok := t[k].(string)
				if !ok {
					f.problems = append(f.problems, waitProblem{key: "path", msg: "is " + valueType(t[k]) + ", not a string"})
					continue
				}
				f.Path = s
			case "delete_file":
				f.decodeDelete(t[k])
			default:
				f.problems = append(f.problems, waitProblem{key: k, msg: fmt.Sprintf("%q is not a field of until.file; use %s", k, joinOr(waitFileKeys))})
			}
		}
	default:
		f.problems = append(f.problems, waitProblem{msg: "is " + valueType(v) + "; until.file is a path, or a table with path and delete_file"})
	}
}

func (f *WaitFile) decodeDelete(v any) {
	list, ok := v.([]any)
	if !ok {
		f.problems = append(f.problems, waitProblem{key: "delete_file", rule: ruleWaitDeleteFile, msg: "is " + valueType(v) + ", not a list; list any of " + joinOr(DeleteFileWhens)})
		return
	}
	f.DeleteFile = []string{}
	for i, x := range list {
		s, ok := x.(string)
		key := fmt.Sprintf("delete_file[%d]", i)
		switch {
		case !ok:
			f.problems = append(f.problems, waitProblem{key: key, rule: ruleWaitDeleteFile, msg: "is " + valueType(x) + ", not one of " + joinOr(DeleteFileWhens)})
		case !slices.Contains(DeleteFileWhens, s):
			f.problems = append(f.problems, waitProblem{key: key, rule: ruleWaitDeleteFile, msg: fmt.Sprintf("%q is not %s", s, joinOr(DeleteFileWhens))})
		case slices.Contains(f.DeleteFile, s):
			f.problems = append(f.problems, waitProblem{key: key, rule: ruleWaitDeleteFile, msg: fmt.Sprintf("%q is listed twice", s)})
		default:
			f.DeleteFile = append(f.DeleteFile, s)
		}
	}
}

// Deletes tells whether the file wait removes its file at when, one of
// DeleteFileWhens.
func (f *WaitFile) Deletes(when string) bool {
	return f != nil && slices.Contains(f.DeleteFile, when)
}

// valueType names the TOML type of a decoded value, as a message shows it.
func valueType(v any) string {
	switch v.(type) {
	case string:
		return "a string"
	case map[string]any:
		return "a table"
	case []any, []map[string]any:
		return "a list"
	case bool:
		return "a boolean"
	case int64:
		return "an integer"
	case float64:
		return "a float"
	}
	return "a date or time"
}

// waitUntil checks a wait step's until and the condition it holds, and
// that the step declares no outputs its condition does not set.
func (v *validator) waitUntil(s *Step) {
	field := s.Field + ".until"
	u := s.Until
	switch {
	case u == nil:
		v.add(field, ruleWaitUntil, "is required: a wait step waits until its condition holds, such as until = { file = \"done\" }")
		return
	case u.notTable != "":
		v.add(field, ruleWaitUntil, "is "+u.notTable+", not a table; until holds one condition: "+joinOr(UntilConditions))
		return
	}
	for _, k := range u.unknown {
		v.add(field+"."+tmpl.QuoteName(k), ruleWaitUntil, fmt.Sprintf("%q is not a condition; until holds one of %s", k, joinOr(UntilConditions)))
	}
	switch n := u.conditions(); {
	case n == 0 && len(u.unknown) == 0:
		v.add(field, ruleWaitUntil, "holds no condition; set one of "+joinOr(UntilConditions))
	case n > 1:
		v.add(field, ruleWaitUntil, fmt.Sprintf("holds %d conditions; a wait has exactly one", n))
	}
	if u.File != nil {
		v.waitFile(s, field+".file", u.File)
	}
	for _, p := range u.commandProblems {
		v.add(field+".command"+p.key, ruleWaitUntilCommand, p.msg)
	}
	if u.Signal != nil {
		v.waitSignal(field+".signal", u)
	}
	if u.API != nil {
		v.waitAPI(field+".api", u.API)
	}
	if c := u.Condition(); s.Outputs != nil && (c == UntilFile || c == UntilSignal) {
		v.add(s.Field+".outputs", ruleWaitOutputs, "a wait on until."+c+" sets no outputs, so it declares none")
	}
}

func (v *validator) waitSignal(field string, u *WaitUntil) {
	switch {
	case u.signalType != "":
		v.add(field, ruleWaitUntilSignal, "is "+u.signalType+", not true; until.signal is true, for a wait that only a signal from outside the run ends")
	case !*u.Signal:
		v.add(field, ruleWaitUntilSignal, "is false; a wait with no signal sets another condition, such as file")
	}
}

func (v *validator) waitFile(s *Step, field string, f *WaitFile) {
	for _, p := range f.problems {
		at := field
		if p.key != "" {
			at += "." + p.key
		}
		v.add(at, cmp.Or(p.rule, ruleWaitUntilFile), p.msg)
	}
	if strings.TrimSpace(f.Path) != "" || slices.ContainsFunc(f.problems, func(p waitProblem) bool { return p.key == "path" || p.key == "" }) {
		return
	}
	if f.table {
		v.add(field+".path", ruleWaitUntilFile, "is required, and must not be blank")
		return
	}
	v.add(field, ruleWaitUntilFile, "is blank; until.file is the path of the file to wait for")
}

// waitRefs parses the path of a file wait, a template rendered as plain
// text, the commands of a command wait, under the shell quoting rules as a
// shell step's run is, and the request fields of an api wait.
func (v *validator) waitRefs(sc scope, s *Step) {
	if s.Until.Command != nil {
		s.Until.Commands = v.commands(sc, s.Field+".until.command", s.Until.Command)
	}
	if s.Until.API != nil {
		v.waitAPIRefs(sc, s, s.Until.API)
	}
	f := s.Until.File
	if f == nil {
		return
	}
	field := s.Field + ".until.file"
	if f.table {
		field += ".path"
	}
	f.PathT = v.template(sc, field, f.Path)
}
