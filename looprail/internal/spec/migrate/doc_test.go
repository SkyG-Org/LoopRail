package migrate

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
)

// TestCorpus reads every looprail file of spec 0.10.0, and a JSON one, and
// writes each back to the same bytes. It also checks the scan against the
// decoder: every key the decoder finds is a key of the scan, and the text the
// scan finds for each value decodes to that value.
func TestCorpus(t *testing.T) {
	var files []string
	for _, root := range []string{"testdata/1.0.0/corpus", "testdata/json"} {
		err := filepath.WalkDir(root, func(path string, e fs.DirEntry, err error) error {
			if err == nil && !e.IsDir() {
				files = append(files, path)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(files) < 40 {
		t.Fatalf("found %d files; the corpus is missing", len(files))
	}
	for _, path := range files {
		t.Run(path, func(t *testing.T) {
			src, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			d, err := Parse(path, src)
			if err != nil {
				t.Fatal(err)
			}
			if got := d.String(); got != string(src) {
				t.Fatalf("written back, it differs:\n%s", unifiedDiff(path, string(src), got))
			}
			checkScan(t, d, nil, d.value)
		})
	}
}

func checkScan(t *testing.T, d *Doc, at Key, v any) {
	t.Helper()
	n := d.find(at)
	if n == nil {
		t.Errorf("%s: the decoder has it, the scan does not", at)
		return
	}
	switch v := v.(type) {
	case map[string]any:
		for k, e := range v {
			checkScan(t, d, at.Add(k), e)
		}
		return
	case []map[string]any:
		for i, e := range v {
			checkScan(t, d, at.Add(i), e)
		}
		return
	case []any:
		for i, e := range v {
			checkScan(t, d, at.Add(i), e)
		}
	}
	e := n.entry()
	if e == nil {
		t.Errorf("%s: no value in the scan", at)
		return
	}
	text := string(d.src[e.val.start:e.val.end])
	got, err := decodeValue(text, d.json)
	if err != nil {
		t.Errorf("%s: the scan's text %q does not decode: %v", at, text, err)
		return
	}
	if !reflect.DeepEqual(got, v) {
		t.Errorf("%s: the scan's text %q is %#v, the decoder's value %#v", at, text, got, v)
	}
}

func decodeValue(text string, isJSON bool) (any, error) {
	if isJSON {
		m, err := decode([]byte(`{"v": `+text+`}`), true)
		return m["v"], err
	}
	var m map[string]any
	_, err := toml.Decode("v = "+text, &m)
	return m["v"], err
}

const layoutTOML = `# Reviews a change.
[metadata]
spec_version = "0.10.0" # the old one
name = "review"

[agents.coder]
lifetime = "step"
llm = [
  { command = ["cmd", "acp"], model = "z-ai/glm" },
  {
    provider = "claude", # the fallback
    model = "sonnet",
  },
]

[[step.review]]
kind = "shell"
description = "Reviews it."
run = ["./review.sh"]

[step.review.outputs]
clean = { type = "bool", description = "Clean." }

# Ships it.
[[step.ship]]
kind = "shell"
description = "Ships it."
run = ["./ship.sh"]
`

// TestEditKeepsLayout makes each kind of edit to a file with comments, a
// multi-line inline table and arrays of tables, and checks that only the
// edited lines change.
func TestEditKeepsLayout(t *testing.T) {
	d, err := Parse("review.toml", []byte(layoutTOML))
	if err != nil {
		t.Fatal(err)
	}
	steps := []error{
		d.Set(Key{"metadata", "spec_version"}, "1.0.0"),
		d.Set(Key{"metadata", "description"}, "Reviews a change."),
		d.Set(Key{"agents", "coder", "llm", 1, "config"}, Table{{Key: "effort", Value: "low"}}),
		d.Rename(Key{"agents", "coder", "llm", 0, "model"}, "default_model"),
		d.Remove(Key{"step", "review", 0, "outputs", "clean", "type"}),
		d.Set(Key{"step", "review", 0, "outputs", "clean", "schema"}, Table{{Key: "type", Value: "boolean"}}),
		d.Set(Key{"step", "ship", 0, "needs"}, []string{"review"}),
		d.Set(Key{"agents", "coder", "llm", 2}, Table{{Key: "provider", Value: "codex"}}),
		d.InsertTable(Key{"step", "ship", 1}),
		d.Set(Key{"step", "ship", 1, "kind"}, "human"),
		d.Remove(Key{"agents", "coder", "lifetime"}),
	}
	for i, err := range steps {
		if err != nil {
			t.Fatalf("edit %d: %v", i, err)
		}
	}
	want := `# Reviews a change.
[metadata]
spec_version = "1.0.0" # the old one
name = "review"
description = "Reviews a change."

[agents.coder]
llm = [
  { command = ["cmd", "acp"], default_model = "z-ai/glm" },
  {
    provider = "claude", # the fallback
    model = "sonnet",
    config = { effort = "low" },
  },
  { provider = "codex" },
]

[[step.review]]
kind = "shell"
description = "Reviews it."
run = ["./review.sh"]

[step.review.outputs]
clean = { description = "Clean.", schema = { type = "boolean" } }

# Ships it.
[[step.ship]]
kind = "shell"
description = "Ships it."
run = ["./ship.sh"]
needs = ["review"]

[[step.ship]]
kind = "human"
`
	if got := d.String(); got != want {
		t.Fatalf("got:\n%s\ndiff:\n%s", got, unifiedDiff("review.toml", want, got))
	}
	if err := d.Remove(Key{"step", "review"}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(d.String(), "review.sh") || strings.Contains(d.String(), "outputs") {
		t.Errorf("removing step.review left its lines:\n%s", d)
	}
	if !strings.Contains(d.String(), "# Ships it.\n[[step.ship]]") {
		t.Errorf("removing step.review took the comment of step.ship:\n%s", d)
	}
}

const layoutJSON = `{
    "metadata": {
        "spec_version": "0.10.0",
        "name": "review"
    },
    "step": {
        "review": [
            {"kind": "shell", "run": ["./review.sh"]}
        ]
    }
}
`

func TestEditJSONKeepsOrderAndIndent(t *testing.T) {
	d, err := Parse("review.json", []byte(layoutJSON))
	if err != nil {
		t.Fatal(err)
	}
	for i, err := range []error{
		d.Set(Key{"metadata", "spec_version"}, "1.0.0"),
		d.Set(Key{"metadata", "description"}, "Reviews."),
		d.Rename(Key{"metadata", "name"}, "title"),
		d.Set(Key{"step", "review", 0, "needs"}, []string{"a"}),
		d.Set(Key{"state", "passes"}, Table{{Key: "description", Value: "Passes."}}),
		d.Remove(Key{"step", "review", 0, "kind"}),
	} {
		if err != nil {
			t.Fatalf("edit %d: %v", i, err)
		}
	}
	want := `{
    "metadata": {
        "spec_version": "1.0.0",
        "title": "review",
        "description": "Reviews."
    },
    "step": {
        "review": [
            {"run": ["./review.sh"], "needs": ["a"]}
        ]
    },
    "state": {
        "passes": {
            "description": "Passes."
        }
    }
}
`
	if got := d.String(); got != want {
		t.Fatalf("got:\n%s\ndiff:\n%s", got, unifiedDiff("review.json", want, got))
	}
	var v any
	if err := json.Unmarshal(d.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
}

// TestJSONLayout checks how jsonLayout lays out compact JSON: over lines
// or on one, an array of plain values on one line, and a string's escaped
// quotes, brackets and commas kept whole.
func TestJSONLayout(t *testing.T) {
	const src = `{"a":"q\"]},[{","b":[1,"x,]"],"c":[{"d":"\\"}],"e":{},"f":[]}`
	for _, c := range []struct {
		name  string
		multi bool
		want  string
	}{
		{"one line", false, `{"a": "q\"]},[{", "b": [1, "x,]"], "c": [{"d": "\\"}], "e": {}, "f": []}`},
		{"over lines", true, `{
>  "a": "q\"]},[{",
>  "b": [1, "x,]"],
>  "c": [
>    {
>      "d": "\\"
>    }
>  ],
>  "e": {},
>  "f": []
>}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := &jsonLayout{src: []byte(src), unit: "  "}
			f.value(">", c.multi)
			if got := f.out.String(); got != c.want {
				t.Errorf("got:\n%s\nwant:\n%s", got, c.want)
			}
			if f.i != len(src) {
				t.Errorf("stopped at %d of %d", f.i, len(src))
			}
		})
	}
}

func TestDocLineAndGet(t *testing.T) {
	d, err := Parse("review.toml", []byte(layoutTOML))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		key  Key
		line int
	}{
		{Key{"metadata"}, 2},
		{Key{"metadata", "spec_version"}, 3},
		{Key{"agents", "coder", "llm", 1, "provider"}, 11},
		{Key{"step", "review", 0}, 16},
		{Key{"step", "review", 0, "outputs", "clean", "type"}, 22},
		{Key{"step", "ship", 0, "run"}, 28},
		{Key{"step", "nothing"}, 0},
	} {
		if got := d.Line(c.key); got != c.line {
			t.Errorf("Line(%s) = %d, want %d", c.key, got, c.line)
		}
	}
	if v, _ := d.GetString(Key{"agents", "coder", "llm", 1, "model"}); v != "sonnet" {
		t.Errorf("model = %q", v)
	}
	if got := d.Keys(Key{"step"}); !reflect.DeepEqual(got, []string{"review", "ship"}) {
		t.Errorf("Keys(step) = %v", got)
	}
}
