package install

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
	"go.yaml.in/yaml/v3"
)

// matches reports whether every key of want has the same value in have,
// once both are decoded the same way.
func matches(have map[string]any, want map[string]any) bool {
	for k, v := range want {
		if !reflect.DeepEqual(have[k], v) {
			return false
		}
	}
	return true
}

// ConfigFormat is how install reads and writes its entry in one kind of
// harness config file.
type ConfigFormat struct {
	// Merge writes the entry, with its marker when the file holds comments.
	Merge Format
	// Part is the entry in data, as the fields install owns, and false when
	// data has none.
	Part func(data []byte) (map[string]any, bool, error)
	// Want is the fields Merge writes for e.
	Want func(e Entry) map[string]any
	// Marker is the checksum the marker beside the entry names, "" for
	// none, and false when the entry is written in a form that cannot hold
	// the marker, so the manifest holds it. Nil when the file holds no
	// comments, so the manifest always holds it.
	Marker func(data []byte) (string, bool)
}

var (
	mcpServersFormat = ConfigFormat{Merge: MCPServersJSON, Part: jsonPart, Want: mcpWant}
	piMCPFormat      = ConfigFormat{Merge: PiMCPJSON, Part: jsonPart, Want: mcpWant}
	codexFormat      = ConfigFormat{Merge: CodexTOML, Part: codexPart, Want: mcpWant, Marker: codexMarker}
	gooseFormat      = ConfigFormat{Merge: GooseYAML, Part: goosePart, Want: gooseWant, Marker: gooseMarker}
)

// mcpWant is the fields of an MCP entry install owns: the command and its
// arguments. Every other key, such as env or pi's exposure, is the user's.
func mcpWant(e Entry) map[string]any {
	return map[string]any{"command": e.Command, "args": stringsAny(e.Args)}
}

// pick is the keys of want's from have.
func pick(have map[string]any, want map[string]any) map[string]any {
	out := map[string]any{}
	for k := range want {
		out[k] = have[k]
	}
	return out
}

func jsonPart(data []byte) (map[string]any, bool, error) {
	top, err := parseObject(data)
	if err != nil {
		return nil, false, err
	}
	servers, err := top.child("mcpServers")
	if err != nil {
		return nil, false, err
	}
	raw, ok := servers.get(ServerName)
	if !ok || string(raw) == "null" {
		return nil, false, nil
	}
	entry, err := parseObject(raw)
	if err != nil {
		return nil, false, fmt.Errorf("mcpServers.%s is not a JSON object", ServerName)
	}
	return pick(entry.decode(), mcpWant(Entry{})), true, nil
}

func codexPart(data []byte) (map[string]any, bool, error) {
	have, found, err := codexEntry(bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n")))
	if err != nil || !found {
		return nil, false, err
	}
	return pick(have, mcpWant(Entry{})), true, nil
}

// codexMarker is the marker among the lines of the [mcp_servers.looprail]
// table, and false when the entry is not written as that table, such as an
// inline table or dotted keys, which hold no marker.
func codexMarker(data []byte) (string, bool) {
	lines := strings.Split(string(data), "\n")
	for i, l := range lines {
		if !codexHeader.MatchString(strings.TrimSuffix(l, "\r")) {
			continue
		}
		for _, l := range lines[i+1:] {
			if tomlHeader.MatchString(l) {
				break
			}
			if m := markerLine.FindStringSubmatch(l); m != nil {
				return m[1], true
			}
		}
		return "", true
	}
	return "", false
}

func stringsAny(ss []string) []any {
	out := make([]any, len(ss))
	for i, s := range ss {
		out[i] = s
	}
	return out
}

// MCPServersJSON is the "mcpServers" object that Claude Code (.mcp.json,
// ~/.claude.json) reads. Every other key keeps its place and value; the
// file is written with two-space indents.
func MCPServersJSON(old []byte, e Entry) ([]byte, error) {
	return mcpServersJSON(old, e, nil)
}

// PiMCPJSON is pi's mcp.json (.pi/mcp.json, ~/.pi/agent/mcp.json): the
// same "mcpServers" object, with the tools declared to the model
// ("exposure": "direct") unless the entry already sets an exposure.
func PiMCPJSON(old []byte, e Entry) ([]byte, error) {
	return mcpServersJSON(old, e, map[string]any{"exposure": "direct"})
}

// mcpServersJSON merges the entry, and each key of defaults the entry does
// not have yet.
func mcpServersJSON(old []byte, e Entry, defaults map[string]any) ([]byte, error) {
	top, err := parseObject(old)
	if err != nil {
		return nil, err
	}
	servers, err := top.child("mcpServers")
	if err != nil {
		return nil, err
	}
	entry, err := servers.child(ServerName)
	if err != nil {
		entry = object{}
	}
	have := entry.decode()
	want := map[string]any{"command": e.Command, "args": stringsAny(e.Args)}
	for _, k := range slices.Sorted(maps.Keys(defaults)) {
		if _, ok := have[k]; !ok {
			want[k] = defaults[k]
		}
	}
	if matches(have, want) {
		return old, nil
	}
	entry = entry.set("command", e.Command).set("args", e.Args)
	for _, k := range slices.Sorted(maps.Keys(defaults)) {
		if _, ok := have[k]; !ok {
			entry = entry.set(k, defaults[k])
		}
	}
	servers = servers.set(ServerName, json.RawMessage(entry.marshal()))
	top = top.set("mcpServers", json.RawMessage(servers.marshal()))
	var out bytes.Buffer
	if err := json.Indent(&out, top.marshal(), "", "  "); err != nil {
		return nil, err
	}
	out.WriteByte('\n')
	return out.Bytes(), nil
}

type member struct {
	key string
	val json.RawMessage
}

// object is a JSON object that keeps its keys in order.
type object []member

func parseObject(b []byte) (object, error) {
	if len(bytes.TrimSpace(b)) == 0 {
		return object{}, nil
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, errors.New("it is not a JSON object")
	}
	var o object
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, fmt.Errorf("it is not valid JSON: %w", err)
		}
		var val json.RawMessage
		if err := dec.Decode(&val); err != nil {
			return nil, fmt.Errorf("it is not valid JSON: %w", err)
		}
		o = append(o, member{key: tok.(string), val: val})
	}
	if _, err := dec.Token(); err != nil {
		return nil, fmt.Errorf("it is not valid JSON: %w", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("it is not valid JSON: it goes on after the object")
	}
	return o, nil
}

// child is the object under key, empty when the key is missing or null.
func (o object) child(key string) (object, error) {
	for _, m := range o {
		if m.key != key {
			continue
		}
		if string(m.val) == "null" {
			return object{}, nil
		}
		c, err := parseObject(m.val)
		if err != nil {
			return nil, fmt.Errorf("%q is not a JSON object", key)
		}
		return c, nil
	}
	return object{}, nil
}

func (o object) decode() map[string]any {
	out := map[string]any{}
	for _, m := range o {
		var v any
		if json.Unmarshal(m.val, &v) == nil {
			out[m.key] = v
		}
	}
	return out
}

func (o object) set(key string, v any) object {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.Encode(v)
	val := json.RawMessage(bytes.TrimSpace(buf.Bytes()))
	for i, m := range o {
		if m.key == key {
			o[i].val = val
			return o
		}
	}
	return append(o, member{key: key, val: val})
}

func (o object) marshal() []byte {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, m := range o {
		if i > 0 {
			b.WriteByte(',')
		}
		k, _ := json.Marshal(m.key)
		b.Write(k)
		b.WriteByte(':')
		b.Write(m.val)
	}
	b.WriteByte('}')
	return b.Bytes()
}

var codexHeader = regexp.MustCompile(`^\s*\[\s*mcp_servers\s*\.\s*(looprail|"looprail"|'looprail')\s*\]\s*(#.*)?$`)
var tomlHeader = regexp.MustCompile(`^\s*\[`)
var codexOwnKey = regexp.MustCompile(`^\s*(command|args)\s*=`)

// keepLineEnding runs format on old with its CRLF line ends made LF, and
// gives the result old's line end: CRLF when its first line ends so.
func keepLineEnding(old []byte, e Entry, format Format) ([]byte, error) {
	lf := bytes.ReplaceAll(old, []byte("\r\n"), []byte("\n"))
	out, err := format(lf, e)
	if err != nil {
		return nil, err
	}
	if bytes.Equal(out, lf) {
		return old, nil
	}
	if i := bytes.IndexByte(old, '\n'); i > 0 && old[i-1] == '\r' {
		out = bytes.ReplaceAll(out, []byte("\n"), []byte("\r\n"))
	}
	return out, nil
}

// CodexTOML is Codex's [mcp_servers.<name>] table in config.toml. The file
// is edited as text, so its comments, layout and line ends stay: a missing
// table is added at the end, and an existing one has its command and args
// lines replaced.
func CodexTOML(old []byte, e Entry) ([]byte, error) {
	return keepLineEnding(old, e, codexTOML)
}

func codexTOML(old []byte, e Entry) ([]byte, error) {
	want := map[string]any{"command": e.Command, "args": stringsAny(e.Args)}
	sum := checksumOf(mcpWant(e))
	have, found, err := codexEntry(old)
	if err != nil {
		return nil, err
	}
	if marker, table := codexMarker(old); found && matches(have, want) && (marker == sum || !table) {
		return old, nil
	}
	own := []string{markerText("config.toml", sum), "command = " + tomlString(e.Command), "args = " + tomlArray(e.Args)}
	var out string
	if !found {
		out = string(old)
		if out != "" && !strings.HasSuffix(out, "\n") {
			out += "\n"
		}
		if out != "" {
			out += "\n"
		}
		out += "[mcp_servers." + ServerName + "]\n" + strings.Join(own, "\n") + "\n"
	} else {
		lines := strings.Split(string(old), "\n")
		at := -1
		for i, l := range lines {
			if codexHeader.MatchString(l) {
				at = i
				break
			}
		}
		if at < 0 {
			return nil, fmt.Errorf("mcp_servers.%s is not written as a [mcp_servers.%s] table, so it cannot be updated here: change its command to %s and its args to %s by hand", ServerName, ServerName, tomlString(e.Command), tomlArray(e.Args))
		}
		kept := append([]string{}, lines[:at+1]...)
		kept = append(kept, own...)
		i := at + 1
		for ; i < len(lines) && !tomlHeader.MatchString(lines[i]); i++ {
			if !codexOwnKey.MatchString(lines[i]) && !markerLine.MatchString(lines[i]) {
				kept = append(kept, lines[i])
			}
		}
		out = strings.Join(append(kept, lines[i:]...), "\n")
	}
	have, found, err = codexEntry([]byte(out))
	if err != nil || !found || !matches(have, want) {
		return nil, fmt.Errorf("its [mcp_servers.%s] table could not be updated as text: set its command to %s and its args to %s by hand", ServerName, tomlString(e.Command), tomlArray(e.Args))
	}
	return []byte(out), nil
}

func codexEntry(b []byte) (map[string]any, bool, error) {
	var doc map[string]any
	if _, err := toml.Decode(string(b), &doc); err != nil {
		return nil, false, fmt.Errorf("it is not valid TOML: %w", err)
	}
	servers, ok := doc["mcp_servers"].(map[string]any)
	if !ok {
		return nil, false, nil
	}
	entry, ok := servers[ServerName].(map[string]any)
	return entry, ok, nil
}

func tomlString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&b, `\u%04X`, r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func tomlArray(ss []string) string {
	parts := make([]string, len(ss))
	for i, s := range ss {
		parts[i] = tomlString(s)
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

// gooseDefaults are the keys of goose's entry that the user may change:
// install sets them only when the entry does not have them.
var gooseDefaults = map[string]any{"enabled": true, "timeout": 300}

// GooseYAML is goose's extensions map in config.yaml. Comments, line ends,
// every other key and the entry's enabled and timeout stay; the file is
// written with two-space indents.
func GooseYAML(old []byte, e Entry) ([]byte, error) {
	return keepLineEnding(old, e, gooseYAML)
}

// gooseWant is the fields of goose's entry install owns; enabled and timeout
// are the user's once set.
func gooseWant(e Entry) map[string]any {
	return map[string]any{
		"type":        "stdio",
		"name":        ServerName,
		"description": description,
		"cmd":         e.Command,
		"args":        stringsAny(e.Args),
	}
}

// gooseKey is the key node of the extensions.looprail entry in data, nil
// when it has none.
func gooseKey(data []byte) (*yaml.Node, *yaml.Node, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, nil, fmt.Errorf("it is not valid YAML: %w", err)
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, nil, nil
	}
	_, ext := findKey(doc.Content[0], "extensions")
	if ext == nil || ext.Kind != yaml.MappingNode {
		return nil, nil, nil
	}
	k, v := findKey(ext, ServerName)
	return k, v, nil
}

func findKey(m *yaml.Node, key string) (*yaml.Node, *yaml.Node) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i], m.Content[i+1]
		}
	}
	return nil, nil
}

func goosePart(data []byte) (map[string]any, bool, error) {
	k, v, err := gooseKey(data)
	if err != nil || k == nil || v.Kind != yaml.MappingNode {
		return nil, false, err
	}
	var have map[string]any
	if err := v.Decode(&have); err != nil {
		return nil, false, err
	}
	return pick(have, gooseWant(Entry{})), true, nil
}

func gooseMarker(data []byte) (string, bool) {
	k, _, err := gooseKey(data)
	if err != nil || k == nil {
		return "", true
	}
	return readMarker([]byte(k.HeadComment)), true
}

// setMarker puts the marker line in the comment above n, in place of any
// marker it had.
func setMarker(n *yaml.Node, line string) {
	var keep []string
	for _, l := range strings.Split(n.HeadComment, "\n") {
		if l != "" && !markerLine.MatchString(l) {
			keep = append(keep, l)
		}
	}
	n.HeadComment = strings.Join(append(keep, line), "\n")
}

func gooseYAML(old []byte, e Entry) ([]byte, error) {
	head, bare, err := onlyComments(old)
	if err != nil {
		return nil, err
	}
	var doc yaml.Node
	if !bare {
		if err := yaml.Unmarshal(old, &doc); err != nil {
			return nil, fmt.Errorf("it is not valid YAML: %w", err)
		}
	}
	if doc.Kind == 0 {
		doc = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode, Tag: "!!map"}}}
	}
	out, err := gooseDoc(old, &doc, e)
	if err != nil || !bare || head == "" {
		return out, err
	}
	// yaml.v3 would move a comment-only file's comments and drop its ---,
	// so they are kept as text above the new mapping.
	return append([]byte(head+"\n"), out...), nil
}

func gooseDoc(old []byte, doc *yaml.Node, e Entry) ([]byte, error) {
	root := doc.Content[0]
	if isNull(root) {
		*root = yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", HeadComment: root.HeadComment, FootComment: root.FootComment}
	}
	if root.Kind != yaml.MappingNode {
		return nil, errors.New("it is not a YAML mapping")
	}
	ext := mapValue(root, "extensions")
	if ext.Kind != yaml.MappingNode {
		return nil, errors.New("its extensions is not a mapping")
	}
	entry := mapValue(ext, ServerName)
	if entry.Kind != yaml.MappingNode {
		*entry = yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	}
	key, _ := findKey(ext, ServerName)
	sum := checksumOf(gooseWant(e))
	var have map[string]any
	entry.Decode(&have)
	want := gooseWant(e)
	for k, v := range gooseDefaults {
		if have[k] == nil {
			want[k] = v
		}
	}
	if matches(have, want) && readMarker([]byte(key.HeadComment)) == sum {
		return old, nil
	}
	setMarker(key, markerText("config.yaml", sum))
	for _, k := range []string{"enabled", "type", "name", "description", "cmd", "args", "timeout"} {
		v, ok := want[k]
		if !ok {
			continue
		}
		if k == "args" {
			v = e.Args
		}
		var n yaml.Node
		if err := n.Encode(v); err != nil {
			return nil, err
		}
		*mapValue(entry, k) = n
	}
	var out bytes.Buffer
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	if err := enc.Encode(doc); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// onlyComments says whether a YAML file holds nothing but comments, blank
// lines and one --- marker, and is then its text without the blank lines at
// its ends.
func onlyComments(b []byte) (string, bool, error) {
	text := strings.TrimLeft(strings.TrimRight(string(b), " \t\n"), "\n")
	markers := 0
	for _, l := range strings.Split(text, "\n") {
		switch t := strings.TrimSpace(l); {
		case t == "" || strings.HasPrefix(t, "#"):
		case strings.TrimRight(l, " \t") == "---" || strings.HasPrefix(l, "--- #"):
			markers++
		default:
			return "", false, nil
		}
	}
	if markers > 1 {
		return "", false, errors.New("it holds more than one YAML document, so goose would not read an extension added after them")
	}
	return text, true, nil
}

func isNull(n *yaml.Node) bool {
	return n.Kind == yaml.ScalarNode && n.Tag == "!!null"
}

// mapValue is the value node under key in the mapping m, added as an empty
// mapping when the key is missing and made one when it is null.
func mapValue(m *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			v := m.Content[i+1]
			if isNull(v) {
				*v = yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", LineComment: v.LineComment}
			}
			return v
		}
	}
	v := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	m.Content = append(m.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, v)
	return v
}
