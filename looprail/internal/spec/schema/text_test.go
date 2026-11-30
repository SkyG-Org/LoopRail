package schema

import (
	"reflect"
	"testing"
)

// The text rule of LRP-0031's "Text", pinned for each kind of value and for a
// type that is one type, a list holding string, and left out.
func TestFromText(t *testing.T) {
	str := M{"type": "string"}
	tests := []struct {
		name   string
		schema M
		text   string
		want   any
		err    string
	}{
		// type = "string": the text is the value.
		{"string keeps JSON-looking text", str, `123`, "123", ""},
		{"string keeps quotes", str, `"a"`, `"a"`, ""},
		{"string empty", str, ``, "", ""},
		{"string is checked", M{"type": "string", "minLength": int64(2)}, `a`, nil, `"a" is 1 characters, below minLength 2`},
		{"string enum", M{"type": "string", "enum": L{"fast", "full"}}, `slow`, nil, `"slow" is not one of "fast", "full"`},

		// A type with no string: the text is JSON.
		{"integer", M{"type": "integer"}, `42`, int64(42), ""},
		{"integer written as a float", M{"type": "integer"}, `2.0`, int64(2), ""},
		{"integer with an exponent", M{"type": "integer"}, `2e0`, int64(2), ""},
		{"integer given a fraction", M{"type": "integer"}, `2.5`, nil, `2.5 is not a whole number`},
		{"integer given text", M{"type": "integer"}, `abc`, nil, `"abc" is not a whole number`},
		{"integer given nothing", M{"type": "integer"}, ``, nil, `"" is not a whole number`},
		{"integer given trailing text", M{"type": "integer"}, `1 2`, nil, `"1 2" is not a whole number`},
		{"integer bound", M{"type": "integer", "minimum": int64(1)}, `0`, nil, `0 is below minimum 1`},
		{"number", M{"type": "number"}, `2.5`, 2.5, ""},
		{"number given text", M{"type": "number"}, `x`, nil, `"x" is not a number`},
		{"boolean true", M{"type": "boolean"}, `true`, true, ""},
		{"boolean false", M{"type": "boolean"}, `false`, false, ""},
		{"boolean 1", M{"type": "boolean"}, `1`, nil, `1 is not true or false`},
		{"boolean t", M{"type": "boolean"}, `t`, nil, `"t" is not true or false`},
		{"boolean TRUE", M{"type": "boolean"}, `TRUE`, nil, `"TRUE" is not true or false`},
		{"array", M{"type": "array", "items": M{"type": "integer"}}, `[1, 2.0]`, L{int64(1), int64(2)}, ""},
		{"array of the wrong items", M{"type": "array", "items": M{"type": "integer"}}, `["a"]`, nil, `[0]: "a" is not a whole number`},
		{"array given text", M{"type": "array"}, `a,b`, nil, `"a,b" is not an array`},
		{"object", M{"type": "object"}, `{"a": 1.0}`, M{"a": int64(1)}, ""},
		{"object given an array", M{"type": "object"}, `[]`, nil, `[] is not an object`},
		{"null is no value", M{"type": "object"}, `null`, nil, `"null" is not an object`},
		{"two types, no string", M{"type": L{"integer", "boolean"}}, `true`, true, ""},
		{"two types, no string, text", M{"type": L{"integer", "boolean"}}, `yes`, nil, `"yes" is not a whole number or true or false`},

		// A list of types holding string: JSON when it is JSON and passes.
		{"string or integer, an integer", M{"type": L{"string", "integer"}}, `42`, int64(42), ""},
		{"string or integer, text", M{"type": L{"string", "integer"}}, `abc`, "abc", ""},
		{"string or integer, a fraction", M{"type": L{"string", "integer"}}, `2.5`, "2.5", ""},
		{"string or integer, quoted", M{"type": L{"string", "integer"}}, `"abc"`, "abc", ""},
		{"string or boolean, true", M{"type": L{"string", "boolean"}}, `true`, true, ""},
		{"string or boolean, TRUE", M{"type": L{"string", "boolean"}}, `TRUE`, "TRUE", ""},
		{"string or boolean, 1", M{"type": L{"string", "boolean"}}, `1`, "1", ""},
		{"string or array", M{"type": L{"string", "array"}}, `["a"]`, L{"a"}, ""},
		{"string or array, not JSON", M{"type": L{"string", "array"}}, `[a`, "[a", ""},
		{"string or object", M{"type": L{"string", "object"}}, `{"a":1}`, M{"a": int64(1)}, ""},
		{"string or integer, bound fails as JSON", M{"type": L{"string", "integer"}, "minimum": int64(10)}, `5`, "5", ""},
		{"string or integer, text fails too", M{"type": L{"string", "integer"}, "minLength": int64(3)}, `ab`, nil, `"ab" is 2 characters, below minLength 3`},

		// No type: JSON when it is JSON and passes.
		{"no type, an integer", M{}, `42`, int64(42), ""},
		{"no type, a float", M{}, `2.5`, 2.5, ""},
		{"no type, a whole float", M{}, `2.0`, int64(2), ""},
		{"no type, a boolean", M{}, `true`, true, ""},
		{"no type, TRUE", M{}, `TRUE`, "TRUE", ""},
		{"no type, t", M{}, `t`, "t", ""},
		{"no type, an array", M{}, `[1, 2]`, L{int64(1), int64(2)}, ""},
		{"no type, an object", M{}, `{"a": [true]}`, M{"a": L{true}}, ""},
		{"no type, plain text", M{}, `hello world`, "hello world", ""},
		{"no type, quoted text", M{}, `"hi"`, "hi", ""},
		{"no type, null", M{}, `null`, "null", ""},
		{"no type, empty", M{}, ``, "", ""},
		{"no type, an enum of strings", M{"enum": L{"fast", "full"}}, `fast`, "fast", ""},
		{"no type, an enum of numbers", M{"enum": L{int64(1), int64(2)}}, `2`, int64(2), ""},
		{"no type, an enum that fails", M{"enum": L{int64(1), int64(2)}}, `3`, nil, `"3" is not one of 1, 2`},
		{"no type, a bound the JSON fails", M{"minimum": int64(10)}, `5`, "5", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parse(t, tt.schema).FromText(tt.text)
			if tt.err != "" {
				if err == nil || err.Error() != tt.err {
					t.Fatalf("got %#v, %v; want the error %q", got, err, tt.err)
				}
				return
			}
			if err != nil || !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %#v (%T), %v; want %#v", got, got, err, tt.want)
			}
		})
	}
}
