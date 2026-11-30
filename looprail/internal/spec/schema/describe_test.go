package schema

import "testing"

func TestTypeName(t *testing.T) {
	tests := []struct {
		name   string
		schema M
		want   string
	}{
		{"string", M{"type": "string"}, "a string"},
		{"integer", M{"type": "integer"}, "a whole number"},
		{"number", M{"type": "number"}, "a number"},
		{"boolean", M{"type": "boolean"}, "true or false"},
		{"array", M{"type": "array"}, "an array"},
		{"object", M{"type": "object"}, "an object"},
		{"a list", M{"type": L{"string", "array"}}, "a string or an array"},
		{"three", M{"type": L{"string", "integer", "boolean"}}, "a string or a whole number or true or false"},
		{"an enum", M{"enum": L{"a"}}, "a value"},
		{"no type", M{}, "a value"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := parse(t, tt.schema).TypeName(); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
	if got := TypeName("integer", "number"); got != "a whole number or a number" {
		t.Errorf("got %q", got)
	}
}

func TestDescribe(t *testing.T) {
	tests := []struct {
		name   string
		schema M
		want   string
	}{
		{"string", M{"type": "string"}, "string"},
		{"integer", M{"type": "integer"}, "integer"},
		{"number", M{"type": "number"}, "number"},
		{"boolean", M{"type": "boolean"}, "boolean"},
		{"array", M{"type": "array"}, "array"},
		{"object", M{"type": "object"}, "object"},
		{"integer with a minimum", M{"type": "integer", "minimum": int64(1)}, "integer, minimum 1"},
		{"number with bounds", M{"type": "number", "exclusiveMinimum": int64(0), "maximum": 1.5, "multipleOf": 0.5}, "number, above 0, maximum 1.5, multiple of 0.5"},
		{"a whole float bound", M{"type": "integer", "minimum": 1.0}, "integer, minimum 1"},
		{"string with lengths", M{"type": "string", "minLength": int64(1), "maxLength": int64(8)}, "string, minLength 1, maxLength 8"},
		{"string with a pattern", M{"type": "string", "pattern": "^[a-z]+$"}, "string, pattern ^[a-z]+$"},
		{"array of strings", M{"type": "array", "items": M{"type": "string"}, "maxItems": int64(3), "uniqueItems": true}, "array of string, maxItems 3, unique items"},
		{"object with required", M{"type": "object", "required": L{"title", "line"}}, "object, required title, line"},
		{"a list of types", M{"type": L{"string", "integer"}}, "string or integer"},
		{"enum of strings", M{"type": "string", "enum": L{"fast", "full"}}, "one of fast, full"},
		{"enum of numbers", M{"enum": L{int64(1), 2.5}}, "one of 1, 2.5"},
		{"const string", M{"const": "fast"}, "exactly fast"},
		{"const number", M{"type": "integer", "const": int64(3)}, "exactly 3"},
		{"no type", M{}, "any value"},
		{"no type with a bound", M{"minLength": int64(2)}, "any value, minLength 2"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := parse(t, tt.schema).Describe(); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}
