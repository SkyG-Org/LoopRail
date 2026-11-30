package spec

import (
	"strings"
	"testing"
)

func TestDecoderErrorsNameNoGoTypes(t *testing.T) {
	for _, tt := range []struct {
		text string
		json bool
		want string
	}{
		{text: "[metadata]\nspec_version = \"1.0.0\"\nname = 3\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"true\"]\n", want: "metadata.name: line 3: is a whole number, but must be a string"},
		{text: "[metadata]\nspec_version = \"1.0.0\"\nname = \"x\"\n[inputs.static]\nn = { description = \"The n.\", schema = { type = \"integer\", minimum = \"low\" } }\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"true\"]\n", want: "inputs.static.n.schema.minimum: minimum must be a number"},
		{text: "[metadata]\nspec_version = \"1.0.0\"\nname = \"x\"\n[step]\na = 1\n", want: "step.a: line 5: is a whole number, but must be a list"},
		{text: `["x"]`, json: true, want: "the file is not a JSON object: it is an array"},
		{text: `{"metadata":{"spec_version":"1.0.0","name":"x"},"inputs":[1],"step":{"a":{"kind":"shell","description":"Runs a.","run":["true"]}}}`, json: true, want: "inputs: is an array, but must be an object"},
	} {
		_, err := Parse([]byte(tt.text), Source{Dir: ".", JSON: tt.json})
		if err == nil || err.Error() != tt.want {
			t.Errorf("%s: got %v, want %s", tt.text, err, tt.want)
		}
		if err != nil && (strings.Contains(err.Error(), "Go ") || strings.Contains(err.Error(), "slice") || strings.Contains(err.Error(), "int64")) {
			t.Errorf("%s: %v names a Go type", tt.text, err)
		}
	}
}
