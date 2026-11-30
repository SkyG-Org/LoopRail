package spec

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec/rules"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/schema"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/tmpl"
)

// Decl declares an input or an output: its type and bounds.
type Decl struct {
	Type        string   `toml:"type"`
	Description string   `toml:"description"`
	Default     any      `toml:"default"`
	Values      []string `toml:"values"`
	MinLength   *Int     `toml:"min_length"`
	MaxLength   *Int     `toml:"max_length"`
	Min         *float64 `toml:"min"`
	Max         *float64 `toml:"max"`
	// Items declares the fields every item of a list has. A list without it
	// holds anything.
	Items map[string]*Decl `toml:"items"`

	// Schema is the JSON Schema the declaration became, once it passed its
	// checks (see declschema.go). A run checks every value against it.
	Schema *schema.Schema `toml:"-"`
}

// InputTypes are the types an input may have, and OutputTypes those of an
// output or of a list item's field.
var InputTypes = []string{"string", "enum", "bool", "int", "float"}

var OutputTypes = append(slices.Clone(InputTypes), "list")

// check reports what is wrong with the declaration itself, one error per
// field, each relative to the declaration (max_length: ...).
func (d *Decl) check(types []string) []FieldError {
	var errs []FieldError
	add := func(field string, r *rules.Rule, args ...any) {
		errs = append(errs, at(field, r, args...))
	}
	if !slices.Contains(types, d.Type) {
		add("type", ruleType, d.Type, strings.Join(types, ", "))
		return errs
	}
	if d.Type == "enum" && len(d.Values) == 0 {
		add("values", ruleEnumValues)
	}
	if d.Type != "enum" && d.Values != nil {
		add("values", ruleValuesNotEnum)
	}
	if d.Type != "string" {
		if d.MinLength != nil {
			add("min_length", ruleBoundType, article(d.Type), "min_length")
		}
		if d.MaxLength != nil {
			add("max_length", ruleBoundType, article(d.Type), "max_length")
		}
	}
	if d.Type != "int" && d.Type != "float" {
		if d.Min != nil {
			add("min", ruleBoundType, article(d.Type), "min")
		}
		if d.Max != nil {
			add("max", ruleBoundType, article(d.Type), "max")
		}
	}
	if d.MinLength != nil && *d.MinLength < 0 {
		add("min_length", ruleLengthNeg)
	}
	if d.MinLength != nil && d.MaxLength != nil && *d.MinLength > *d.MaxLength {
		add("min_length", ruleLengthOrder, *d.MinLength, *d.MaxLength)
	}
	if d.Min != nil && d.Max != nil && *d.Min > *d.Max {
		add("min", ruleBoundOrder, num(*d.Min), num(*d.Max))
	}
	if d.Type == "int" {
		if d.Min != nil && *d.Min != math.Trunc(*d.Min) {
			add("min", ruleIntBound, num(*d.Min))
		}
		if d.Max != nil && *d.Max != math.Trunc(*d.Max) {
			add("max", ruleIntBound, num(*d.Max))
		}
	}
	if d.Type != "list" && d.Items != nil {
		add("items", ruleItemsNotList)
	}
	if d.Items != nil && len(d.Items) == 0 {
		add("items", ruleItemsEmpty)
	}
	for _, name := range sortedKeys(d.Items) {
		field := "items." + tmpl.QuoteName(name)
		if d.Items[name].Default != nil {
			add(field+".default", ruleItemDefault)
		}
		for _, e := range d.Items[name].check(OutputTypes) {
			errs = append(errs, e.under(field+"."))
		}
	}
	return errs
}

func num(f float64) string {
	return strconv.FormatFloat(f, 'f', -1, 64)
}

// Check returns v as the declared type (string, int64, float64, bool or
// []any) or says which bound it breaks.
func (d *Decl) Check(v any) (any, error) {
	switch d.Type {
	case "string":
		s, ok := v.(string)
		if !ok {
			return nil, wrongType("a string", v)
		}
		n := utf8.RuneCountInString(s)
		if d.MinLength != nil && n < int(*d.MinLength) {
			return nil, fmt.Errorf("%q is %d characters, below min_length %d", s, n, *d.MinLength)
		}
		if d.MaxLength != nil && n > int(*d.MaxLength) {
			return nil, fmt.Errorf("%q is %d characters, above max_length %d", s, n, *d.MaxLength)
		}
		return s, nil
	case "enum":
		s, ok := v.(string)
		if !ok || !slices.Contains(d.Values, s) {
			return nil, fmt.Errorf("%s is not one of %s", show(v), strings.Join(d.Values, ", "))
		}
		return s, nil
	case "bool":
		b, ok := v.(bool)
		if !ok {
			return nil, wrongType("true or false", v)
		}
		return b, nil
	case "int":
		n, ok := wholeNumber(v)
		if !ok {
			return nil, wrongType("a whole number", v)
		}
		return n, d.bounds(float64(n), show(v))
	case "float":
		f, ok := anyNumber(v)
		if !ok {
			return nil, wrongType("a number", v)
		}
		return f, d.bounds(f, show(v))
	case "list":
		l, ok := v.([]any)
		if !ok {
			return nil, wrongType("a list", v)
		}
		if d.Items == nil {
			return l, nil
		}
		return d.checkItems(l)
	}
	return nil, fmt.Errorf("unknown type %q", d.Type)
}

func (d *Decl) bounds(f float64, shown string) error {
	if d.Min != nil && f < *d.Min {
		return fmt.Errorf("%s is below min %s", shown, num(*d.Min))
	}
	if d.Max != nil && f > *d.Max {
		return fmt.Errorf("%s is above max %s", shown, num(*d.Max))
	}
	return nil
}

// FromText converts a value written as text, as in a KEY=value line.
func (d *Decl) FromText(s string) (any, error) {
	switch d.Type {
	case "bool":
		b, err := strconv.ParseBool(s)
		if err != nil {
			return nil, wrongType("true or false", s)
		}
		return d.Check(b)
	case "int", "float":
		if _, err := strconv.ParseFloat(s, 64); err != nil {
			return d.Check(s)
		}
		return d.Check(json.Number(s))
	case "list":
		return nil, fmt.Errorf("a list is written as JSON, not as KEY=value")
	}
	return d.Check(s)
}

func wrongType(want string, v any) error {
	return fmt.Errorf("%s is not %s", show(v), want)
}

func show(v any) string {
	switch v := v.(type) {
	case string:
		return strconv.Quote(v)
	case json.Number:
		return v.String()
	case nil:
		return "null"
	}
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}

func wholeNumber(v any) (int64, bool) {
	switch v := v.(type) {
	case int64:
		return v, true
	case int:
		return int64(v), true
	case float64:
		if v == math.Trunc(v) && math.Abs(v) < 1<<53 {
			return int64(v), true
		}
	case json.Number:
		if n, err := v.Int64(); err == nil {
			return n, true
		}
		if f, err := v.Float64(); err == nil {
			return wholeNumber(f)
		}
	}
	return 0, false
}

// Int is a whole-number field. It takes a float such as 2.0 too, because
// JSON Schema counts 2.0 as an integer, and a JSON file reaches the decoder
// as TOML, where 2.0 is a float.
type Int int

const notWhole = " is not a whole number"

func (n *Int) UnmarshalTOML(v any) error {
	w, ok := wholeNumber(v)
	if !ok || int64(Int(w)) != w {
		return notWholeRule(show(v)).Err(show(v))
	}
	*n = Int(w)
	return nil
}

// notWholeRule tells a fraction from a whole number too large to hold
// exactly, which the schema lets through. It reads the shown value, because
// the TOML decoder passes on only the text of UnmarshalTOML's error.
func notWholeRule(shown string) *rules.Rule {
	if f, err := strconv.ParseFloat(shown, 64); err == nil && !math.IsInf(f, 0) && f == math.Trunc(f) {
		return ruleWholeRange
	}
	return ruleWholeNumber
}

func anyNumber(v any) (float64, bool) {
	switch v := v.(type) {
	case int64:
		return float64(v), true
	case int:
		return float64(v), true
	case float64:
		return v, true
	case json.Number:
		f, err := v.Float64()
		return f, err == nil
	}
	return 0, false
}

// CheckOutputs checks values against the declared outputs. Every declared
// output must be present, and nothing undeclared may be.
func CheckOutputs(decls map[string]*Decl, values map[string]any) (map[string]any, error) {
	out := make(map[string]any, len(values))
	for _, name := range sortedKeys(values) {
		d, ok := decls[name]
		if !ok {
			return nil, fmt.Errorf("output %s is not declared", name)
		}
		v, err := d.Schema.Check(values[name])
		if err != nil {
			return nil, fmt.Errorf("output %s: %w", name, err)
		}
		out[name] = v
	}
	for _, name := range sortedKeys(decls) {
		if _, ok := out[name]; !ok {
			return nil, fmt.Errorf("output %s is missing", name)
		}
	}
	return out, nil
}

// Normalize turns every json.Number inside v into an int64 when it is
// whole and a float64 otherwise, so values decoded from JSON compare and
// print as the engine's own do.
func Normalize(v any) any {
	switch v := v.(type) {
	case json.Number:
		if n, err := v.Int64(); err == nil {
			return n
		}
		f, _ := v.Float64()
		return f
	case map[string]any:
		for k, e := range v {
			v[k] = Normalize(e)
		}
	case []any:
		for i, e := range v {
			v[i] = Normalize(e)
		}
	}
	return v
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// Input is one static input, in the order the file declares them.
type Input struct {
	Name string
	Decl
}

// InputError names an input that is wrong or missing.
type InputError struct {
	Field   string
	Msg     string
	Missing bool
}

func (e InputError) Error() string {
	return e.Field + ": " + e.Msg
}

// CheckInputs checks the values a caller passed against the static inputs
// and fills in defaults.
func (f *File) CheckInputs(given map[string]any) (map[string]any, []InputError) {
	values := make(map[string]any, len(f.Static))
	var errs []InputError
	for _, in := range f.Static {
		v, ok := given[in.Name]
		if !ok || v == nil {
			if in.Default == nil {
				errs = append(errs, InputError{Field: in.Name, Msg: "is required", Missing: true})
				continue
			}
			v = in.Default
		}
		checked, err := in.Schema.Check(v)
		if err != nil {
			errs = append(errs, InputError{Field: in.Name, Msg: err.Error()})
			continue
		}
		values[in.Name] = checked
	}
	for _, name := range sortedKeys(given) {
		if !slices.ContainsFunc(f.Static, func(in Input) bool { return in.Name == name }) {
			errs = append(errs, InputError{Field: name, Msg: "is not an input of this looprail"})
		}
	}
	return values, errs
}

// checkItems checks each item of a list against Items. An item may carry
// fields Items does not name.
func (d *Decl) checkItems(l []any) ([]any, error) {
	out := make([]any, len(l))
	for i, e := range l {
		m, ok := e.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("item %d: %s is not an object", i, show(e))
		}
		item := make(map[string]any, len(m))
		for k, v := range m {
			item[k] = v
		}
		for _, name := range sortedKeys(d.Items) {
			v, ok := m[name]
			if !ok {
				return nil, fmt.Errorf("item %d has no %s", i, name)
			}
			c, err := d.Items[name].Check(v)
			if err != nil {
				return nil, fmt.Errorf("item %d: %s: %w", i, name, err)
			}
			item[name] = c
		}
		out[i] = item
	}
	return out, nil
}
