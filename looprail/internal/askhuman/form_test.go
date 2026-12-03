package askhuman

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestParseFormRefuses(t *testing.T) {
	cases := []struct {
		name, schema  string
		prop, keyword string
	}{
		{"not an object", `[]`, "", ""},
		{"top keyword", `{"type":"object","$ref":"#","properties":{"a":{"type":"string"}}}`, "", "$ref"},
		{"top type", `{"type":"array","properties":{"a":{"type":"string"}}}`, "", "type"},
		{"no properties", `{"type":"object","properties":{}}`, "", "properties"},
		{"additional true", `{"type":"object","additionalProperties":true,"properties":{"a":{"type":"string"}}}`, "", "additionalProperties"},
		{"required unknown", `{"type":"object","properties":{"a":{"type":"string"}},"required":["b"]}`, "", "required"},
		{"nested", `{"type":"object","properties":{"a":{"type":"object","properties":{}}}}`, "a", "type"},
		{"ref", `{"type":"object","properties":{"a":{"$ref":"#/x"}}}`, "a", "$ref"},
		{"no type", `{"type":"object","properties":{"a":{"title":"A"}}}`, "a", "type"},
		{"oneOf", `{"type":"object","properties":{"a":{"type":"string","oneOf":[{"minLength":1}]}}}`, "a", "oneOf"},
		{"keyword for another type", `{"type":"object","properties":{"a":{"type":"string","minimum":1}}}`, "a", "minimum"},
		{"format", `{"type":"object","properties":{"a":{"type":"string","format":"email"}}}`, "a", "format"},
		{"type list", `{"type":"object","properties":{"a":{"type":["string","null"]}}}`, "a", "type"},
		{"number enum", `{"type":"object","properties":{"a":{"type":"string","enum":[1,2]}}}`, "a", "enum"},
		{"items not enum", `{"type":"object","properties":{"a":{"type":"array","items":{"type":"string"}}}}`, "a", "items.enum"},
		{"items keyword", `{"type":"object","properties":{"a":{"type":"array","items":{"type":"string","enum":["x"],"minLength":1}}}}`, "a", "items.minLength"},
		{"bad pattern", `{"type":"object","properties":{"a":{"type":"string","pattern":"("}}}`, "a", "pattern"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := ParseForm(json.RawMessage(c.schema))
			var se *SchemaError
			if !errors.As(err, &se) {
				t.Fatalf("ParseForm() = %v, want a *SchemaError", err)
			}
			if se.Property != c.prop || se.Keyword != c.keyword {
				t.Fatalf("ParseForm() = %v, want property %q keyword %q", err, c.prop, c.keyword)
			}
			if c.keyword != "" && !strings.Contains(err.Error(), `"`+c.keyword+`"`) {
				t.Fatalf("ParseForm() = %v, want it to name %q", err, c.keyword)
			}
		})
	}
}

func TestParseFormBadDefault(t *testing.T) {
	_, err := ParseForm(json.RawMessage(`{"type":"object","properties":{"a":{"type":"integer","minimum":5,"default":1}}}`))
	if err == nil {
		t.Fatal("ParseForm() accepted a default below the minimum")
	}
}

func TestParseFormFields(t *testing.T) {
	form, err := ParseForm(json.RawMessage(formSchema))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range form.Fields {
		names = append(names, f.Name)
	}
	if want := []string{"name", "age", "ratio", "ok", "color", "tags", "code"}; !reflect.DeepEqual(names, want) {
		t.Fatalf("fields = %v, want %v", names, want)
	}
	age, _ := form.Field("age")
	if age.Type != TypeInteger || !age.Required || age.Default != int64(30) || age.Minimum == nil || *age.Minimum != 0 {
		t.Fatalf("age = %+v", age)
	}
	name, _ := form.Field("name")
	if name.Title != "Name" || name.Description != "Your full name" || name.MinLength == nil || *name.MinLength != 1 {
		t.Fatalf("name = %+v", name)
	}
	tags, _ := form.Field("tags")
	if tags.Type != TypeArray || !reflect.DeepEqual(tags.Enum, []string{"x", "y"}) || !tags.UniqueItems || tags.Required {
		t.Fatalf("tags = %+v", tags)
	}
	color, _ := form.Field("color")
	if !reflect.DeepEqual(color.Enum, []string{"red", "blue"}) {
		t.Fatalf("color = %+v", color)
	}
}

func TestFieldFromText(t *testing.T) {
	form, err := ParseForm(json.RawMessage(formSchema))
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		field, text string
		want        any
		err         string
	}{
		{"name", "Ann", "Ann", ""},
		{"name", "", nil, "below minLength 1"},
		{"age", " 7 ", int64(7), ""},
		{"age", "7.5", nil, "not a whole number"},
		{"ratio", "0.25", 0.25, ""},
		{"ratio", "2", nil, "below 1"},
		{"ok", "false", false, ""},
		{"ok", "perhaps", nil, "not true or false"},
		{"color", "red", "red", ""},
		{"color", "green", nil, `"green" is not one of "red", "blue"`},
		{"tags", "y\nx", []any{"y", "x"}, ""},
		{"tags", `["x"]`, []any{"x"}, ""},
		{"tags", "x, z", nil, `"z" is not one of "x", "y"`},
	}
	for _, c := range cases {
		t.Run(c.field+"="+c.text, func(t *testing.T) {
			f, _ := form.Field(c.field)
			got, err := f.FromText(c.text)
			if c.err != "" {
				var fe *FieldError
				if !errors.As(err, &fe) || fe.Field != c.field || !strings.Contains(err.Error(), c.err) {
					t.Fatalf("FromText() = %v, %v; want a field error containing %q", got, err, c.err)
				}
				return
			}
			if err != nil || !reflect.DeepEqual(got, c.want) {
				t.Fatalf("FromText() = %#v, %v; want %#v", got, err, c.want)
			}
		})
	}
}
