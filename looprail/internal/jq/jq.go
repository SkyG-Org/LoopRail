// Package jq compiles and runs the jq filters of script steps on the builtin
// runtime jq, in-process through gojq.
//
// A filter is a function of its input alone. It compiles with no environment
// and no module loader, so env, $ENV, input, inputs, import and include are
// unavailable, and the functions that read the clock, the machine's time zone
// or the input's file name are refused: Refused lists them. So is strptime
// with %Z, or %+, which holds it, in its format, as %Z reads a zone's name by
// the machine's time zone. Compile refuses what it can see in the filter; a
// refused function the filter reaches anyway, or a format it computes, fails
// when it runs.
//
// It imports nothing of looprail.
package jq

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/itchyny/gojq"
)

// Refused lists the functions a filter may not call, as name/arity, beside
// the variable $ENV, which it may not use.
var Refused = []string{"env/0", "input_filename/0", "now/0", "localtime/0", "strflocaltime/1"}

// builtinStrptime is the name refusedDefs gives the builtin strptime/1, for
// its own strptime to call once the format passed. A filter may not name it.
const builtinStrptime = "_looprail_builtin_strptime"

// refusedDefs shadows each refused function, in the scope of the filter's own
// functions, with one that fails, so a call Compile cannot see still fails,
// and strptime/1 with one that fails on a format that reads a zone's name.
// The builtins that call them, such as fromdate, keep their own.
var refusedDefs = func() string {
	var b strings.Builder
	for _, f := range Refused {
		name, arity, _ := strings.Cut(f, "/")
		b.WriteString("def " + name)
		if arity == "1" {
			b.WriteString("(f)")
		}
		fmt.Fprintf(&b, ": error(%q); ", refusal(f))
	}
	// gsub drops each %%, a literal %, so a % left starts a directive.
	fmt.Fprintf(&b, "def %s(f): strptime(f); ", builtinStrptime)
	fmt.Fprintf(&b, `def strptime(f): f as $f | if ($f | type) != "string" then %s($f) `, builtinStrptime)
	fmt.Fprintf(&b, `else ($f | gsub("%%%%"; "")) as $d | if ($d | test("%%Z")) then error(%q) elif ($d | test("%%\\+")) then error(%q) else %s($f) end end; `,
		zoneRefusal("%Z"), zoneRefusal("%+"), builtinStrptime)
	return b.String() + "."
}()

func refusal(f string) string {
	return f + " is refused: a filter is a function of its input alone"
}

// zoneRefusal is the refusal of strptime with the directive d in its format.
func zoneRefusal(d string) string {
	if d == "%+" {
		d = "%+, which holds %Z,"
	}
	return "strptime with " + d + " is refused: a filter is a function of its input alone"
}

// zoneDirective is the directive of a strptime format that reads a zone's
// name, %Z or %+, "" when it has none.
func zoneDirective(format string) string {
	for i := 0; i < len(format)-1; i++ {
		if format[i] != '%' {
			continue
		}
		i++
		switch format[i] {
		case 'Z':
			return "%Z"
		case '+':
			return "%+"
		}
	}
	return ""
}

// literal is the string q is when it is a string literal alone, and whether
// it is.
func literal(q *gojq.Query) (string, bool) {
	if q == nil || q.Left != nil || q.Right != nil || len(q.FuncDefs) > 0 || q.Term == nil {
		return "", false
	}
	t := q.Term
	if t.Type != gojq.TermTypeString || t.Str == nil || t.Str.Queries != nil || t.Format != "" || len(t.SuffixList) > 0 {
		return "", false
	}
	return t.Str.Str, true
}

// Filter is a compiled filter.
type Filter struct {
	code *gojq.Code
}

// Error is a filter that does not compile. Line and Col, from 1, say where,
// and are 0 when the problem has no place in the text.
type Error struct {
	Line, Col int
	Msg       string
}

func (e *Error) Error() string {
	if e.Line == 0 {
		return e.Msg
	}
	return fmt.Sprintf("line %d, column %d: %s", e.Line, e.Col, e.Msg)
}

// Compile parses and compiles a filter, and fails with an *Error when it
// does not parse, uses a module or reaches what is unavailable.
func Compile(text string) (*Filter, error) {
	q, err := gojq.Parse(text)
	if err != nil {
		return nil, parseError(text, err)
	}
	if len(q.Imports) > 0 {
		return nil, &Error{Msg: "import and include are unavailable: a filter uses no module"}
	}
	if problem := refused(q); problem != "" {
		return nil, &Error{Msg: problem}
	}
	defs, err := gojq.Parse(refusedDefs)
	if err != nil {
		return nil, err
	}
	q.FuncDefs = append(defs.FuncDefs, q.FuncDefs...)
	code, err := gojq.Compile(q)
	if err != nil {
		return nil, &Error{Msg: err.Error()}
	}
	return &Filter{code: code}, nil
}

// parseError places a parse error at the start of the token it stopped on,
// or at the end of the text.
func parseError(text string, err error) error {
	var pe *gojq.ParseError
	if !errors.As(err, &pe) {
		return &Error{Msg: err.Error()}
	}
	at := min(max(pe.Offset-len(pe.Token), 0), len(text))
	if pe.Token == "" {
		at = len(text)
	}
	before := text[:at]
	line := strings.Count(before, "\n") + 1
	col := utf8.RuneCountInString(before[strings.LastIndexByte(before, '\n')+1:]) + 1
	return &Error{Line: line, Col: col, Msg: pe.Error()}
}

// refused says which refused function or variable the filter uses, or the
// format of strptime it gives that reads a zone's name, "" when it uses
// none. A function the filter defines itself, by the same name and
// arity anywhere in it, is its own.
func refused(q *gojq.Query) string {
	defined := map[string]bool{}
	var used, formats []string
	walk(reflect.ValueOf(q), func(v any) {
		switch n := v.(type) {
		case *gojq.FuncDef:
			defined[n.Name+"/"+strconv.Itoa(len(n.Args))] = true
			for _, arg := range n.Args {
				defined[strings.TrimPrefix(arg, "$")+"/0"] = true
			}
		case *gojq.Func:
			if n.Name == "$ENV" {
				used = append(used, n.Name)
			} else {
				used = append(used, n.Name+"/"+strconv.Itoa(len(n.Args)))
			}
			if format, ok := "", n.Name == "strptime" && len(n.Args) == 1; ok {
				if format, ok = literal(n.Args[0]); ok {
					formats = append(formats, format)
				}
			}
		case *gojq.ObjectKeyVal:
			if n.Key == "$ENV" { // {$ENV}
				used = append(used, n.Key)
			}
		}
	})
	for _, f := range used {
		if f == "$ENV" {
			return "$ENV is unavailable: a filter is a function of its input alone"
		}
		if !defined[f] && slices.Contains(Refused, f) {
			return refusal(f)
		}
		if !defined[f] && f == builtinStrptime+"/1" {
			return "function not defined: " + builtinStrptime + "/1"
		}
	}
	if defined["strptime/1"] {
		return ""
	}
	for _, format := range formats {
		if d := zoneDirective(format); d != "" {
			return zoneRefusal(d)
		}
	}
	return ""
}

// walk calls visit with each pointer to a struct reachable from v, as the
// parsed filter holds its nodes.
func walk(v reflect.Value, visit func(any)) {
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() {
			return
		}
		if v.Elem().Kind() == reflect.Struct {
			visit(v.Interface())
		}
		walk(v.Elem(), visit)
	case reflect.Struct:
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() {
				walk(v.Field(i), visit)
			}
		}
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			walk(v.Index(i), visit)
		}
	case reflect.Interface:
		walk(v.Elem(), visit)
	}
}

// CountError is a filter that gave other than one value.
type CountError struct {
	N int
}

func (e *CountError) Error() string {
	if e.N == 0 {
		return "gave none; a filter gives one value, the step's result"
	}
	return fmt.Sprintf("gave %d values where 1 is needed", e.N)
}

// Run runs the filter on input, one JSON value, until it ends or ctx does,
// and gives the one value it emits, as JSON. A filter that emits none or
// more than one fails with a *CountError, and one that fails with its error.
func (f *Filter) Run(ctx context.Context, input []byte) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(input))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, fmt.Errorf("input: %w", err)
	}
	iter := f.code.RunWithContext(ctx, numbers(v))
	var out any
	n := 0
	for {
		got, ok := iter.Next()
		if !ok {
			break
		}
		if err, ok := got.(error); ok {
			var halt *gojq.HaltError
			if errors.As(err, &halt) && halt.Value() == nil {
				break
			}
			return nil, err
		}
		n++
		out = got
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if n != 1 {
		return nil, &CountError{N: n}
	}
	return gojq.Marshal(out)
}

// numbers turns each json.Number in v into a number gojq computes with: an
// int, a *big.Int when it is a whole number too big for one, or a float64.
func numbers(v any) any {
	switch v := v.(type) {
	case json.Number:
		if i, err := strconv.Atoi(v.String()); err == nil {
			return i
		}
		if b, ok := new(big.Int).SetString(v.String(), 10); ok {
			return b
		}
		f, _ := v.Float64()
		return f
	case []any:
		for i, e := range v {
			v[i] = numbers(e)
		}
	case map[string]any:
		for k, e := range v {
			v[k] = numbers(e)
		}
	}
	return v
}
