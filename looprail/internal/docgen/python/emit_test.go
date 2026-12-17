package python

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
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
	schema, err := os.ReadFile("../../../looprail-std.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	text, err := os.ReadFile("../../../../python/src/looprail/protocol.py")
	if err != nil {
		t.Fatal(err)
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
			if !bytes.Contains(text, []byte("class "+name+":")) {
				t.Errorf("protocol.py has no class %s for %s", name, ref)
			}
		}
	}
	for _, alias := range []string{"from_", "continue_", "in_"} {
		if !bytes.Contains(text, []byte(alias)) {
			t.Errorf("protocol.py does not keep the wire name behind %s", alias)
		}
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
