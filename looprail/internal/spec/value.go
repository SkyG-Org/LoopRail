package spec

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"sort"
	"strconv"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec/rules"
)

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

// CheckOutputs checks values against the declared outputs. Every declared
// output must be present, and nothing undeclared may be.
func CheckOutputs(decls map[string]*Declaration, values map[string]any) (map[string]any, error) {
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
	Declaration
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
