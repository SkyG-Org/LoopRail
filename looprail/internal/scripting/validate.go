package scripting

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"go.starlark.net/resolve"
	"go.starlark.net/starlark"
	"go.starlark.net/syntax"
)

const entrypoint = "main"

// Validate parses, resolves and lints a script without executing it. It
// returns nil or an *Error of kind validation whose Diagnostics carry the line
// and column of each problem.
func Validate(name string, src []byte) error {
	if len(src) > MaxSourceBytes {
		return validationError(name, []Diagnostic{{
			Code: codeSourceTooLarge,
			Msg:  fmt.Sprintf("source is %d bytes, over the %d-byte limit", len(src), MaxSourceBytes),
		}})
	}

	file, err := (&syntax.FileOptions{}).Parse(name, src, 0)
	if err != nil {
		return validationError(name, []Diagnostic{syntaxDiagnostic(name, err)})
	}

	var diags []Diagnostic
	if err := resolve.File(file, noPredeclared, starlark.Universe.Has); err != nil {
		diags = append(diags, resolveDiagnostics(err)...)
	}
	diags = append(diags, lint(file)...)
	return validationError(name, diags)
}

func noPredeclared(string) bool { return false }

func validationError(name string, diags []Diagnostic) error {
	if len(diags) == 0 {
		return nil
	}
	sortDiagnostics(diags)
	return &Error{
		Kind:        KindValidation,
		Script:      name,
		Msg:         fmt.Sprintf("%d problem%s", len(diags), plural(len(diags))),
		Diagnostics: diags,
	}
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

func syntaxDiagnostic(name string, err error) Diagnostic {
	var se syntax.Error
	if errors.As(err, &se) {
		return Diagnostic{Pos: position(se.Pos), Code: codeSyntax, Msg: se.Msg}
	}
	return Diagnostic{Pos: Position{File: name}, Code: codeSyntax, Msg: err.Error()}
}

func resolveDiagnostics(err error) []Diagnostic {
	var list resolve.ErrorList
	if !errors.As(err, &list) {
		return []Diagnostic{{Code: codeResolve, Msg: err.Error()}}
	}
	diags := make([]Diagnostic, 0, len(list))
	for _, e := range list {
		diags = append(diags, Diagnostic{Pos: position(e.Pos), Code: resolveCode(e.Msg), Msg: e.Msg})
	}
	return diags
}

func resolveCode(msg string) string {
	if strings.HasPrefix(msg, "undefined:") {
		return codeUndefined
	}
	return codeResolve
}

func position(p syntax.Position) Position {
	return Position{File: p.Filename(), Line: int(p.Line), Col: int(p.Col)}
}

func sortDiagnostics(diags []Diagnostic) {
	sort.SliceStable(diags, func(i, j int) bool {
		a, b := diags[i], diags[j]
		if a.Pos.Line != b.Pos.Line {
			return a.Pos.Line < b.Pos.Line
		}
		if a.Pos.Col != b.Pos.Col {
			return a.Pos.Col < b.Pos.Col
		}
		if a.Code != b.Code {
			return a.Code < b.Code
		}
		return a.Msg < b.Msg
	})
}

func lint(f *syntax.File) []Diagnostic {
	var diags []Diagnostic
	syntax.Walk(f, func(n syntax.Node) bool {
		if n, ok := n.(*syntax.LoadStmt); ok {
			diags = append(diags, Diagnostic{
				Pos:  position(n.Load),
				Code: codeForbiddenLoad,
				Msg:  "load is not allowed: a script is one file",
			})
		}
		return true
	})
	return append(diags, entrypointDiagnostics(f)...)
}

func entrypointDiagnostics(f *syntax.File) []Diagnostic {
	var defs []*syntax.DefStmt
	for _, stmt := range f.Stmts {
		if d, ok := stmt.(*syntax.DefStmt); ok && d.Name.Name == entrypoint {
			defs = append(defs, d)
		}
	}
	switch len(defs) {
	case 0:
		return []Diagnostic{{
			Code: codeMissingEntry,
			Msg:  fmt.Sprintf("script must define def %s(input) at top level", entrypoint),
		}}
	case 1:
		if onePositionalParam(defs[0]) {
			return nil
		}
		return []Diagnostic{{
			Pos:  position(defs[0].Name.NamePos),
			Code: codeBadEntry,
			Msg:  fmt.Sprintf("entrypoint %s must take exactly one positional parameter", entrypoint),
		}}
	}
	return []Diagnostic{{
		Pos:  position(defs[1].Name.NamePos),
		Code: codeBadEntry,
		Msg:  fmt.Sprintf("entrypoint %s is defined %d times", entrypoint, len(defs)),
	}}
}

func onePositionalParam(d *syntax.DefStmt) bool {
	if len(d.Params) != 1 {
		return false
	}
	_, ok := d.Params[0].(*syntax.Ident)
	return ok
}
