package schema

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"
)

// ValueError is the first rule a value breaks, worded as LRP-0031's "Rules
// and their messages" words it.
type ValueError struct {
	// Where is the place inside the value, as [2].title, and empty at its top.
	Where   string
	Message string
}

func (e *ValueError) Error() string {
	if e.Where == "" {
		return e.Message
	}
	return e.Where + ": " + e.Message
}

// Check checks a value against the schema. It returns the value to hand on:
// a copy in which a number with no fraction is a whole number, inside arrays
// and objects too. The error is a *ValueError naming the first rule the value
// breaks. A value decoded with UseNumber needs no preparation.
func (s *Schema) Check(v any) (any, error) {
	v = normalize(v)
	if _, err := evalSchema(s.root(), v, ""); err != nil {
		return nil, err
	}
	return v, nil
}

// root is the schema as the evaluator reads it: a table or a boolean.
func (s *Schema) root() any {
	switch {
	case s == nil:
		return true
	case s.boolean != nil:
		return *s.boolean
	}
	return s.table
}

// normalize copies a value into the forms the checker reads: string, bool,
// int64, float64, []any and map[string]any. A number with no fraction that fits
// 64 bits is an int64; any other number is a float64.
func normalize(v any) any {
	switch t := v.(type) {
	case json.Number:
		if n, err := t.Int64(); err == nil {
			return n
		}
		f, _ := t.Float64()
		return wholeOrFloat(f)
	case float64:
		return wholeOrFloat(t)
	case float32:
		return wholeOrFloat(float64(t))
	case int:
		return int64(t)
	case int8:
		return int64(t)
	case int16:
		return int64(t)
	case int32:
		return int64(t)
	case uint:
		return unsigned(uint64(t))
	case uint8:
		return int64(t)
	case uint16:
		return int64(t)
	case uint32:
		return int64(t)
	case uint64:
		return unsigned(t)
	case []string:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = e
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = normalize(e)
		}
		return out
	case []map[string]any:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = normalize(e)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, e := range t {
			out[k] = normalize(e)
		}
		return out
	}
	return v
}

func unsigned(u uint64) any {
	if u <= math.MaxInt64 {
		return int64(u)
	}
	return float64(u)
}

// wholeOrFloat is the whole number a float holds when it has no fraction and
// fits an int64, and the float otherwise.
func wholeOrFloat(f float64) any {
	if f == math.Trunc(f) && f >= -(1<<63) && f < 1<<63 {
		return int64(f)
	}
	return f
}

// jsonText is a value as JSON, a string quoted.
func jsonText(v any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return fmt.Sprint(v)
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// typeNouns name each type as the messages do.
var typeNouns = map[string]string{
	"string": "a string", "integer": "a whole number", "number": "a number",
	"boolean": "true or false", "array": "an array", "object": "an object",
}

// TypeName names the types of a type keyword as a message does: `a string`,
// `a whole number`, `a number`, `true or false`, `an array` or `an object`,
// several joined with `or`.
func TypeName(types ...string) string {
	names := make([]string, len(types))
	for i, t := range types {
		names[i] = typeNouns[t]
		if names[i] == "" {
			names[i] = t
		}
	}
	return strings.Join(names, " or ")
}

func hasType(name string, v any) bool {
	switch name {
	case "string":
		_, ok := v.(string)
		return ok
	case "boolean":
		_, ok := v.(bool)
		return ok
	case "array":
		_, ok := v.([]any)
		return ok
	case "object":
		_, ok := v.(map[string]any)
		return ok
	case "number":
		switch v.(type) {
		case int64, float64:
			return true
		}
	case "integer":
		switch t := v.(type) {
		case int64:
			return true
		case float64:
			return t == math.Trunc(t) && !math.IsInf(t, 0)
		}
	}
	return false
}

// evaluated is what a schema evaluated of a value: the properties and the
// items its keywords applied to, which unevaluatedProperties and
// unevaluatedItems leave out.
type evaluated struct {
	props map[string]bool
	items map[int]bool
}

func (e *evaluated) prop(name string) {
	if e.props == nil {
		e.props = map[string]bool{}
	}
	e.props[name] = true
}

func (e *evaluated) item(i int) {
	if e.items == nil {
		e.items = map[int]bool{}
	}
	e.items[i] = true
}

func (e *evaluated) merge(o *evaluated) {
	if o == nil {
		return
	}
	for name := range o.props {
		e.prop(name)
	}
	for i := range o.items {
		e.item(i)
	}
}

func fail(path, format string, args ...any) *ValueError {
	return &ValueError{Where: path, Message: fmt.Sprintf(format, args...)}
}

func indexPath(path string, i int) string {
	return path + "[" + strconv.Itoa(i) + "]"
}

// evalSchema evaluates a table or a boolean schema.
func evalSchema(sch, v any, path string) (*evaluated, *ValueError) {
	switch t := sch.(type) {
	case bool:
		if !t {
			return nil, fail(path, "%s is not allowed", jsonText(v))
		}
		return nil, nil
	case map[string]any:
		return evalTable(t, v, path)
	}
	return nil, nil
}

func evalTable(t map[string]any, v any, path string) (*evaluated, *ValueError) {
	ev := &evaluated{}
	if err := assertions(t, v, path); err != nil {
		return nil, err
	}
	for _, step := range []func(map[string]any, any, string, *evaluated) *ValueError{
		applyItems, applyContains, applyProperties, applyDependentSchemas, applyCombinators,
		applyUnevaluatedItems, applyUnevaluatedProperties,
	} {
		if err := step(t, v, path, ev); err != nil {
			return nil, err
		}
	}
	return ev, nil
}

// assertions checks the keywords that hold no schema.
func assertions(t map[string]any, v any, path string) *ValueError {
	if types, ok := t["type"]; ok {
		names := typeNames(types)
		if !slices.ContainsFunc(names, func(n string) bool { return hasType(n, v) }) {
			return fail(path, "%s is not %s", jsonText(v), TypeName(names...))
		}
	}
	if list, ok := asList(t["enum"]); ok {
		if !slices.ContainsFunc(list, func(e any) bool { return equal(normalize(e), v) }) {
			texts := make([]string, len(list))
			for i, e := range list {
				texts[i] = jsonText(normalize(e))
			}
			return fail(path, "%s is not one of %s", jsonText(v), strings.Join(texts, ", "))
		}
	}
	if c, ok := t["const"]; ok {
		c = normalize(c)
		if !equal(c, v) {
			return fail(path, "%s is not %s", jsonText(v), jsonText(c))
		}
	}
	switch x := v.(type) {
	case int64, float64:
		return numberKeywords(t, x, path)
	case string:
		return stringKeywords(t, x, path)
	case []any:
		return arrayKeywords(t, x, path)
	case map[string]any:
		return objectKeywords(t, x, path)
	}
	return nil
}

func numberKeywords(t map[string]any, v any, path string) *ValueError {
	if b, ok := t["minimum"]; ok && numCmp(v, b) < 0 {
		return fail(path, "%s is below minimum %s", jsonText(v), jsonText(normalize(b)))
	}
	if b, ok := t["maximum"]; ok && numCmp(v, b) > 0 {
		return fail(path, "%s is above maximum %s", jsonText(v), jsonText(normalize(b)))
	}
	if b, ok := t["exclusiveMinimum"]; ok && numCmp(v, b) <= 0 {
		return fail(path, "%s is not above %s", jsonText(v), jsonText(normalize(b)))
	}
	if b, ok := t["exclusiveMaximum"]; ok && numCmp(v, b) >= 0 {
		return fail(path, "%s is not below %s", jsonText(v), jsonText(normalize(b)))
	}
	if b, ok := t["multipleOf"]; ok && !multiple(v, normalize(b)) {
		return fail(path, "%s is not a multiple of %s", jsonText(v), jsonText(normalize(b)))
	}
	return nil
}

func stringKeywords(t map[string]any, s, path string) *ValueError {
	n := utf8.RuneCountInString(s)
	if b, ok := t["minLength"]; ok && numCmp(int64(n), b) < 0 {
		return fail(path, "%s is %d characters, below minLength %s", jsonText(s), n, jsonText(normalize(b)))
	}
	if b, ok := t["maxLength"]; ok && numCmp(int64(n), b) > 0 {
		return fail(path, "%s is %d characters, above maxLength %s", jsonText(s), n, jsonText(normalize(b)))
	}
	if re, ok := t["pattern"].(string); ok {
		if c, ok := compiled(re); ok && !c.MatchString(s) {
			return fail(path, "%s does not match pattern %q", jsonText(s), re)
		}
	}
	return nil
}

func arrayKeywords(t map[string]any, a []any, path string) *ValueError {
	n := int64(len(a))
	if b, ok := t["minItems"]; ok && numCmp(n, b) < 0 {
		return fail(path, "has %d items, below minItems %s", n, jsonText(normalize(b)))
	}
	if b, ok := t["maxItems"]; ok && numCmp(n, b) > 0 {
		return fail(path, "has %d items, above maxItems %s", n, jsonText(normalize(b)))
	}
	if u, _ := t["uniqueItems"].(bool); u {
		for j := range a {
			for i := 0; i < j; i++ {
				if equal(a[i], a[j]) {
					return fail(path, "items %d and %d are equal", i, j)
				}
			}
		}
	}
	return nil
}

func objectKeywords(t map[string]any, o map[string]any, path string) *ValueError {
	if names, ok := asList(t["required"]); ok {
		for _, name := range names {
			if s, _ := name.(string); !has(o, s) {
				return fail(path, "has no %s", s)
			}
		}
	}
	n := int64(len(o))
	if b, ok := t["minProperties"]; ok && numCmp(n, b) < 0 {
		return fail(path, "has %d properties, below minProperties %s", n, jsonText(normalize(b)))
	}
	if b, ok := t["maxProperties"]; ok && numCmp(n, b) > 0 {
		return fail(path, "has %d properties, above maxProperties %s", n, jsonText(normalize(b)))
	}
	deps, _ := t["dependentRequired"].(map[string]any)
	for _, name := range slices.Sorted(maps.Keys(deps)) {
		if !has(o, name) {
			continue
		}
		needs, _ := asList(deps[name])
		for _, need := range needs {
			if s, _ := need.(string); !has(o, s) {
				return fail(path, "has no %s", s)
			}
		}
	}
	return nil
}

func has(o map[string]any, name string) bool {
	_, ok := o[name]
	return ok
}

// compiledPatterns holds every regular expression a check has compiled, by
// its text, and nil for one that does not compile. Patterns come only from
// spec files, so it stays small.
var compiledPatterns sync.Map

// compiled is the regular expression of a pattern, compiled once. ok is false
// for one that does not compile, which Parse has reported already.
func compiled(re string) (c *regexp.Regexp, ok bool) {
	if v, ok := compiledPatterns.Load(re); ok {
		c = v.(*regexp.Regexp)
		return c, c != nil
	}
	c, _ = regexp.Compile(re)
	compiledPatterns.Store(re, c)
	return c, c != nil
}

func applyItems(t map[string]any, v any, path string, ev *evaluated) *ValueError {
	a, ok := v.([]any)
	if !ok {
		return nil
	}
	prefix, _ := asList(t["prefixItems"])
	for i := 0; i < len(prefix) && i < len(a); i++ {
		if _, err := evalSchema(prefix[i], a[i], indexPath(path, i)); err != nil {
			return err
		}
		ev.item(i)
	}
	if items, ok := t["items"]; ok {
		for i := len(prefix); i < len(a); i++ {
			if _, err := evalSchema(items, a[i], indexPath(path, i)); err != nil {
				return err
			}
			ev.item(i)
		}
	}
	return nil
}

func applyContains(t map[string]any, v any, path string, ev *evaluated) *ValueError {
	a, ok := v.([]any)
	contains, set := t["contains"]
	if !ok || !set {
		return nil
	}
	count := int64(0)
	for i, e := range a {
		if _, err := evalSchema(contains, e, indexPath(path, i)); err == nil {
			count++
			ev.item(i)
		}
	}
	lower := int64(1)
	if b, ok := t["minContains"]; ok {
		if n, ok := number(b); ok {
			lower = int64(n)
		}
	}
	switch {
	case count == 0 && lower > 0:
		return fail(path, "has no item that matches contains")
	case count < lower:
		return fail(path, "has %d items that match contains, below minContains %d", count, lower)
	}
	if b, ok := t["maxContains"]; ok && numCmp(count, b) > 0 {
		return fail(path, "has %d items that match contains, above maxContains %s", count, jsonText(normalize(b)))
	}
	return nil
}

func applyProperties(t map[string]any, v any, path string, ev *evaluated) *ValueError {
	o, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	props, _ := t["properties"].(map[string]any)
	patterns, _ := t["patternProperties"].(map[string]any)
	for _, name := range slices.Sorted(maps.Keys(props)) {
		if e, ok := o[name]; ok {
			if _, err := evalSchema(props[name], e, join(path, name)); err != nil {
				return err
			}
			ev.prop(name)
		}
	}
	for _, re := range slices.Sorted(maps.Keys(patterns)) {
		c, ok := compiled(re)
		if !ok {
			continue
		}
		for _, name := range slices.Sorted(maps.Keys(o)) {
			if !c.MatchString(name) {
				continue
			}
			if _, err := evalSchema(patterns[re], o[name], join(path, name)); err != nil {
				return err
			}
			ev.prop(name)
		}
	}
	if extra, ok := t["additionalProperties"]; ok {
		for _, name := range slices.Sorted(maps.Keys(o)) {
			if ev.props[name] {
				continue
			}
			if err := applyToProperty(extra, o[name], path, name); err != nil {
				return err
			}
			ev.prop(name)
		}
	}
	if names, ok := t["propertyNames"]; ok {
		for _, name := range slices.Sorted(maps.Keys(o)) {
			if _, err := evalSchema(names, name, path); err != nil {
				return err
			}
		}
	}
	return nil
}

// applyToProperty checks a property against the schema of additionalProperties
// or unevaluatedProperties, where false says the property is not allowed.
func applyToProperty(sch, v any, path, name string) *ValueError {
	if allowed, ok := sch.(bool); ok && !allowed {
		return fail(path, "has %s, which the schema does not allow", name)
	}
	_, err := evalSchema(sch, v, join(path, name))
	return err
}

func applyDependentSchemas(t map[string]any, v any, path string, ev *evaluated) *ValueError {
	o, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	deps, _ := t["dependentSchemas"].(map[string]any)
	for _, name := range slices.Sorted(maps.Keys(deps)) {
		if !has(o, name) {
			continue
		}
		sub, err := evalSchema(deps[name], v, path)
		if err != nil {
			return err
		}
		ev.merge(sub)
	}
	return nil
}

func applyCombinators(t map[string]any, v any, path string, ev *evaluated) *ValueError {
	if list, ok := asList(t["allOf"]); ok {
		for _, sch := range list {
			sub, err := evalSchema(sch, v, path)
			if err != nil {
				return err
			}
			ev.merge(sub)
		}
	}
	if list, ok := asList(t["anyOf"]); ok {
		passed := false
		for _, sch := range list {
			if sub, err := evalSchema(sch, v, path); err == nil {
				passed = true
				ev.merge(sub)
			}
		}
		if !passed {
			return fail(path, "matches none of anyOf")
		}
	}
	if list, ok := asList(t["oneOf"]); ok {
		var matched []*evaluated
		for _, sch := range list {
			if sub, err := evalSchema(sch, v, path); err == nil {
				matched = append(matched, sub)
			}
		}
		switch len(matched) {
		case 0:
			return fail(path, "matches none of oneOf")
		case 1:
			ev.merge(matched[0])
		default:
			return fail(path, "matches more than one of oneOf")
		}
	}
	if sch, ok := t["not"]; ok {
		if _, err := evalSchema(sch, v, path); err == nil {
			return fail(path, "matches not")
		}
	}
	if cond, ok := t["if"]; ok {
		branch := "else"
		sub, err := evalSchema(cond, v, path)
		if err == nil {
			branch = "then"
			ev.merge(sub)
		}
		if sch, ok := t[branch]; ok {
			sub, err := evalSchema(sch, v, path)
			if err != nil {
				return err
			}
			ev.merge(sub)
		}
	}
	return nil
}

func applyUnevaluatedItems(t map[string]any, v any, path string, ev *evaluated) *ValueError {
	a, ok := v.([]any)
	sch, set := t["unevaluatedItems"]
	if !ok || !set {
		return nil
	}
	for i, e := range a {
		if ev.items[i] {
			continue
		}
		if allowed, ok := sch.(bool); ok && !allowed {
			return fail(path, "has item %d, which the schema does not allow", i)
		}
		if _, err := evalSchema(sch, e, indexPath(path, i)); err != nil {
			return err
		}
		ev.item(i)
	}
	return nil
}

func applyUnevaluatedProperties(t map[string]any, v any, path string, ev *evaluated) *ValueError {
	o, ok := v.(map[string]any)
	sch, set := t["unevaluatedProperties"]
	if !ok || !set {
		return nil
	}
	for _, name := range slices.Sorted(maps.Keys(o)) {
		if ev.props[name] {
			continue
		}
		if err := applyToProperty(sch, o[name], path, name); err != nil {
			return err
		}
		ev.prop(name)
	}
	return nil
}

// equal compares two normalized values as JSON does: 2 and 2.0 are one number.
func equal(a, b any) bool {
	switch x := a.(type) {
	case []any:
		y, ok := b.([]any)
		return ok && slices.EqualFunc(x, y, equal)
	case map[string]any:
		y, ok := b.(map[string]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for k, e := range x {
			o, ok := y[k]
			if !ok || !equal(e, o) {
				return false
			}
		}
		return true
	case int64, float64:
		switch b.(type) {
		case int64, float64:
			return numCmp(a, b) == 0
		}
		return false
	}
	return a == b
}

// numCmp orders two numbers, whole ones exactly.
func numCmp(a, b any) int {
	if n, ok := b.(int); ok {
		b = int64(n)
	}
	ai, aok := a.(int64)
	bi, bok := b.(int64)
	if aok && bok {
		return cmpInt(ai, bi)
	}
	af, _ := number(a)
	bf, _ := number(b)
	// An int64 and a float compare exactly, as big numbers.
	if (aok || bok) && !math.IsNaN(af) && !math.IsNaN(bf) {
		return new(big.Float).SetPrec(128).SetFloat64(af).Cmp(new(big.Float).SetPrec(128).SetFloat64(bf))
	}
	switch {
	case af < bf:
		return -1
	case af > bf:
		return 1
	}
	return 0
}

// multiple reports that v is a whole multiple of m, read as decimal numbers so
// that 0.3 is a multiple of 0.1.
func multiple(v, m any) bool {
	vi, vok := v.(int64)
	mi, mok := m.(int64)
	if vok && mok {
		return mi != 0 && vi%mi == 0
	}
	vr, mr := ratOf(v), ratOf(m)
	if vr == nil || mr == nil || mr.Sign() == 0 {
		return false
	}
	return new(big.Rat).Quo(vr, mr).IsInt()
}

func ratOf(v any) *big.Rat {
	switch t := v.(type) {
	case int64:
		return new(big.Rat).SetInt64(t)
	case float64:
		r, ok := new(big.Rat).SetString(strconv.FormatFloat(t, 'g', -1, 64))
		if ok {
			return r
		}
	}
	return nil
}
