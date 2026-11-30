package spec

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec/schema"
)

// This file is scaffolding for LRP-0031: a 0.x declaration is turned into the
// schema the run reads, by the table of the migration guide to 1.0.0. Loading
// reads `schema` instead and deletes it, with Decl.

// table is the JSON Schema of the declaration, by the guide's table: int is
// integer, float is number, bool is boolean, list is array, an enum is a
// string with enum, the bounds are minimum, maximum, minLength and maxLength,
// and items is an object schema with every field required.
func (d *Decl) table() map[string]any {
	t := map[string]any{}
	switch d.Type {
	case "string":
		t["type"] = "string"
	case "enum":
		t["type"] = "string"
		values := make([]any, len(d.Values))
		for i, v := range d.Values {
			values[i] = v
		}
		t["enum"] = values
	case "bool":
		t["type"] = "boolean"
	case "int":
		t["type"] = "integer"
	case "float":
		t["type"] = "number"
	case "list":
		t["type"] = "array"
	}
	if d.MinLength != nil {
		t["minLength"] = int64(*d.MinLength)
	}
	if d.MaxLength != nil {
		t["maxLength"] = int64(*d.MaxLength)
	}
	if d.Min != nil {
		t["minimum"] = bound(d.Type, *d.Min)
	}
	if d.Max != nil {
		t["maximum"] = bound(d.Type, *d.Max)
	}
	if d.Items != nil {
		required := make([]any, 0, len(d.Items))
		props := make(map[string]any, len(d.Items))
		for _, name := range sortedKeys(d.Items) {
			required = append(required, name)
			field := d.Items[name].table()
			if desc := d.Items[name].Description; desc != "" {
				field["description"] = desc
			}
			props[name] = field
		}
		t["items"] = map[string]any{"type": "object", "required": required, "properties": props}
	}
	return t
}

// bound is a bound as the schema holds it: a whole number for an int.
func bound(typ string, f float64) any {
	if typ == "int" {
		return int64(f)
	}
	return f
}

// build sets the schema of a declaration that passed its checks. It reports
// the problems the load rules of the schema find, which a declaration that
// passed does not have.
func (d *Decl) build() error {
	s, problems := schema.Parse(d.table())
	if len(problems) > 0 {
		return problems[0]
	}
	d.Schema = s
	return nil
}

// checkDecl reports what is wrong with the declaration itself, as check does,
// and then builds its schema and checks the default against it.
func (d *Decl) checkDecl(types []string) []FieldError {
	errs := d.check(types)
	if len(errs) > 0 {
		return errs
	}
	if err := d.build(); err != nil {
		return []FieldError{atErr("schema", "", err)}
	}
	if d.Default != nil {
		if _, err := d.Schema.Check(Normalize(plain(d.Default))); err != nil {
			return []FieldError{at("default", ruleDefault, err)}
		}
	}
	return nil
}

// schemaDecl is the declaration of an output a kind sets itself, written as the
// schema directly.
func schemaDecl(table map[string]any) *Decl {
	s, problems := schema.Parse(table)
	if len(problems) > 0 {
		panic(fmt.Sprintf("spec: built-in schema: %s", problems[0]))
	}
	return &Decl{Schema: s}
}

// typeDecl is the declaration of a value of one JSON Schema type.
func typeDecl(typ string) *Decl {
	return schemaDecl(map[string]any{"type": typ})
}

// statusDecl is `status`: one of the statuses.
func statusDecl() *Decl {
	values := make([]any, len(Statuses))
	for i, s := range Statuses {
		values[i] = s
	}
	return schemaDecl(map[string]any{"enum": values})
}

// valueTexts lists values as a message shows them: a string as it is, any
// other value as JSON.
func valueTexts(values []any) []string {
	out := make([]string, len(values))
	for i, v := range values {
		if s, ok := v.(string); ok {
			out[i] = s
			continue
		}
		b, _ := json.Marshal(v)
		out[i] = string(b)
	}
	return out
}

// typeWords names the type of a schema as a state_update message does: the
// values of an enum or const, or the type as the value messages name it.
func typeWords(s *schema.Schema) string {
	if values, ok := s.Values(); ok {
		return "one of " + strings.Join(valueTexts(values), ", ")
	}
	return s.TypeName()
}

// hasValue reports whether values holds the string s.
func hasValue(values []any, s string) bool {
	return slices.Contains(values, any(s))
}

// jsonType is the JSON Schema type of a 0.x type name.
func jsonType(typ string) string {
	switch typ {
	case "int":
		return "integer"
	case "float":
		return "number"
	case "bool":
		return "boolean"
	case "list":
		return "array"
	}
	return typ
}
