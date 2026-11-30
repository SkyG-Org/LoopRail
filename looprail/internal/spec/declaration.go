package spec

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec/schema"
)

// Declaration declares an input, an output or a state entry (LRP-0031): what it
// means, the JSON Schema of its value and, on an input or a state entry, the
// value it has when none is given.
type Declaration struct {
	Description string `toml:"description"`
	Default     any    `toml:"default"`
	// Written is the schema as the file wrote it, until the declaration is
	// checked.
	Written any `toml:"schema"`

	// Schema is the schema the declaration holds, once it passed its checks.
	// A run checks every value against it.
	Schema *schema.Schema `toml:"-"`
}

// removedFields are the fields of a 0.x declaration, which LRP-0031 moved into
// schema.
var removedFields = []string{"type", "values", "min", "max", "min_length", "max_length", "items"}

// check reads the declaration's schema and checks its default against it. It
// reports what the schema's load rules find, each error under field.schema down
// to the keyword. The declaration always ends up with a schema, so a check
// that follows never reads a nil one.
func (d *Declaration) check(field string) []FieldError {
	if d.Written == nil {
		d.Schema = emptySchema()
		return []FieldError{at(field+".schema", ruleSchemaRequired)}
	}
	s, problems := schema.Parse(plain(d.Written))
	if len(problems) > 0 {
		d.Schema = s
		if s == nil {
			d.Schema = emptySchema()
		}
		errs := make([]FieldError, len(problems))
		for i, p := range problems {
			f := field + ".schema"
			if p.Path != "" {
				f += "." + p.Path
			}
			errs[i] = at(f, schemaRules[p.Rule], p.Message)
		}
		return errs
	}
	d.Schema = s
	if d.Default != nil {
		if _, err := s.Check(Normalize(plain(d.Default))); err != nil {
			return []FieldError{at(field+".default", ruleDefault, err)}
		}
	}
	return nil
}

func emptySchema() *schema.Schema {
	s, _ := schema.Parse(map[string]any{})
	return s
}

// schemaDecl is the declaration of an output a kind sets itself, written as the
// schema directly.
func schemaDecl(table map[string]any) *Declaration {
	s, problems := schema.Parse(table)
	if len(problems) > 0 {
		panic(fmt.Sprintf("spec: built-in schema: %s", problems[0]))
	}
	return &Declaration{Schema: s}
}

// typeDecl is the declaration of a value of one JSON Schema type.
func typeDecl(typ string) *Declaration {
	return schemaDecl(map[string]any{"type": typ})
}

// statusDecl is `status`: one of the statuses.
func statusDecl() *Declaration {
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
