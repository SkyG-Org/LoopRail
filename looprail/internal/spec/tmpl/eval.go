package tmpl

import (
	"encoding/json"
	"fmt"
)

// none is the value of a reference that has no value. It equals only itself.
type none struct{}

// Eval evaluates a when expression and returns true or false.
func Eval(e Expr, r Resolver) (bool, error) {
	v, err := eval(e, r)
	if err != nil {
		return false, err
	}
	b, ok := v.(bool)
	if !ok {
		return false, fmt.Errorf("the expression is not true or false")
	}
	return b, nil
}

func eval(e Expr, r Resolver) (any, error) {
	switch e := e.(type) {
	case Lit:
		return e.Value, nil
	case RefExpr:
		v, ok, err := r.Resolve(e.Ref)
		if err != nil || !ok {
			return none{}, err
		}
		return v, nil
	case Not:
		b, err := evalBool(e.X, r, "!")
		return !b, err
	case Binary:
		return evalBinary(e, r)
	}
	return nil, fmt.Errorf("unknown expression %T", e)
}

func evalBool(e Expr, r Resolver, op string) (bool, error) {
	v, err := eval(e, r)
	if err != nil {
		return false, err
	}
	b, ok := v.(bool)
	if !ok {
		return false, fmt.Errorf("%s needs true or false, not %s", op, describe(v))
	}
	return b, nil
}

func evalBinary(e Binary, r Resolver) (any, error) {
	switch e.Op {
	case "&&", "||":
		l, err := evalBool(e.L, r, e.Op)
		if err != nil {
			return nil, err
		}
		if l == (e.Op == "||") {
			return l, nil
		}
		return evalBool(e.R, r, e.Op)
	}
	l, err := eval(e.L, r)
	if err != nil {
		return nil, err
	}
	rv, err := eval(e.R, r)
	if err != nil {
		return nil, err
	}
	return Equal(l, rv) == (e.Op == "=="), nil
}

// Equal compares two values. Numbers compare by value, whatever their Go
// type, and values of different kinds are not equal.
func Equal(a, b any) bool {
	if fa, ok := number(a); ok {
		fb, ok := number(b)
		return ok && fa == fb
	}
	switch a := a.(type) {
	case string:
		b, ok := b.(string)
		return ok && a == b
	case bool:
		b, ok := b.(bool)
		return ok && a == b
	case none:
		_, ok := b.(none)
		return ok
	}
	return false
}

func number(v any) (float64, bool) {
	switch v := v.(type) {
	case int64:
		return float64(v), true
	case int:
		return float64(v), true
	case float64:
		return v, true
	case json.Number:
		f, err := v.Float64()
		return f, err == nil
	}
	return 0, false
}

func describe(v any) string {
	if _, ok := v.(none); ok {
		return "a reference with no value"
	}
	return fmt.Sprintf("%v", v)
}
