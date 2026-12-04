package events

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
)

// validator checks a value against one definition of the protocol's schema.
func validator(t *testing.T, root *jsonschema.Schema, def string) *jsonschema.Resolved {
	t.Helper()
	r, err := (&jsonschema.Schema{Ref: "#/$defs/" + def, Defs: root.Defs}).Resolve(nil)
	if err != nil {
		t.Fatalf("%s: %v", def, err)
	}
	return r
}

// asJSON is v as a JSON line decodes: maps, slices, strings, float64s.
func asJSON(t *testing.T, v any) any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func refs(ss []*jsonschema.Schema) []string {
	var out []string
	for _, s := range ss {
		out = append(out, strings.TrimPrefix(s.Ref, "#/$defs/"))
	}
	return out
}

// Every registered line has a definition, which event or reply names, a
// line added by a test included.
func TestTheSchemaDefinesEveryLine(t *testing.T) {
	saved := slices.Clone(table)
	t.Cleanup(func() { table = saved })
	registerThrowaway()
	s, err := Schema()
	if err != nil {
		t.Fatal(err)
	}
	events, replies := refs(s.Defs[EventDef].OneOf), refs(s.Defs[ReplyDef].AnyOf)
	for _, e := range table {
		name := DefName(e.direction, e.name)
		if s.Defs[name] == nil {
			t.Errorf("no definition %s", name)
		}
		in := events
		if e.direction == DirReply {
			in = replies
		}
		if !slices.Contains(in, name) {
			t.Errorf("%s is not among %q", name, in)
		}
	}
	if len(s.Defs) != len(table)+2 || len(events)+len(replies) != len(table) {
		t.Errorf("%d definitions, %d events and %d replies for %d lines", len(s.Defs), len(events), len(replies), len(table))
	}
	if !slices.Contains(events, "throwaway_event") {
		t.Errorf("events %q", events)
	}
}

// Every example, and every full value, matches its line's definition and
// the definition of its direction; an event's event is its name, and a
// reply's key is required.
func TestEveryExampleMatchesTheSchema(t *testing.T) {
	s, err := Schema()
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range sorted() {
		name := DefName(e.direction, e.name)
		dir := EventDef
		if e.direction == DirReply {
			dir = ReplyDef
			if !slices.Contains(s.Defs[name].Required, e.key) {
				t.Errorf("%s does not require %s", name, e.key)
			}
		} else if c := s.Defs[name].Properties["event"].Const; c == nil || *c != e.name {
			t.Errorf("%s: event is not the constant %s", name, e.name)
		}
		for _, v := range []any{e.example, e.full} {
			if v == nil {
				continue
			}
			line := asJSON(t, v)
			if err := validator(t, s, name).Validate(line); err != nil {
				t.Errorf("%s: %v", name, err)
			}
			if err := validator(t, s, dir).Validate(line); err != nil {
				t.Errorf("%s as %s: %v", name, dir, err)
			}
		}
	}
}

// A field the schema does not know is let through, at the top and nested,
// since a client ignores it; a documented field of the wrong type is not,
// nor an event of the wrong name or a reply with no key.
func TestTheSchemaIsOpenButTyped(t *testing.T) {
	s, err := Schema()
	if err != nil {
		t.Fatal(err)
	}
	event, reply := validator(t, s, EventDef), validator(t, s, ReplyDef)
	for _, c := range []struct {
		line string
		v    *jsonschema.Resolved
		ok   bool
	}{
		{`{"event":"step","step":"a","status":"running","loops":1,"new_field":[1]}`, event, true},
		{`{"event":"step","step":"a","status":"running","loops":1,"tokens":{"in":1,"out":2,"cached":3}}`, event, true},
		{`{"event":"step","step":"a","status":"running","loops":1,"started_at":"2026-11-09T10:00:00Z"}`, event, true},
		{`{"event":"step","step":"a","status":"running","loops":"one"}`, event, false},
		{`{"event":"step","step":"a","status":"running","loops":1,"tokens":{"in":"1","out":2}}`, event, false},
		{`{"event":"step","step":"a","status":"running"}`, event, false},
		{`{"event":"steps","step":"a","status":"running","loops":1}`, event, false},
		{`{"event":"step","step":"a","status":"running","loops":1,"accepted":null}`, event, false},
		{`{"event":"checkpoint","dir":"d","saved":"2026-11-09T10:00:00Z","finished":null}`, event, true},
		{`{"answer":"q1","text":"yes","later":true}`, reply, true},
		{`{"answer":"q1","values":{"any":["shape"]}}`, reply, true},
		{`{"answer":1}`, reply, false},
		{`{"continue":null}`, reply, false},
		{`{"text":"yes"}`, reply, false},
	} {
		var v any
		if err := json.Unmarshal([]byte(c.line), &v); err != nil {
			t.Fatal(err)
		}
		if err := c.v.Validate(v); (err == nil) != c.ok {
			t.Errorf("%s: valid %v, want %v: %v", c.line, err == nil, c.ok, err)
		}
	}
}

// property is the schema of the field at a doc path, going into arrays'
// items and maps' values as a path does.
func property(s *jsonschema.Schema, path string) *jsonschema.Schema {
	for name := range strings.SplitSeq(path, ".") {
		for s.Items != nil || len(s.Properties) == 0 && s.AdditionalProperties != nil && !strings.HasPrefix(name, "<") {
			if s.Items != nil {
				s = s.Items
			} else {
				s = s.AdditionalProperties
			}
		}
		if strings.HasPrefix(name, "<") {
			s = s.AdditionalProperties
		} else {
			s = s.Properties[name]
		}
		if s == nil {
			return nil
		}
	}
	return s
}

// Each field's doc is its property's description.
func TestEveryFieldDocIsADescription(t *testing.T) {
	s, err := Schema()
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range sorted() {
		docs := e.fields
		if e.direction == DirReply {
			docs = map[string]Doc{}
			for k, d := range e.fields {
				docs[k] = d
			}
			for k, d := range replyDocs {
				docs[k] = d
			}
		}
		name := DefName(e.direction, e.name)
		if s.Defs[name].Description != e.summary {
			t.Errorf("%s is described %q", name, s.Defs[name].Description)
		}
		for path, d := range docs {
			if p := property(s.Defs[name], path); p == nil || p.Description != d.What {
				t.Errorf("%s.%s: %v", name, path, p)
			}
		}
	}
}

// A field with no doc, and a doc of no field, fail the schema.
func TestTheSchemaNeedsADocForEachField(t *testing.T) {
	saved := slices.Clone(table)
	t.Cleanup(func() { table = saved })
	register(entry{order: 1, name: "bare", direction: DirEvent, summary: "Never.", example: throwaway{Event: "bare"},
		fields: map[string]Doc{"event": {Type: "string", What: "Always bare."}}})
	if _, err := Schema(); err == nil || !strings.Contains(err.Error(), "event bare has no description for note") {
		t.Errorf("error %v", err)
	}
	table = slices.Clone(saved)
	register(entry{order: 1, name: "extra", direction: DirEvent, summary: "Never.", example: throwaway{Event: "extra"},
		fields: map[string]Doc{"event": {Type: "string", What: "Always extra."}, "note": {Type: "string", What: "A note."}, "gone": {Type: "string", What: "Gone."}}})
	if _, err := Schema(); err == nil || !strings.Contains(err.Error(), "event extra describes gone") {
		t.Errorf("error %v", err)
	}
}
