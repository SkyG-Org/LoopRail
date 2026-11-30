package schema

import (
	"strings"
)

// TypeName is the type of the schema as a message names it: `a string`, `a
// whole number`, `a number`, `true or false`, `an array` or `an object`, several
// joined with `or`. A schema with no type is `a value`.
func (s *Schema) TypeName() string {
	types := s.Types()
	if len(types) == 0 {
		return "a value"
	}
	return TypeName(types...)
}

// Describe is the one line that says what to enter in a form or a list of
// inputs: the type and the bounds a person needs, such as `integer, minimum 1`
// or `one of fast, full`. What it cannot say is left to the schema's JSON.
func (s *Schema) Describe() string {
	t := s.Table()
	if values, ok := s.Values(); ok {
		texts := make([]string, len(values))
		for i, v := range values {
			texts[i] = plain(v)
		}
		if _, isConst := t["const"]; isConst && len(t) > 0 && t["enum"] == nil {
			return "exactly " + texts[0]
		}
		return "one of " + strings.Join(texts, ", ")
	}
	parts := []string{kindWords(s)}
	if items := s.Items(); items != nil && strings.Contains(parts[0], "array") && len(items.Types()) > 0 {
		parts[0] += " of " + kindWords(items)
	}
	for _, kw := range describedBounds {
		if v, ok := t[kw.key]; ok {
			if flag, isBool := v.(bool); isBool {
				if flag {
					parts = append(parts, kw.label)
				}
				continue
			}
			parts = append(parts, kw.label+" "+plain(v))
		}
	}
	if names, ok := asList(t["required"]); ok && len(names) > 0 {
		list := make([]string, len(names))
		for i, n := range names {
			list[i] = plain(n)
		}
		parts = append(parts, "required "+strings.Join(list, ", "))
	}
	return strings.Join(parts, ", ")
}

// describedBounds are the keywords Describe names, in order.
var describedBounds = []struct{ key, label string }{
	{"minimum", "minimum"}, {"exclusiveMinimum", "above"},
	{"maximum", "maximum"}, {"exclusiveMaximum", "below"},
	{"multipleOf", "multiple of"},
	{"minLength", "minLength"}, {"maxLength", "maxLength"}, {"pattern", "pattern"},
	{"minItems", "minItems"}, {"maxItems", "maxItems"}, {"uniqueItems", "unique items"},
	{"minProperties", "minProperties"}, {"maxProperties", "maxProperties"},
}

// kindWords names the types of a schema as a form does: integer, string, or
// several joined with `or`.
func kindWords(s *Schema) string {
	types := s.Types()
	if len(types) == 0 {
		return "any value"
	}
	return strings.Join(types, " or ")
}

// plain is a value as a person types it: a string without quotes.
func plain(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return jsonText(normalize(v))
}
