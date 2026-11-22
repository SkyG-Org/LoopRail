package convert

import (
	"encoding/json"
	"errors"
	"math"
	"math/big"
	"reflect"
	"strings"
	"testing"

	"go.starlark.net/starlark"
)

func decode(t *testing.T, doc string) any {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(doc))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("%s: %v", doc, err)
	}
	return v
}

func canonical(t *testing.T, v any) any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal %T: %v", v, err)
	}
	return normalise(t, decode(t, string(b)))
}

func normalise(t *testing.T, v any) any {
	t.Helper()
	switch v := v.(type) {
	case json.Number:
		rat, ok := new(big.Rat).SetString(string(v))
		if !ok {
			t.Fatalf("%q is not a number", v)
		}
		return rat.RatString()
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = normalise(t, item)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, item := range v {
			out[k] = normalise(t, item)
		}
		return out
	}
	return v
}

func TestInputOutputRoundTrip(t *testing.T) {
	docs := []string{
		`null`,
		`true`,
		`false`,
		`0`,
		`-1`,
		`9007199254740993`,
		`18446744073709551617`,
		`-9223372036854775808`,
		`1.5`,
		`-0.25`,
		`1e21`,
		`"hello"`,
		`"quote \" and \\ and \n"`,
		`"héllo ☃"`,
		`[]`,
		`{}`,
		`[1, "two", null, true, 3.5]`,
		`{"a": 1, "b": [1, 2, {"c": "d"}], "e": {"f": null}}`,
	}
	for _, doc := range docs {
		t.Run(doc, func(t *testing.T) {
			in := decode(t, doc)
			sv, err := Input(in)
			if err != nil {
				t.Fatalf("Input(%s): %v", doc, err)
			}
			out, err := Output(sv, 0, 64)
			if err != nil {
				t.Fatalf("Output(%s): %v", doc, err)
			}
			if got, want := canonical(t, out), canonical(t, in); !reflect.DeepEqual(got, want) {
				t.Errorf("round trip = %#v, want %#v", got, want)
			}
		})
	}
}

func TestInputFreezes(t *testing.T) {
	sv, err := Input([]any{1, 2})
	if err != nil {
		t.Fatal(err)
	}
	list, ok := sv.(*starlark.List)
	if !ok {
		t.Fatalf("Input([]any) = %T, want a list", sv)
	}
	if err := list.Append(starlark.MakeInt(3)); err == nil {
		t.Fatal("appending to the converted list succeeded, want a frozen-list error")
	}
}

func TestInputRejects(t *testing.T) {
	type want struct {
		path string
		msg  string
	}
	cases := []struct {
		name  string
		value any
		want  want
	}{
		{"nan", math.NaN(), want{path: "$", msg: "not representable"}},
		{"inf", math.Inf(1), want{path: "$", msg: "not representable"}},
		{"nested nan", map[string]any{"a": []any{math.NaN()}}, want{path: "$.a[0]", msg: "not representable"}},
		{"float overflow", json.Number("1e400"), want{path: "$", msg: "out of range"}},
		{"float underflow", json.Number("1e-400"), want{path: "$", msg: "underflows"}},
		{"underflow nested", map[string]any{"x": json.Number("2e-324")}, want{path: "$.x", msg: "underflows"}},
		{"invalid utf8", map[string]any{"k": "\xff"}, want{path: "$.k", msg: "valid UTF-8"}},
		{"struct", struct{ A int }{1}, want{path: "$", msg: "not JSON-shaped"}},
		{"odd key path", map[string]any{"a b": []any{struct{}{}}}, want{path: `$["a b"][0]`, msg: "not JSON-shaped"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Input(tc.value)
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
			if ce.Path != tc.want.path {
				t.Errorf("path = %q, want %q", ce.Path, tc.want.path)
			}
			if !strings.Contains(ce.Msg, tc.want.msg) {
				t.Errorf("msg = %q, want it to mention %q", ce.Msg, tc.want.msg)
			}
		})
	}
}

func TestInputSortsDictKeys(t *testing.T) {
	sv, err := Input(map[string]any{"b": 1, "a": 2, "c": 3})
	if err != nil {
		t.Fatal(err)
	}
	dict, ok := sv.(*starlark.Dict)
	if !ok {
		t.Fatalf("Input(map) = %T, want a dict", sv)
	}
	var keys []string
	for _, k := range dict.Keys() {
		keys = append(keys, string(k.(starlark.String)))
	}
	if !reflect.DeepEqual(keys, []string{"a", "b", "c"}) {
		t.Errorf("dict order = %v, want sorted", keys)
	}
}
