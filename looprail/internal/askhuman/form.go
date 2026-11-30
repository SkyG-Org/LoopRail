package askhuman

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
)

// Form is a form question's schema: a flat object of fields.
type Form struct {
	Fields   []Field
	resolved *jsonschema.Resolved
}

// Field is one property of a form's schema, as a front end draws it.
type Field struct {
	Name        string
	Type        string
	Title       string
	Description string
	// Enum holds the values of a string enum, or of an array's items.
	Enum    []string
	Default any
	// Required reports a name the schema's required lists.
	Required bool

	Minimum, Maximum                   *float64
	ExclusiveMinimum, ExclusiveMaximum *float64
	MinLength, MaxLength               *int
	MinItems, MaxItems                 *int
	Pattern                            string
	UniqueItems                        bool

	resolved *jsonschema.Resolved
}

// FieldError is a problem with one field of a form's answer.
type FieldError struct {
	Field   string
	Message string
}

func (e *FieldError) Error() string {
	return fmt.Sprintf("field %q: %s", e.Field, e.Message)
}

// SchemaError is a form schema outside the subset. Property is empty for a
// problem at the schema's top.
type SchemaError struct {
	Property string
	Keyword  string
	Message  string
}

func (e *SchemaError) Error() string {
	at := "the schema"
	if e.Property != "" {
		at = fmt.Sprintf("property %q", e.Property)
	}
	if e.Keyword != "" {
		return fmt.Sprintf("%s: keyword %q %s", at, e.Keyword, e.Message)
	}
	return fmt.Sprintf("%s: %s", at, e.Message)
}

// The types a field may have.
const (
	TypeString  = "string"
	TypeNumber  = "number"
	TypeInteger = "integer"
	TypeBoolean = "boolean"
	TypeArray   = "array"
)

var fieldTypes = []string{TypeString, TypeNumber, TypeInteger, TypeBoolean, TypeArray}

var topKeywords = []string{"type", "properties", "required", "title", "description", "additionalProperties"}

var commonKeywords = []string{"type", "title", "description", "default"}

var typeKeywords = map[string][]string{
	TypeString:  {"enum", "minLength", "maxLength", "pattern"},
	TypeNumber:  {"minimum", "maximum", "exclusiveMinimum", "exclusiveMaximum"},
	TypeInteger: {"minimum", "maximum", "exclusiveMinimum", "exclusiveMaximum"},
	TypeBoolean: {},
	TypeArray:   {"items", "minItems", "maxItems", "uniqueItems"},
}

// ParseForm reads a form schema, refuses what is outside the subset with the
// property and the keyword, and returns its fields in the order the schema
// lists them.
func ParseForm(raw json.RawMessage) (*Form, error) {
	var top map[string]any
	if err := json.Unmarshal(raw, &top); err != nil || top == nil {
		return nil, &SchemaError{Message: "is not a JSON object"}
	}
	if err := checkTop(top); err != nil {
		return nil, err
	}
	order := propertyOrder(raw)
	props := top["properties"].(map[string]any)
	for _, name := range order {
		if err := checkProperty(name, props[name]); err != nil {
			return nil, err
		}
	}
	var s jsonschema.Schema
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, &SchemaError{Message: err.Error()}
	}
	resolved, err := s.Resolve(&jsonschema.ResolveOptions{ValidateDefaults: true})
	if err != nil {
		return nil, &SchemaError{Message: err.Error()}
	}
	form := &Form{resolved: resolved}
	for _, name := range order {
		f, err := newField(name, s.Properties[name], slices.Contains(s.Required, name))
		if err != nil {
			return nil, err
		}
		form.Fields = append(form.Fields, f)
	}
	return form, nil
}

func checkTop(top map[string]any) error {
	for _, k := range sortedKeys(top) {
		if !slices.Contains(topKeywords, k) {
			return &SchemaError{Keyword: k, Message: "is outside the form subset"}
		}
	}
	if top["type"] != "object" {
		return &SchemaError{Keyword: "type", Message: `must be "object"`}
	}
	if ap, ok := top["additionalProperties"]; ok && ap != false {
		return &SchemaError{Keyword: "additionalProperties", Message: "may only be false"}
	}
	props, ok := top["properties"].(map[string]any)
	if !ok || len(props) == 0 {
		return &SchemaError{Keyword: "properties", Message: "must be an object with at least one property"}
	}
	if req, ok := top["required"]; ok {
		list, ok := req.([]any)
		if !ok {
			return &SchemaError{Keyword: "required", Message: "must be a list of property names"}
		}
		for _, n := range list {
			name, ok := n.(string)
			if !ok {
				return &SchemaError{Keyword: "required", Message: "must be a list of property names"}
			}
			if _, ok := props[name]; !ok {
				return &SchemaError{Keyword: "required", Message: fmt.Sprintf("names %q, which is not a property", name)}
			}
		}
	}
	return nil
}

func checkProperty(name string, v any) error {
	p, ok := v.(map[string]any)
	if !ok {
		return &SchemaError{Property: name, Message: "must be an object"}
	}
	t, ok := p["type"].(string)
	if t == "object" {
		return &SchemaError{Property: name, Keyword: "type", Message: `may not be "object": a form is flat`}
	}
	for _, k := range sortedKeys(p) {
		if !anyTypeKeyword(k) {
			return &SchemaError{Property: name, Keyword: k, Message: "is outside the form subset"}
		}
	}
	if !ok || !slices.Contains(fieldTypes, t) {
		return &SchemaError{Property: name, Keyword: "type", Message: "must be one of " + strings.Join(fieldTypes, ", ")}
	}
	allowed := append(slices.Clone(commonKeywords), typeKeywords[t]...)
	for _, k := range sortedKeys(p) {
		if !slices.Contains(allowed, k) {
			return &SchemaError{Property: name, Keyword: k, Message: "is outside the form subset for a " + t}
		}
	}
	if e, ok := p["enum"]; ok && !stringList(e) {
		return &SchemaError{Property: name, Keyword: "enum", Message: "must be a list of strings"}
	}
	if pat, ok := p["pattern"].(string); ok {
		if _, err := regexp.Compile(pat); err != nil {
			return &SchemaError{Property: name, Keyword: "pattern", Message: "is not a valid regular expression"}
		}
	}
	if t == TypeArray {
		return checkItems(name, p["items"])
	}
	return nil
}

func anyTypeKeyword(k string) bool {
	if slices.Contains(commonKeywords, k) {
		return true
	}
	for _, kws := range typeKeywords {
		if slices.Contains(kws, k) {
			return true
		}
	}
	return false
}

func checkItems(name string, v any) error {
	items, ok := v.(map[string]any)
	if !ok {
		return &SchemaError{Property: name, Keyword: "items", Message: "must be an enum of strings"}
	}
	for _, k := range sortedKeys(items) {
		if k != "type" && k != "enum" {
			return &SchemaError{Property: name, Keyword: "items." + k, Message: "is outside the form subset"}
		}
	}
	if t, ok := items["type"]; ok && t != TypeString {
		return &SchemaError{Property: name, Keyword: "items.type", Message: `must be "string"`}
	}
	if !stringList(items["enum"]) {
		return &SchemaError{Property: name, Keyword: "items.enum", Message: "must be a list of strings"}
	}
	return nil
}

func stringList(v any) bool {
	list, ok := v.([]any)
	if !ok || len(list) == 0 {
		return false
	}
	for _, x := range list {
		if _, ok := x.(string); !ok {
			return false
		}
	}
	return true
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// propertyOrder is the names of the top's properties in the order the JSON
// lists them, each once. Decoding into a map would lose the order.
func propertyOrder(raw []byte) []string {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil
	}
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return nil
		}
		if key != "properties" {
			var skip json.RawMessage
			if dec.Decode(&skip) != nil {
				return nil
			}
			continue
		}
		if t, err := dec.Token(); err != nil || t != json.Delim('{') {
			return nil
		}
		var names []string
		for dec.More() {
			name, err := dec.Token()
			if err != nil {
				return nil
			}
			var skip json.RawMessage
			if dec.Decode(&skip) != nil {
				return nil
			}
			if s, ok := name.(string); ok && !slices.Contains(names, s) {
				names = append(names, s)
			}
		}
		return names
	}
	return nil
}

func newField(name string, s *jsonschema.Schema, required bool) (Field, error) {
	f := Field{
		Name:             name,
		Type:             s.Type,
		Title:            s.Title,
		Description:      s.Description,
		Required:         required,
		Minimum:          s.Minimum,
		Maximum:          s.Maximum,
		ExclusiveMinimum: s.ExclusiveMinimum,
		ExclusiveMaximum: s.ExclusiveMaximum,
		MinLength:        s.MinLength,
		MaxLength:        s.MaxLength,
		MinItems:         s.MinItems,
		MaxItems:         s.MaxItems,
		Pattern:          s.Pattern,
		UniqueItems:      s.UniqueItems,
	}
	enum := s.Enum
	if s.Items != nil {
		enum = s.Items.Enum
	}
	for _, v := range enum {
		f.Enum = append(f.Enum, v.(string))
	}
	if len(s.Default) > 0 {
		if err := json.Unmarshal(s.Default, &f.Default); err != nil {
			return Field{}, &SchemaError{Property: name, Keyword: "default", Message: "is not JSON"}
		}
	}
	resolved, err := s.Resolve(nil)
	if err != nil {
		return Field{}, &SchemaError{Property: name, Message: err.Error()}
	}
	f.resolved = resolved
	return f, nil
}

// Field is the form's field of that name.
func (f *Form) Field(name string) (*Field, bool) {
	for i := range f.Fields {
		if f.Fields[i].Name == name {
			return &f.Fields[i], true
		}
	}
	return nil, false
}

// FromText turns what a person typed into the field's value and checks it.
// A number is digits, a boolean true, false, yes or no, and an array a JSON
// list of strings or its values separated by commas or new lines.
func (f *Field) FromText(text string) (any, error) {
	v, err := f.parse(text)
	if err != nil {
		return nil, err
	}
	return f.Check(v)
}

func (f *Field) parse(text string) (any, error) {
	trimmed := strings.TrimSpace(text)
	switch f.Type {
	case TypeInteger:
		n, err := strconv.ParseInt(trimmed, 10, 64)
		if err != nil {
			return nil, f.fail("%q is not a whole number", text)
		}
		return n, nil
	case TypeNumber:
		n, err := strconv.ParseFloat(trimmed, 64)
		if err != nil || math.IsInf(n, 0) || math.IsNaN(n) {
			return nil, f.fail("%q is not a number", text)
		}
		return n, nil
	case TypeBoolean:
		b, ok := parseYesNo(trimmed)
		if !ok {
			return nil, f.fail("%q is not true or false", text)
		}
		return b, nil
	case TypeArray:
		list, ok := splitList(text)
		if !ok {
			return nil, f.fail("%q is not a list of values", text)
		}
		return list, nil
	}
	return text, nil
}

// Check checks a value for the field: a JSON value of its type, or text,
// which FromText reads, for a field that is not a string. It returns the
// value as the answer holds it.
func (f *Field) Check(v any) (any, error) {
	if s, ok := v.(string); ok && f.Type != TypeString {
		parsed, err := f.parse(s)
		if err != nil {
			return nil, err
		}
		v = parsed
	}
	if list, ok := v.([]string); ok {
		v = anyList(list)
	}
	if f.Type == TypeArray {
		if list, ok := v.([]any); ok {
			if err := f.checkItems(list); err != nil {
				return nil, err
			}
		}
	}
	if err := f.resolved.Validate(v); err != nil {
		return nil, f.fail("%s", f.explain(v))
	}
	return v, nil
}

func (f *Field) checkItems(list []any) error {
	for _, x := range list {
		s, ok := x.(string)
		if !ok || !slices.Contains(f.Enum, s) {
			return f.fail("%s is not one of %s", jsonText(x), strings.Join(f.Enum, ", "))
		}
	}
	return nil
}

// explain says why a value the field's schema refused does not fit, in the
// words of a form rather than of the validator.
func (f *Field) explain(v any) string {
	var rules []string
	switch f.Type {
	case TypeString:
		rules = append(rules, "a string")
		if len(f.Enum) > 0 {
			rules = []string{"one of " + strings.Join(f.Enum, ", ")}
		}
		rules = addInt(rules, "at least %d characters", f.MinLength)
		rules = addInt(rules, "at most %d characters", f.MaxLength)
		if f.Pattern != "" {
			rules = append(rules, "matching "+f.Pattern)
		}
	case TypeNumber, TypeInteger:
		rules = append(rules, map[string]string{TypeNumber: "a number", TypeInteger: "a whole number"}[f.Type])
		rules = addFloat(rules, "at least %s", f.Minimum)
		rules = addFloat(rules, "at most %s", f.Maximum)
		rules = addFloat(rules, "above %s", f.ExclusiveMinimum)
		rules = addFloat(rules, "below %s", f.ExclusiveMaximum)
	case TypeBoolean:
		rules = append(rules, "true or false")
	case TypeArray:
		rules = append(rules, "a list of "+strings.Join(f.Enum, ", "))
		rules = addInt(rules, "at least %d of them", f.MinItems)
		rules = addInt(rules, "at most %d of them", f.MaxItems)
		if f.UniqueItems {
			rules = append(rules, "each once")
		}
	}
	return fmt.Sprintf("%s is not %s", jsonText(v), strings.Join(rules, ", "))
}

func addInt(rules []string, format string, n *int) []string {
	if n == nil {
		return rules
	}
	return append(rules, fmt.Sprintf(format, *n))
}

func addFloat(rules []string, format string, n *float64) []string {
	if n == nil {
		return rules
	}
	return append(rules, fmt.Sprintf(format, strconv.FormatFloat(*n, 'f', -1, 64)))
}

func (f *Field) fail(format string, args ...any) *FieldError {
	return &FieldError{Field: f.Name, Message: fmt.Sprintf(format, args...)}
}

// Value checks a form's answer: an object whose names are fields, each value
// fitting its field, with every required field. An empty string for a field
// that is not a string counts as left out. It returns the answer with each
// value as its field holds it.
func (f *Form) Value(values map[string]any) (map[string]any, error) {
	out, err := f.fields(values)
	if err != nil {
		return nil, err
	}
	for _, field := range f.Fields {
		if _, ok := out[field.Name]; field.Required && !ok {
			return nil, &FieldError{Field: field.Name, Message: "is required"}
		}
	}
	if err := f.resolved.Validate(out); err != nil {
		return nil, fmt.Errorf("the form does not fit its schema: %w", err)
	}
	return out, nil
}

// fields checks each value given against its field. Value checks that the
// required fields are there.
func (f *Form) fields(values map[string]any) (map[string]any, error) {
	out := map[string]any{}
	for _, name := range sortedKeys(values) {
		field, ok := f.Field(name)
		if !ok {
			return nil, &FieldError{Field: name, Message: "is not a field of the form"}
		}
		v := values[name]
		if s, isText := v.(string); isText && field.Type != TypeString && strings.TrimSpace(s) == "" {
			continue
		}
		checked, err := field.Check(v)
		if err != nil {
			return nil, err
		}
		out[name] = checked
	}
	return out, nil
}

func parseYesNo(s string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "yes", "true":
		return true, true
	case "no", "false":
		return false, true
	}
	return false, false
}

// splitList reads a JSON list of strings, or values separated by commas or
// new lines, dropping empty ones.
func splitList(text string) ([]any, bool) {
	trimmed := strings.TrimSpace(text)
	if strings.HasPrefix(trimmed, "[") {
		var list []string
		if err := json.Unmarshal([]byte(trimmed), &list); err != nil {
			return nil, false
		}
		return anyList(list), true
	}
	out := []any{}
	for _, part := range strings.FieldsFunc(trimmed, func(r rune) bool { return r == ',' || r == '\n' }) {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out, true
}

func anyList(list []string) []any {
	out := make([]any, len(list))
	for i, s := range list {
		out[i] = s
	}
	return out
}

func jsonText(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}
