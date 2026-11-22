package convert

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"

	"go.starlark.net/starlark"
	"go.starlark.net/starlarkstruct"
	"go.starlark.net/syntax"
)

func eval(t *testing.T, src string) starlark.Value {
	t.Helper()
	v, err := starlark.EvalOptions(&syntax.FileOptions{}, &starlark.Thread{Name: "test"}, "test.star", src, nil)
	if err != nil {
		t.Fatalf("eval %q: %v", src, err)
	}
	return v
}

func TestOutputRejects(t *testing.T) {
	dictWithIntKey := starlark.NewDict(1)
	if err := dictWithIntKey.SetKey(starlark.MakeInt(1), starlark.String("x")); err != nil {
		t.Fatal(err)
	}
	nestedBadKey := starlark.NewDict(1)
	if err := nestedBadKey.SetKey(starlark.String("d"), dictWithIntKey); err != nil {
		t.Fatal(err)
	}
	deep := starlark.NewList(nil)
	nest := deep
	for i := 0; i < 70; i++ {
		inner := starlark.NewList(nil)
		if err := nest.Append(inner); err != nil {
			t.Fatal(err)
		}
		nest = inner
	}
	selfContaining := starlark.NewList(nil)
	if err := selfContaining.Append(selfContaining); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name  string
		value starlark.Value
		path  string
		msg   string
	}{
		{"int dict key", dictWithIntKey, "$", "is not a string"},
		{"nested int dict key", nestedBadKey, "$.d", "is not a string"},
		{"bytes", starlark.Bytes("ab"), "$", "bytes cannot be written as JSON"},
		{"set", starlark.NewSet(0), "$", "set cannot be written as JSON"},
		{"function", eval(t, "lambda x: x"), "$", "function cannot be written as JSON"},
		{"nan", starlark.Float(math.NaN()), "$", "cannot be written as JSON"},
		{"inf", starlark.Float(math.Inf(-1)), "$", "cannot be written as JSON"},
		{"invalid utf8", starlark.String("\xff"), "$", "valid UTF-8"},
		{"depth", deep, "$[0][0][0]", "nested deeper than 64"},
		{"self containing", selfContaining, "$[0][0][0]", "nested deeper than 64"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Output(tc.value, 0, 64)
			if err == nil {
				t.Fatal("want an error")
			}
			var ce *Error
			if !errors.As(err, &ce) {
				t.Fatalf("error = %T, want *convert.Error", err)
			}
			if ce.Kind != KindData {
				t.Errorf("kind = %v, want data", ce.Kind)
			}
			if !strings.HasPrefix(ce.Path, tc.path) {
				t.Errorf("path = %q, want it to start with %q", ce.Path, tc.path)
			}
			if !strings.Contains(ce.Msg, tc.msg) {
				t.Errorf("msg = %q, want it to mention %q", ce.Msg, tc.msg)
			}
		})
	}
}

func TestOutputCoercesTupleAndStruct(t *testing.T) {
	out, err := Output(eval(t, "(1, 'two')"), 0, 64)
	if err != nil {
		t.Fatalf("tuple: %v", err)
	}
	if got, want := out.([]any), []any{int64(1), "two"}; len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("tuple = %#v, want %#v", out, want)
	}

	structValue := starlarkstruct.FromStringDict(starlarkstruct.Default, starlark.StringDict{
		"a": starlark.MakeInt(1),
		"b": starlark.String("two"),
	})
	out, err = Output(structValue, 0, 64)
	if err != nil {
		t.Fatalf("struct: %v", err)
	}
	if got, ok := out.(map[string]any); !ok || got["a"] != int64(1) || got["b"] != "two" {
		t.Errorf("struct = %#v, want a map with a=1 b=two", out)
	}
}

func TestOutputBigInt(t *testing.T) {
	out, err := Output(eval(t, "18446744073709551617"), 0, 64)
	if err != nil {
		t.Fatal(err)
	}
	enc, err := json.Marshal(out)
	if err != nil {
		t.Fatalf("marshal %T: %v", out, err)
	}
	if string(enc) != "18446744073709551617" {
		t.Errorf("marshalled = %s, want the exact integer", enc)
	}
}

func TestOutputCapIsExact(t *testing.T) {
	sources := []string{
		"None",
		"True",
		"[1, 2, 3]",
		"[]",
		"{\"a\": 1, \"b\": [True, None]}",
		"'quote \" backslash \\\\ newline \\n tab \\t'",
		"'héllo ☃'",
		"1.5",
		"9007199254740993",
		"18446744073709551617",
	}
	for _, src := range sources {
		t.Run(src, func(t *testing.T) {
			v := eval(t, src)
			out, err := Output(v, 0, 64)
			if err != nil {
				t.Fatal(err)
			}
			enc, err := json.Marshal(out)
			if err != nil {
				t.Fatal(err)
			}
			size := len(enc)

			if _, err := Output(v, size, 64); err != nil {
				t.Errorf("cap %d (exact size): %v", size, err)
			}
			_, err = Output(v, size-1, 64)
			if err == nil {
				t.Fatalf("cap %d (one byte short) succeeded, want a limit error", size-1)
			}
			var ce *Error
			if !errors.As(err, &ce) || ce.Kind != KindLimit || ce.Limit != "output" {
				t.Errorf("error = %v, want a KindLimit output error", err)
			}
		})
	}
}

func TestOutputCapTripsBeforeBuildingTheWholeValue(t *testing.T) {
	list := starlark.NewList(nil)
	for i := 0; i < 100_000; i++ {
		if err := list.Append(starlark.String("aaaaaaaaaaaaaaaa")); err != nil {
			t.Fatal(err)
		}
	}
	_, err := Output(list, 1024, 64)
	var ce *Error
	if !errors.As(err, &ce) || ce.Kind != KindLimit {
		t.Fatalf("error = %v, want a KindLimit error", err)
	}
	if ce.Limit != "output" {
		t.Errorf("limit = %q, want output", ce.Limit)
	}
}
