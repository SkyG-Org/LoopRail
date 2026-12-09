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
		{"items missing", `{"type":"object","properties":{"a":{"type":"array"}}}`, "a", "items"},
		{"items no type", `{"type":"object","properties":{"a":{"type":"array","items":{"title":"A"}}}}`, "a", "items.type"},
		{"items array", `{"type":"object","properties":{"a":{"type":"array","items":{"type":"array"}}}}`, "a", "items.type"},
		{"items keyword", `{"type":"object","properties":{"a":{"type":"array","items":{"type":"string","enum":["x"],"oneOf":[]}}}}`, "a", "items.oneOf"},
		{"items keyword for another type", `{"type":"object","properties":{"a":{"type":"array","items":{"type":"number","minLength":1}}}}`, "a", "items.minLength"},
		{"items number enum", `{"type":"object","properties":{"a":{"type":"array","items":{"type":"string","enum":[1]}}}}`, "a", "items.enum"},
		{"items default", `{"type":"object","properties":{"a":{"type":"array","items":{"type":"string","default":"x"}}}}`, "a", "items.default"},
		{"closed object item no properties", `{"type":"object","properties":{"a":{"type":"array","items":{"type":"object","additionalProperties":false}}}}`, "a", "items.properties"},
		{"object item properties not an object", `{"type":"object","properties":{"a":{"type":"array","items":{"type":"object","properties":[]}}}}`, "a", "items.properties"},
		{"object item nested", `{"type":"object","properties":{"a":{"type":"array","items":{"type":"object","properties":{"b":{"type":"object"}}}}}}`, "a", "items.properties.b.type"},
		{"object item list", `{"type":"object","properties":{"a":{"type":"array","items":{"type":"object","properties":{"b":{"type":"array"}}}}}}`, "a", "items.properties.b.type"},
		{"object item column keyword", `{"type":"object","properties":{"a":{"type":"array","items":{"type":"object","properties":{"b":{"type":"string","minimum":1}}}}}}`, "a", "items.properties.b.minimum"},
		{"object item additional object", `{"type":"object","properties":{"a":{"type":"array","items":{"type":"object","additionalProperties":{"type":"object"}}}}}`, "a", "items.additionalProperties.type"},
		{"object item additional keyword", `{"type":"object","properties":{"a":{"type":"array","items":{"type":"object","additionalProperties":{"type":"number","pattern":"x"}}}}}`, "a", "items.additionalProperties.pattern"},
		{"object item additional text", `{"type":"object","properties":{"a":{"type":"array","items":{"type":"object","additionalProperties":"yes"}}}}`, "a", "items.additionalProperties"},
		{"object item required unknown", `{"type":"object","properties":{"a":{"type":"array","items":{"type":"object","properties":{"b":{"type":"string"}},"required":["c"]}}}}`, "a", "items.required"},
		{"object item keyword", `{"type":"object","properties":{"a":{"type":"array","items":{"type":"object","properties":{"b":{"type":"string"}},"patternProperties":{}}}}}`, "a", "items.patternProperties"},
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

const listSchema = `{
	"type": "object",
	"properties": {
		"ports": {"type": "array", "items": {"type": "integer", "minimum": 1}, "uniqueItems": true, "maxItems": 3},
		"ratios": {"type": "array", "items": {"type": "number"}},
		"flags": {"type": "array", "items": {"type": "boolean"}},
		"names": {"type": "array", "items": {"type": "string", "minLength": 1, "maxLength": 3, "pattern": "^[a-z]+$"}},
		"envs": {"type": "array", "items": {"enum": ["dev", "prod"]}},
		"hosts": {"type": "array", "items": {"type": "object", "additionalProperties": false,
			"properties": {"name": {"type": "string", "title": "Host"}, "port": {"type": "integer", "minimum": 1, "exclusiveMaximum": 65536}, "tls": {"type": "boolean"}, "env": {"type": "string", "enum": ["dev", "prod"]}},
			"required": ["name"]}},
		"tags": {"type": "array", "items": {"type": "object"}},
		"limits": {"type": "array", "items": {"type": "object", "properties": {"name": {"type": "string"}}, "additionalProperties": {"type": "integer", "minimum": 0}}}
	}
}`

func TestParseFormItems(t *testing.T) {
	form, err := ParseForm(json.RawMessage(listSchema))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"ports": TypeInteger, "ratios": TypeNumber, "flags": TypeBoolean, "names": TypeString, "envs": TypeString, "hosts": TypeObject}
	for name, typ := range want {
		f, _ := form.Field(name)
		if f.Items == nil || f.Items.Type != typ {
			t.Fatalf("%s items = %+v, want type %s", name, f.Items, typ)
		}
	}
	envs, _ := form.Field("envs")
	if !reflect.DeepEqual(envs.Items.Enum, []string{"dev", "prod"}) || !reflect.DeepEqual(envs.Enum, envs.Items.Enum) {
		t.Fatalf("envs = %+v, items %+v", envs, envs.Items)
	}
	hosts, _ := form.Field("hosts")
	var cols []string
	for _, c := range hosts.Items.Columns {
		cols = append(cols, c.Name+":"+c.Type)
	}
	if want := []string{"name:string", "port:integer", "tls:boolean", "env:string"}; !reflect.DeepEqual(cols, want) {
		t.Fatalf("columns = %v, want %v, in the schema's order", cols, want)
	}
	if c := hosts.Items.Columns; !c[0].Required || c[1].Required || c[0].Title != "Host" || !reflect.DeepEqual(c[3].Enum, []string{"dev", "prod"}) {
		t.Fatalf("columns = %+v", c)
	}
	ports, _ := form.Field("ports")
	if ports.Enum != nil || ports.Items.Minimum == nil || *ports.Items.Minimum != 1 || ports.Minimum != nil {
		t.Fatalf("ports = %+v, items %+v: want the items' minimum 1 and no enum", ports, ports.Items)
	}
	names, _ := form.Field("names")
	if it := names.Items; it.MinLength == nil || *it.MinLength != 1 || it.MaxLength == nil || *it.MaxLength != 3 || it.Pattern != "^[a-z]+$" {
		t.Fatalf("names items = %+v, want their length bounds and pattern", it)
	}
	if port := hosts.Items.Columns[1]; port.Minimum == nil || *port.Minimum != 1 || port.ExclusiveMaximum == nil || *port.ExclusiveMaximum != 65536 {
		t.Fatalf("port column = %+v, want its bounds", port)
	}
	if hosts.Items.Extra != nil {
		t.Fatalf("hosts allow other keys %+v, with additionalProperties false", hosts.Items.Extra)
	}
	tags, _ := form.Field("tags")
	if it := tags.Items; it.Type != TypeObject || len(it.Columns) != 0 || it.Extra == nil || it.Extra.Type != "" {
		t.Fatalf("tags items = %+v, want free keys of any value", it)
	}
	limits, _ := form.Field("limits")
	if x := limits.Items.Extra; x == nil || x.Type != TypeInteger || x.Minimum == nil || *x.Minimum != 0 || len(limits.Items.Columns) != 1 {
		t.Fatalf("limits items = %+v, want a name column and other keys of whole numbers from 0", limits.Items)
	}
}

// TestFormListValues checks lists as the page sends them, JSON values, and
// as text, the fallback: each item is read and checked as the items' type.
func TestFormListValues(t *testing.T) {
	form, err := ParseForm(json.RawMessage(listSchema))
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		field string
		value any
		want  any
		err   string
	}{
		{"ports", []any{80.0, 443.0}, []any{int64(80), int64(443)}, ""},
		{"ports", "80, 443", []any{int64(80), int64(443)}, ""},
		{"ports", "80\n8080", []any{int64(80), int64(8080)}, ""},
		{"ports", "[80, 443]", []any{int64(80), int64(443)}, ""},
		{"ports", []any{80.0, "http"}, nil, `[1]: "http" is not a whole number`},
		{"ports", "80, http", nil, "not a whole number"},
		{"ports", []any{80.5}, nil, "not a whole number"},
		{"ports", []any{0.0}, nil, "below minimum 1"},
		{"ports", []any{80.0, 80.0}, nil, "items 0 and 1 are equal"},
		{"ports", []any{1.0, 2.0, 3.0, 4.0}, nil, "maxItems"},
		{"ratios", "0.5, 2e1", []any{0.5, int64(20)}, ""},
		{"flags", "yes, false", []any{true, false}, ""},
		{"flags", []any{true, "maybe"}, nil, "not true or false"},
		{"names", "a, b", []any{"a", "b"}, ""},
		{"names", []any{"a", 3.0}, nil, "not a string"},
		{"names", []any{"abcd"}, nil, `[0]: "abcd" is 4 characters, above maxLength 3`},
		{"names", []any{"a1"}, nil, `[0]: "a1" does not match pattern`},
		{"hosts", []any{map[string]any{"name": "a", "port": 0.0}}, nil, "[0].port: 0 is below minimum 1"},
		{"hosts", []any{map[string]any{"name": "a", "port": 65536.0}}, nil, "[0].port: 65536 is not below 65536"},
		{"tags", []any{map[string]any{"env": "dev", "n": 3.0, "ok": true, "deep": map[string]any{"x": 1.0}}}, []any{map[string]any{"env": "dev", "n": int64(3), "ok": true, "deep": map[string]any{"x": int64(1)}}}, ""},
		{"tags", []any{"dev"}, nil, "not an object"},
		{"limits", []any{map[string]any{"name": "a", "cpu": 2.0}}, []any{map[string]any{"name": "a", "cpu": int64(2)}}, ""},
		{"limits", []any{map[string]any{"name": "a", "cpu": "two"}}, nil, `[0].cpu: "two" is not a whole number`},
		{"limits", []any{map[string]any{"name": "a", "cpu": -1.0}}, nil, "[0].cpu: -1 is below minimum 0"},
		{"envs", []any{"dev"}, []any{"dev"}, ""},
		{"envs", []any{"dev", "qa"}, nil, `"qa" is not one of "dev", "prod"`},
		{"hosts", []any{map[string]any{"name": "a", "port": 22.0, "tls": true, "env": "prod"}}, []any{map[string]any{"name": "a", "port": int64(22), "tls": true, "env": "prod"}}, ""},
		{"hosts", `[{"name": "a"}]`, []any{map[string]any{"name": "a"}}, ""},
		{"hosts", []any{map[string]any{"port": 22.0}}, nil, "name"},
		{"hosts", []any{map[string]any{"name": "a", "port": "ssh"}}, nil, `[0].port: "ssh" is not a whole number`},
		{"hosts", []any{map[string]any{"name": "a", "env": "qa"}}, nil, `"qa" is not one of`},
		{"hosts", []any{map[string]any{"name": "a", "extra": 1.0}}, nil, "has extra, which the schema does not allow"},
		{"hosts", []any{map[string]any{"name": map[string]any{}}}, nil, "not a string"},
		{"hosts", "a, b", nil, "not an array"},
	}
	for _, c := range cases {
		t.Run(c.field+"="+jsonText(c.value), func(t *testing.T) {
			f, _ := form.Field(c.field)
			got, err := f.Check(c.value)
			if c.err != "" {
				var fe *FieldError
				if !errors.As(err, &fe) || fe.Field != c.field || !strings.Contains(err.Error(), c.err) {
					t.Fatalf("Check() = %v, %v; want a field error containing %q", got, err, c.err)
				}
				return
			}
			if err != nil || !reflect.DeepEqual(got, c.want) {
				t.Fatalf("Check() = %#v, %v; want %#v", got, err, c.want)
			}
		})
	}
}

func TestKeyOrder(t *testing.T) {
	raw := []byte(`{"a":1,"properties":{"x":{"items":{"properties":{"q":1,"p":2}}},"y":{}}}`)
	if got := keyOrder(raw, "properties"); !reflect.DeepEqual(got, []string{"x", "y"}) {
		t.Fatalf("top = %v", got)
	}
	if got := keyOrder(raw, "properties", "x", "items", "properties"); !reflect.DeepEqual(got, []string{"q", "p"}) {
		t.Fatalf("nested = %v", got)
	}
	if got := keyOrder(raw, "properties", "y", "items", "properties"); got != nil {
		t.Fatalf("missing = %v", got)
	}
}
