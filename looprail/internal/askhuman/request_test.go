package askhuman

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

var abc = []Option{{ID: "a", Label: "Alpha", Description: "the first"}, {ID: "b"}, {ID: "c"}}

const formSchema = `{
	"type": "object",
	"properties": {
		"name": {"type": "string", "title": "Name", "description": "Your full name", "minLength": 1},
		"age": {"type": "integer", "minimum": 0, "default": 30},
		"ratio": {"type": "number", "exclusiveMaximum": 1},
		"ok": {"type": "boolean"},
		"color": {"type": "string", "enum": ["red", "blue"]},
		"tags": {"type": "array", "items": {"type": "string", "enum": ["x", "y"]}, "uniqueItems": true},
		"code": {"type": "string", "pattern": "^[A-Z]+$"}
	},
	"required": ["name", "age"]
}`

func TestRequestCheck(t *testing.T) {
	cases := []struct {
		name string
		req  Request
		want string
	}{
		{"text", Request{Prompt: "Why?"}, ""},
		{"text default", Request{Prompt: "Why?", Kind: KindText, Default: "because"}, ""},
		{"text bad default", Request{Prompt: "Why?", Default: true}, "default does not fit"},
		{"unknown kind", Request{Prompt: "Why?", Kind: "essay"}, `kind "essay" is not one of`},
		{"no prompt", Request{Prompt: "  ", Kind: KindConfirm}, "prompt is empty"},
		{"confirm", Request{Prompt: "Go?", Kind: KindConfirm, Default: true}, ""},
		{"confirm bad default", Request{Prompt: "Go?", Kind: KindConfirm, Default: "maybe"}, "default does not fit"},
		{"confirm options", Request{Prompt: "Go?", Kind: KindConfirm, Options: abc}, "takes no options"},
		{"choice", Request{Prompt: "Pick", Kind: KindChoice, Options: abc, Default: "b"}, ""},
		{"choice no options", Request{Prompt: "Pick", Kind: KindChoice}, "needs options"},
		{"choice empty id", Request{Prompt: "Pick", Kind: KindChoice, Options: []Option{{ID: "a"}, {ID: ""}}}, "option 2 has no id"},
		{"choice repeated id", Request{Prompt: "Pick", Kind: KindChoice, Options: []Option{{ID: "a"}, {ID: "a"}}}, `option id "a" is repeated`},
		{"choice bad default", Request{Prompt: "Pick", Kind: KindChoice, Options: abc, Default: "z"}, "default does not fit"},
		{"multi", Request{Prompt: "Pick", Kind: KindMultiChoice, Options: abc, Default: []any{"a", "c"}}, ""},
		{"multi no options", Request{Prompt: "Pick", Kind: KindMultiChoice}, "needs options"},
		{"multi repeated default", Request{Prompt: "Pick", Kind: KindMultiChoice, Options: abc, Default: []any{"a", "a"}}, "given twice"},
		{"form", Request{Prompt: "Fill", Kind: KindForm, Schema: json.RawMessage(formSchema), Default: map[string]any{"name": "Ann", "age": 30.0, "color": "red"}}, ""},
		{"form partial default", Request{Prompt: "Fill", Kind: KindForm, Schema: json.RawMessage(formSchema), Default: map[string]any{"color": "red"}}, `field "name": is required`},
		{"form no schema", Request{Prompt: "Fill", Kind: KindForm}, "needs a schema"},
		{"form bad schema", Request{Prompt: "Fill", Kind: KindForm, Schema: json.RawMessage(`{"type":"object","properties":{"a":{"$ref":"#/x"}}}`)}, `keyword "$ref"`},
		{"form bad default", Request{Prompt: "Fill", Kind: KindForm, Schema: json.RawMessage(formSchema), Default: map[string]any{"color": "green"}}, `field "color"`},
		{"schema on text", Request{Prompt: "Why?", Schema: json.RawMessage(formSchema)}, "takes no schema"},
		{"attachment no path", Request{Prompt: "See", Attachments: []Attachment{{Label: "x"}}}, "attachment 1 has no path"},
		{"too many attachments", Request{Prompt: "See", Attachments: make([]Attachment, MaxAttachments+1)}, "more than the"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.req.Check()
			if c.want == "" {
				if err != nil {
					t.Fatalf("Check() = %v, want nil", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("Check() = %v, want it to contain %q", err, c.want)
			}
		})
	}
}

func TestValue(t *testing.T) {
	text := Request{Prompt: "Why?"}
	confirm := Request{Prompt: "Go?", Kind: KindConfirm}
	confirmDefault := Request{Prompt: "Go?", Kind: KindConfirm, Default: false}
	choice := Request{Prompt: "Pick", Kind: KindChoice, Options: abc}
	multi := Request{Prompt: "Pick", Kind: KindMultiChoice, Options: abc}
	form := Request{Prompt: "Fill", Kind: KindForm, Schema: json.RawMessage(formSchema)}
	formDefault := form
	formDefault.Default = map[string]any{"name": "Ann", "age": 30.0}
	textDefault := Request{Prompt: "Why?", Default: "because"}
	optional := Request{Prompt: "Fill", Kind: KindForm, Schema: json.RawMessage(`{"type":"object","properties":{"note":{"type":"string"}}}`)}
	cases := []struct {
		name  string
		req   Request
		in    Answer
		want  any
		err   string
		field string
	}{
		{"text", text, Answer{Text: "because"}, "because", "", ""},
		{"text as action", text, Answer{Action: "because"}, "because", "", ""},
		{"text empty", text, Answer{}, nil, "empty", ""},
		{"text not a string", text, Answer{Values: 3.0}, nil, "is a string", ""},
		{"confirm values", confirm, Answer{Values: true}, true, "", ""},
		{"confirm action yes", confirm, Answer{Action: "yes"}, true, "", ""},
		{"confirm action no", confirm, Answer{Action: "no"}, false, "", ""},
		{"confirm text yes", confirm, Answer{Text: "Yes"}, true, "", ""},
		{"confirm text no", confirm, Answer{Text: "no"}, false, "", ""},
		{"confirm bad", confirm, Answer{Text: "maybe"}, nil, "not yes or no", ""},
		{"confirm default", confirmDefault, Answer{}, false, "", ""},
		{"choice values", choice, Answer{Values: "b"}, "b", "", ""},
		{"choice action", choice, Answer{Action: "a"}, "a", "", ""},
		{"choice text", choice, Answer{Text: " c "}, "c", "", ""},
		{"choice bad", choice, Answer{Action: "z"}, nil, `"z" is not an option`, ""},
		{"multi values", multi, Answer{Values: []any{"c", "a"}}, []string{"c", "a"}, "", ""},
		{"multi text", multi, Answer{Text: "a, b"}, []string{"a", "b"}, "", ""},
		{"multi json text", multi, Answer{Text: `["b"]`}, []string{"b"}, "", ""},
		{"multi action", multi, Answer{Action: "c"}, []string{"c"}, "", ""},
		{"multi none", multi, Answer{Values: []any{}}, []string{}, "", ""},
		{"multi repeated", multi, Answer{Values: []any{"a", "a"}}, nil, "given twice", ""},
		{"multi unknown", multi, Answer{Text: "a,z"}, nil, `"z" is not an option`, ""},
		{"form values", form, Answer{Values: map[string]any{"name": "Ann", "age": 4.0, "tags": []any{"x"}}},
			map[string]any{"name": "Ann", "age": int64(4), "tags": []any{"x"}}, "", ""},
		{"form typed text", form, Answer{Values: map[string]any{"name": "Ann", "age": "4", "ok": "yes", "ratio": "0.5", "tags": "x, y", "color": "blue"}},
			map[string]any{"name": "Ann", "age": int64(4), "ok": true, "ratio": 0.5, "tags": []any{"x", "y"}, "color": "blue"}, "", ""},
		{"form blank optional", form, Answer{Values: map[string]any{"name": "Ann", "age": 1.0, "ratio": ""}},
			map[string]any{"name": "Ann", "age": int64(1)}, "", ""},
		{"form as text", form, Answer{Text: `{"name":"Ann","age":2}`}, map[string]any{"name": "Ann", "age": int64(2)}, "", ""},
		{"form missing required", form, Answer{Values: map[string]any{"name": "Ann"}}, nil, "is required", "age"},
		{"form below minimum", form, Answer{Values: map[string]any{"name": "Ann", "age": -1.0}}, nil, "-1 is below minimum 0", "age"},
		{"form not a number", form, Answer{Values: map[string]any{"name": "Ann", "age": "old"}}, nil, "not a whole number", "age"},
		{"form bad enum", form, Answer{Values: map[string]any{"name": "Ann", "age": 1.0, "color": "green"}}, nil, `"green" is not one of "red", "blue"`, "color"},
		{"form bad item", form, Answer{Values: map[string]any{"name": "Ann", "age": 1.0, "tags": []any{"z"}}}, nil, `"z" is not one of "x", "y"`, "tags"},
		{"form repeated item", form, Answer{Values: map[string]any{"name": "Ann", "age": 1.0, "tags": []any{"x", "x"}}}, nil, "items 0 and 1 are equal", "tags"},
		{"form unknown field", form, Answer{Values: map[string]any{"name": "Ann", "age": 1.0, "zip": "1"}}, nil, "not a field", "zip"},
		{"form not an object", form, Answer{Text: "hello"}, nil, "JSON object", ""},
		{"form default", formDefault, Answer{}, map[string]any{"name": "Ann", "age": int64(30)}, "", ""},
		{"text blank values", text, Answer{Values: ""}, nil, "empty", ""},
		{"text spaces values", text, Answer{Values: "  "}, nil, "empty", ""},
		{"text blank values default", textDefault, Answer{Values: ""}, "because", "", ""},
		{"text spaces values default", textDefault, Answer{Values: "  "}, "because", "", ""},
		{"confirm blank values default", confirmDefault, Answer{Values: " "}, false, "", ""},
		{"choice blank values", choice, Answer{Values: ""}, nil, "empty", ""},
		{"form blank optional enum", form, Answer{Values: map[string]any{"name": "Ann", "age": 1.0, "color": ""}},
			map[string]any{"name": "Ann", "age": int64(1)}, "", ""},
		{"form blank optional pattern", form, Answer{Values: map[string]any{"name": "Ann", "age": 1.0, "code": " "}},
			map[string]any{"name": "Ann", "age": int64(1)}, "", ""},
		{"form blank optional of each type", form, Answer{Values: map[string]any{"name": "Ann", "age": 1.0, "ratio": " ", "ok": "", "tags": "\n"}},
			map[string]any{"name": "Ann", "age": int64(1)}, "", ""},
		{"form bad pattern", form, Answer{Values: map[string]any{"name": "Ann", "age": 1.0, "code": "ab"}}, nil, "does not match pattern", "code"},
		{"form blank required string", form, Answer{Values: map[string]any{"name": "", "age": 1.0}}, nil, "is required", "name"},
		{"form blank required integer", form, Answer{Values: map[string]any{"name": "Ann", "age": " "}}, nil, "is required", "age"},
		{"form empty object default", formDefault, Answer{Values: map[string]any{}}, map[string]any{"name": "Ann", "age": int64(30)}, "", ""},
		{"form blank fields default", formDefault, Answer{Values: map[string]any{"color": "", "name": " "}}, map[string]any{"name": "Ann", "age": int64(30)}, "", ""},
		{"form empty text default", formDefault, Answer{Text: "{}"}, map[string]any{"name": "Ann", "age": int64(30)}, "", ""},
		{"form empty object required", form, Answer{Values: map[string]any{}}, nil, "is required", "name"},
		{"form empty object optional", optional, Answer{Values: map[string]any{}}, map[string]any{}, "", ""},
		{"form blank fields optional", optional, Answer{Values: map[string]any{"note": ""}}, map[string]any{}, "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := c.req.Value(c.in)
			if c.err != "" {
				if err == nil || !strings.Contains(err.Error(), c.err) {
					t.Fatalf("Value() = %v, %v; want an error containing %q", got, err, c.err)
				}
				var fe *FieldError
				if c.field != "" && (!errors.As(err, &fe) || fe.Field != c.field) {
					t.Fatalf("Value() error %v names no field %q", err, c.field)
				}
				return
			}
			if err != nil {
				t.Fatalf("Value() error = %v", err)
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("Value() = %#v, want %#v", got, c.want)
			}
		})
	}
}

func TestLegacy(t *testing.T) {
	cases := []struct {
		name    string
		req     Request
		ask     []string
		choices []string
	}{
		{"text", Request{Prompt: "Why?"}, []string{"Why?"}, nil},
		{"confirm", Request{Prompt: "Go?", Kind: KindConfirm}, []string{"Go?"}, []string{"yes", "no"}},
		{"choice", Request{Prompt: "Pick", Kind: KindChoice, Options: abc}, []string{"Pick", "- `a`: Alpha (the first)", "- `c`"}, []string{"a", "b", "c"}},
		{"multi", Request{Prompt: "Pick", Kind: KindMultiChoice, Options: abc}, []string{"Pick", "separated by commas", "- `b`"}, nil},
		{"form", Request{Prompt: "Fill", Kind: KindForm, Schema: json.RawMessage(formSchema)}, []string{"Fill", "- `name` (string, required): Name", "- `color` (string, one of red, blue)"}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ask, choices := c.req.Legacy()
			for _, want := range c.ask {
				if !strings.Contains(ask, want) {
					t.Errorf("ask = %q, want it to contain %q", ask, want)
				}
			}
			if !reflect.DeepEqual(choices, c.choices) {
				t.Errorf("choices = %v, want %v", choices, c.choices)
			}
		})
	}
}

func TestResult(t *testing.T) {
	cases := []struct {
		name string
		res  Result
		want string
	}{
		{"answered false", Answered(false, "", nil), `{"status":"answered","value":false}`},
		{"answered files", Answered("x", "see file", []string{"/r/q/a.txt"}), `{"status":"answered","value":"x","text":"see file","files":["/r/q/a.txt"]}`},
		{"declined", Declined(), `{"status":"declined","guidance":"` + Guidance + `"}`},
		{"cancelled", Cancelled(), `{"status":"cancelled","guidance":"` + Guidance + `"}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			b, err := json.Marshal(c.res)
			if err != nil {
				t.Fatal(err)
			}
			if string(b) != c.want {
				t.Fatalf("json = %s, want %s", b, c.want)
			}
		})
	}
}
