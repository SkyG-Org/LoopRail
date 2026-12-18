// Package specdoc generates the looprail file spec, the pages looprail spec
// serves, and its JSON Schema from the schema structs in spec, the descriptions in
// fields.go and the examples in examples.go. Every field must be described
// and every example must load as it says, or the generation fails. The
// pages' templates are in pages/, and the site's Spec page shows the pages.
//
// It puts each LRP and migration guide of lrp into the pages. Beside two
// LRPs with one number, an unknown status or type, an implemented LRP with
// no since, a breaking LRP with no migration guide and a guide that names
// an LRP that does not exist, it fails on:
//
//   - a field or kind with no since entry in spec.SinceTable;
//   - a since that names an LRP that is missing, or is neither implemented
//     nor accepted;
//   - a since whose version differs from the LRP's since;
//   - a spec.Version lower than the highest since;
//   - an LRP that supersedes itself, or names in supersedes an LRP whose
//     status is not superseded;
//   - a superseded LRP that no LRP names in supersedes;
//   - a breaking LRP whose guide does not list it;
//   - a guide that lists an LRP that is not breaking, or whose migration is
//     another version;
//   - a guide whose from is not below its to;
//   - a guide with no "## Steps" section, or whose "## Steps" lists no step;
//   - a step with no fix id, or a fix id that is not lowercase words and
//     digits joined by "-";
//   - a step with no mark, no colon after its mark, or a mark that is
//     neither "automatic" nor "by hand";
//   - two steps of one guide with the same fix id.
package specdoc

import (
	"cmp"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/anchor"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

type row struct {
	Key string
	// Place is the field's key in fields and spec.SinceTable.
	Place    string
	Type     string
	Required bool
	Desc     string
	Not      string
	Rules    []string
}

type table struct {
	Name  string
	Title string
	Where string
	Rows  []row
}

func (t *table) Anchor() string {
	return anchor.Slug(t.Title + " fields")
}

type model struct {
	fields map[string]field
	tables map[string]tableInfo
	used   map[string]bool

	order  []*table
	byName map[string]*table
	root   map[string]any
	defs   map[string]map[string]any
	errs   []string
}

func (m *model) fail(format string, args ...any) {
	m.errs = append(m.errs, fmt.Sprintf(format, args...))
}

func build(root reflect.Type, fields map[string]field, tables map[string]tableInfo) (*model, error) {
	m := &model{
		fields: fields, tables: tables, used: map[string]bool{},
		byName: map[string]*table{}, defs: map[string]map[string]any{},
	}
	m.root = m.object(root, "", "")
	for _, k := range slices.Sorted(maps.Keys(fields)) {
		if !m.used[k] {
			m.fail("fields.go describes %s, which the schema has no field for; remove it", k)
		}
	}
	for _, k := range slices.Sorted(maps.Keys(tables)) {
		isBase := slices.ContainsFunc(slices.Collect(maps.Values(tables)), func(t tableInfo) bool { return t.Base == k })
		if m.byName[k] == nil && !isBase {
			m.fail("fields.go has a table %q that no field leads to; remove it", k)
		}
	}
	if len(m.errs) > 0 {
		return nil, fmt.Errorf("spec: %s", strings.Join(m.errs, "\n"))
	}
	return m, nil
}

func tomlKey(sf reflect.StructField) string {
	if sf.Tag.Get("removed") != "" {
		return ""
	}
	tag, _, _ := strings.Cut(sf.Tag.Get("toml"), ",")
	if tag == "-" || !sf.IsExported() && tag == "" {
		return ""
	}
	if tag == "" {
		return sf.Name
	}
	return tag
}

func (m *model) lookup(name, key string) (string, field, bool) {
	for n := name; ; {
		path := key
		if n != "" {
			path = n + "." + key
		}
		if f, ok := m.fields[path]; ok {
			m.used[path] = true
			return path, f, true
		}
		base := m.tables[n].Base
		if base == "" {
			return "", field{}, false
		}
		n = base
	}
}

func (m *model) object(t reflect.Type, name, where string) map[string]any {
	info, ok := m.tables[name]
	if !ok {
		m.fail("the table %s has no entry in tables in fields.go", show(name))
	}
	tab := &table{Name: name, Title: info.Title, Where: info.Where}
	m.byName[name] = tab
	m.order = append(m.order, tab)
	props := map[string]any{}
	var required []string
	for i := range t.NumField() {
		sf := t.Field(i)
		key := tomlKey(sf)
		if key == "" {
			continue
		}
		path, f, ok := m.lookup(name, key)
		if !ok {
			m.fail("the field %s has no description; add %q to fields in fields.go", show(join(name, key)), join(name, key))
			continue
		}
		if f.Desc == "" {
			m.fail("the field %s has an empty description in fields.go", path)
		}
		r := row{Key: key, Place: path, Required: f.Required, Desc: cmp.Or(f.Cell, f.Desc), Not: f.Not}
		if f.Not != "" {
			tab.Rows = append(tab.Rows, r)
			continue
		}
		s, typ := m.value(spec.FieldType(sf), f, join(where, key))
		maps.Copy(s, f.Schema)
		r.Type = typ
		if f.Type != "" {
			r.Type = f.Type
		}
		r.Rules = append(schemaRules(f.Schema), f.Rules...)
		if f.Blank {
			blank(s)
			r.Rules = append(r.Rules, "Empty means unset.")
		}
		if len(f.Elem) > 0 {
			r.Rules = append(r.Rules, prefixRules("Each entry: ", schemaRules(f.Elem))...)
		}
		if f.OrString {
			s = orString(s)
			r.Type = "string or " + r.Type
			r.Rules = append(r.Rules, "A string must not be blank.")
		}
		tab.Rows = append(tab.Rows, r)
		props[key] = s
		if f.Required {
			required = append(required, key)
		}
	}
	s := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	if info.Desc != "" {
		s["description"] = info.Desc
	}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

// orString lets a field's table also be written as a string that is not
// blank, keeping the field's description beside both.
func orString(s map[string]any) map[string]any {
	table := maps.Clone(s)
	out := map[string]any{"anyOf": []any{map[string]any{"type": "string", "pattern": `\S`}, table}}
	if d, ok := table["description"]; ok {
		out["description"] = d
		delete(table, "description")
	}
	return out
}

func blank(s map[string]any) {
	sub := map[string]any{}
	for _, k := range []string{"enum", "pattern"} {
		if v, ok := s[k]; ok {
			sub[k] = v
			delete(s, k)
		}
	}
	s["anyOf"] = []any{map[string]any{"const": ""}, sub}
}

func join(a, b string) string {
	if a == "" {
		return b
	}
	return a + "." + b
}

func show(name string) string {
	if name == "" {
		return "(top level)"
	}
	return name
}

// where is the field's place in the file, as in step.<name>.agent.
func (m *model) value(t reflect.Type, f field, where string) (map[string]any, string) {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	s := map[string]any{}
	if f.Desc != "" {
		s["description"] = f.Desc
	}
	switch t.Kind() {
	case reflect.Map:
		key := "<" + f.Key + ">"
		shown := "`" + key + "`"
		if f.Key == "" {
			m.fail("the table field %s needs a Key in fields.go to name its keys", where)
		}
		inner := field{Def: f.Def}
		var elem map[string]any
		var typ string
		if f.Single {
			e, et := m.value(t.Elem().Elem(), inner, where+"."+key)
			elem = map[string]any{"anyOf": []any{e, map[string]any{"type": "array", "items": e, "minItems": 1, "maxItems": 1}}}
			typ = et
		} else {
			elem, typ = m.value(t.Elem(), inner, where+"."+key)
		}
		maps.Copy(elem, f.Elem)
		s["type"] = "object"
		s["additionalProperties"] = elem
		return s, "table of " + shown + " to " + typ
	case reflect.Slice:
		elem, typ := m.value(t.Elem(), field{Def: f.Def, Key: f.Key}, where+"[]")
		maps.Copy(elem, f.Elem)
		s["type"] = "array"
		s["items"] = elem
		return s, "list of " + plural(typ)
	case reflect.Struct:
		name := f.Def
		if name == "" {
			name = where
		}
		if _, done := m.byName[name]; !done {
			obj := m.object(t, name, where)
			if f.Def == "" {
				maps.Copy(s, obj)
				return s, link(m.byName[name])
			}
			m.defs[name] = obj
		}
		s["$ref"] = "#/$defs/" + name
		return s, link(m.byName[name])
	case reflect.String:
		s["type"] = "string"
		return s, "string"
	case reflect.Bool:
		s["type"] = "boolean"
		return s, "true or false"
	case reflect.Int, reflect.Int64:
		s["type"] = "integer"
		return s, "whole number"
	case reflect.Float64:
		s["type"] = "number"
		return s, "number"
	case reflect.Interface:
		// additionalProperties applies only to objects, so it accepts no more
		// files; it tells strict-mode tools such as tombi that a table here is
		// open.
		s["additionalProperties"] = true
		return s, "any value"
	}
	m.fail("the field %s has the Go type %s, which the generator does not handle", where, t)
	return s, ""
}

func link(t *table) string {
	return "[" + strings.ToLower(t.Title) + "](#" + t.Anchor() + ")"
}

func plural(typ string) string {
	switch typ {
	case "string":
		return "strings"
	case "whole number":
		return "whole numbers"
	}
	return typ
}

func schemaRules(kw map[string]any) []string {
	var out []string
	for _, k := range slices.Sorted(maps.Keys(kw)) {
		switch v := kw[k].(type) {
		case bool:
			if k == "uniqueItems" && v {
				out = append(out, "No entry may be listed twice.")
			}
		case []string:
			switch k {
			case "enum":
				out = append(out, "Must be "+oneOf(v)+".")
			}
		case map[string]any:
			if k == "propertyNames" {
				if e, ok := v["enum"].([]string); ok {
					out = append(out, "Each key must be "+oneOf(e)+".")
				}
			}
		case int:
			switch k {
			case "minimum":
				out = append(out, fmt.Sprintf("At least %d.", v))
			case "minLength", "minItems", "minProperties":
				if v > 1 {
					out = append(out, fmt.Sprintf("At least %d entries.", v))
				} else {
					out = append(out, "Must not be empty.")
				}
			case "maxItems":
				out = append(out, fmt.Sprintf("At most %d entries.", v))
			}
		}
	}
	return out
}

func prefixRules(prefix string, rs []string) []string {
	for i, r := range rs {
		rs[i] = prefix + strings.ToLower(r[:1]) + r[1:]
	}
	return rs
}

func oneOf(items []string) string {
	if len(items) == 1 {
		return "`" + items[0] + "`"
	}
	return "one of " + codeList(items, "or")
}

func codeList(items []string, last string) string {
	quoted := make([]string, len(items))
	for i, it := range items {
		quoted[i] = "`" + it + "`"
	}
	if len(quoted) < 2 {
		return strings.Join(quoted, "")
	}
	return strings.Join(quoted[:len(quoted)-1], ", ") + " " + last + " " + quoted[len(quoted)-1]
}

// kindRules adds to the step schema what each kind needs and may not set,
// from spec.KindFields and KindOptional. The loader reads an empty string as unset, so a
// kind's string fields must not be empty, and another kind's may be.
func kindRules() []any {
	own := append(kindOwnFields(), "outputs")
	var out []any
	for _, k := range spec.Kinds {
		fields := spec.KindFields[k]
		props := map[string]any{}
		for _, f := range own {
			isString := stepFieldKind(f) == reflect.String
			switch {
			case slices.Contains(fields, f) && isString:
				props[f] = map[string]any{"minLength": 1}
			case slices.Contains(fields, f) || slices.Contains(spec.KindOptional[k], f) || f == "outputs" && spec.HasOutputs(k):
			case isString:
				props[f] = map[string]any{"const": ""}
			default:
				props[f] = false
			}
		}
		if !slices.Contains(fields, "agent") {
			props["failover"] = map[string]any{"enum": []string{"", spec.FailoverHuman}}
		}
		for _, f := range spec.KindDenies[k] {
			if stepFieldKind(f) == reflect.String {
				props[f] = map[string]any{"const": ""}
			} else {
				props[f] = false
			}
		}
		out = append(out, map[string]any{
			"if":   map[string]any{"properties": map[string]any{"kind": map[string]any{"const": k}}, "required": []string{"kind"}},
			"then": map[string]any{"required": fields, "properties": props},
		})
	}
	return out
}

func stepFieldKind(key string) reflect.Kind {
	t := reflect.TypeFor[spec.Step]()
	for i := range t.NumField() {
		if tomlKey(t.Field(i)) == key {
			return t.Field(i).Type.Kind()
		}
	}
	return reflect.Invalid
}

func kindOwnFields() []string {
	var own []string
	for _, k := range spec.Kinds {
		for _, f := range slices.Concat(spec.KindFields[k], spec.KindOptional[k]) {
			if !slices.Contains(own, f) {
				own = append(own, f)
			}
		}
	}
	return own
}

func questionRules() []any {
	rule := func(typ string, then map[string]any) any {
		return map[string]any{
			"if":   map[string]any{"properties": map[string]any{"type": map[string]any{"const": typ}}, "required": []string{"type"}},
			"then": then,
		}
	}
	return []any{
		rule(spec.QuestionChoice, map[string]any{"required": []string{"criteria"}, "properties": map[string]any{"levels": false}}),
		rule(spec.QuestionYesNo, map[string]any{"properties": map[string]any{"criteria": false, "levels": false, "probabilities": false}}),
		rule(spec.QuestionScore, map[string]any{"required": []string{"levels"}, "properties": map[string]any{"criteria": false}}),
	}
}
