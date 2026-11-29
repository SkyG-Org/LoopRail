package schema

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/BurntSushi/toml"
)

type (
	M = map[string]any
	L = []any
)

func problems(t *testing.T, v any) []Problem {
	t.Helper()
	_, ps := Parse(v)
	return ps
}

// The table of LRP-0031's "The schemas looprail reads": an allowed keyword
// loads, a banned one fails with its why, and any other key fails.
func TestKeywordTable(t *testing.T) {
	sub := M{"type": "string"}
	allowed := M{
		"type": "string", "enum": L{"a"}, "const": "a", "multipleOf": int64(2), "minimum": int64(1), "maximum": int64(2),
		"exclusiveMinimum": int64(1), "exclusiveMaximum": int64(2), "minLength": int64(1), "maxLength": int64(2),
		"pattern": "^a", "minItems": int64(1), "maxItems": int64(2), "uniqueItems": true, "minContains": int64(1),
		"maxContains": int64(2), "minProperties": int64(1), "maxProperties": int64(2), "required": L{"a"},
		"dependentRequired": M{"a": L{"b"}},
		"properties":        M{"a": sub}, "patternProperties": M{"^a": sub}, "additionalProperties": sub, "propertyNames": sub,
		"items": sub, "prefixItems": L{sub}, "contains": sub, "allOf": L{sub}, "anyOf": L{sub}, "oneOf": L{sub},
		"not": sub, "if": sub, "then": sub, "else": sub, "dependentSchemas": M{"a": sub},
		"unevaluatedItems": sub, "unevaluatedProperties": sub,
		"$comment": "c", "title": "t", "examples": L{"a"}, "deprecated": true, "readOnly": true, "writeOnly": true,
		"$schema": Draft,
	}
	for key, v := range allowed {
		// type = "string" would exclude the keywords of other types, so each is tried alone.
		if ps := problems(t, M{key: v}); len(ps) != 0 {
			t.Errorf("%s: %v", key, ps)
		}
		if ps := problems(t, M{"properties": M{"x": M{key: v}}}); len(ps) != 0 {
			t.Errorf("nested %s: %v", key, ps)
		}
	}
	// description is an annotation below the top.
	if ps := problems(t, M{"properties": M{"x": M{"description": "d"}}}); len(ps) != 0 {
		t.Errorf("nested description: %v", ps)
	}

	const (
		ref     = "a schema is self-contained, and nothing is fetched or resolved"
		content = "they would check nothing"
	)
	bannedWhy := map[string]string{
		"$ref": ref, "$defs": ref, "definitions": ref, "$id": ref, "$anchor": ref, "$dynamicRef": ref,
		"$dynamicAnchor": ref, "$vocabulary": ref,
		"default":     "an input's or a state entry's `default` stands beside `schema`, and nothing fills in a default inside a value",
		"description": "it stands beside `schema`",
		"format":      content, "contentEncoding": content, "contentMediaType": content, "contentSchema": content,
	}
	for key, why := range bannedWhy {
		want := []Problem{{RuleBannedKeyword, key, `"` + key + `" is not allowed in a looprail schema; ` + why}}
		if got := problems(t, M{key: "x"}); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %v, want %v", key, got, want)
		}
	}
	// default is banned anywhere, but a property may be named default.
	want := []Problem{{RuleBannedKeyword, "items.default", `"default" is not allowed in a looprail schema; ` + bannedWhy["default"]}}
	if got := problems(t, M{"items": M{"default": int64(1)}}); !reflect.DeepEqual(got, want) {
		t.Errorf("nested default: got %v, want %v", got, want)
	}
	if ps := problems(t, M{"properties": M{"default": sub, "format": sub, "$ref": sub}}); len(ps) != 0 {
		t.Errorf("property names: %v", ps)
	}

	for _, key := range []string{"minLenght", "dependencies", "additionalItems", "$recursiveRef", "x-note"} {
		want := []Problem{{RuleUnknownKeyword, key, `"` + key + `" is not a JSON Schema keyword`}}
		if got := problems(t, M{key: "x"}); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %v, want %v", key, got, want)
		}
	}
}

func TestRules(t *testing.T) {
	const draft = `"https://json-schema.org/draft/2020-12/schema"`
	tests := []struct {
		name   string
		schema any
		want   []Problem
	}{
		{"top is a string", "x", []Problem{{RuleTable, "", `must be a table holding a JSON Schema, such as { type = "string" }`}}},
		{"top is a boolean", true, []Problem{{RuleTable, "", `must be a table holding a JSON Schema, such as { type = "string" }`}}},
		{"top is null", nil, []Problem{{RuleTable, "", `must be a table holding a JSON Schema, such as { type = "string" }`}}},
		{"items is a string", M{"items": "x"}, []Problem{{RuleTable, "items", `must be a table holding a JSON Schema, such as { type = "string" }`}}},
		{"nested property is a number", M{"items": M{"properties": M{"a": int64(1)}}},
			[]Problem{{RuleTable, "items.properties.a", `must be a table holding a JSON Schema, such as { type = "string" }`}}},
		{"allOf item is a list", M{"allOf": L{M{}, L{}}}, []Problem{{RuleTable, "allOf[1]", `must be a table holding a JSON Schema, such as { type = "string" }`}}},

		{"draft", M{"$schema": "http://json-schema.org/draft-07/schema#"},
			[]Problem{{RuleDraft, "$schema", `"http://json-schema.org/draft-07/schema#" is not a draft looprail reads; leave $schema out, or set it to ` + draft}}},
		{"draft nested", M{"items": M{"$schema": "x"}},
			[]Problem{{RuleDraft, "items.$schema", `"x" is not a draft looprail reads; leave $schema out, or set it to ` + draft}}},

		{"type int", M{"type": "int"}, []Problem{{RuleType, "type", `"int" is not a JSON Schema type; use integer`}}},
		{"type float", M{"type": "float"}, []Problem{{RuleType, "type", `"float" is not a JSON Schema type; use number`}}},
		{"type bool", M{"type": "bool"}, []Problem{{RuleType, "type", `"bool" is not a JSON Schema type; use boolean`}}},
		{"type list", M{"type": "list"}, []Problem{{RuleType, "type", `"list" is not a JSON Schema type; use array`}}},
		{"type enum", M{"type": "enum"}, []Problem{{RuleType, "type", `"enum" is not a JSON Schema type; use enum = [...] in place of type`}}},
		{"type other", M{"type": "text"},
			[]Problem{{RuleType, "type", `"text" is not a JSON Schema type; use one of string, integer, number, boolean, array or object`}}},
		{"type in a list, nested", M{"items": M{"type": L{"string", "int"}}},
			[]Problem{{RuleType, "items.type", `"int" is not a JSON Schema type; use integer`}}},

		{"type null", M{"type": "null"}, []Problem{{RuleNull, "type", "a value is never null; leave the property out of required instead"}}},
		{"type list with null", M{"type": L{"string", "null"}}, []Problem{{RuleNull, "type", "a value is never null; leave the property out of required instead"}}},
		{"enum with null", M{"properties": M{"a": M{"enum": L{"x", nil}}}},
			[]Problem{{RuleNull, "properties.a.enum", "a value is never null; leave the property out of required instead"}}},
		{"const holding null", M{"const": M{"a": L{nil}}}, []Problem{{RuleNull, "const", "a value is never null; leave the property out of required instead"}}},

		{"minLength negative", M{"minLength": int64(-1)}, []Problem{{RuleKeywordValue, "minLength", "minLength must be a whole number of 0 or more"}}},
		{"maxItems fraction", M{"items": M{"maxItems": 1.5}}, []Problem{{RuleKeywordValue, "items.maxItems", "maxItems must be a whole number of 0 or more"}}},
		{"minContains string", M{"minContains": "1"}, []Problem{{RuleKeywordValue, "minContains", "minContains must be a whole number of 0 or more"}}},
		{"required string", M{"required": "x"}, []Problem{{RuleKeywordValue, "required", "required must be a list of different strings"}}},
		{"required repeats", M{"required": L{"x", "x"}}, []Problem{{RuleKeywordValue, "required", "required must be a list of different strings"}}},
		{"dependentRequired", M{"dependentRequired": M{"a": "b"}},
			[]Problem{{RuleKeywordValue, "dependentRequired", "dependentRequired must be a table of lists of different strings"}}},
		{"multipleOf zero", M{"multipleOf": int64(0)}, []Problem{{RuleKeywordValue, "multipleOf", "multipleOf must be a number above 0"}}},
		{"minimum string", M{"minimum": "1"}, []Problem{{RuleKeywordValue, "minimum", "minimum must be a number"}}},
		{"uniqueItems string", M{"uniqueItems": "yes"}, []Problem{{RuleKeywordValue, "uniqueItems", "uniqueItems must be true or false"}}},
		{"title number", M{"title": int64(1)}, []Problem{{RuleKeywordValue, "title", "title must be a string"}}},
		{"examples table", M{"examples": M{}}, []Problem{{RuleKeywordValue, "examples", "examples must be a list"}}},
		{"enum table", M{"enum": M{}}, []Problem{{RuleKeywordValue, "enum", "enum must be a list"}}},
		{"type number", M{"type": int64(1)}, []Problem{{RuleKeywordValue, "type", "type must be a type name or a list of different type names"}}},
		{"type repeats", M{"type": L{"string", "string"}}, []Problem{{RuleKeywordValue, "type", "type must be a type name or a list of different type names"}}},
		{"properties list", M{"properties": L{}}, []Problem{{RuleKeywordValue, "properties", "properties must be a table of schemas"}}},
		{"anyOf empty", M{"items": M{"anyOf": L{}}}, []Problem{{RuleKeywordValue, "items.anyOf", "anyOf must be a list of at least one schema"}}},
		{"pattern number", M{"pattern": int64(1)}, []Problem{{RuleKeywordValue, "pattern", "pattern must be a string"}}},

		{"minLength with integer", M{"type": "integer", "minLength": int64(1)},
			[]Problem{{RuleKeywordType, "minLength", "minLength applies to a string, and this schema's type is integer"}}},
		{"items with object", M{"type": "object", "items": M{}},
			[]Problem{{RuleKeywordType, "items", "items applies to an array, and this schema's type is object"}}},
		{"minimum with string, nested", M{"items": M{"properties": M{"a": M{"type": "string", "minimum": int64(1)}}}},
			[]Problem{{RuleKeywordType, "items.properties.a.minimum", "minimum applies to a number, and this schema's type is string"}}},
		{"required with array", M{"type": "array", "required": L{"a"}},
			[]Problem{{RuleKeywordType, "required", "required applies to an object, and this schema's type is array"}}},
		{"type list excludes", M{"type": L{"integer", "boolean"}, "pattern": "a"},
			[]Problem{{RuleKeywordType, "pattern", "pattern applies to a string, and this schema's type is integer or boolean"}}},

		{"minimum above maximum", M{"minimum": int64(5), "maximum": int64(2)}, []Problem{{RuleBoundOrder, "minimum", "minimum 5 exceeds maximum 2"}}},
		{"minimum above maximum, floats", M{"minimum": 2.5, "maximum": int64(2)}, []Problem{{RuleBoundOrder, "minimum", "minimum 2.5 exceeds maximum 2"}}},
		{"minLength above maxLength", M{"items": M{"minLength": int64(3), "maxLength": 2.0}},
			[]Problem{{RuleBoundOrder, "items.minLength", "minLength 3 exceeds maxLength 2"}}},
		{"minItems above maxItems", M{"minItems": int64(3), "maxItems": int64(1)}, []Problem{{RuleBoundOrder, "minItems", "minItems 3 exceeds maxItems 1"}}},
		{"minContains above maxContains", M{"minContains": int64(3), "maxContains": int64(1)},
			[]Problem{{RuleBoundOrder, "minContains", "minContains 3 exceeds maxContains 1"}}},
		{"minProperties above maxProperties", M{"properties": M{"a": M{"minProperties": int64(3), "maxProperties": int64(1)}}},
			[]Problem{{RuleBoundOrder, "properties.a.minProperties", "minProperties 3 exceeds maxProperties 1"}}},
		{"bounds equal", M{"minimum": int64(2), "maximum": 2.0, "minLength": int64(0), "maxLength": int64(0)}, nil},
		{"a bad bound is not ordered", M{"minLength": int64(-1), "maxLength": int64(-2)},
			[]Problem{{RuleKeywordValue, "maxLength", "maxLength must be a whole number of 0 or more"}, {RuleKeywordValue, "minLength", "minLength must be a whole number of 0 or more"}}},

		{"enum empty", M{"enum": L{}}, []Problem{{RuleEnumValues, "enum", "an enum needs at least one value"}}},
		{"enum empty, nested", M{"items": M{"properties": M{"a": M{"enum": L{}}}}},
			[]Problem{{RuleEnumValues, "items.properties.a.enum", "an enum needs at least one value"}}},

		{"pattern look-ahead", M{"pattern": "^(?=a)"},
			[]Problem{{RulePattern, "pattern", "\"^(?=a)\" is not a regular expression looprail reads: invalid or unsupported Perl syntax: `(?=`"}}},
		{"pattern back-reference", M{"items": M{"pattern": `(a)\1`}},
			[]Problem{{RulePattern, "items.pattern", "\"(a)\\\\1\" is not a regular expression looprail reads: invalid escape sequence: `\\1`"}}},
		{"patternProperties key", M{"patternProperties": M{"(": M{}}},
			[]Problem{{RulePattern, "patternProperties.(", "\"(\" is not a regular expression looprail reads: missing closing ): `(`"}}},

		{"problems come in the order of the keywords", M{"type": "int", "items": M{"minLength": int64(-1), "type": "bool"}, "enum": L{}},
			[]Problem{
				{RuleEnumValues, "enum", "an enum needs at least one value"},
				{RuleKeywordValue, "items.minLength", "minLength must be a whole number of 0 or more"},
				{RuleType, "items.type", `"bool" is not a JSON Schema type; use boolean`},
				{RuleType, "type", `"int" is not a JSON Schema type; use integer`},
			}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := problems(t, tt.schema); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got  %v\nwant %v", got, tt.want)
			}
		})
	}
}

func TestLoadsClean(t *testing.T) {
	tests := []struct {
		name   string
		schema any
	}{
		{"empty", M{}},
		{"boolean under a keyword", M{"type": "object", "additionalProperties": false}},
		{"true under a keyword", M{"items": true}},
		{"booleans in lists and tables", M{"allOf": L{true, false}, "properties": M{"a": true}}},
		{"the draft", M{"$schema": "https://json-schema.org/draft/2020-12/schema", "type": "string"}},
		{"whole floats", M{"minLength": 1.0, "maxItems": 3.0}},
		{"a property named like a banned keyword", M{"properties": M{"default": M{}, "description": M{}}}},
		{"an enum of text holding no schema", M{"enum": L{M{"$ref": "x"}}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := problems(t, tt.schema); len(got) != 0 {
				t.Errorf("got %v", got)
			}
		})
	}
}

// The schema tables of LRP-0031's examples, in TOML and in JSON.
func TestLRPExamples(t *testing.T) {
	tomls := []string{
		`schema = { type = "integer", minimum = 1 }`,
		`schema = { type = "string", enum = ["fast", "full"] }`,
		`schema = { type = "array", items = { type = "object", required = ["title", "line"], properties = { title = { type = "string", minLength = 1 }, line = { type = "integer", minimum = 1 } } } }`,
		`schema = { type = "array", items = { type = "string", pattern = "^[a-z-]+$" }, maxItems = 3, uniqueItems = true }`,
		"[schema]\ntype = \"array\"\n[[schema.allOf]]\ntype = \"array\"\n[[schema.allOf]]\nminItems = 1\n",
	}
	for _, src := range tomls {
		var doc struct{ Schema any }
		if _, err := toml.Decode(src, &doc); err != nil {
			t.Fatal(err)
		}
		if ps := problems(t, doc.Schema); len(ps) != 0 {
			t.Errorf("%s: %v", src, ps)
		}
	}
	const src = `{"schema": {"type": "array", "items": {"type": "object", "required": ["title", "line"],
    "properties": {"title": {"type": "string", "minLength": 1}, "line": {"type": "integer", "minimum": 1}}}}}`
	var doc struct{ Schema any }
	if err := json.Unmarshal([]byte(src), &doc); err != nil {
		t.Fatal(err)
	}
	// JSON gives float64 for every number; a whole one counts as whole.
	if ps := problems(t, doc.Schema); len(ps) != 0 {
		t.Errorf("json: %v", ps)
	}
}

func TestParseKeepsTheTable(t *testing.T) {
	in := M{"type": "string", "minLength": int64(1)}
	s, ps := Parse(in)
	if len(ps) != 0 || !reflect.DeepEqual(s.Table(), in) {
		t.Errorf("got %v %v", s.Table(), ps)
	}
	if s, ps := Parse(true); s != nil || len(ps) != 1 {
		t.Errorf("a boolean top: %v %v", s, ps)
	}
}

func TestProblemError(t *testing.T) {
	if got := (Problem{RuleNull, "", "m"}).Error(); got != "m" {
		t.Error(got)
	}
	if got := (Problem{RuleNull, "a.b", "m"}).Error(); got != "a.b: m" {
		t.Error(got)
	}
}
