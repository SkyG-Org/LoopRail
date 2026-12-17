package python

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// File is the module path from the repo root.
const File = "python/src/looprail/protocol.py"

// Module reads the bytes of looprail-std.schema.json and returns protocol.py.
// The same bytes produce the same text. An unsupported shape fails with the
// schema path of the node.
func Module(schema []byte) ([]byte, error) {
	var root map[string]any
	if err := json.Unmarshal(schema, &root); err != nil {
		return nil, fmt.Errorf("schema: %w", err)
	}
	defs, ok := object(root["$defs"])
	if !ok {
		return nil, fmt.Errorf("$defs: unsupported schema shape %q", "$defs")
	}
	c := &compiler{defs: defs, seen: map[string]bool{}}
	owned, err := replyFromPaths(defs)
	if err != nil {
		return nil, err
	}
	c.owned = owned
	events, err := c.union("$defs.event", defs["event"], "oneOf", kindEvent)
	if err != nil {
		return nil, err
	}
	replies, err := c.union("$defs.reply", defs["reply"], "anyOf", kindReply)
	if err != nil {
		return nil, err
	}
	if len(events) == 0 || len(replies) == 0 {
		return nil, fmt.Errorf("$defs: unsupported schema shape %q", "oneOf")
	}
	var b strings.Builder
	b.WriteString(prelude)
	for _, class := range c.classes {
		writeClass(&b, class)
	}
	writeAlias(&b, "Event", events)
	b.WriteString("\n")
	writeAlias(&b, "Reply", replies)
	b.WriteString("\n\n")
	writeDispatch(&b, events, replies)
	return []byte(b.String()), nil
}

const (
	kindEvent = "event"
	kindReply = "reply"
)

type compiler struct {
	defs    map[string]any
	classes []*classDef
	seen    map[string]bool
	// owned marks a reply's from field by its schema path. The description
	// is not the marker: rewording it must not start serialising from.
	owned map[string]bool
}

type classDef struct {
	name     string
	fields   []fieldDef
	tag      string
	replyKey string
}

type fieldDef struct {
	jsonName    string
	pyName      string
	ann         string
	parse       string
	required    bool
	nullable    bool
	isConst     bool
	constVal    string
	senderOwned bool
}

type compiled struct {
	ann      string
	parse    string
	nullable bool
}

func (c *compiler) union(path string, node any, key, kind string) ([]*classDef, error) {
	obj, ok := object(node)
	if !ok {
		return nil, unsupported(path, key)
	}
	if err := unknownKeys(obj, path); err != nil {
		return nil, err
	}
	raw, ok := obj[key].([]any)
	if !ok {
		return nil, unsupported(path, key)
	}
	var out []*classDef
	for _, item := range raw {
		ref, ok := object(item)
		if !ok {
			return nil, unsupported(path, "$ref")
		}
		if err := unknownKeys(ref, path); err != nil {
			return nil, err
		}
		name, err := localRef(ref, path)
		if err != nil {
			return nil, err
		}
		class, err := c.compileDef(name, "$defs."+name, kind)
		if err != nil {
			return nil, err
		}
		out = append(out, class)
	}
	return out, nil
}

func (c *compiler) compileDef(name, path, kind string) (*classDef, error) {
	node, ok := object(c.defs[name])
	if !ok {
		return nil, unsupported(path, name)
	}
	return c.compileObject(node, path, pascal(name), kind)
}

func (c *compiler) compileObject(node map[string]any, path, className, kind string) (*classDef, error) {
	if err := unknownKeys(node, path); err != nil {
		return nil, err
	}
	if c.seen[className] {
		return nil, unsupported(path, className)
	}
	c.seen[className] = true
	props, ok := object(node["properties"])
	if !ok {
		return nil, unsupported(path, "properties")
	}
	if _, ok := node["additionalProperties"]; ok {
		return nil, unsupported(path, "additionalProperties")
	}
	required, err := stringSet(node["required"], path)
	if err != nil {
		return nil, err
	}
	var fields []fieldDef
	for _, name := range sortedKeys(props) {
		prop, ok := object(props[name])
		if !ok {
			return nil, unsupported(path+".properties."+name, name)
		}
		field, err := c.compileField(name, prop, path+".properties."+name, className, required[name])
		if err != nil {
			return nil, err
		}
		fields = append(fields, field)
	}
	class := &classDef{name: className, fields: fields}
	if kind == kindEvent {
		for _, field := range fields {
			if field.jsonName == "event" && field.isConst {
				class.tag = field.constVal
			}
		}
		if class.tag == "" {
			return nil, unsupported(path, "const")
		}
	}
	if kind == kindReply {
		for _, field := range fields {
			if !field.required || field.jsonName == "id" || field.jsonName == "from" || field.isConst {
				continue
			}
			if class.replyKey != "" {
				return nil, unsupported(path, field.jsonName)
			}
			class.replyKey = field.jsonName
		}
		if class.replyKey == "" {
			return nil, unsupported(path, "required")
		}
	}
	c.classes = append(c.classes, class)
	return class, nil
}

// replyFromPaths is the from property of each reply in $defs.reply.anyOf.
// A nested field that is also named from, such as an event's eta, is not one.
func replyFromPaths(defs map[string]any) (map[string]bool, error) {
	reply, ok := object(defs["reply"])
	if !ok {
		return nil, unsupported("$defs.reply", "anyOf")
	}
	raw, ok := reply["anyOf"].([]any)
	if !ok {
		return nil, unsupported("$defs.reply", "anyOf")
	}
	owned := map[string]bool{}
	for _, item := range raw {
		ref, ok := object(item)
		if !ok {
			return nil, unsupported("$defs.reply", "$ref")
		}
		name, err := localRef(ref, "$defs.reply")
		if err != nil {
			return nil, err
		}
		def, ok := object(defs[name])
		if !ok {
			return nil, unsupported("$defs."+name, name)
		}
		props, ok := object(def["properties"])
		if !ok {
			return nil, unsupported("$defs."+name, "properties")
		}
		if _, ok := props["from"]; !ok {
			continue
		}
		owned["$defs."+name+".properties.from"] = true
	}
	return owned, nil
}

func (c *compiler) compileField(name string, prop map[string]any, path, parent string, required bool) (fieldDef, error) {
	if err := unknownKeys(prop, path); err != nil {
		return fieldDef{}, err
	}
	field := fieldDef{jsonName: name, pyName: pyIdent(name), required: required, senderOwned: c.owned[path]}
	if _, ok := prop["const"]; ok {
		val, ok := prop["const"].(string)
		if !ok {
			return fieldDef{}, unsupported(path, "const")
		}
		field.isConst = true
		field.constVal = val
		return field, nil
	}
	typ, err := c.compileType(prop, path, parent+pascal(name), true)
	if err != nil {
		return fieldDef{}, err
	}
	field.ann = typ.ann
	field.parse = typ.parse
	field.nullable = typ.nullable
	return field, nil
}

func (c *compiler) compileType(node map[string]any, path, className string, asField bool) (compiled, error) {
	if err := unknownKeys(node, path); err != nil {
		return compiled{}, err
	}
	node, nullable, err := splitNull(node, path)
	if err != nil {
		return compiled{}, err
	}
	typ, err := c.compileShape(node, path, className)
	if err != nil {
		return compiled{}, err
	}
	return finish(typ, nullable, asField), nil
}

func (c *compiler) compileShape(node map[string]any, path, className string) (compiled, error) {
	if _, ok := node["$ref"]; ok {
		for _, key := range []string{"type", "const", "properties", "items", "oneOf", "anyOf", "additionalProperties"} {
			if _, ok := node[key]; ok {
				return compiled{}, unsupported(path, "$ref")
			}
		}
		return c.compileRef(node, path)
	}
	if _, ok := node["oneOf"]; ok {
		return compiled{}, unsupported(path, "oneOf")
	}
	if _, ok := node["anyOf"]; ok {
		return compiled{}, unsupported(path, "anyOf")
	}
	if _, ok := node["const"]; ok {
		val, ok := node["const"].(string)
		if !ok {
			return compiled{}, unsupported(path, "const")
		}
		return compiled{ann: "Literal[" + pyString(val) + "]", parse: "_const_value(" + pyString(val) + ")"}, nil
	}
	if _, ok := node["properties"]; ok {
		if _, ok := node["additionalProperties"]; ok {
			return compiled{}, unsupported(path, "additionalProperties")
		}
		if _, err := c.compileObject(node, path, className, ""); err != nil {
			return compiled{}, err
		}
		return compiled{ann: className, parse: className + ".from_json"}, nil
	}
	if ap, ok := node["additionalProperties"]; ok {
		return c.compileMap(ap, path, className)
	}
	raw, ok := node["type"]
	if !ok {
		return compiled{ann: "JSON", parse: "_json"}, nil
	}
	name, ok := raw.(string)
	if !ok {
		return compiled{}, unsupported(path, "type")
	}
	switch name {
	case "string":
		return compiled{ann: "str", parse: "_str"}, nil
	case "integer":
		return compiled{ann: "int", parse: "_int"}, nil
	case "number":
		return compiled{ann: "float", parse: "_float"}, nil
	case "boolean":
		return compiled{ann: "bool", parse: "_bool"}, nil
	case "array":
		items, ok := node["items"]
		if !ok {
			return compiled{}, unsupported(path, "items")
		}
		if _, ok := items.([]any); ok {
			return compiled{}, unsupported(path, "items")
		}
		item, ok := object(items)
		if !ok {
			return compiled{}, unsupported(path, "items")
		}
		inner, err := c.compileType(item, path+".items", className+"Item", false)
		if err != nil {
			return compiled{}, err
		}
		return compiled{ann: "list[" + inner.ann + "]", parse: "_lists(" + inner.parse + ")"}, nil
	case "object":
		return compiled{ann: "dict[str, JSON]", parse: "_map_json"}, nil
	default:
		return compiled{}, unsupported(path, "type")
	}
}

func (c *compiler) compileRef(node map[string]any, path string) (compiled, error) {
	name, err := localRef(node, path)
	if err != nil {
		return compiled{}, err
	}
	def, ok := object(c.defs[name])
	if !ok {
		return compiled{}, unsupported(path, "$ref")
	}
	className := pascal(name)
	if !c.seen[className] {
		if _, err := c.compileObject(def, "$defs."+name, className, ""); err != nil {
			return compiled{}, err
		}
	}
	return compiled{ann: className, parse: className + ".from_json"}, nil
}

func (c *compiler) compileMap(ap any, path, className string) (compiled, error) {
	switch value := ap.(type) {
	case bool:
		if !value {
			return compiled{}, unsupported(path, "additionalProperties")
		}
		return compiled{ann: "dict[str, JSON]", parse: "_map_json"}, nil
	case map[string]any:
		if openSchema(value) {
			return compiled{ann: "dict[str, JSON]", parse: "_map_json"}, nil
		}
		inner, err := c.compileType(value, path+".additionalProperties", className+"Value", false)
		if err != nil {
			return compiled{}, err
		}
		parse := "_maps(" + inner.parse + ")"
		if inner.parse == "_json" {
			parse = "_map_json"
		}
		return compiled{ann: "dict[str, " + inner.ann + "]", parse: parse}, nil
	default:
		return compiled{}, unsupported(path, "additionalProperties")
	}
}

func finish(typ compiled, nullable, asField bool) compiled {
	if !nullable {
		return typ
	}
	if asField {
		typ.nullable = true
		return typ
	}
	return compiled{ann: typ.ann + " | None", parse: "_or_null(" + typ.parse + ")"}
}

func (f fieldDef) annotation() string {
	if f.isConst {
		return "Literal[" + pyString(f.constVal) + "]"
	}
	ann := f.ann
	if f.nullable {
		ann += " | None"
	}
	if !f.required {
		ann += " | Unset"
	}
	return ann
}

func (f fieldDef) hasDefault() bool {
	return f.isConst || !f.required
}

func (f fieldDef) parseCall() string {
	fn := "_opt"
	switch {
	case f.required && f.nullable:
		fn = "_req_null"
	case f.required:
		fn = "_req"
	case f.nullable:
		fn = "_opt_null"
	}
	return fmt.Sprintf("%s=%s(obj, %s, %s)", f.pyName, fn, pyString(f.jsonName), f.parse)
}

func ordered(fields []fieldDef) []fieldDef {
	var head, tail []fieldDef
	for _, field := range fields {
		if field.hasDefault() {
			tail = append(tail, field)
		} else {
			head = append(head, field)
		}
	}
	sort.Slice(head, func(i, j int) bool { return head[i].pyName < head[j].pyName })
	sort.Slice(tail, func(i, j int) bool { return tail[i].pyName < tail[j].pyName })
	return append(head, tail...)
}

func writeClass(b *strings.Builder, class *classDef) {
	fields := ordered(class.fields)
	fmt.Fprintf(b, "@dataclass(frozen=True, kw_only=True)\nclass %s:\n", class.name)
	for _, field := range fields {
		b.WriteString("    " + field.pyName + ": " + field.annotation())
		if field.isConst {
			b.WriteString(" = " + pyString(field.constVal))
		} else if !field.required {
			b.WriteString(" = UNSET")
		}
		b.WriteString("\n")
	}
	fmt.Fprintf(b, "\n    @classmethod\n    def from_json(cls, value: JSON) -> %s:\n", class.name)
	b.WriteString("        obj = _object(value)\n")
	for _, field := range fields {
		if field.isConst {
			fmt.Fprintf(b, "        _const(obj, %s, %s)\n", pyString(field.jsonName), pyString(field.constVal))
		}
	}
	var args []string
	for _, field := range fields {
		if !field.isConst {
			args = append(args, field.parseCall())
		}
	}
	writeCall(b, "        ", "return cls", args)
	b.WriteString("\n    def to_json(self) -> dict[str, JSON]:\n")
	b.WriteString("        out: dict[str, JSON] = {}\n")
	for _, field := range fields {
		if field.senderOwned {
			continue
		}
		fmt.Fprintf(b, "        _assign(out, %s, self.%s)\n", pyString(field.jsonName), field.pyName)
	}
	b.WriteString("        return out\n\n\n")
}

func writeCall(b *strings.Builder, indent, fun string, args []string) {
	one := indent + fun + "(" + strings.Join(args, ", ") + ")"
	if len(one) <= 100 {
		b.WriteString(one + "\n")
		return
	}
	b.WriteString(indent + fun + "(\n")
	inner := indent + "    "
	for _, arg := range args {
		line := inner + arg + ","
		if len(line) <= 100 {
			b.WriteString(line + "\n")
			continue
		}
		writeBrokenArg(b, inner, arg)
	}
	b.WriteString(indent + ")\n")
}

func writeBrokenArg(b *strings.Builder, indent, arg string) {
	eq := strings.IndexByte(arg, '=')
	rest := arg[eq+1:]
	open := strings.IndexByte(rest, '(')
	fun := rest[:open]
	parts := splitArgs(rest[open+1 : len(rest)-1])
	b.WriteString(indent + arg[:eq] + "=" + fun + "(\n")
	for _, part := range parts {
		b.WriteString(indent + "    " + part + ",\n")
	}
	b.WriteString(indent + "),\n")
}

func writeAlias(b *strings.Builder, name string, classes []*classDef) {
	parts := make([]string, len(classes))
	for i, class := range classes {
		parts[i] = class.name
	}
	line := name + ": TypeAlias = " + strings.Join(parts, " | ")
	if len(line) <= 100 {
		b.WriteString(line + "\n")
		return
	}
	b.WriteString(name + ": TypeAlias = (\n")
	for i, part := range parts {
		if i == 0 {
			b.WriteString("    " + part + "\n")
			continue
		}
		b.WriteString("    | " + part + "\n")
	}
	b.WriteString(")\n")
}

func writeDispatch(b *strings.Builder, events, replies []*classDef) {
	b.WriteString("def event_from_json(value: object) -> Event | None:\n")
	b.WriteString("    obj = _object(_json(value))\n")
	b.WriteString("    tag = obj.get(\"event\")\n")
	for i, class := range events {
		kw := "if"
		if i > 0 {
			kw = "elif"
		}
		fmt.Fprintf(b, "    %s tag == %s:\n        return %s.from_json(obj)\n", kw, pyString(class.tag), class.name)
	}
	b.WriteString("    return None\n\n\n")
	b.WriteString("def iter_events(lines: Iterable[str]) -> Iterator[Event]:\n")
	b.WriteString("    for line in lines:\n")
	b.WriteString("        if line.strip() == \"\":\n")
	b.WriteString("            continue\n")
	b.WriteString("        try:\n")
	b.WriteString("            loaded = json.loads(line)\n")
	b.WriteString("        except json.JSONDecodeError as exc:\n")
	b.WriteString("            raise ProtocolError(\"invalid JSON\") from exc\n")
	b.WriteString("        event = event_from_json(loaded)\n")
	b.WriteString("        if event is None:\n")
	b.WriteString("            continue\n")
	b.WriteString("        yield event\n\n\n")
	b.WriteString("def reply_from_json(value: object) -> Reply:\n")
	b.WriteString("    obj = _object(_json(value))\n")
	for i, class := range replies {
		kw := "if"
		if i > 0 {
			kw = "elif"
		}
		key := pyString(class.replyKey)
		fmt.Fprintf(b, "    %s %s in obj and obj[%s] is not None:\n        return %s.from_json(obj)\n", kw, key, key, class.name)
	}
	b.WriteString("    raise ProtocolError(\"unknown reply\")\n")
}

func splitNull(node map[string]any, path string) (map[string]any, bool, error) {
	raw, ok := node["type"]
	if !ok {
		return node, false, nil
	}
	list, ok := raw.([]any)
	if !ok {
		return node, false, nil
	}
	var types []string
	null := false
	for _, item := range list {
		name, ok := item.(string)
		if !ok {
			return nil, false, unsupported(path, "type")
		}
		if name == "null" {
			null = true
			continue
		}
		types = append(types, name)
	}
	if len(types) != 1 || !null {
		return nil, false, unsupported(path, "type")
	}
	clone := make(map[string]any, len(node))
	for key, value := range node {
		clone[key] = value
	}
	clone["type"] = types[0]
	return clone, true, nil
}

func openSchema(node map[string]any) bool {
	for key := range node {
		switch key {
		case "description", "title", "$comment", "format":
		default:
			return false
		}
	}
	return true
}

func localRef(node map[string]any, path string) (string, error) {
	ref, _ := node["$ref"].(string)
	const prefix = "#/$defs/"
	name := strings.TrimPrefix(ref, prefix)
	if !strings.HasPrefix(ref, prefix) || name == "" || strings.Contains(name, "/") {
		return "", unsupported(path, "$ref")
	}
	return name, nil
}

func stringSet(value any, path string) (map[string]bool, error) {
	out := map[string]bool{}
	if value == nil {
		return out, nil
	}
	items, ok := value.([]any)
	if !ok {
		return nil, unsupported(path, "required")
	}
	for _, item := range items {
		name, ok := item.(string)
		if !ok {
			return nil, unsupported(path, "required")
		}
		out[name] = true
	}
	return out, nil
}

func object(value any) (map[string]any, bool) {
	node, ok := value.(map[string]any)
	return node, ok
}

func sortedKeys(node map[string]any) []string {
	keys := make([]string, 0, len(node))
	for key := range node {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func splitArgs(input string) []string {
	var args []string
	depth := 0
	start := 0
	quote := byte(0)
	for i := 0; i < len(input); i++ {
		ch := input[i]
		if quote != 0 {
			if ch == '\\' {
				i++
				continue
			}
			if ch == quote {
				quote = 0
			}
			continue
		}
		switch ch {
		case '"', '\'':
			quote = ch
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				args = append(args, strings.TrimSpace(input[start:i]))
				start = i + 1
			}
		}
	}
	args = append(args, strings.TrimSpace(input[start:]))
	return args
}

func unsupported(path, key string) error {
	return fmt.Errorf("%s: unsupported schema shape %q", path, key)
}

func pascal(name string) string {
	var b strings.Builder
	for _, part := range strings.Split(name, "_") {
		if part == "" {
			continue
		}
		r, size := utf8.DecodeRuneInString(part)
		b.WriteRune(unicode.ToUpper(r))
		b.WriteString(part[size:])
	}
	return b.String()
}

func pyIdent(name string) string {
	if pyKeywords[name] {
		return name + "_"
	}
	return name
}

func pyString(value string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range value {
		switch r {
		case '\\', '"':
			b.WriteByte('\\')
			b.WriteRune(r)
		case '\n':
			b.WriteString(`\n`)
		default:
			if r < 0x20 {
				fmt.Fprintf(&b, `\u%04x`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

var pyKeywords = map[string]bool{}

func init() {
	for _, word := range strings.Fields(`False None True and as assert async await break class continue def del elif else except finally for from global if import in is lambda nonlocal not or pass raise return try while with yield match case`) {
		pyKeywords[word] = true
	}
}

var allowedKey = map[string]bool{
	"$comment": true, "$ref": true, "additionalProperties": true, "anyOf": true,
	"const": true, "description": true, "format": true, "items": true, "oneOf": true,
	"properties": true, "required": true, "title": true, "type": true,
}

func unknownKeys(node map[string]any, path string) error {
	var bad []string
	for key := range node {
		if !allowedKey[key] {
			bad = append(bad, key)
		}
	}
	if len(bad) == 0 {
		return nil
	}
	sort.Strings(bad)
	return unsupported(path, bad[0])
}

// prelude is the handwritten runtime. It is already Ruff-clean: the emitter
// never formats protocol.py after writing it.
const prelude = `"""Generated by looprail-gen from looprail/looprail-std.schema.json. Do not edit."""

from __future__ import annotations

import json
from collections.abc import Callable, Iterable, Iterator
from dataclasses import dataclass
from typing import Literal, Protocol, TypeAlias, TypeVar, runtime_checkable

JSON: TypeAlias = str | int | float | bool | None | list["JSON"] | dict[str, "JSON"]

T = TypeVar("T")


class Unset:
    def __repr__(self) -> str:
        return "UNSET"


UNSET = Unset()


class ProtocolError(Exception):
    pass


@runtime_checkable
class _Encodable(Protocol):
    def to_json(self) -> dict[str, JSON]: ...


def _json(value: object) -> JSON:
    if value is None or isinstance(value, str | bool):
        return value
    if isinstance(value, int):
        return value
    if isinstance(value, float):
        return value
    if isinstance(value, list):
        return [_json(item) for item in value]
    if isinstance(value, dict):
        out: dict[str, JSON] = {}
        for key, item in value.items():
            if not isinstance(key, str):
                raise ProtocolError("expected a string key")
            out[key] = _json(item)
        return out
    raise ProtocolError("expected JSON")


def _object(value: JSON) -> dict[str, JSON]:
    got = _json(value)
    if not isinstance(got, dict):
        raise ProtocolError("expected an object")
    return got


def _str(value: JSON) -> str:
    if not isinstance(value, str):
        raise ProtocolError("expected a string")
    return value


def _bool(value: JSON) -> bool:
    if not isinstance(value, bool):
        raise ProtocolError("expected a boolean")
    return value


def _int(value: JSON) -> int:
    if isinstance(value, bool) or not isinstance(value, int):
        raise ProtocolError("expected an integer")
    return value


def _float(value: JSON) -> float:
    if isinstance(value, bool) or not isinstance(value, int | float):
        raise ProtocolError("expected a number")
    return float(value)


def _const(obj: dict[str, JSON], key: str, want: str) -> None:
    if key not in obj:
        raise ProtocolError(f"{key}: missing")
    if obj[key] != want:
        raise ProtocolError(f"{key}: expected {want!r}")


def _const_value(want: str) -> Callable[[JSON], str]:
    def parse(value: JSON) -> str:
        if not isinstance(value, str) or value != want:
            raise ProtocolError(f"expected {want!r}")
        return want

    return parse


def _req(obj: dict[str, JSON], key: str, parse: Callable[[JSON], T]) -> T:
    if key not in obj:
        raise ProtocolError(f"{key}: missing")
    got = obj[key]
    if got is None:
        raise ProtocolError(f"{key}: null")
    return parse(got)


def _req_null(obj: dict[str, JSON], key: str, parse: Callable[[JSON], T]) -> T | None:
    if key not in obj:
        raise ProtocolError(f"{key}: missing")
    got = obj[key]
    if got is None:
        return None
    return parse(got)


def _opt(obj: dict[str, JSON], key: str, parse: Callable[[JSON], T]) -> T | Unset:
    if key not in obj:
        return UNSET
    got = obj[key]
    if got is None:
        raise ProtocolError(f"{key}: null")
    return parse(got)


def _opt_null(obj: dict[str, JSON], key: str, parse: Callable[[JSON], T]) -> T | None | Unset:
    if key not in obj:
        return UNSET
    got = obj[key]
    if got is None:
        return None
    return parse(got)


def _list(value: JSON, parse: Callable[[JSON], T]) -> list[T]:
    if not isinstance(value, list):
        raise ProtocolError("expected a list")
    return [parse(item) for item in value]


def _map(value: JSON, parse: Callable[[JSON], T]) -> dict[str, T]:
    obj = _object(value)
    out: dict[str, T] = {}
    for key, item in obj.items():
        out[key] = parse(item)
    return out


def _map_json(value: JSON) -> dict[str, JSON]:
    return _map(value, _json)


def _lists(parse: Callable[[JSON], T]) -> Callable[[JSON], list[T]]:
    def _parse(value: JSON) -> list[T]:
        return _list(value, parse)

    return _parse


def _maps(parse: Callable[[JSON], T]) -> Callable[[JSON], dict[str, T]]:
    def _parse(value: JSON) -> dict[str, T]:
        return _map(value, parse)

    return _parse


def _or_null(parse: Callable[[JSON], T]) -> Callable[[JSON], T | None]:
    def _parse(value: JSON) -> T | None:
        if value is None:
            return None
        return parse(value)

    return _parse


def _assign(out: dict[str, JSON], key: str, value: object) -> None:
    if isinstance(value, Unset):
        return
    out[key] = _as_json_value(value)


def _as_json_value(value: object) -> JSON:
    if isinstance(value, Unset):
        raise ProtocolError("unset has no JSON value")
    if value is None or isinstance(value, str | bool):
        return value
    if isinstance(value, int):
        return value
    if isinstance(value, float):
        return value
    if isinstance(value, _Encodable):
        return value.to_json()
    if isinstance(value, list):
        return [_as_json_value(item) for item in value]
    if isinstance(value, dict):
        out: dict[str, JSON] = {}
        for key, item in value.items():
            if not isinstance(key, str):
                raise ProtocolError("expected a string key")
            out[key] = _as_json_value(item)
        return out
    raise ProtocolError("expected JSON")


`
