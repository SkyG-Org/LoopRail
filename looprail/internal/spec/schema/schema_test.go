package schema

import (
	"reflect"
	"testing"

	"github.com/BurntSushi/toml"
)

func parse(t *testing.T, v any) *Schema {
	t.Helper()
	s, ps := Parse(v)
	if len(ps) != 0 {
		t.Fatal(ps)
	}
	return s
}

func TestKind(t *testing.T) {
	tests := []struct {
		name   string
		schema M
		want   Kind
	}{
		{"string", M{"type": "string"}, KindString},
		{"integer is a number", M{"type": "integer"}, KindNumber},
		{"number", M{"type": "number"}, KindNumber},
		{"boolean", M{"type": "boolean"}, KindBoolean},
		{"array", M{"type": "array"}, KindArray},
		{"object", M{"type": "object"}, KindObject},
		{"a list of one type", M{"type": L{"string"}}, KindString},
		{"a list of two types", M{"type": L{"string", "integer"}}, KindUnknown},
		{"integer and number are one kind", M{"type": L{"integer", "number"}}, KindNumber},
		{"a list of types and an enum", M{"type": L{"string", "integer"}, "enum": L{"a", "b"}}, KindString},
		{"enum of strings", M{"enum": L{"a", "b"}}, KindString},
		{"enum of numbers", M{"enum": L{int64(1), 2.5}}, KindNumber},
		{"enum of mixed values", M{"enum": L{"a", int64(1)}}, KindUnknown},
		{"const string", M{"const": "a"}, KindString},
		{"const boolean", M{"const": false}, KindBoolean},
		{"const object", M{"const": M{"a": int64(1)}}, KindObject},
		{"const array", M{"const": L{"a"}}, KindArray},
		{"enum and const agree", M{"enum": L{"a"}, "const": "a"}, KindString},
		{"enum and const differ", M{"enum": L{"a"}, "const": int64(1)}, KindUnknown},
		{"type wins over enum", M{"type": "string", "enum": L{"a"}}, KindString},
		{"no type", M{"minLength": int64(1)}, KindUnknown},
		{"empty", M{}, KindUnknown},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := parse(t, tt.schema).Kind(); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestValues(t *testing.T) {
	tests := []struct {
		name   string
		schema M
		want   L
		ok     bool
	}{
		{"enum", M{"enum": L{"a", "b"}}, L{"a", "b"}, true},
		{"const", M{"const": "a"}, L{"a"}, true},
		{"enum wins", M{"enum": L{"a", "b"}, "const": "a"}, L{"a", "b"}, true},
		{"neither", M{"type": "string"}, nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := parse(t, tt.schema).Values()
			if ok != tt.ok || !reflect.DeepEqual(got, []any(tt.want)) {
				t.Errorf("got %v %v, want %v %v", got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestItemsAndProperties(t *testing.T) {
	s := parse(t, M{"type": "array", "items": M{
		"type":     "object",
		"required": L{"title"},
		"properties": M{
			"title": M{"type": "string", "minLength": int64(1)},
			"line":  M{"type": "integer"},
			"any":   true,
		},
	}})
	items := s.Items()
	if items == nil || items.Kind() != KindObject {
		t.Fatalf("items %v", items)
	}
	var names []string
	for _, p := range items.Properties() {
		names = append(names, p.Name)
	}
	if want := []string{"any", "line", "title"}; !reflect.DeepEqual(names, want) {
		t.Errorf("names %v, want %v", names, want)
	}
	props := items.Properties()
	if props[1].Schema.Kind() != KindNumber || props[2].Schema.Kind() != KindString {
		t.Errorf("properties %v", props)
	}
	if v, ok := props[0].Schema.IsBool(); !ok || !v {
		t.Errorf("a boolean property: %v %v", v, ok)
	}

	if parse(t, M{"type": "array"}).Items() != nil {
		t.Error("no items keyword, yet items")
	}
	if got := parse(t, M{"type": "string"}).Properties(); len(got) != 0 {
		t.Errorf("properties of a string: %v", got)
	}
	if b := parse(t, M{"items": false}).Items(); b == nil {
		t.Error("a boolean items has no schema")
	} else if v, ok := b.IsBool(); !ok || v {
		t.Errorf("items = false: %v %v", v, ok)
	}
}

func TestEmpty(t *testing.T) {
	tests := []struct {
		name   string
		schema M
		want   any
		ok     bool
	}{
		{"string", M{"type": "string"}, "", true},
		{"boolean", M{"type": "boolean"}, false, true},
		{"integer", M{"type": "integer"}, int64(0), true},
		{"number", M{"type": "number"}, float64(0), true},
		{"array", M{"type": "array"}, []any{}, true},
		{"object", M{"type": "object"}, map[string]any{}, true},
		{"a list of one type", M{"type": L{"integer"}}, int64(0), true},
		{"two types", M{"type": L{"integer", "number"}}, nil, false},
		{"no type", M{"enum": L{"a"}}, nil, false},
		{"empty", M{}, nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := parse(t, tt.schema).Empty()
			if ok != tt.ok || !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %#v %v, want %#v %v", got, ok, tt.want, tt.ok)
			}
		})
	}
}

// TOML decodes an array of tables as []map[string]any, which is a list too.
func TestTOMLArrayOfTables(t *testing.T) {
	var doc struct{ Schema any }
	src := "[schema]\ntype = \"array\"\n[[schema.allOf]]\nminItems = 1\n[[schema.prefixItems]]\ntype = \"string\"\n"
	if _, err := toml.Decode(src, &doc); err != nil {
		t.Fatal(err)
	}
	if got, ok := doc.Schema.(map[string]any)["allOf"].([]map[string]any); !ok || len(got) != 1 {
		t.Fatalf("toml gave %T", doc.Schema.(map[string]any)["allOf"])
	}
	parse(t, doc.Schema)

	bad := M{"allOf": []map[string]any{{"minItems": int64(-1)}}}
	want := []Problem{{RuleKeywordValue, "allOf[0].minItems", "minItems must be a whole number of 0 or more"}}
	if got := problems(t, bad); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if k := parse(t, M{"const": []map[string]any{{"a": "b"}}}).Kind(); k != KindArray {
		t.Errorf("const array of tables: %q", k)
	}
}
