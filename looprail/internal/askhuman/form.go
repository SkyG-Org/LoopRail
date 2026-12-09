package askhuman

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec/schema"
)

// Form is a form question's schema: a flat object of fields.
type Form struct {
	Fields []Field
	// schema is the whole object's schema, without its description or the
	// properties' defaults, which a looprail schema does not hold.
	schema *schema.Schema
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
	// Items is what an array's items are, nil for a field of another type.
	Items *Items
	// Required reports a name the schema's required lists.
	Required bool

	Minimum, Maximum                   *float64
	ExclusiveMinimum, ExclusiveMaximum *float64
	MinLength, MaxLength               *int
	MinItems, MaxItems                 *int
	Pattern                            string
	UniqueItems                        bool

	// schema is the property's schema without its default.
	schema *schema.Schema
}

// Items is what an array field's items are, as a front end draws them: one
// of the primitive types, or an object whose properties are each one of
// them, the columns of a grid.
type Items struct {
	// Field is the item: its Type, string, number, integer, boolean or
	// object, and for a primitive item its Enum and bounds.
	Field
	// Columns are an object item's properties, in the order the schema
	// lists them, each with its type, enum and bounds; Required marks a
	// name the item's required lists.
	Columns []Field
	// Extra is what an object item's other keys hold, the ones its
	// properties do not name: nil when it holds none, a Type of "" when
	// they may hold any value, else a primitive type with its bounds.
	Extra *Field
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
	TypeObject  = "object"
)

var fieldTypes = []string{TypeString, TypeNumber, TypeInteger, TypeBoolean, TypeArray}

// itemTypes are the types an array's items, and an object item's
// properties, may have.
var itemTypes = []string{TypeString, TypeNumber, TypeInteger, TypeBoolean}

// itemKeywords are what an array's items, and an object item's properties,
// take besides their type's keywords, and objectItemKeywords what an object
// item takes.
var (
	itemKeywords       = []string{"type", "title", "description"}
	objectItemKeywords = []string{"type", "title", "description", "properties", "required", "additionalProperties"}
)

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
// lists them. Inside the subset, the load rules of a looprail schema
// (internal/spec/schema) apply to each property and to the whole object.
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
	required, _ := top["required"].([]any)
	form := &Form{}
	bare := map[string]any{}
	for _, name := range order {
		f, err := newField(name, props[name].(map[string]any), slices.Contains(required, any(name)))
		if err != nil {
			return nil, err
		}
		if items, ok := props[name].(map[string]any)["items"].(map[string]any); ok && f.Type == TypeArray {
			f.Items = newItems(items, keyOrder(raw, "properties", name, "items", "properties"))
		}
		form.Fields = append(form.Fields, f)
		bare[name] = f.schema.Table()
	}
	// A looprail schema holds no description at its top, which a form's may.
	whole := maps.Clone(top)
	delete(whole, "description")
	whole["properties"] = bare
	s, problems := schema.Parse(whole)
	if len(problems) > 0 {
		return nil, &SchemaError{Keyword: problems[0].Path, Message: problems[0].Message}
	}
	form.schema = s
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

// checkItems checks an array's items: a primitive type, a string enum, or
// a flat object whose properties are each a primitive type.
func checkItems(name string, v any) error {
	types := strings.Join(itemTypes, ", ") + " or object"
	items, ok := v.(map[string]any)
	if !ok {
		return &SchemaError{Property: name, Keyword: "items", Message: "must be the schema of the items, of type " + types}
	}
	t, hasType := items["type"].(string)
	_, set := items["type"]
	if set && !hasType || !set && items["enum"] == nil {
		return &SchemaError{Property: name, Keyword: "items.type", Message: "must be one of " + types}
	}
	if !set {
		// An enum with no type is a string enum, as the subset always read it.
		t = TypeString
	}
	if t == TypeObject {
		return checkObjectItems(name, items)
	}
	return checkPrimitive(name, "items.", t, items)
}

// checkPrimitive checks the schema s of an item or of an object item's
// property, at prefix, of the primitive type t.
func checkPrimitive(name, prefix, t string, s map[string]any) error {
	if !slices.Contains(itemTypes, t) {
		return &SchemaError{Property: name, Keyword: prefix + "type", Message: "must be one of " + strings.Join(itemTypes, ", ") + ": an item holds no list"}
	}
	allowed := append(slices.Clone(itemKeywords), typeKeywords[t]...)
	for _, k := range sortedKeys(s) {
		if !slices.Contains(allowed, k) {
			return &SchemaError{Property: name, Keyword: prefix + k, Message: "is outside the form subset for a " + t}
		}
	}
	if e, ok := s["enum"]; ok && !stringList(e) {
		return &SchemaError{Property: name, Keyword: prefix + "enum", Message: "must be a list of strings"}
	}
	return nil
}

// checkObjectItems checks the schema of an object item: its properties,
// each a primitive type, the ones it requires, and its other keys, which
// additionalProperties allows as JSON Schema does: any value when it is
// left out or true, a primitive type when it is the schema of one, and none
// when it is false. An item that allows no other key names its properties.
func checkObjectItems(name string, items map[string]any) error {
	for _, k := range sortedKeys(items) {
		if !slices.Contains(objectItemKeywords, k) {
			return &SchemaError{Property: name, Keyword: "items." + k, Message: "is outside the form subset for an object item"}
		}
	}
	closed := false
	switch ap := items["additionalProperties"].(type) {
	case nil:
	case bool:
		closed = !ap
	case map[string]any:
		t, _ := ap["type"].(string)
		if err := checkPrimitive(name, "items.additionalProperties.", t, ap); err != nil {
			return err
		}
	default:
		return &SchemaError{Property: name, Keyword: "items.additionalProperties", Message: "must be true, false or the schema of a " + strings.Join(itemTypes, ", ")}
	}
	props, ok := items["properties"].(map[string]any)
	if _, set := items["properties"]; set && !ok || closed && len(props) == 0 {
		return &SchemaError{Property: name, Keyword: "items.properties", Message: "must be an object with at least one property, unless additionalProperties allows other keys"}
	}
	for _, key := range sortedKeys(props) {
		at := "items.properties." + key
		p, ok := props[key].(map[string]any)
		if !ok {
			return &SchemaError{Property: name, Keyword: at, Message: "must be an object"}
		}
		t, _ := p["type"].(string)
		if err := checkPrimitive(name, at+".", t, p); err != nil {
			return err
		}
	}
	if req, ok := items["required"]; ok {
		list, ok := req.([]any)
		if !ok {
			return &SchemaError{Property: name, Keyword: "items.required", Message: "must be a list of property names"}
		}
		for _, n := range list {
			key, ok := n.(string)
			if !ok {
				return &SchemaError{Property: name, Keyword: "items.required", Message: "must be a list of property names"}
			}
			if _, ok := props[key]; !ok {
				return &SchemaError{Property: name, Keyword: "items.required", Message: fmt.Sprintf("names %q, which is not a property", key)}
			}
		}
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
	return keyOrder(raw, "properties")
}

// keyOrder is the names of the object at path inside raw, each step of the
// path a name, in the order the JSON lists them, each once; nil when there
// is none.
func keyOrder(raw []byte, path ...string) []string {
	dec := json.NewDecoder(bytes.NewReader(raw))
	for depth := 0; ; depth++ {
		if t, err := dec.Token(); err != nil || t != json.Delim('{') {
			return nil
		}
		if depth == len(path) {
			break
		}
		found := false
		for !found && dec.More() {
			key, err := dec.Token()
			if err != nil {
				return nil
			}
			if key == path[depth] {
				found = true
				continue
			}
			var skip json.RawMessage
			if dec.Decode(&skip) != nil {
				return nil
			}
		}
		if !found {
			return nil
		}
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

// newField reads a property the form subset accepts. Its schema, without its
// default and its description, goes through the load rules of a looprail
// schema, and its default must fit it. Those rules read the property as the
// top of a schema, where a description is refused; a form's property may hold
// one.
func newField(name string, p map[string]any, required bool) (Field, error) {
	bare := maps.Clone(p)
	delete(bare, "default")
	delete(bare, "description")
	s, problems := schema.Parse(bare)
	if len(problems) > 0 {
		return Field{}, &SchemaError{Property: name, Keyword: problems[0].Path, Message: problems[0].Message}
	}
	f := Field{
		Name:             name,
		Type:             p["type"].(string),
		Required:         required,
		Minimum:          number(p, "minimum"),
		Maximum:          number(p, "maximum"),
		ExclusiveMinimum: number(p, "exclusiveMinimum"),
		ExclusiveMaximum: number(p, "exclusiveMaximum"),
		MinLength:        count(p, "minLength"),
		MaxLength:        count(p, "maxLength"),
		MinItems:         count(p, "minItems"),
		MaxItems:         count(p, "maxItems"),
		schema:           s,
	}
	f.Title, _ = p["title"].(string)
	f.Description, _ = p["description"].(string)
	f.Pattern, _ = p["pattern"].(string)
	f.UniqueItems, _ = p["uniqueItems"].(bool)
	f.Enum = stringValues(p["enum"])
	if items, ok := p["items"].(map[string]any); ok {
		f.Enum = stringValues(items["enum"])
	}
	if def, ok := p["default"]; ok {
		v, err := s.Check(def)
		if err != nil {
			return Field{}, &SchemaError{Property: name, Keyword: "default", Message: "does not fit the property: " + err.Error()}
		}
		f.Default = v
	}
	return f, nil
}

// newItems reads the items of an array the form subset accepts: a
// primitive item's type, enum and bounds, or an object item's columns in
// order, the order of the names the JSON lists, else by name, and what its
// other keys hold.
func newItems(items map[string]any, order []string) *Items {
	it := &Items{Field: itemField("", items)}
	if it.Type == "" {
		// An enum with no type is a string enum.
		it.Type = TypeString
	}
	if it.Type != TypeObject {
		return it
	}
	props, _ := items["properties"].(map[string]any)
	required, _ := items["required"].([]any)
	if len(order) != len(props) {
		order = sortedKeys(props)
	}
	for _, key := range order {
		col := itemField(key, props[key].(map[string]any))
		col.Required = slices.Contains(required, any(key))
		it.Columns = append(it.Columns, col)
	}
	switch ap := items["additionalProperties"].(type) {
	case nil:
		it.Extra = &Field{}
	case bool:
		if ap {
			it.Extra = &Field{}
		}
	case map[string]any:
		extra := itemField("", ap)
		it.Extra = &extra
	}
	return it
}

// itemField reads the schema p of an item, or of an object item's property
// named name: its type, words, enum and bounds.
func itemField(name string, p map[string]any) Field {
	f := Field{
		Name:             name,
		Enum:             stringValues(p["enum"]),
		Minimum:          number(p, "minimum"),
		Maximum:          number(p, "maximum"),
		ExclusiveMinimum: number(p, "exclusiveMinimum"),
		ExclusiveMaximum: number(p, "exclusiveMaximum"),
		MinLength:        count(p, "minLength"),
		MaxLength:        count(p, "maxLength"),
	}
	f.Type, _ = p["type"].(string)
	f.Title, _ = p["title"].(string)
	f.Description, _ = p["description"].(string)
	f.Pattern, _ = p["pattern"].(string)
	return f
}

// stringValues is the strings an enum holds, nil for none.
func stringValues(v any) []string {
	list, _ := v.([]any)
	var out []string
	for _, x := range list {
		if s, ok := x.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// number is the number a keyword holds, or nil when it is not set.
func number(p map[string]any, keyword string) *float64 {
	n, ok := p[keyword].(float64)
	if !ok {
		return nil
	}
	return &n
}

// count is the whole number a keyword holds, or nil when it is not set.
func count(p map[string]any, keyword string) *int {
	n := number(p, keyword)
	if n == nil {
		return nil
	}
	i := int(*n)
	return &i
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

// FromText turns what a person typed into the field's value and checks it,
// as LRP-0031 reads text for a looprail value. A boolean may also be yes or
// no, and an array its values separated by commas or new lines.
func (f *Field) FromText(text string) (any, error) {
	if v, ok := f.readText(text); ok {
		return f.check(v)
	}
	v, err := f.schema.FromText(text)
	if err != nil {
		return nil, f.fail("%s", err)
	}
	return v, nil
}

// readText reads the text a form takes that a looprail value does not: yes or
// no for a boolean, and a list separated by commas or new lines for an array.
func (f *Field) readText(text string) (any, bool) {
	switch f.Type {
	case TypeBoolean:
		return parseYesNo(text)
	case TypeArray:
		return splitList(text, f.Items)
	}
	return nil, false
}

// Check checks a value for the field: a JSON value of its type, or text,
// which FromText reads, for a field that is not a string. It returns the
// value as the answer holds it, a whole number as an int64.
func (f *Field) Check(v any) (any, error) {
	if s, ok := v.(string); ok && f.Type != TypeString {
		return f.FromText(s)
	}
	return f.check(v)
}

func (f *Field) check(v any) (any, error) {
	out, err := f.schema.Check(v)
	if err != nil {
		return nil, f.fail("%s", err)
	}
	return out, nil
}

func (f *Field) fail(format string, args ...any) *FieldError {
	return &FieldError{Field: f.Name, Message: fmt.Sprintf(format, args...)}
}

// Value checks a form's answer: an object whose names are fields, each value
// fitting its field, with every required field. A value that is blank text
// counts as left out, whatever the field's type, so a blank required field
// is refused as required. It returns the answer with each value as its field
// holds it.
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
	if _, err := f.schema.Check(out); err != nil {
		return nil, fmt.Errorf("the form does not fit its schema: %w", err)
	}
	return out, nil
}

// fields checks each value given against its field, leaving out blank text.
// Value checks that the required fields are there.
func (f *Form) fields(values map[string]any) (map[string]any, error) {
	out := map[string]any{}
	for _, name := range sortedKeys(values) {
		field, ok := f.Field(name)
		if !ok {
			return nil, &FieldError{Field: name, Message: "is not a field of the form"}
		}
		v := values[name]
		if blankText(v) {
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

// blankForm reports a form's answer with no field left once Value leaves out
// blank text.
func blankForm(values map[string]any) bool {
	for _, v := range values {
		if !blankText(v) {
			return false
		}
	}
	return true
}

// blankText reports text that is empty or only white space.
func blankText(v any) bool {
	s, ok := v.(string)
	return ok && strings.TrimSpace(s) == ""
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

// splitList reads a JSON list, or values separated by commas or new lines,
// dropping empty ones, each read as the items' type: a number as a number,
// yes or no as a boolean. A value that is not of the type stays text, for
// the check to refuse. A list of objects is read only as JSON.
func splitList(text string, items *Items) ([]any, bool) {
	trimmed := strings.TrimSpace(text)
	if strings.HasPrefix(trimmed, "[") {
		var list []any
		if err := json.Unmarshal([]byte(trimmed), &list); err != nil {
			return nil, false
		}
		return list, true
	}
	itemType := TypeString
	if items != nil {
		itemType = items.Type
	}
	if itemType == TypeObject {
		return nil, false
	}
	out := []any{}
	for _, part := range strings.FieldsFunc(trimmed, func(r rune) bool { return r == ',' || r == '\n' }) {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, itemOf(p, itemType))
		}
	}
	return out, true
}

// itemOf reads the text of one item of a list as its type, or leaves it
// text when it is not of it.
func itemOf(text, itemType string) any {
	switch itemType {
	case TypeNumber, TypeInteger:
		if n, err := strconv.ParseFloat(text, 64); err == nil && !math.IsInf(n, 0) && !math.IsNaN(n) {
			return n
		}
	case TypeBoolean:
		if b, ok := parseYesNo(text); ok {
			return b
		}
	}
	return text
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
