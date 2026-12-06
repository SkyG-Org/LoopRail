package schema

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func decode(t *testing.T, text string) any {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

// The value table of LRP-0031's "Rules and their messages": each row has the
// exact message, at the top of a value and at a nested place.
func TestValueMessages(t *testing.T) {
	tests := []struct {
		name   string
		schema M
		value  string
		want   string
	}{
		{"type string", M{"type": "string"}, `3`, `3 is not a string`},
		{"type integer", M{"type": "integer"}, `2.5`, `2.5 is not a whole number`},
		{"type integer of a string", M{"type": "integer"}, `"abc"`, `"abc" is not a whole number`},
		{"type number", M{"type": "number"}, `"x"`, `"x" is not a number`},
		{"type boolean", M{"type": "boolean"}, `1`, `1 is not true or false`},
		{"type array", M{"type": "array"}, `{}`, `{} is not an array`},
		{"type object", M{"type": "object"}, `[1]`, `[1] is not an object`},
		{"type list", M{"type": L{"string", "integer"}}, `true`, `true is not a string or a whole number`},
		{"enum", M{"enum": L{"fast", "full"}}, `"slow"`, `"slow" is not one of "fast", "full"`},
		{"enum of numbers", M{"enum": L{int64(1), 2.5}}, `3`, `3 is not one of 1, 2.5`},
		{"const", M{"const": "a"}, `"b"`, `"b" is not "a"`},
		{"const object", M{"const": M{"a": int64(1)}}, `{"a":2}`, `{"a":2} is not {"a":1}`},
		{"minLength", M{"minLength": int64(2)}, `"a"`, `"a" is 1 characters, below minLength 2`},
		{"maxLength", M{"maxLength": int64(2)}, `"héé!"`, `"héé!" is 4 characters, above maxLength 2`},
		{"pattern", M{"pattern": "^[a-z]+$"}, `"A1"`, `"A1" does not match pattern "^[a-z]+$"`},
		{"minimum", M{"minimum": int64(1)}, `0`, `0 is below minimum 1`},
		{"maximum", M{"maximum": int64(1)}, `2`, `2 is above maximum 1`},
		{"maximum float", M{"maximum": 1.5}, `1.75`, `1.75 is above maximum 1.5`},
		{"exclusiveMinimum", M{"exclusiveMinimum": int64(1)}, `1`, `1 is not above 1`},
		{"exclusiveMaximum", M{"exclusiveMaximum": int64(1)}, `1`, `1 is not below 1`},
		{"multipleOf", M{"multipleOf": int64(3)}, `10`, `10 is not a multiple of 3`},
		{"multipleOf float", M{"multipleOf": 0.1}, `0.25`, `0.25 is not a multiple of 0.1`},
		{"minItems", M{"minItems": int64(2)}, `[1]`, `has 1 items, below minItems 2`},
		{"maxItems", M{"maxItems": int64(1)}, `[1,2]`, `has 2 items, above maxItems 1`},
		{"uniqueItems", M{"uniqueItems": true}, `[1,"a",1]`, `items 0 and 2 are equal`},
		{"contains", M{"contains": M{"type": "string"}}, `[1,2]`, `has no item that matches contains`},
		{"minContains", M{"contains": M{"type": "string"}, "minContains": int64(2)}, `["a",1]`, `has 1 items that match contains, below minContains 2`},
		{"maxContains", M{"contains": M{"type": "string"}, "maxContains": int64(1)}, `["a","b"]`, `has 2 items that match contains, above maxContains 1`},
		{"required", M{"required": L{"a", "b"}}, `{"a":1}`, `has no b`},
		{"dependentRequired", M{"dependentRequired": M{"a": L{"b"}}}, `{"a":1}`, `has no b`},
		{"additionalProperties", M{"properties": M{"a": M{}}, "additionalProperties": false}, `{"a":1,"z":2}`, `has z, which the schema does not allow`},
		{"unevaluatedProperties", M{"properties": M{"a": M{}}, "unevaluatedProperties": false}, `{"a":1,"z":2}`, `has z, which the schema does not allow`},
		{"minProperties", M{"minProperties": int64(2)}, `{"a":1}`, `has 1 properties, below minProperties 2`},
		{"maxProperties", M{"maxProperties": int64(1)}, `{"a":1,"b":2}`, `has 2 properties, above maxProperties 1`},
		{"allOf", M{"allOf": L{M{"type": "string"}, M{"minLength": int64(3)}}}, `"ab"`, `"ab" is 2 characters, below minLength 3`},
		{"anyOf", M{"anyOf": L{M{"type": "string"}, M{"type": "integer"}}}, `true`, `matches none of anyOf`},
		{"oneOf none", M{"oneOf": L{M{"type": "string"}, M{"type": "integer"}}}, `true`, `matches none of oneOf`},
		{"oneOf more", M{"oneOf": L{M{"type": "number"}, M{"type": "integer"}}}, `1`, `matches more than one of oneOf`},
		{"not", M{"not": M{"type": "string"}}, `"a"`, `matches not`},
		{"then", M{"if": M{"type": "string"}, "then": M{"minLength": int64(3)}}, `"a"`, `"a" is 1 characters, below minLength 3`},
		{"else", M{"if": M{"type": "string"}, "else": M{"minimum": int64(3)}}, `1`, `1 is below minimum 3`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parse(t, tt.schema).Check(decode(t, tt.value))
			if err == nil || err.Error() != tt.want {
				t.Fatalf("at the top: got %v, want %q", err, tt.want)
			}
			nested := parse(t, M{"type": "array", "items": tt.schema})
			_, err = nested.Check(decode(t, "["+tt.value+"]"))
			if err == nil || err.Error() != "[0]: "+tt.want {
				t.Fatalf("nested: got %v, want %q", err, "[0]: "+tt.want)
			}
		})
	}
}

func TestPlaceInTheValue(t *testing.T) {
	s := parse(t, M{
		"type": "array",
		"items": M{
			"type":       "object",
			"required":   L{"title"},
			"properties": M{"title": M{"type": "string", "minLength": int64(1)}, "tags": M{"type": "array", "items": M{"type": "string"}}},
		},
	})
	tests := []struct{ name, value, want string }{
		{"a property of an item", `[{"title":"a"},{"title":"b"},{"title":""}]`, `[2].title: "" is 0 characters, below minLength 1`},
		{"an item of a property", `[{"title":"a","tags":["x",3]}]`, `[0].tags[1]: 3 is not a string`},
		{"a missing property names the object", `[{"title":"a"},{}]`, `[1]: has no title`},
		{"the top", `{}`, `{} is not an array`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := s.Check(decode(t, tt.value))
			if err == nil || err.Error() != tt.want {
				t.Fatalf("got %v, want %q", err, tt.want)
			}
		})
	}
	_, err := parse(t, M{"properties": M{"a": M{"type": "string"}}}).Check(M{"a": int64(1)})
	if e, ok := err.(*ValueError); !ok || e.Where != "a" || e.Message != "1 is not a string" {
		t.Fatalf("got %#v", err)
	}
}

func TestFirstRuleBroken(t *testing.T) {
	s := parse(t, M{"type": "string", "minLength": int64(5), "pattern": "^x"})
	_, err := s.Check("ab")
	if want := `"ab" is 2 characters, below minLength 5`; err == nil || err.Error() != want {
		t.Fatalf("got %v, want %q", err, want)
	}
}

func TestPassingValues(t *testing.T) {
	tests := []struct {
		name   string
		schema M
		value  string
	}{
		{"empty schema", M{}, `{"a":[1,"b"]}`},
		{"items and prefixItems", M{"prefixItems": L{M{"type": "string"}}, "items": M{"type": "integer"}}, `["a",1,2]`},
		{"contains with minContains 0", M{"contains": M{"type": "string"}, "minContains": int64(0)}, `[1]`},
		{"multipleOf decimals", M{"multipleOf": 0.1}, `0.3`},
		{"patternProperties", M{"patternProperties": M{"^x": M{"type": "integer"}}}, `{"x1":1,"y":"a"}`},
		{"propertyNames", M{"propertyNames": M{"pattern": "^[a-z]+$"}}, `{"a":1}`},
		{"dependentSchemas", M{"dependentSchemas": M{"a": M{"required": L{"b"}}}}, `{"a":1,"b":2}`},
		{"unevaluatedProperties sees allOf", M{"allOf": L{M{"properties": M{"a": M{}}}}, "unevaluatedProperties": false}, `{"a":1}`},
		{"unevaluatedProperties sees then", M{"if": M{"required": L{"a"}}, "then": M{"properties": M{"b": M{}}}, "unevaluatedProperties": M{"type": "integer"}}, `{"a":1,"b":"x"}`},
		{"unevaluatedItems sees prefixItems", M{"prefixItems": L{M{}}, "unevaluatedItems": false}, `[1]`},
		{"unevaluatedItems sees contains", M{"contains": M{"type": "string"}, "minContains": int64(0), "unevaluatedItems": false}, `["a"]`},
		{"oneOf", M{"oneOf": L{M{"type": "string"}, M{"type": "integer"}}}, `1`},
		{"anyOf", M{"anyOf": L{M{"type": "string"}, M{"type": "integer"}}}, `"a"`},
		{"not", M{"not": M{"type": "string"}}, `1`},
		{"enum of equal numbers", M{"enum": L{int64(2)}}, `2.0`},
		{"const array", M{"const": L{int64(1), "a"}}, `[1.0,"a"]`},
		{"minimum on a string is no rule", M{"minimum": int64(5)}, `"a"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := parse(t, tt.schema).Check(decode(t, tt.value)); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// A pattern is compiled once and kept, so each check after the first reads
// the kept one: the results must not change.
func TestPatternsCheckedAgain(t *testing.T) {
	tests := []struct {
		name   string
		schema M
		value  string
		want   string
	}{
		{"pattern over strings passes", M{"items": M{"pattern": "^[a-z]+$"}}, `["a","bc","def"]`, ""},
		{"pattern over strings fails", M{"items": M{"pattern": "^[a-z]+$"}}, `["a","bc","D1"]`, `[2]: "D1" does not match pattern "^[a-z]+$"`},
		{"patternProperties passes", M{"patternProperties": M{"^n_": M{"type": "integer"}}}, `{"n_a":1,"n_b":2,"s":"x"}`, ""},
		{"patternProperties fails", M{"patternProperties": M{"^n_": M{"type": "integer"}}}, `{"n_a":1,"n_b":"x"}`, `n_b: "x" is not a whole number`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := parse(t, tt.schema)
			for range 2 {
				got := ""
				if _, err := s.Check(decode(t, tt.value)); err != nil {
					got = err.Error()
				}
				if got != tt.want {
					t.Fatalf("got %q, want %q", got, tt.want)
				}
			}
		})
	}
}

func TestUnevaluatedFails(t *testing.T) {
	_, err := parse(t, M{"prefixItems": L{M{}}, "unevaluatedItems": false}).Check(L{int64(1), int64(2)})
	if want := "has item 1, which the schema does not allow"; err == nil || err.Error() != want {
		t.Fatalf("got %v, want %q", err, want)
	}
	_, err = parse(t, M{"unevaluatedProperties": M{"type": "integer"}}).Check(M{"a": "x"})
	if want := `a: "x" is not a whole number`; err == nil || err.Error() != want {
		t.Fatalf("got %v, want %q", err, want)
	}
}

func TestNumbers(t *testing.T) {
	integer := parse(t, M{"type": "integer"})
	for _, text := range []string{"2", "2.0", "2e0", "20e-1"} {
		got, err := integer.Check(decode(t, text))
		if err != nil || got != int64(2) {
			t.Errorf("%s: got %#v, %v; want the whole number 2", text, got, err)
		}
	}
	if _, err := integer.Check(decode(t, "2.5")); err == nil {
		t.Error("2.5 passed integer")
	}

	number := parse(t, M{"type": "number"})
	tests := []struct {
		text string
		want any
	}{
		{"9223372036854775807", int64(9223372036854775807)},
		{"-9223372036854775808", int64(-9223372036854775808)},
		{"9223372036854775808", float64(9223372036854775808)},
		{"-9223372036854777000", float64(-9223372036854777000)},
		{"1e300", 1e300},
		{"9223372036854775808.0", float64(9223372036854775808)},
		{"2.5", 2.5},
	}
	for _, tt := range tests {
		got, err := number.Check(decode(t, tt.text))
		if err != nil || !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: got %#v (%T), %v; want %#v", tt.text, got, got, err, tt.want)
		}
	}
	// A float above 2^63 has no fraction, so it is an integer, handed on as a float.
	got, err := integer.Check(decode(t, "1e30"))
	if err != nil || got != 1e30 {
		t.Errorf("1e30: got %#v, %v", got, err)
	}
}

func TestNumbersInsideValues(t *testing.T) {
	s := parse(t, M{})
	got, err := s.Check(decode(t, `{"a":[1.0,2e0,{"b":3.0,"c":0.5}]}`))
	want := M{"a": L{int64(1), int64(2), M{"b": int64(3), "c": 0.5}}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, %v; want %#v", got, err, want)
	}
}

func TestCheckLeavesTheValueAlone(t *testing.T) {
	in := M{"a": L{2.0}}
	got, err := parse(t, M{}).Check(in)
	if err != nil || !reflect.DeepEqual(got, M{"a": L{int64(2)}}) {
		t.Fatalf("got %#v, %v", got, err)
	}
	if !reflect.DeepEqual(in, M{"a": L{2.0}}) {
		t.Errorf("the input changed: %#v", in)
	}
}

func TestGoNumbers(t *testing.T) {
	got, err := parse(t, M{"type": "array", "items": M{"type": "integer"}}).Check([]any{1, int8(2), uint64(3), float32(4)})
	if err != nil || !reflect.DeepEqual(got, L{int64(1), int64(2), int64(3), int64(4)}) {
		t.Fatalf("got %#v, %v", got, err)
	}
}
