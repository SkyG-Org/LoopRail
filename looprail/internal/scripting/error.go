package scripting

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Kind is the category of an Error. Callers branch on it instead of parsing
// messages.
type Kind uint8

const (
	KindValidation Kind = iota + 1
	KindRuntime
	KindLimit
	KindCancelled
	KindData
)

var (
	ErrValidation = errors.New("scripting: validation")
	ErrRuntime    = errors.New("scripting: runtime")
	ErrLimit      = errors.New("scripting: limit")
	ErrCancelled  = errors.New("scripting: cancelled")
	ErrData       = errors.New("scripting: data")
)

func (k Kind) String() string {
	switch k {
	case KindValidation:
		return "validation"
	case KindRuntime:
		return "runtime"
	case KindLimit:
		return "limit"
	case KindCancelled:
		return "cancelled"
	case KindData:
		return "data"
	}
	return fmt.Sprintf("kind(%d)", uint8(k))
}

func (k Kind) sentinel() error {
	switch k {
	case KindValidation:
		return ErrValidation
	case KindRuntime:
		return ErrRuntime
	case KindLimit:
		return ErrLimit
	case KindCancelled:
		return ErrCancelled
	case KindData:
		return ErrData
	}
	return nil
}

// Position is a 1-based source location. The zero value means "not from
// source".
type Position struct {
	File string
	Line int
	Col  int
}

func (p Position) String() string {
	if p.Line == 0 {
		return ""
	}
	if p.Col == 0 {
		return fmt.Sprintf("%s:%d", p.File, p.Line)
	}
	return fmt.Sprintf("%s:%d:%d", p.File, p.Line, p.Col)
}

// Frame is one level of a runtime call stack, outermost first.
type Frame struct {
	Func string
	Pos  Position
}

// Diagnostic is one validation finding.
type Diagnostic struct {
	Pos  Position
	Code string
	Msg  string
}

const (
	codeSyntax         = "syntax"
	codeUndefined      = "undefined"
	codeResolve        = "resolve"
	codeForbiddenLoad  = "forbidden-load"
	codeMissingEntry   = "missing-entrypoint"
	codeBadEntry       = "bad-entrypoint"
	codeSourceTooLarge = "source-too-large"
)

// Error is the single concrete error type. Kind says which fields apply.
type Error struct {
	Kind        Kind
	Script      string
	Msg         string
	Pos         Position
	Frames      []Frame
	Diagnostics []Diagnostic
	Limit       string
	Path        string
	Err         error
}

func (e *Error) message() string {
	if e.Msg != "" {
		return e.Msg
	}
	if e.Err != nil {
		return e.Err.Error()
	}
	return ""
}

func (e *Error) Error() string {
	var b strings.Builder
	if p := e.Pos.String(); p != "" {
		b.WriteString(p)
		b.WriteString(": ")
	} else if e.Script != "" {
		b.WriteString(e.Script)
		b.WriteString(": ")
	}
	b.WriteString(e.Kind.String())
	if e.Limit != "" {
		b.WriteString(" (")
		b.WriteString(e.Limit)
		b.WriteString(")")
	}
	if msg := e.message(); msg != "" {
		b.WriteString(": ")
		b.WriteString(msg)
	}
	return b.String()
}

func (e *Error) Unwrap() error { return e.Err }

func (e *Error) Is(target error) bool {
	return target != nil && target == e.Kind.sentinel()
}

// Backtrace renders the error with its call stack, for operators.
func (e *Error) Backtrace() string {
	if len(e.Frames) == 0 {
		return e.Error()
	}
	var b strings.Builder
	if p := e.Pos.String(); p != "" {
		b.WriteString(p)
		b.WriteString(": ")
	}
	b.WriteString(e.Kind.String())
	b.WriteString(" error\nTraceback (most recent call last):")
	for _, f := range e.Frames {
		b.WriteString("\n  ")
		b.WriteString(f.Pos.String())
		b.WriteString(": in ")
		b.WriteString(f.Func)
	}
	b.WriteString("\n")
	b.WriteString(e.message())
	return b.String()
}

type positionJSON struct {
	File   string `json:"file,omitempty"`
	Line   int    `json:"line"`
	Column int    `json:"column"`
}

type frameJSON struct {
	Func   string `json:"func"`
	File   string `json:"file,omitempty"`
	Line   int    `json:"line"`
	Column int    `json:"column"`
}

type diagnosticJSON struct {
	Code    string `json:"code"`
	File    string `json:"file,omitempty"`
	Line    int    `json:"line"`
	Column  int    `json:"column"`
	Message string `json:"message"`
}

func (e *Error) MarshalJSON() ([]byte, error) {
	out := struct {
		Kind        string           `json:"kind"`
		Script      string           `json:"script,omitempty"`
		Message     string           `json:"message"`
		Position    *positionJSON    `json:"position,omitempty"`
		Frames      []frameJSON      `json:"frames,omitempty"`
		Diagnostics []diagnosticJSON `json:"diagnostics,omitempty"`
		Limit       string           `json:"limit,omitempty"`
		Path        string           `json:"path,omitempty"`
	}{
		Kind:    e.Kind.String(),
		Script:  e.Script,
		Message: e.message(),
		Limit:   e.Limit,
		Path:    e.Path,
	}
	if e.Pos.Line != 0 {
		out.Position = &positionJSON{File: e.Pos.File, Line: e.Pos.Line, Column: e.Pos.Col}
	}
	for _, f := range e.Frames {
		out.Frames = append(out.Frames, frameJSON{Func: f.Func, File: f.Pos.File, Line: f.Pos.Line, Column: f.Pos.Col})
	}
	for _, d := range e.Diagnostics {
		out.Diagnostics = append(out.Diagnostics, diagnosticJSON{
			Code:    d.Code,
			File:    d.Pos.File,
			Line:    d.Pos.Line,
			Column:  d.Pos.Col,
			Message: d.Msg,
		})
	}
	return json.Marshal(out)
}
