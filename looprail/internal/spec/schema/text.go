package schema

import (
	"bytes"
	"encoding/json"
	"io"
	"slices"
)

// FromText reads a value that arrived as text, a shell step's KEY=value line or
// an input a caller gave as text, and checks it (LRP-0031's "Text").
//
// With type "string" the text is the value. With a type that names no string,
// the text is read as JSON, and text that is not JSON fails as `type` does.
// Otherwise the text is read as JSON when that is JSON and passes the schema,
// and is the text itself when not.
func (s *Schema) FromText(text string) (any, error) {
	types := s.Types()
	switch {
	case slices.Equal(types, []string{"string"}):
		return s.Check(text)
	case len(types) > 0 && !slices.Contains(types, "string"):
		v, ok := readJSON(text)
		if !ok {
			return nil, fail("", "%s is not %s", jsonText(text), TypeName(types...))
		}
		return s.Check(v)
	}
	if v, ok := readJSON(text); ok {
		if v, err := s.Check(v); err == nil {
			return v, nil
		}
	}
	return s.Check(text)
}

// readJSON reads text that is one JSON value, none of it null: no value in a
// looprail is null.
func readJSON(text string) (any, bool) {
	dec := json.NewDecoder(bytes.NewReader([]byte(text)))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, false
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, false
	}
	if hasNull(v) {
		return nil, false
	}
	return v, true
}
