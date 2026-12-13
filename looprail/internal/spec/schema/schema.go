// Package schema reads the JSON Schema of a declaration (LRP-0031): it
// parses a schema table, applies the load rules of the LRP to it, and answers
// what the loader's reference checks and the front ends ask of a schema: of
// an input, an output or a state entry. The guide's Types section,
// https://looprails.skyg.ca/guide/#format-types, says what an author writes.
//
// It imports nothing of internal/spec, which imports it. It registers no
// rule: the rules of internal/spec/rules.go name the ids this package
// reports, and take their messages from here.
package schema

import (
	"encoding/json"
	"maps"
	"slices"
)

// Schema is a JSON Schema as written: a table, or a boolean where a keyword
// holds a schema. The table is kept as the file gave it, since the --std
// protocol and an agent's prompt show it.
type Schema struct {
	table map[string]any
	// boolean is the value of a boolean schema, which has no table.
	boolean *bool
}

// Kind is what a reference compares a value's schema by. An integer and a
// number are both a number.
type Kind string

const (
	KindUnknown Kind = ""
	KindString  Kind = "string"
	KindNumber  Kind = "number"
	KindBoolean Kind = "boolean"
	KindArray   Kind = "array"
	KindObject  Kind = "object"
)

// Property is a name a schema's `properties` holds, with its schema.
type Property struct {
	Name   string
	Schema *Schema
}

// Parse takes the value TOML or JSON decoding gives for `schema` and returns
// the schema with every problem the load rules find, in a stable order. The
// schema is nil when the top is not a table. A schema with problems must not
// be used.
func Parse(v any) (*Schema, []Problem) {
	w := &walker{}
	w.schema(v, "", true)
	if t, ok := v.(map[string]any); ok {
		return &Schema{table: t}, w.problems
	}
	return nil, w.problems
}

// Numbers copies a decoded value, such as a schema table an event carries,
// with each json.Number in the form Parse reads: an int64 when it is whole as
// written, else a float64. 3.0 and 1e2 are float64.
func Numbers(v any) any {
	switch t := v.(type) {
	case json.Number:
		if n, err := t.Int64(); err == nil {
			return n
		}
		f, _ := t.Float64()
		return f
	case []any:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = Numbers(e)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, e := range t {
			out[k] = Numbers(e)
		}
		return out
	}
	return v
}

// wrap makes a Schema of a table or a boolean.
func wrap(v any) (*Schema, bool) {
	switch t := v.(type) {
	case map[string]any:
		return &Schema{table: t}, true
	case bool:
		return &Schema{boolean: &t}, true
	}
	return nil, false
}

// Table is the schema as written, or nil for a boolean schema. It is the
// caller's decoded table, shared with the Schema and its sub-schemas, so it
// must not be modified: clone it first, as askhuman's form does.
func (s *Schema) Table() map[string]any {
	if s == nil {
		return nil
	}
	return s.table
}

// IsBool reports a boolean schema, and which one.
func (s *Schema) IsBool() (value, ok bool) {
	if s == nil || s.boolean == nil {
		return false, false
	}
	return *s.boolean, true
}

// Types is the `type` of the schema as a list, in the order written, or nil
// when it has none.
func (s *Schema) Types() []string {
	return typeNames(s.Table()["type"])
}

func typeNames(v any) []string {
	switch t := v.(type) {
	case string:
		return []string{t}
	case []any:
		var out []string
		for _, e := range t {
			name, ok := e.(string)
			if !ok {
				return nil
			}
			out = append(out, name)
		}
		return out
	}
	return nil
}

// Kind is the top-level type of the schema: its `type` when that is one type,
// the type every `enum` and `const` value shares otherwise, or KindUnknown.
func (s *Schema) Kind() Kind {
	if kinds := kindsOf(s.Types()); len(kinds) == 1 {
		return kinds[0]
	}
	var shared Kind
	for _, v := range s.valueSets() {
		k := valueKind(v)
		if k == KindUnknown || shared != KindUnknown && k != shared {
			return KindUnknown
		}
		shared = k
	}
	return shared
}

// kindsOf lists the distinct kinds of type names.
func kindsOf(types []string) []Kind {
	var out []Kind
	for _, t := range types {
		k := typeKind(t)
		if k != KindUnknown && !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	return out
}

func typeKind(t string) Kind {
	switch t {
	case "string":
		return KindString
	case "integer", "number":
		return KindNumber
	case "boolean":
		return KindBoolean
	case "array":
		return KindArray
	case "object":
		return KindObject
	}
	return KindUnknown
}

func valueKind(v any) Kind {
	switch v.(type) {
	case string:
		return KindString
	case int, int64, float64:
		return KindNumber
	case bool:
		return KindBoolean
	case []any, []map[string]any:
		return KindArray
	case map[string]any:
		return KindObject
	}
	return KindUnknown
}

// valueSets lists the `enum` values and the `const` value.
func (s *Schema) valueSets() []any {
	var out []any
	if list, ok := asList(s.Table()["enum"]); ok {
		out = append(out, list...)
	}
	if c, ok := s.Table()["const"]; ok {
		out = append(out, c)
	}
	return out
}

// Values are the values the schema limits its value to: its `enum`, or its
// `const` as one value. ok is false when it has neither.
func (s *Schema) Values() (values []any, ok bool) {
	if list, ok := asList(s.Table()["enum"]); ok {
		return list, true
	}
	if c, ok := s.Table()["const"]; ok {
		return []any{c}, true
	}
	return nil, false
}

// Items is the schema of the `items` keyword, or nil.
func (s *Schema) Items() *Schema {
	v, ok := s.Table()["items"]
	if !ok {
		return nil
	}
	item, _ := wrap(v)
	return item
}

// Properties lists the names and schemas of `properties`, sorted by name.
func (s *Schema) Properties() []Property {
	props, _ := s.Table()["properties"].(map[string]any)
	var out []Property
	for _, name := range slices.Sorted(maps.Keys(props)) {
		if p, ok := wrap(props[name]); ok {
			out = append(out, Property{Name: name, Schema: p})
		}
	}
	return out
}

// Empty is the value of the schema's `type` that holds nothing: "", false, 0,
// 0.0, [] or {}. ok is false unless the schema has exactly one type, as `type`
// names it: a list of integer and number is two.
func (s *Schema) Empty() (value any, ok bool) {
	types := s.Types()
	slices.Sort(types)
	types = slices.Compact(types)
	if len(types) != 1 {
		return nil, false
	}
	switch types[0] {
	case "string":
		return "", true
	case "boolean":
		return false, true
	case "integer":
		return int64(0), true
	case "number":
		return float64(0), true
	case "array":
		return []any{}, true
	case "object":
		return map[string]any{}, true
	}
	return nil, false
}

// asList reads the lists a decoder gives: an array, and TOML's array of tables.
func asList(v any) ([]any, bool) {
	switch t := v.(type) {
	case []any:
		return t, true
	case []map[string]any:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = e
		}
		return out, true
	}
	return nil, false
}
