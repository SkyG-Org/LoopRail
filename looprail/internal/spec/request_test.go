package spec

import (
	"reflect"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec/schema"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/tmpl"
)

const requestTOML = `
[metadata]
spec_version = "1.0.0"
name = "post"

[inputs.static]
channel = { description = "The channel.", schema = { type = "string" } }

[[step.find]]
kind = "shell"
description = "Finds the ids."
run = ["true"]

[step.find.outputs]
ids = { description = "The ids.", schema = { type = "array" } }

[[step.post]]
kind = "mcp"
description = "Posts."
needs = ["find"]
url = "https://{{ env.HOST }}/mcp"
headers = { Authorization = "Bearer {{ env.TOKEN }}" }
tool = "post"

[step.post.arguments]
channel = "{{ inputs.channel }}"
ids = "{{ steps.find.outputs.ids }}"
blocks = [{ text = "key {{ env.KEY }}" }]

[step.post.arguments.meta]
count = 2
note = "{{ env.TOKEN }}"
`

func TestRequestRefs(t *testing.T) {
	f, err := parse(t, requestTOML)
	if err != nil {
		t.Fatal(err)
	}
	s := f.Step("post")
	if want := []string{"HOST", "KEY", "TOKEN"}; !reflect.DeepEqual(s.EnvRefs, want) {
		t.Errorf("env refs %v, want %v", s.EnvRefs, want)
	}
	if s.Out["text"] == nil || s.Out["text"].Schema.Kind() != schema.KindString {
		t.Errorf("outputs %v", s.Out)
	}
	sc := resolver{"inputs.channel": "C1", "steps.find.outputs.ids": []any{"a", "b"}, "env.TOKEN": "t", "env.KEY": "k"}
	got, err := RenderValue(s.Arguments, sc)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"channel": "C1", "ids": []any{"a", "b"},
		"blocks": []any{map[string]any{"text": "key k"}},
		"meta":   map[string]any{"count": int64(2), "note": "t"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("arguments %#v, want %#v", got, want)
	}
}

func TestRequestRefsAreChecked(t *testing.T) {
	text := strings.Replace(requestTOML, `channel = "{{ inputs.channel }}"`, `channel = "{{ inputs.nope }}"`, 1)
	text = strings.Replace(text, `count = 2`, `count = "{{ env.A.B }}"`, 1)
	_, err := parse(t, text)
	for _, want := range []string{
		`step.post.arguments.channel: {{ inputs.nope }}: no input is named "nope"`,
		"step.post.arguments.meta.count: {{ env.A.B }}: write a variable as env.<NAME>",
	} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("error %v, want %q", err, want)
		}
	}
}

type resolver map[string]any

func (r resolver) Resolve(ref tmpl.Ref) (any, bool, error) {
	v, ok := r[ref.String()]
	return v, ok, nil
}
