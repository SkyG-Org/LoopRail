package schema

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"regexp/syntax"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// The ids of the rules a schema can break. The messages are those of
// LRP-0031's "Rules and their messages".
const (
	RuleTable          = "schema-table"
	RuleDraft          = "schema-draft"
	RuleUnknownKeyword = "schema-unknown-keyword"
	RuleBannedKeyword  = "schema-banned-keyword"
	RuleType           = "schema-type"
	RuleNull           = "schema-null"
	RuleKeywordValue   = "schema-keyword-value"
	RuleKeywordType    = "schema-keyword-type"
	RulePattern        = "schema-pattern"
	RuleBoundOrder     = "bound-order"
	RuleEnumValues     = "enum-values"
)

// Draft is the one draft of JSON Schema looprail reads.
const Draft = "https://json-schema.org/draft/2020-12/schema"

// Problem is one thing wrong with a schema.
type Problem struct {
	// Rule is the id of the rule it breaks.
	Rule string
	// Path is the keyword inside the schema, as items.properties.title.minLength,
	// and empty for the top of the schema.
	Path    string
	Message string
}

func (p Problem) Error() string {
	if p.Path == "" {
		return p.Message
	}
	return p.Path + ": " + p.Message
}

const tableMsg = `must be a table holding a JSON Schema, such as { type = "string" }`

const (
	whyRef     = "a schema is self-contained, and nothing is fetched or resolved"
	whyDefault = "an input's or a state entry's `default` stands beside `schema`, and nothing fills in a default inside a value"
	whyDesc    = "it stands beside `schema`"
	whyContent = "they would check nothing"
)

// banned are the keywords the LRP's table refuses, with the why of its row.
var banned = map[string]string{
	"$ref": whyRef, "$defs": whyRef, "definitions": whyRef, "$id": whyRef, "$anchor": whyRef,
	"$dynamicRef": whyRef, "$dynamicAnchor": whyRef, "$vocabulary": whyRef,
	"default": whyDefault,
	"format":  whyContent, "contentEncoding": whyContent, "contentMediaType": whyContent, "contentSchema": whyContent,
}

// Keywords by what they hold.
var (
	// lengths hold a whole number of 0 or more.
	lengths = []string{"minLength", "maxLength", "minItems", "maxItems", "minContains", "maxContains", "minProperties", "maxProperties"}
	// numbers hold any number.
	numbers = []string{"minimum", "maximum", "exclusiveMinimum", "exclusiveMaximum"}
	// flags hold true or false.
	flags = []string{"uniqueItems", "deprecated", "readOnly", "writeOnly"}
	// strs hold a string.
	strs = []string{"$comment", "title", "description"}
	// subschemas hold one schema.
	subschemas = []string{"additionalProperties", "propertyNames", "items", "contains", "not", "if", "then", "else", "unevaluatedItems", "unevaluatedProperties"}
	// schemaLists hold a list of schemas.
	schemaLists = []string{"prefixItems", "allOf", "anyOf", "oneOf"}
	// schemaTables hold a table of schemas.
	schemaTables = []string{"properties", "patternProperties", "dependentSchemas"}
)

// appliesTo is the kind of value a keyword checks, by the type it needs.
var appliesTo = map[string]Kind{}

func init() {
	for _, k := range []string{"multipleOf", "minimum", "maximum", "exclusiveMinimum", "exclusiveMaximum"} {
		appliesTo[k] = KindNumber
	}
	for _, k := range []string{"minLength", "maxLength", "pattern"} {
		appliesTo[k] = KindString
	}
	for _, k := range []string{"minItems", "maxItems", "uniqueItems", "minContains", "maxContains", "items", "prefixItems", "contains", "unevaluatedItems"} {
		appliesTo[k] = KindArray
	}
	for _, k := range []string{"minProperties", "maxProperties", "required", "dependentRequired", "properties", "patternProperties", "additionalProperties", "propertyNames", "dependentSchemas", "unevaluatedProperties"} {
		appliesTo[k] = KindObject
	}
}

var kindArticle = map[Kind]string{
	KindString: "a string", KindNumber: "a number", KindArray: "an array", KindObject: "an object",
}

// boundPairs are the lower and upper bound of a schema, in the order checked.
var boundPairs = [][2]string{
	{"minimum", "maximum"}, {"minLength", "maxLength"}, {"minItems", "maxItems"},
	{"minContains", "maxContains"}, {"minProperties", "maxProperties"},
}

const (
	wantLength = "a whole number of 0 or more"
	wantType   = "a type name or a list of different type names"
)

type walker struct {
	problems []Problem
}

func (w *walker) add(rule, path, format string, args ...any) {
	w.problems = append(w.problems, Problem{Rule: rule, Path: path, Message: fmt.Sprintf(format, args...)})
}

func join(path, key string) string {
	if path == "" {
		return key
	}
	return path + "." + key
}

// schema walks a value that must hold a schema. The top must be a table; a
// boolean may stand anywhere below.
func (w *walker) schema(v any, path string, top bool) {
	switch t := v.(type) {
	case map[string]any:
		w.table(t, path, top)
	case bool:
		if top {
			w.add(RuleTable, path, tableMsg)
		}
	default:
		w.add(RuleTable, path, tableMsg)
	}
}

// table walks the keywords of a schema, in the order of their names.
func (w *walker) table(t map[string]any, path string, top bool) {
	keys := make([]string, 0, len(t))
	for k := range t {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	types, typesOK := validTypes(t["type"])
	for _, k := range keys {
		v, kp := t[k], join(path, k)
		if why, ok := banned[k]; ok {
			w.add(RuleBannedKeyword, kp, "%q is not allowed in a looprail schema; %s", k, why)
			continue
		}
		if k == "description" && top {
			w.add(RuleBannedKeyword, kp, "%q is not allowed in a looprail schema; %s", k, whyDesc)
			continue
		}
		if !known(k) {
			w.add(RuleUnknownKeyword, kp, "%q is not a JSON Schema keyword", k)
			continue
		}
		if need, ok := appliesTo[k]; ok && typesOK && len(types) > 0 && !slices.Contains(kindsOf(types), need) {
			w.add(RuleKeywordType, kp, "%s applies to %s, and this schema's type is %s", k, kindArticle[need], strings.Join(types, " or "))
		}
		w.keyword(t, k, v, kp)
	}
}

func known(k string) bool {
	switch k {
	case "$schema", "type", "enum", "const", "multipleOf", "pattern", "required", "dependentRequired", "examples":
		return true
	}
	return slices.Contains(lengths, k) || slices.Contains(numbers, k) || slices.Contains(flags, k) ||
		slices.Contains(strs, k) || slices.Contains(subschemas, k) || slices.Contains(schemaLists, k) ||
		slices.Contains(schemaTables, k)
}

// keyword checks the value of one keyword, and walks the schemas it holds.
func (w *walker) keyword(t map[string]any, k string, v any, kp string) {
	switch {
	case k == "$schema":
		if s, ok := v.(string); !ok {
			w.add(RuleKeywordValue, kp, "%s must be a string", k)
		} else if s != Draft {
			w.add(RuleDraft, kp, `%q is not a draft looprail reads; leave $schema out, or set it to %q`, s, Draft)
		}
	case k == "type":
		w.typeKeyword(v, kp)
	case k == "enum":
		list, ok := asList(v)
		switch {
		case !ok:
			w.add(RuleKeywordValue, kp, "enum must be a list")
		case len(list) == 0:
			w.add(RuleEnumValues, kp, "an enum needs at least one value")
		case hasNull(list):
			w.add(RuleNull, kp, nullMsg)
		}
	case k == "const":
		if hasNull(v) {
			w.add(RuleNull, kp, nullMsg)
		}
	case k == "multipleOf":
		if n, ok := number(v); !ok || n <= 0 {
			w.add(RuleKeywordValue, kp, "multipleOf must be a number above 0")
		}
	case k == "pattern":
		w.pattern(v, kp)
	case k == "required":
		if !stringSet(v) {
			w.add(RuleKeywordValue, kp, "required must be a list of different strings")
		}
	case k == "dependentRequired":
		m, ok := v.(map[string]any)
		for _, e := range m {
			ok = ok && stringSet(e)
		}
		if !ok {
			w.add(RuleKeywordValue, kp, "dependentRequired must be a table of lists of different strings")
		}
	case k == "examples":
		if _, ok := asList(v); !ok {
			w.add(RuleKeywordValue, kp, "examples must be a list")
		}
	case slices.Contains(lengths, k):
		if !lengthOK(v) {
			w.add(RuleKeywordValue, kp, "%s must be %s", k, wantLength)
			break
		}
		w.boundOrder(t, k, v, kp)
	case slices.Contains(numbers, k):
		if _, ok := number(v); !ok {
			w.add(RuleKeywordValue, kp, "%s must be a number", k)
			break
		}
		w.boundOrder(t, k, v, kp)
	case slices.Contains(flags, k):
		if _, ok := v.(bool); !ok {
			w.add(RuleKeywordValue, kp, "%s must be true or false", k)
		}
	case slices.Contains(strs, k):
		if _, ok := v.(string); !ok {
			w.add(RuleKeywordValue, kp, "%s must be a string", k)
		}
	case slices.Contains(subschemas, k):
		w.schema(v, kp, false)
	case slices.Contains(schemaLists, k):
		list, ok := asList(v)
		if !ok || len(list) == 0 {
			w.add(RuleKeywordValue, kp, "%s must be a list of at least one schema", k)
			break
		}
		for i, e := range list {
			w.schema(e, fmt.Sprintf("%s[%d]", kp, i), false)
		}
	case slices.Contains(schemaTables, k):
		m, ok := v.(map[string]any)
		if !ok {
			w.add(RuleKeywordValue, kp, "%s must be a table of schemas", k)
			break
		}
		names := make([]string, 0, len(m))
		for name := range m {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			if k == "patternProperties" {
				w.pattern(name, join(kp, name))
			}
			w.schema(m[name], join(kp, name), false)
		}
	}
}

const nullMsg = "a value is never null; leave the property out of required instead"

// typeKeyword checks a `type`: a type name, or a list of different ones.
func (w *walker) typeKeyword(v any, kp string) {
	var names []any
	if list, ok := asList(v); ok {
		names = list
	} else {
		names = []any{v}
	}
	if len(names) == 0 {
		w.add(RuleKeywordValue, kp, "type must be %s", wantType)
		return
	}
	var seen []string
	for _, n := range names {
		name, ok := n.(string)
		if !ok || slices.Contains(seen, name) {
			w.add(RuleKeywordValue, kp, "type must be %s", wantType)
			return
		}
		seen = append(seen, name)
	}
	for _, name := range seen {
		switch {
		case name == "null":
			w.add(RuleNull, kp, nullMsg)
		case typeKind(name) == KindUnknown:
			w.add(RuleType, kp, "%q is not a JSON Schema type; use %s", name, typeHint(name))
		}
	}
}

func typeHint(name string) string {
	switch name {
	case "int":
		return "integer"
	case "float":
		return "number"
	case "bool":
		return "boolean"
	case "list":
		return "array"
	case "enum":
		return "enum = [...] in place of type"
	}
	return "one of string, integer, number, boolean, array or object"
}

// validTypes reads a `type` that is a list of known type names, so that the
// keywords it excludes can be named. A bad `type` has its own problem.
func validTypes(v any) ([]string, bool) {
	names := typeNames(v)
	if names == nil {
		return nil, false
	}
	for _, n := range names {
		if typeKind(n) == KindUnknown {
			return nil, false
		}
	}
	return names, true
}

// pattern checks that a string is a regular expression in RE2 syntax, which is
// what Go's regexp reads.
func (w *walker) pattern(v any, kp string) {
	re, ok := v.(string)
	if !ok {
		w.add(RuleKeywordValue, kp, "pattern must be a string")
		return
	}
	if _, err := regexp.Compile(re); err != nil {
		w.add(RulePattern, kp, "%q is not a regular expression looprail reads: %s", re, why(err))
	}
}

// why is what a regexp error says, without its "error parsing regexp: ".
func why(err error) string {
	var se *syntax.Error
	if errors.As(err, &se) {
		return fmt.Sprintf("%s: `%s`", se.Code, se.Expr)
	}
	return strings.TrimPrefix(err.Error(), "error parsing regexp: ")
}

// boundOrder reports k, when it is the lower bound of a pair whose upper
// bound is set and is not below it.
func (w *walker) boundOrder(t map[string]any, k string, v any, kp string) {
	for _, pair := range boundPairs {
		if pair[0] != k {
			continue
		}
		upper, ok := t[pair[1]]
		if !ok || !validBound(pair[1], upper) {
			return
		}
		if compare(v, upper) > 0 {
			w.add(RuleBoundOrder, kp, "%s %s exceeds %s %s", k, format(v), pair[1], format(upper))
		}
	}
}

func validBound(k string, v any) bool {
	if slices.Contains(lengths, k) {
		return lengthOK(v)
	}
	_, ok := number(v)
	return ok
}

// compare orders two numbers, whole ones exactly.
func compare(a, b any) int {
	ai, aok := a.(int64)
	bi, bok := b.(int64)
	if aok && bok {
		return cmpInt(ai, bi)
	}
	af, _ := number(a)
	bf, _ := number(b)
	switch {
	case af < bf:
		return -1
	case af > bf:
		return 1
	}
	return 0
}

func cmpInt(a, b int64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func format(v any) string {
	if i, ok := v.(int64); ok {
		return strconv.FormatInt(i, 10)
	}
	f, _ := number(v)
	return strconv.FormatFloat(f, 'g', -1, 64)
}

// number reads a number a decoder gives.
func number(v any) (float64, bool) {
	switch t := v.(type) {
	case int:
		return float64(t), true
	case int64:
		return float64(t), true
	case float64:
		return t, !math.IsNaN(t) && !math.IsInf(t, 0)
	}
	return 0, false
}

// lengthOK reports a whole number of 0 or more: 2.0 is whole, as 2020-12 says.
func lengthOK(v any) bool {
	n, ok := number(v)
	return ok && n >= 0 && n == math.Trunc(n)
}

// stringSet reports a list of different strings.
func stringSet(v any) bool {
	list, ok := asList(v)
	if !ok {
		return false
	}
	var seen []string
	for _, e := range list {
		s, ok := e.(string)
		if !ok || slices.Contains(seen, s) {
			return false
		}
		seen = append(seen, s)
	}
	return true
}

// hasNull reports a null anywhere in a value.
func hasNull(v any) bool {
	switch t := v.(type) {
	case nil:
		return true
	case []any:
		return slices.ContainsFunc(t, hasNull)
	case []map[string]any:
		for _, e := range t {
			if hasNull(e) {
				return true
			}
		}
	case map[string]any:
		for _, e := range t {
			if hasNull(e) {
				return true
			}
		}
	}
	return false
}
