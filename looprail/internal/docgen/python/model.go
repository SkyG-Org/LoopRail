package python

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ModelFile is the model module's path from the repo root.
const ModelFile = "python/src/looprail/looprail_model.py"

// lineLimit is the line length of python/pyproject.toml's Ruff settings.
const lineLimit = 100

// LooprailModel reads the bytes of looprail.schema.json and returns
// looprail_model.py: one pydantic v2 class per object of the schema, with
// the schema's descriptions as docstrings, and Looprail for the file. The
// model holds the field names and types. The rules across fields, such as
// which fields a step kind takes, and the bounds and patterns of a value are
// left to looprail validate. The same bytes produce the same text. An
// unsupported shape fails with the schema path of the node.
func LooprailModel(schema []byte) ([]byte, error) {
	var root map[string]any
	if err := json.Unmarshal(schema, &root); err != nil {
		return nil, fmt.Errorf("schema: %w", err)
	}
	defs, ok := object(root["$defs"])
	if !ok {
		return nil, fmt.Errorf("$defs: unsupported schema shape %q", "$defs")
	}
	m := &modelCompiler{
		defs:    defs,
		refs:    map[string]string{},
		names:   map[string]string{},
		literal: map[string]string{},
		uses:    map[string]bool{},
	}
	top := m.class("Looprail", "#")
	if _, err := m.compileClass(root, "#", top); err != nil {
		return nil, err
	}
	return m.write(), nil
}

type modelCompiler struct {
	defs map[string]any
	// refs is the type of each $defs entry compiled so far.
	refs map[string]string
	// names is the schema path of each class or alias name, so two shapes
	// never share one.
	names   map[string]string
	classes []*modelClass
	aliases []modelAlias
	// literal is the alias of each set of values, so a set is named once.
	literal map[string]string
	uses    map[string]bool
}

type modelClass struct {
	name   string
	doc    string
	fields []modelField
}

type modelField struct {
	jsonName string
	pyName   string
	typ      string
	doc      string
	required bool
}

type modelAlias struct {
	name   string
	values []string
}

// shapeKeys decide a node's Python type. ignoredKeys only narrow the values
// of that type, or tie fields together, and looprail validate checks them.
var (
	shapeKeys = map[string]bool{
		"$ref": true, "additionalProperties": true, "anyOf": true, "const": true,
		"enum": true, "items": true, "oneOf": true, "properties": true, "type": true,
	}
	ignoredKeys = map[string]bool{
		"$comment": true, "allOf": true, "deprecated": true, "description": true,
		"else": true, "examples": true, "exclusiveMaximum": true, "exclusiveMinimum": true,
		"format": true, "if": true, "maxItems": true, "maxLength": true, "maxProperties": true,
		"maximum": true, "minItems": true, "minLength": true, "minProperties": true,
		"minimum": true, "multipleOf": true, "not": true, "pattern": true,
		"propertyNames": true, "required": true, "then": true, "title": true,
		"uniqueItems": true,
	}
)

// baseModelNames are the attributes of pydantic's BaseModel a field may not
// shadow, so a field of that name takes a trailing underscore.
var baseModelNames = map[string]bool{}

func init() {
	for _, word := range strings.Fields(`construct copy dict from_orm json parse_file parse_obj parse_raw schema schema_json update_forward_refs validate`) {
		baseModelNames[word] = true
	}
}

func (m *modelCompiler) claim(name, path string) error {
	if old, ok := m.names[name]; ok && old != path {
		return fmt.Errorf("%s: the Python name %s is already %s", path, name, old)
	}
	m.names[name] = path
	return nil
}

func (m *modelCompiler) class(name, path string) *modelClass {
	class := &modelClass{name: name}
	m.names[name] = path
	m.classes = append(m.classes, class)
	return class
}

// compileType is the Python type of node at path. name names a class or an
// alias the node needs.
func (m *modelCompiler) compileType(node any, path, name string) (string, error) {
	if b, ok := node.(bool); ok {
		if !b {
			return "", unsupported(path, "false")
		}
		return m.use("JsonValue"), nil
	}
	obj, ok := object(node)
	if !ok {
		return "", unsupported(path, "schema")
	}
	for _, key := range sortedKeys(obj) {
		if !shapeKeys[key] && !ignoredKeys[key] {
			return "", unsupported(path, key)
		}
	}
	if _, ok := obj["$ref"]; ok {
		ref, err := localRef(obj, path)
		if err != nil {
			return "", err
		}
		return m.compileRef(ref)
	}
	if value, ok := obj["const"]; ok {
		return m.literalType([]any{value}, path, name)
	}
	if values, ok := obj["enum"].([]any); ok {
		return m.literalType(values, path, name)
	}
	if typ, done, err := m.compileBranches(obj, path, name); done || err != nil {
		return typ, err
	}
	switch raw := obj["type"].(type) {
	case nil:
		if hasAny(obj, "properties", "items") {
			return "", unsupported(path, "type")
		}
		return m.use("JsonValue"), nil
	case string:
		return m.compileOne(obj, raw, path, name)
	case []any:
		var parts []string
		for _, item := range raw {
			one, ok := item.(string)
			if !ok {
				return "", unsupported(path, "type")
			}
			typ, err := m.compileOne(obj, one, path, name)
			if err != nil {
				return "", err
			}
			parts = append(parts, typ)
		}
		return union(parts), nil
	default:
		return "", unsupported(path, "type")
	}
}

// compileBranches handles anyOf and oneOf. Branches that only require
// fields, or only narrow the node's own type with a pattern, change no
// type, and branches of constants and enums make one Literal.
func (m *modelCompiler) compileBranches(obj map[string]any, path, name string) (string, bool, error) {
	var branches []any
	for _, key := range []string{"anyOf", "oneOf"} {
		if raw, ok := obj[key]; ok {
			list, ok := raw.([]any)
			if !ok || len(list) == 0 || branches != nil {
				return "", false, unsupported(path, key)
			}
			branches = list
		}
	}
	if branches == nil {
		return "", false, nil
	}
	shaped, literal := false, true
	var values []any
	for _, branch := range branches {
		item, ok := object(branch)
		if !ok {
			shaped, literal = true, false
			continue
		}
		if hasAny(item, "$ref", "type", "properties", "items", "additionalProperties", "anyOf", "oneOf") {
			shaped = true
		}
		switch {
		case item["const"] != nil:
			values = append(values, item["const"])
		case item["enum"] != nil:
			list, ok := item["enum"].([]any)
			if !ok {
				return "", false, unsupported(path, "enum")
			}
			values = append(values, list...)
		default:
			literal = false
		}
	}
	if !shaped && literal {
		typ, err := m.literalType(values, path, name)
		return typ, true, err
	}
	if !shaped {
		// Refinements of the node's own type, which looprail validate checks.
		if _, ok := obj["type"]; !ok && !hasAny(obj, "properties") {
			return "", false, unsupported(path, "anyOf")
		}
		return "", false, nil
	}
	if hasAny(obj, "type", "properties") {
		return "", false, unsupported(path, "anyOf")
	}
	var parts []string
	for i, branch := range branches {
		typ, err := m.compileType(branch, fmt.Sprintf("%s.anyOf[%d]", path, i), name)
		if err != nil {
			return "", false, err
		}
		parts = append(parts, typ)
	}
	return union(parts), true, nil
}

func (m *modelCompiler) compileOne(obj map[string]any, typ, path, name string) (string, error) {
	switch typ {
	case "string", "integer", "number", "boolean":
		return m.scalar(typ), nil
	case "array":
		items, ok := obj["items"]
		if !ok {
			return "list[" + m.use("JsonValue") + "]", nil
		}
		inner, err := m.compileType(items, path+".items", name+"Item")
		if err != nil {
			return "", err
		}
		return "list[" + inner + "]", nil
	case "object":
		return m.compileObjectType(obj, path, name)
	default:
		return "", unsupported(path, "type")
	}
}

func (m *modelCompiler) compileObjectType(obj map[string]any, path, name string) (string, error) {
	props, hasProps := object(obj["properties"])
	if hasProps && len(props) > 0 {
		if extra, ok := obj["additionalProperties"].(bool); !ok || extra {
			return "", unsupported(path, "additionalProperties")
		}
		if err := m.claim(name, path); err != nil {
			return "", err
		}
		class := m.class(name, path)
		return m.compileClass(obj, path, class)
	}
	extra, ok := obj["additionalProperties"]
	if !ok {
		return "dict[str, " + m.use("JsonValue") + "]", nil
	}
	if b, ok := extra.(bool); ok && !b {
		return "", unsupported(path, "additionalProperties")
	}
	inner, err := m.compileType(extra, path+".additionalProperties", name+"Value")
	if err != nil {
		return "", err
	}
	return "dict[str, " + inner + "]", nil
}

func (m *modelCompiler) compileClass(obj map[string]any, path string, class *modelClass) (string, error) {
	class.doc, _ = obj["description"].(string)
	props, ok := object(obj["properties"])
	if !ok {
		return "", unsupported(path, "properties")
	}
	required, err := stringSet(obj["required"], path)
	if err != nil {
		return "", err
	}
	taken := map[string]string{}
	for _, jsonName := range sortedKeys(props) {
		propPath := path + ".properties." + jsonName
		pyName, err := fieldName(jsonName, propPath)
		if err != nil {
			return "", err
		}
		if old, ok := taken[pyName]; ok {
			return "", fmt.Errorf("%s: the Python name %s is already %s", propPath, pyName, old)
		}
		taken[pyName] = jsonName
		typ, err := m.compileType(props[jsonName], propPath, class.name+modelPascal(jsonName))
		if err != nil {
			return "", err
		}
		doc := ""
		if prop, ok := object(props[jsonName]); ok {
			doc, _ = prop["description"].(string)
		}
		class.fields = append(class.fields, modelField{
			jsonName: jsonName, pyName: pyName, typ: typ, doc: doc, required: required[jsonName],
		})
	}
	return class.name, nil
}

// compileRef is the type of a $defs entry. A def is compiled once, and its
// class is named after it.
func (m *modelCompiler) compileRef(name string) (string, error) {
	if typ, ok := m.refs[name]; ok {
		return typ, nil
	}
	path := "$defs." + name
	node, ok := m.defs[name]
	if !ok {
		return "", unsupported(path, "$ref")
	}
	className := modelPascal(name)
	// The name is set before the body compiles, so a def that refers to
	// itself, as a schema does, ends there.
	if obj, ok := object(node); ok && hasAny(obj, "properties") {
		m.refs[name] = m.refType(obj, className)
	}
	typ, err := m.compileType(node, path, className)
	if err != nil {
		return "", err
	}
	m.refs[name] = typ
	return typ, nil
}

// refType is the type a def with properties compiles to, from its type
// alone: the class, or the class beside the other types it allows.
func (m *modelCompiler) refType(obj map[string]any, className string) string {
	list, ok := obj["type"].([]any)
	if !ok {
		return className
	}
	var parts []string
	for _, item := range list {
		switch item {
		case "object":
			parts = append(parts, className)
		case "boolean", "string", "integer", "number":
			parts = append(parts, m.scalar(item.(string)))
		}
	}
	return union(parts)
}

// scalar is the pydantic type of a JSON scalar type. Each is strict, so a
// value of another type fails and is never coerced, such as "3" for an
// integer, while the model's containers stay lax, so a Python caller may pass
// a tuple for an array. A JSON integer stays an int for a number, so the file
// the model writes keeps it.
func (m *modelCompiler) scalar(typ string) string {
	switch typ {
	case "string":
		return m.use("StrictStr")
	case "integer":
		return m.use("StrictInt")
	case "number":
		return m.use("StrictInt") + " | " + m.use("StrictFloat")
	default:
		return m.use("StrictBool")
	}
}

// literalType is one Literal, under an alias named once per set of values.
func (m *modelCompiler) literalType(values []any, path, name string) (string, error) {
	var parts []string
	seen := map[string]bool{}
	for _, value := range values {
		text, err := pyLiteral(value, path)
		if err != nil {
			return "", err
		}
		if !seen[text] {
			seen[text] = true
			parts = append(parts, text)
		}
	}
	if len(parts) == 0 {
		return "", unsupported(path, "enum")
	}
	m.use("Literal")
	if len(parts) == 1 {
		return "Literal[" + parts[0] + "]", nil
	}
	key := strings.Join(parts, "\x00")
	if alias, ok := m.literal[key]; ok {
		return alias, nil
	}
	if err := m.claim(name, path); err != nil {
		return "", err
	}
	m.use("TypeAlias")
	m.literal[key] = name
	m.aliases = append(m.aliases, modelAlias{name: name, values: parts})
	return name, nil
}

func (m *modelCompiler) use(name string) string {
	m.uses[name] = true
	return name
}

func (m *modelCompiler) write() []byte {
	var b strings.Builder
	b.WriteString(modelPrelude)
	b.WriteString("\n")
	typing := imported(m.uses, "Literal", "TypeAlias")
	if typing != "" {
		b.WriteString("from typing import " + typing + "\n\n")
	}
	pydantic := []string{"BaseModel", "ConfigDict"}
	for _, class := range m.classes {
		for _, field := range class.fields {
			if field.pyName != field.jsonName {
				m.use("Field")
			}
		}
	}
	if m.uses["Field"] {
		pydantic = append(pydantic, "Field")
	}
	for _, name := range []string{"JsonValue", "StrictBool", "StrictFloat", "StrictInt", "StrictStr"} {
		if m.uses[name] {
			pydantic = append(pydantic, name)
		}
	}
	line := "from pydantic import " + strings.Join(pydantic, ", ")
	if len(line) > lineLimit {
		// Ruff format puts each name of an import too long for one line on
		// its own line.
		line = "from pydantic import (\n    " + strings.Join(pydantic, ",\n    ") + ",\n)"
	}
	b.WriteString(line + "\n")
	b.WriteString(modelBase)
	for i, alias := range m.aliases {
		if i == 0 {
			b.WriteString("\n")
		}
		b.WriteString("\n" + alias.name + ": TypeAlias = Literal[\n")
		for _, value := range alias.values {
			b.WriteString("    " + value + ",\n")
		}
		b.WriteString("]\n")
	}
	for _, class := range m.classes {
		b.WriteString("\n\n")
		writeModelClass(&b, class)
	}
	return []byte(b.String())
}

func imported(uses map[string]bool, names ...string) string {
	var out []string
	for _, name := range names {
		if uses[name] {
			out = append(out, name)
		}
	}
	return strings.Join(out, ", ")
}

func writeModelClass(b *strings.Builder, class *modelClass) {
	fmt.Fprintf(b, "class %s(_Model):\n", class.name)
	if class.doc != "" {
		writeDocstring(b, "    ", class.doc)
		if len(class.fields) > 0 {
			b.WriteString("\n")
		}
	}
	for i, field := range class.fields {
		if i > 0 {
			b.WriteString("\n")
		}
		writeModelField(b, field)
		if field.doc != "" {
			writeDocstring(b, "    ", field.doc)
		}
	}
}

func writeModelField(b *strings.Builder, field modelField) {
	typ := field.typ
	var args []string
	if !field.required {
		if typ != "JsonValue" {
			typ += " | None"
		}
		args = append(args, "default=None")
	}
	if field.pyName != field.jsonName {
		args = append(args, "alias="+pyString(field.jsonName))
	}
	head := "    " + field.pyName + ": " + typ
	switch {
	case len(args) == 0:
		b.WriteString(head + "\n")
	case len(args) == 1 && args[0] == "default=None":
		b.WriteString(head + " = None\n")
	default:
		one := head + " = Field(" + strings.Join(args, ", ") + ")"
		if utf8.RuneCountInString(one) <= lineLimit {
			b.WriteString(one + "\n")
			return
		}
		b.WriteString(head + " = Field(\n        " + strings.Join(args, ", ") + "\n    )\n")
	}
}

// writeDocstring writes text as a docstring at indent, wrapped at the line
// limit, in the layout Ruff's formatter keeps: Ruff joins a docstring of one
// line with its closing quotes, so the first line leaves room for them.
func writeDocstring(b *strings.Builder, indent, text string) {
	width := lineLimit - len(indent)
	var lines []string
	for i, para := range strings.Split(docText(text), "\n") {
		offset := 0
		if i == 0 {
			offset = len(`""""""`)
		}
		wrapped := wrapWords(para, width, offset)
		if len(wrapped) == 0 {
			wrapped = []string{""}
		}
		lines = append(lines, wrapped...)
	}
	if len(lines) == 1 {
		b.WriteString(indent + `"""` + lines[0] + `"""` + "\n")
		return
	}
	b.WriteString(indent + `"""` + lines[0] + "\n")
	for _, line := range lines[1:] {
		if line == "" {
			b.WriteString("\n")
			continue
		}
		b.WriteString(indent + line + "\n")
	}
	b.WriteString(indent + `"""` + "\n")
}

// docText escapes text for a triple-quoted string, and drops the trailing
// spaces of each line, which Ruff would drop.
func docText(text string) string {
	text = strings.ReplaceAll(text, `\`, `\\`)
	text = strings.ReplaceAll(text, `"""`, `\"\"\"`)
	lines := strings.Split(strings.TrimSpace(text), "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight(line, " \t")
	}
	text = strings.Join(lines, "\n")
	if strings.HasSuffix(text, `"`) {
		text = text[:len(text)-1] + `\"`
	}
	return text
}

// wrapWords breaks text at spaces into lines of at most width runes, the
// first of which starts first runes in. A word longer than a line stays
// whole.
func wrapWords(text string, width, first int) []string {
	var lines []string
	line := ""
	used := first
	for _, word := range strings.Fields(text) {
		size := utf8.RuneCountInString(word)
		switch {
		case line == "":
			line = word
			used += size
		case used+1+size <= width:
			line += " " + word
			used += 1 + size
		default:
			lines = append(lines, line)
			line = word
			used = size
		}
	}
	if line != "" {
		lines = append(lines, line)
	}
	return lines
}

func fieldName(jsonName, path string) (string, error) {
	name := strings.ReplaceAll(strings.TrimPrefix(jsonName, "$"), "-", "_")
	if name == "" || strings.HasPrefix(name, "_") || strings.HasPrefix(name, "model_") {
		return "", fmt.Errorf("%s: no Python field name for %q", path, jsonName)
	}
	for i, r := range name {
		if r == '_' || unicode.IsLetter(r) || (i > 0 && unicode.IsDigit(r)) {
			continue
		}
		return "", fmt.Errorf("%s: no Python field name for %q", path, jsonName)
	}
	if pyKeywords[name] || baseModelNames[name] {
		name += "_"
	}
	return name, nil
}

// modelPascal is a class name from a schema name such as named-agent.
func modelPascal(name string) string {
	return pascal(strings.NewReplacer("-", "_", "$", "_").Replace(name))
}

func pyLiteral(value any, path string) (string, error) {
	switch v := value.(type) {
	case string:
		return pyString(v), nil
	case bool:
		if v {
			return "True", nil
		}
		return "False", nil
	case float64:
		if v != math.Trunc(v) {
			return "", unsupported(path, "const")
		}
		return strconv.FormatFloat(v, 'f', -1, 64), nil
	default:
		return "", unsupported(path, "const")
	}
}

func union(parts []string) string {
	var out []string
	seen := map[string]bool{}
	for _, part := range parts {
		for _, one := range strings.Split(part, " | ") {
			if !seen[one] {
				seen[one] = true
				out = append(out, one)
			}
		}
	}
	if seen["JsonValue"] {
		return "JsonValue"
	}
	return strings.Join(out, " | ")
}

func hasAny(node map[string]any, keys ...string) bool {
	for _, key := range keys {
		if _, ok := node[key]; ok {
			return true
		}
	}
	return false
}

// modelPrelude opens the module. It is already Ruff-clean: the emitter never
// formats looprail_model.py after writing it.
const modelPrelude = `"""Generated by looprail-gen from looprail/looprail.schema.json. Do not edit.

The pydantic model of a looprail file. Looprail is the file, and each other
class is an object of the schema. A field the schema does not name, or a value
of the wrong type, fails at construction. The rules across fields, and the
bounds and patterns of a value, are left to looprail validate.
Looprail.model_dump_json(exclude_unset=True) writes the JSON file the CLI reads.
"""

from __future__ import annotations
`

const modelBase = `

class _Model(BaseModel):
    model_config = ConfigDict(
        extra="forbid",
        validate_by_alias=True,
        validate_by_name=True,
        serialize_by_alias=True,
        use_attribute_docstrings=True,
    )
`
