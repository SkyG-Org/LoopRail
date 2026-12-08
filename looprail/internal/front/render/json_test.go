package render

import (
	"encoding/json"
	"os"
	"regexp"
	"testing"
)

// TestJSONFollowsTheSharedCases holds JSON to the markup looprail.json
// draws for each case of ../ts/common/json.cases.json, which
// json.test.js holds json.ts to.
func TestJSONFollowsTheSharedCases(t *testing.T) {
	b, err := os.ReadFile("../ts/common/json.cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name  string `json:"name"`
		Value any    `json:"value"`
		Opts  struct {
			ID   string `json:"id"`
			Name string `json:"name"`
			Open *int   `json:"open"`
			More *int   `json:"more"`
			Copy *bool  `json:"copy"`
		} `json:"opts"`
		// Component, when a case has it, draws the value as the value
		// component, with its name, label and schema.
		Component *struct {
			Name   string         `json:"name"`
			Label  string         `json:"label"`
			Schema map[string]any `json:"schema"`
		} `json:"component"`
		HTML string `json:"html"`
	}
	if err := json.Unmarshal(b, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) == 0 {
		t.Fatal("no case")
	}
	for _, c := range cases {
		var got string
		if k := c.Component; k != nil {
			got = string(Value(c.Value, ValueOpts{Name: k.Name, Label: k.Label, Schema: k.Schema}))
		} else {
			got = string(JSON(c.Value, JSONOpts{ID: c.Opts.ID, Name: c.Opts.Name, Open: c.Opts.Open, More: c.Opts.More, NoCopy: c.Opts.Copy != nil && !*c.Opts.Copy}))
		}
		if got != c.HTML {
			t.Errorf("%s:\n got %s\nwant %s", c.Name, got, c.HTML)
		}
	}
}

func TestJSONTakesAnyGoValue(t *testing.T) {
	type pair struct {
		A int    `json:"a"`
		B string `json:"b"`
	}
	if got, want := string(JSON(map[string]any{"p": pair{1, "x"}}, JSONOpts{})), string(JSON(ParseJSON(`{"p":{"a":1,"b":"x"}}`), JSONOpts{})); got != want {
		t.Errorf("a struct draws %s, its JSON %s", got, want)
	}
	if ParseJSON("not json") != "not json" {
		t.Error("ParseJSON does not give back what is not JSON")
	}
}

// json.css sets its colours as plain values, never with light-dark(),
// which Safari before 17.5 does not know and leaves unset.
func TestJSONStyleNeedsNoLightDark(t *testing.T) {
	if regexp.MustCompile(`light-dark\([^)]`).MatchString(string(JSONStyle())) {
		t.Error("json.css uses light-dark()")
	}
}
