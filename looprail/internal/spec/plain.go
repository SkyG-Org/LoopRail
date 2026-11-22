package spec

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec/rules"
)

var incompatible = regexp.MustCompile(`^incompatible types: TOML value has type (.+); destination has type (.+)$`)

// tomlKinds names, in plain words, the Go types the TOML decoder reports:
// those of the value it found and the kinds of field it decodes into.
var tomlKinds = map[string]string{
	"string":                  "a string",
	"int64":                   "a whole number",
	"float64":                 "a number",
	"bool":                    "true or false",
	"[]any":                   "a list",
	"[]map[string]any":        "a list of tables",
	"map[string]any":          "a table",
	"time.Time":               "a date or time",
	"slice":                   "a list",
	"map":                     "a table",
	"integer":                 "a whole number",
	"float":                   "a number",
	"boolean":                 "true or false",
	"primitive (string-like)": "a string",
}

// plainTOML rewords the TOML decoder's "incompatible types" message, which
// names Go types, as the value found and the value the field takes.
func plainTOML(msg string) string {
	m := incompatible.FindStringSubmatch(msg)
	if m == nil {
		return msg
	}
	got, ok := tomlKinds[m[1]]
	if !ok && strings.HasPrefix(m[1], "toml.Local") {
		got, ok = "a date or time", true
	}
	want, wok := tomlKinds[m[2]]
	if !ok || !wok {
		return msg
	}
	return fmt.Sprintf("is %s, but must be %s", got, want)
}

// plainJSON rewords the JSON decoder's type errors, which name Go types,
// as the field and the JSON value found where an object goes. Any other
// error is returned as it is, for the file as a whole.
func plainJSON(err error) (field string, r *rules.Rule, msg string) {
	var te *json.UnmarshalTypeError
	if !errors.As(err, &te) {
		return "", ruleJSONShape, err.Error()
	}
	field = strings.TrimPrefix(te.Field, ".")
	if field == "" {
		return "", ruleJSONShape, "it is " + article(te.Value)
	}
	return field, ruleJSONShape, "is " + article(te.Value) + ", but must be an object"
}
