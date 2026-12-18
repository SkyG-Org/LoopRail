package python

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

func TestTheCommittedModuleMatchesTheSchema(t *testing.T) {
	schema, err := os.ReadFile("../../../looprail-std.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	got, err := Module(schema)
	if err != nil {
		t.Fatal(err)
	}
	again, err := Module(schema)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, again) {
		t.Fatal("generation is not deterministic")
	}
	want, err := os.ReadFile("../../../../python/src/looprail/protocol.py")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("protocol.py differs from the schema:\n%s", firstDiff(got, want))
	}
}

func TestEveryRegisteredLineHasAClass(t *testing.T) {
	schema := readSchema(t)
	msgs, err := events.Protocol()
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) == 0 {
		t.Fatal("the Go registry is empty")
	}
	generated := moduleText(t, schema)
	committed := string(readProtocol(t))
	for _, m := range msgs {
		name := pascal(m.Name + "_" + m.Direction)
		for _, sample := range []struct{ label, text string }{
			{"generated module", generated},
			{"protocol.py", committed},
		} {
			if !strings.Contains(sample.text, "class "+name+":") {
				t.Errorf("%s has no class %s for registered %s %s", sample.label, name, m.Direction, m.Name)
			}
		}
	}
	var root map[string]any
	if err := json.Unmarshal(schema, &root); err != nil {
		t.Fatal(err)
	}
	defs := root["$defs"].(map[string]any)
	for _, key := range []string{"oneOf", "anyOf"} {
		node := defs["event"]
		if key == "anyOf" {
			node = defs["reply"]
		}
		for _, item := range node.(map[string]any)[key].([]any) {
			ref := item.(map[string]any)["$ref"].(string)
			name := pascal(strings.TrimPrefix(ref, "#/$defs/"))
			if !strings.Contains(generated, "class "+name+":") {
				t.Errorf("emitter dropped %s", ref)
			}
		}
	}
}

func TestReplyFromDoesNotDependOnDescriptionWording(t *testing.T) {
	schema := readSchema(t)
	paths, err := ownedPathList(schema)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"$defs.answer_reply.properties.from",
		"$defs.authorize_reply.properties.from",
		"$defs.confirm_reply.properties.from",
		"$defs.continue_reply.properties.from",
		"$defs.control_reply.properties.from",
		"$defs.inputs_reply.properties.from",
		"$defs.migrate_reply.properties.from",
		"$defs.operator_reply.properties.from",
		"$defs.signal_reply.properties.from",
		"$defs.title_reply.properties.from",
	}
	if strings.Join(paths, "\n") != strings.Join(want, "\n") {
		t.Fatalf("sender-owned paths:\n%s", strings.Join(paths, "\n"))
	}
	original := moduleText(t, schema)
	var root any
	if err := json.Unmarshal(schema, &root); err != nil {
		t.Fatal(err)
	}
	stripped, err := json.Marshal(stripDescriptions(root))
	if err != nil {
		t.Fatal(err)
	}
	if again := moduleText(t, stripped); again != original {
		t.Fatalf("generation changed when every description was removed:\n%s", firstDiff([]byte(again), []byte(original)))
	}
	eta := classBody(original, "OperatorEventEta")
	if !strings.Contains(eta, `_assign(out, "from", self.from_)`) {
		t.Fatal("OperatorEventEta no longer serialises from")
	}
	for _, path := range paths {
		name := pascal(strings.TrimSuffix(strings.TrimPrefix(path, "$defs."), ".properties.from"))
		body := classBody(original, name)
		if strings.Contains(toJSON(body), `_assign(out, "from"`) {
			t.Errorf("%s serialises from", name)
		}
	}
}

func TestKeywordFieldsKeepTheirWireNames(t *testing.T) {
	text := moduleText(t, readSchema(t))
	saw := map[string]bool{}
	replies := map[string]bool{}
	paths, err := ownedPathList(readSchema(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		name := pascal(strings.TrimSuffix(strings.TrimPrefix(path, "$defs."), ".properties.from"))
		replies[name] = true
	}
	for _, name := range classNames(text) {
		body := classBody(text, name)
		for _, field := range classFields(t, name, body) {
			if field.py != pyIdent(field.json) {
				t.Errorf("%s.%s is the wire name %s, want %s", name, field.py, field.json, pyIdent(field.json))
			}
			if !pyKeywords[field.json] {
				continue
			}
			saw[field.py] = true
			assign := fmt.Sprintf(`_assign(out, "%s", self.%s)`, field.json, field.py)
			has := strings.Contains(toJSON(body), assign)
			if replies[name] && field.json == "from" {
				if has {
					t.Errorf("%s serialises sender-owned from", name)
				}
				continue
			}
			if !has {
				t.Errorf("%s missing %s", name, assign)
			}
		}
	}
	for _, alias := range []string{"from_", "continue_", "in_"} {
		if !saw[alias] {
			t.Errorf("no field keeps the wire name behind %s", alias)
		}
	}
}

func TestShapedFieldsOfTheSchemaStayConcrete(t *testing.T) {
	schema := readSchema(t)
	text := string(readProtocol(t))
	var root any
	if err := json.Unmarshal(schema, &root); err != nil {
		t.Fatal(err)
	}
	byKeys := map[string][]map[string]any{}
	walkObjects(root, func(props map[string]any) {
		keys := make([]string, 0, len(props))
		for key := range props {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		byKeys[strings.Join(keys, "\x00")] = append(byKeys[strings.Join(keys, "\x00")], props)
	})
	if len(byKeys) == 0 {
		t.Fatal("the schema has no object")
	}
	checked := 0
	for _, name := range classNames(text) {
		fields := classFields(t, name, classBody(text, name))
		keys := make([]string, len(fields))
		anns := map[string]string{}
		for i, field := range fields {
			keys[i] = field.json
			anns[field.json] = bareAnn(field.ann)
		}
		sort.Strings(keys)
		matched := byKeys[strings.Join(keys, "\x00")]
		if len(matched) == 0 {
			t.Errorf("%s matches no object of the schema", name)
			continue
		}
		checked++
		for _, props := range matched {
			for key, raw := range props {
				prop, ok := raw.(map[string]any)
				if !ok {
					t.Errorf("%s.%s is not an object schema", name, key)
					continue
				}
				ann := anns[key]
				if schemaShaped(prop) && ann == "JSON" {
					t.Errorf("%s.%s is JSON, though the schema gives it a shape", name, key)
				}
				if schemaOpen(prop) && ann != "JSON" {
					t.Errorf("%s.%s is %s, want JSON", name, key, ann)
				}
			}
		}
	}
	if checked == 0 {
		t.Fatal("no class was checked")
	}
}

func TestShapedFieldsStayConcrete(t *testing.T) {
	got, err := Module([]byte(fixtureSchema))
	if err != nil {
		t.Fatal(err)
	}
	text := string(got)
	thing := classBody(text, "ThingEvent")
	other := classBody(text, "OtherReply")
	reply := classBody(text, "ThingReply")
	if thing == "" || other == "" || reply == "" {
		t.Fatalf("missing a fixture class:\n%s", text)
	}
	if !strings.Contains(thing, "shaped: str") || strings.Contains(thing, "shaped: JSON") {
		t.Errorf("ThingEvent.shaped is not a concrete string:\n%s", thing)
	}
	if !strings.Contains(thing, "free: JSON") {
		t.Errorf("ThingEvent.free is not open JSON:\n%s", thing)
	}
	if !strings.Contains(other, "shaped: JSON") || strings.Contains(other, "shaped: str") {
		t.Errorf("OtherReply.shaped is not open JSON:\n%s", other)
	}
	if !strings.Contains(reply, "shaped: str") || !strings.Contains(reply, "free: JSON") {
		t.Errorf("ThingReply did not keep shaped and free apart:\n%s", reply)
	}
}

func TestAnUnsupportedShapeNamesItsPath(t *testing.T) {
	_, err := Module([]byte(`{
		"$defs": {
			"event": {"oneOf": [{"$ref": "#/$defs/bad_event"}]},
			"reply": {"anyOf": [{"$ref": "#/$defs/bad_reply"}]},
			"bad_event": {
				"type": "object",
				"properties": {"event": {"enum": ["bad"]}},
				"required": ["event"]
			},
			"bad_reply": {
				"type": "object",
				"properties": {"bad": {"type": "string"}},
				"required": ["bad"]
			}
		}
	}`))
	if err == nil || !strings.Contains(err.Error(), "$defs.bad_event.properties.event") {
		t.Fatalf("got %v, want the schema path of the enum", err)
	}
}

func readSchema(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile("../../../looprail-std.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func readProtocol(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile("../../../../python/src/looprail/protocol.py")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func moduleText(t *testing.T, schema []byte) string {
	t.Helper()
	got, err := Module(schema)
	if err != nil {
		t.Fatal(err)
	}
	return string(got)
}

func ownedPathList(schema []byte) ([]string, error) {
	var root map[string]any
	if err := json.Unmarshal(schema, &root); err != nil {
		return nil, err
	}
	defs, ok := object(root["$defs"])
	if !ok {
		return nil, unsupported("$defs", "$defs")
	}
	owned, err := replyFromPaths(defs)
	if err != nil {
		return nil, err
	}
	paths := make([]string, 0, len(owned))
	for path := range owned {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	return paths, nil
}

// stripDescriptions removes the schema's description keyword. A property whose
// JSON name is description stays: that key is only dropped outside properties.
func stripDescriptions(node any) any {
	return stripDoc(node, false)
}

func stripDoc(node any, inProperties bool) any {
	switch value := node.(type) {
	case map[string]any:
		out := make(map[string]any, len(value))
		for key, child := range value {
			if key == "description" && !inProperties {
				continue
			}
			out[key] = stripDoc(child, key == "properties")
		}
		return out
	case []any:
		out := make([]any, len(value))
		for i, child := range value {
			out[i] = stripDoc(child, false)
		}
		return out
	default:
		return node
	}
}

func classNames(text string) []string {
	lines := strings.Split(text, "\n")
	var names []string
	for i, line := range lines {
		if !strings.HasPrefix(line, "class ") || !strings.HasSuffix(line, ":") {
			continue
		}
		if i == 0 || !strings.HasPrefix(lines[i-1], "@dataclass") {
			continue
		}
		names = append(names, strings.TrimSuffix(strings.TrimPrefix(line, "class "), ":"))
	}
	return names
}

type wireField struct {
	py   string
	json string
	ann  string
}

var (
	fieldLine  = regexp.MustCompile(`^    ([A-Za-z_][A-Za-z0-9_]*): (.+)$`)
	parseCall  = regexp.MustCompile(`([A-Za-z_][A-Za-z0-9_]*)=_(?:req_null|opt_null|req|opt)\(obj, "([^"]*)"`)
	parseWrap  = regexp.MustCompile(`([A-Za-z_][A-Za-z0-9_]*)=_(?:req_null|opt_null|req|opt)\(\s+obj,\s+"([^"]*)"`)
	constCall  = regexp.MustCompile(`_const\(obj, "([^"]*)", "([^"]*)"\)`)
	assignCall = regexp.MustCompile(`_assign\(out, "([^"]*)", self\.([A-Za-z_][A-Za-z0-9_]*)\)`)
)

func classFields(t *testing.T, class, body string) []wireField {
	t.Helper()
	head := body
	if i := strings.Index(body, "\n    @classmethod"); i >= 0 {
		head = body[:i]
	}
	jsonOf := map[string]string{}
	for _, m := range assignCall.FindAllStringSubmatch(body, -1) {
		jsonOf[m[2]] = m[1]
	}
	for _, m := range constCall.FindAllStringSubmatch(body, -1) {
		jsonOf[pyIdent(m[1])] = m[1]
	}
	for _, pattern := range []*regexp.Regexp{parseCall, parseWrap} {
		for _, m := range pattern.FindAllStringSubmatch(body, -1) {
			jsonOf[m[1]] = m[2]
		}
	}
	var fields []wireField
	for _, line := range strings.Split(head, "\n") {
		m := fieldLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		jsonName, ok := jsonOf[m[1]]
		if !ok {
			t.Errorf("%s.%s has no wire name", class, m[1])
			continue
		}
		ann := m[2]
		if i := strings.Index(ann, " = "); i >= 0 {
			ann = ann[:i]
		}
		fields = append(fields, wireField{py: m[1], json: jsonName, ann: strings.TrimSpace(ann)})
	}
	return fields
}

func toJSON(body string) string {
	i := strings.Index(body, "def to_json")
	if i < 0 {
		return ""
	}
	return body[i:]
}

func bareAnn(ann string) string {
	ann = strings.ReplaceAll(ann, " | Unset", "")
	ann = strings.ReplaceAll(ann, " | None", "")
	return strings.TrimSpace(ann)
}

func schemaShaped(prop map[string]any) bool {
	for _, key := range []string{"type", "$ref", "const", "anyOf", "oneOf", "allOf"} {
		if _, ok := prop[key]; ok {
			return true
		}
	}
	return false
}

func schemaOpen(prop map[string]any) bool {
	if len(prop) == 0 {
		return true
	}
	return openSchema(prop)
}

func walkObjects(node any, fn func(map[string]any)) {
	switch value := node.(type) {
	case map[string]any:
		if props, ok := value["properties"].(map[string]any); ok {
			fn(props)
		}
		for _, child := range value {
			walkObjects(child, fn)
		}
	case []any:
		for _, child := range value {
			walkObjects(child, fn)
		}
	}
}

func classBody(text, name string) string {
	start := strings.Index(text, "class "+name+":")
	if start < 0 {
		return ""
	}
	rest := text[start:]
	end := strings.Index(rest[1:], "\nclass ")
	if end < 0 {
		end = strings.Index(rest[1:], "\ndef ")
	}
	if end < 0 {
		return rest
	}
	return rest[:end+1]
}

func firstDiff(got, want []byte) string {
	g := bytes.Split(got, []byte("\n"))
	w := bytes.Split(want, []byte("\n"))
	n := len(g)
	if len(w) < n {
		n = len(w)
	}
	for i := 0; i < n; i++ {
		if !bytes.Equal(g[i], w[i]) {
			return fmt.Sprintf("line %d:\n got %s\nwant %s", i+1, g[i], w[i])
		}
	}
	return fmt.Sprintf("length got %d want %d", len(g), len(w))
}

const fixtureSchema = `{
  "$defs": {
    "event": {"oneOf": [{"$ref": "#/$defs/thing_event"}]},
    "reply": {"anyOf": [
      {"$ref": "#/$defs/other_reply"},
      {"$ref": "#/$defs/thing_reply"}
    ]},
    "thing_event": {
      "type": "object",
      "properties": {
        "event": {"type": "string", "const": "thing"},
        "shaped": {"type": "string"},
        "free": {"description": "open"}
      },
      "required": ["event", "shaped"]
    },
    "thing_reply": {
      "type": "object",
      "properties": {
        "thing": {"type": "string"},
        "shaped": {"type": "string"},
        "free": {}
      },
      "required": ["thing"]
    },
    "other_reply": {
      "type": "object",
      "properties": {
        "other": {"type": "string"},
        "shaped": {"description": "open"}
      },
      "required": ["other"]
    }
  }
}`
