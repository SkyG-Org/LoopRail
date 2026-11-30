package specdoc

import "github.com/SkyG-Org/Looprail/looprail/internal/spec/schema"

// schemaRef is the `schema` of a declaration: a table, never a boolean, that
// holds no description of its own, since the description stands beside it.
var schemaRef = map[string]any{
	"$ref":       "#/$defs/schema",
	"type":       "object",
	"properties": map[string]any{"description": false},
}

// schemaDef is `$defs/schema`, a restricted meta-schema of the keywords
// LRP-0031 lets a schema hold. It is recursive: a keyword that holds a schema
// refers to it. It leaves to the loader what a schema cannot say, such as a
// lower bound above an upper bound, a keyword that applies to another type
// than the schema's, and a pattern that is not RE2.
func schemaDef() map[string]any {
	types := []string{"string", "integer", "number", "boolean", "array", "object"}
	ref := map[string]any{"$ref": "#/$defs/schema"}
	whole := map[string]any{"type": "integer", "minimum": 0}
	strs := map[string]any{"type": "array", "items": map[string]any{"type": "string"}}
	list := map[string]any{"type": "array", "items": ref, "minItems": 1}
	table := map[string]any{"type": "object", "additionalProperties": ref}
	props := map[string]any{
		"$schema": map[string]any{"const": schema.Draft},
		"type": map[string]any{"anyOf": []any{
			map[string]any{"enum": types},
			map[string]any{"type": "array", "items": map[string]any{"enum": types}, "minItems": 1},
		}},
		"enum":              map[string]any{"type": "array", "minItems": 1},
		"const":             true,
		"multipleOf":        map[string]any{"type": "number"},
		"pattern":           map[string]any{"type": "string"},
		"uniqueItems":       map[string]any{"type": "boolean"},
		"required":          strs,
		"dependentRequired": map[string]any{"type": "object", "additionalProperties": strs},
		"$comment":          map[string]any{"type": "string"},
		"title":             map[string]any{"type": "string"},
		"description":       map[string]any{"type": "string"},
		"examples":          map[string]any{"type": "array"},
		"deprecated":        map[string]any{"type": "boolean"},
		"readOnly":          map[string]any{"type": "boolean"},
		"writeOnly":         map[string]any{"type": "boolean"},
	}
	for _, k := range []string{"minimum", "maximum", "exclusiveMinimum", "exclusiveMaximum"} {
		props[k] = map[string]any{"type": "number"}
	}
	for _, k := range []string{"minLength", "maxLength", "minItems", "maxItems", "minContains", "maxContains", "minProperties", "maxProperties"} {
		props[k] = whole
	}
	for _, k := range []string{"additionalProperties", "propertyNames", "items", "contains", "not", "if", "then", "else", "unevaluatedItems", "unevaluatedProperties"} {
		props[k] = ref
	}
	for _, k := range []string{"prefixItems", "allOf", "anyOf", "oneOf"} {
		props[k] = list
	}
	for _, k := range []string{"properties", "patternProperties", "dependentSchemas"} {
		props[k] = table
	}
	return map[string]any{
		"description":          "A JSON Schema, draft 2020-12, of the keywords a looprail schema may hold. A keyword that holds a schema holds one that follows these same rules, or `true` or `false`.",
		"type":                 []string{"object", "boolean"},
		"properties":           props,
		"additionalProperties": false,
	}
}
