package spec

import (
	"fmt"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec/tmpl"
)

// The conditions a wait step's until may hold (LRP-0041). Each has an LRP
// of its own, and a condition that is not implemented is no key of until.
const (
	UntilFile   = "file"
	UntilSignal = "signal"
)

// UntilConditions are the conditions until may hold.
var UntilConditions = []string{UntilFile, UntilSignal}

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
// LRP-0041, LRP-0042 and LRP-0044 rather than the decoder's.
type WaitUntil struct {
	File   *WaitFile `toml:"file"`
	Signal *bool     `toml:"signal"`

	// notTable is the type until has when it is no table, and unknown the
	// keys it holds that are no condition, sorted. signalType is the type
	// until.signal has when it is no boolean.
	notTable   string
	unknown    []string
	signalType string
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
		case UntilSignal:
			b, ok := m[k].(bool)
			if !ok {
				u.signalType = valueType(m[k])
			}
			u.Signal = &b
		default:
			u.unknown = append(u.unknown, k)
		}
	}
	return nil
}

// Condition is the condition until holds, as a run shows it, or "" when it
// holds none.
func (u *WaitUntil) Condition() string {
	switch {
	case u == nil:
		return ""
	case u.File != nil:
		return UntilFile
	case u.Signal != nil:
		return UntilSignal
	}
	return ""
}

// conditions counts the conditions until holds.
func (u *WaitUntil) conditions() int {
	n := 0
	if u.File != nil {
		n++
	}
	if u.Signal != nil {
		n++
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

type waitProblem struct {
	key  string
	rule bool // true for wait-delete-file, false for wait-until-file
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
		f.problems = append(f.problems, waitProblem{key: "delete_file", rule: true, msg: "is " + valueType(v) + ", not a list; list any of " + joinOr(DeleteFileWhens)})
		return
	}
	f.DeleteFile = []string{}
	for i, x := range list {
		s, ok := x.(string)
		key := fmt.Sprintf("delete_file[%d]", i)
		switch {
		case !ok:
			f.problems = append(f.problems, waitProblem{key: key, rule: true, msg: "is " + valueType(x) + ", not one of " + joinOr(DeleteFileWhens)})
		case !slices.Contains(DeleteFileWhens, s):
			f.problems = append(f.problems, waitProblem{key: key, rule: true, msg: fmt.Sprintf("%q is not %s", s, joinOr(DeleteFileWhens))})
		case slices.Contains(f.DeleteFile, s):
			f.problems = append(f.problems, waitProblem{key: key, rule: true, msg: fmt.Sprintf("%q is listed twice", s)})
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
	if u.Signal != nil {
		v.waitSignal(field+".signal", u)
	}
	if c := u.Condition(); s.Outputs != nil && c != "" {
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
		if p.rule {
			v.add(at, ruleWaitDeleteFile, p.msg)
		} else {
			v.add(at, ruleWaitUntilFile, p.msg)
		}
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
// text.
func (v *validator) waitRefs(sc scope, s *Step) {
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
