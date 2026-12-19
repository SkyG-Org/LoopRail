package python

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec/catalog"
)

func TestTheCommittedModelMatchesTheSchema(t *testing.T) {
	schema, err := os.ReadFile("../../../looprail.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	got, err := LooprailModel(schema)
	if err != nil {
		t.Fatal(err)
	}
	again, err := LooprailModel(schema)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, again) {
		t.Fatal("generation is not deterministic")
	}
	want, err := os.ReadFile("../../../../python/src/looprail/looprail_model.py")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("looprail_model.py differs from the schema:\n%s", firstDiff(got, want))
	}
}

// The model holds what the schema names: a class per object, a docstring
// per description, an alias for a field the schema names with a hyphen or a
// Python keyword, a Literal for an enum and a strict type for a scalar.
func TestTheModelFollowsTheSchemaShapes(t *testing.T) {
	schema := `{
	  "description": "A file.",
	  "type": "object",
	  "additionalProperties": false,
	  "required": ["step"],
	  "properties": {
	    "step": {
	      "type": "object",
	      "additionalProperties": {"anyOf": [{"$ref": "#/$defs/step"}, {"type": "array", "items": {"$ref": "#/$defs/step"}}]}
	    },
	    "config": {
	      "type": "object", "additionalProperties": false,
	      "properties": {"enable_nix": {"type": "boolean", "description": "Nix."}}
	    }
	  },
	  "$defs": {
	    "step": {
	      "description": "A step.",
	      "type": "object",
	      "additionalProperties": false,
	      "required": ["kind"],
	      "properties": {
	        "kind": {"type": "string", "enum": ["agent", "shell"]},
	        "decision-model": {"type": "string", "description": "Hyphenated."},
	        "from": {"type": "string"},
	        "schema": {"$ref": "#/$defs/schema"},
	        "retries": {"type": "integer", "minimum": 0},
	        "ratio": {"type": "number"},
	        "timeout": {"type": "string", "anyOf": [{"const": ""}, {"pattern": "^[0-9]+s$"}]},
	        "body": {"additionalProperties": true}
	      }
	    },
	    "schema": {
	      "type": ["object", "boolean"],
	      "additionalProperties": false,
	      "properties": {"items": {"$ref": "#/$defs/schema"}}
	    }
	  }
	}`
	got, err := LooprailModel([]byte(schema))
	if err != nil {
		t.Fatal(err)
	}
	text := string(got)
	for _, want := range []string{
		"class Looprail(_Model):\n    \"\"\"A file.\"\"\"\n\n    config: LooprailConfig | None = None\n\n    step: dict[str, Step | list[Step]]\n",
		"class LooprailConfig(_Model):\n    enable_nix: StrictBool | None = None\n    \"\"\"Nix.\"\"\"\n",
		"StepKind: TypeAlias = Literal[\n    \"agent\",\n    \"shell\",\n]\n",
		"    decision_model: StrictStr | None = Field(default=None, alias=\"decision-model\")\n    \"\"\"Hyphenated.\"\"\"\n",
		"    from_: StrictStr | None = Field(default=None, alias=\"from\")\n",
		"    kind: StepKind\n",
		"    schema_: Schema | StrictBool | None = Field(default=None, alias=\"schema\")\n",
		"    retries: StrictInt | None = None\n",
		"    ratio: StrictInt | StrictFloat | None = None\n",
		"    timeout: StrictStr | None = None\n",
		"    body: JsonValue = None\n",
		"class Schema(_Model):\n    items: Schema | StrictBool | None = None\n",
		"from pydantic import (\n    BaseModel,\n    ConfigDict,\n    Field,\n    JsonValue,\n    StrictBool,\n    StrictFloat,\n    StrictInt,\n    StrictStr,\n)\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the model lacks\n%s\nin\n%s", want, text)
		}
	}
	// Only the scalars are strict, so a Python caller may pass a tuple for an
	// array.
	if strings.Contains(text, "strict=True") {
		t.Errorf("the model is strict as a whole:\n%s", text)
	}
}

func TestAnUnsupportedModelShapeNamesItsPath(t *testing.T) {
	for _, tc := range []struct{ props, want string }{
		{`{"a": {"type": "null"}}`, "#.properties.a"},
		{`{"a": {"$ref": "#/$defs/x"}}`, "$defs.x"},
		{`{"a": {"type": "string", "unknownKeyword": 1}}`, "unknownKeyword"},
		{`{"a-b": {"type": "string"}, "a_b": {"type": "string"}}`, "a_b"},
	} {
		schema := `{"$defs": {}, "type": "object", "additionalProperties": false, "properties": ` + tc.props + `}`
		_, err := LooprailModel([]byte(schema))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("properties %s: got %v, want an error naming %s", tc.props, err, tc.want)
		}
	}
}

// Every looprail of docs/examples, as the loader decodes it, loads into the
// generated Looprail, and the JSON its model_dump_json(exclude_unset=True)
// writes is a file looprail validate accepts. It needs python3 with
// pydantic, which nix develop provides.
func TestEveryExampleRoundTripsThroughTheModel(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Fatal("python3 is not on PATH: run this inside nix develop")
	}
	// The copy keeps the repo's layout, since a looprail step's path is from
	// the project root, where looprail validate runs.
	root := t.TempDir()
	work := filepath.Join(root, "docs", "examples")
	if err := os.CopyFS(work, os.DirFS("../../../../docs/examples")); err != nil {
		t.Fatal(err)
	}
	type pair struct{ In, Out string }
	var pairs []pair
	err = filepath.WalkDir(work, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(path) != ".toml" {
			return err
		}
		var decoded map[string]any
		if _, err := toml.DecodeFile(path, &decoded); err != nil {
			return err
		}
		data, err := json.Marshal(decoded)
		if err != nil {
			return err
		}
		in := strings.TrimSuffix(path, ".toml") + ".in.json"
		if err := os.WriteFile(in, data, 0o644); err != nil {
			return err
		}
		pairs = append(pairs, pair{In: in, Out: strings.TrimSuffix(path, ".toml") + ".model.json"})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(pairs) == 0 {
		t.Fatal("docs/examples holds no looprail")
	}
	list, err := json.Marshal(pairs)
	if err != nil {
		t.Fatal(err)
	}
	src, err := filepath.Abs("../../../../python/src")
	if err != nil {
		t.Fatal(err)
	}
	const script = `
import json, sys
from pathlib import Path
from looprail import Looprail
for pair in json.loads(sys.argv[1]):
    model = Looprail.model_validate_json(Path(pair["In"]).read_text())
    Path(pair["Out"]).write_text(model.model_dump_json(exclude_unset=True))
`
	cmd := exec.Command(python, "-P", "-c", script, string(list))
	cmd.Dir = work
	cmd.Env = append(os.Environ(), "PYTHONPATH="+src, "PYTHONDONTWRITEBYTECODE=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("the model refused an example: %v\n%s", err, out)
	}
	for _, p := range pairs {
		_, v := catalog.Load(p.Out, root)
		if !v.Valid {
			t.Errorf("looprail validate refuses the model's dump of %s:\n%s", p.In, v.Text())
		}
	}
}
