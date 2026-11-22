package kinds

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/townsendmerino/goinfer/constrain"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/localagent"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// fakeModels stands in for goinfer: each model file answers with its own
// replies in turn and records what it was asked.
type fakeModels struct {
	mu      sync.Mutex
	replies map[string][]string
	loads   map[string]int
	asked   map[string][][]localagent.Turn
	schemas map[string][][]byte
	closed  map[string]int
}

func newFakeModels(replies map[string][]string) *fakeModels {
	return &fakeModels{replies: replies, loads: map[string]int{}, asked: map[string][][]localagent.Turn{}, schemas: map[string][][]byte{}, closed: map[string]int{}}
}

func (f *fakeModels) load(path string, _ map[string]string) (localagent.Model, error) {
	name := filepath.Base(path)
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.replies[name]; !ok {
		return nil, errors.New("no such model file")
	}
	f.loads[name]++
	return &fakeModel{f: f, name: name}, nil
}

func (f *fakeModels) runners() map[string]engine.Runner {
	r := Runners()
	a := Agent{load: f.load}
	r[spec.KindAgent], r[spec.KindAgentGate] = a, a
	return r
}

type fakeModel struct {
	f    *fakeModels
	name string
}

func (m *fakeModel) Generate(_ context.Context, turns []localagent.Turn, schema []byte) (localagent.Reply, error) {
	f := m.f
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked[m.name] = append(f.asked[m.name], turns)
	f.schemas[m.name] = append(f.schemas[m.name], schema)
	left := f.replies[m.name]
	if len(left) == 0 {
		return localagent.Reply{}, errors.New("the fake has no reply left")
	}
	f.replies[m.name] = left[1:]
	return localagent.Reply{Text: left[0], In: 10, Out: 5}, nil
}

func (m *fakeModel) Close() error {
	m.f.mu.Lock()
	defer m.f.mu.Unlock()
	m.f.closed[m.name]++
	return nil
}

const goinferCoder = `
[agents.coder]
lifetime = "step"

[[agents.coder.llm]]
provider = "goinfer"
model = "models/coder.gguf"
`

const goinferJudge = `
[agents.judge]
lifetime = "step"

[[agents.judge.llm]]
provider = "goinfer"
model = "models/judge.gguf"
`

func TestAGoinferStepSessionKeepsItsConversationAcrossOnFail(t *testing.T) {
	models := newFakeModels(map[string][]string{
		"coder.gguf": {`{"message":"first"}`, `{"message":"second"}`},
		"judge.gguf": {`{"verdict":"no"}`, `{"verdict":"ok"}`},
	})
	r := runAgentsOn(t, models.runners(), goinferCoder+goinferJudge+namedCode+`
[[step.review]]
kind = "agent-gate"
description = "Runs review."
needs = ["code"]
agent = { name = "judge" }
brief = "brief.md"
accept = "ok"
on_fail = "code"
max_loops = 1
`, nil, nil)
	if st := r.st.get("review"); r.code != 0 || st.Status != engine.Passed || !st.Accepted {
		t.Fatalf("exit %d, review %+v\n%s", r.code, st, r.output)
	}
	if st := r.st.get("code"); st.Outputs["message"] != "second" {
		t.Fatalf("code %+v", st)
	}
	if models.loads["coder.gguf"] != 1 {
		t.Errorf("the coder's model loaded %d times, want once", models.loads["coder.gguf"])
	}
	asked := models.asked["coder.gguf"]
	if len(asked) != 2 {
		t.Fatalf("the coder was prompted %d times, want 2", len(asked))
	}
	second := asked[1]
	if len(second) != 3 || second[0].Content != asked[0][0].Content || second[1].Role != "assistant" || second[1].Content != `{"message":"first"}` {
		t.Errorf("the second prompt does not carry the first turn: %+v", second)
	}
	if models.closed["coder.gguf"] != 1 {
		t.Errorf("the coder's model closed %d times, want once at the end", models.closed["coder.gguf"])
	}
	for _, s := range models.schemas["coder.gguf"] {
		if !strings.Contains(string(s), `"message"`) {
			t.Errorf("the coder's reply was not held to its outputs: %s", s)
		}
	}
}

func TestAGoinferModelIsFoundFromTheStepsCwd(t *testing.T) {
	cwd, home, abs := t.TempDir(), t.TempDir(), filepath.Join(t.TempDir(), "abs.gguf")
	t.Setenv("HOME", home)
	for _, tc := range []struct{ name, model, want string }{
		{"relative", "models/coder.gguf", filepath.Join(cwd, "models", "coder.gguf")},
		{"home", "~/models/coder.gguf", filepath.Join(home, "models", "coder.gguf")},
		{"absolute", abs, abs},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got string
			a := Agent{load: func(path string, _ map[string]string) (localagent.Model, error) {
				got = path
				return nil, errors.New("stop here")
			}}
			r := Runners()
			r[spec.KindAgent] = a
			text := strings.Replace(goinferCoder, `"models/coder.gguf"`, fmt.Sprintf("%q", tc.model), 1)
			step := strings.Replace(namedCode, `brief = "brief.md"`, fmt.Sprintf("brief = \"brief.md\"\ncwd = %q", cwd), 1)
			res := runAgentsOn(t, r, text+step, nil, nil)
			if st := res.st.get("code"); !strings.Contains(st.Error, "goinfer: stop here") {
				t.Fatalf("code %+v", st)
			}
			if got != tc.want {
				t.Errorf("loaded %q, want %q", got, tc.want)
			}
		})
	}
}

func TestAGoinferRowNeedsAModel(t *testing.T) {
	models := newFakeModels(nil)
	text := strings.Replace(goinferCoder, `model = "models/coder.gguf"`, "", 1)
	r := runAgentsOn(t, models.runners(), text+namedCode, nil, nil)
	if st := r.st.get("code"); !strings.Contains(st.Error, "goinfer: model is required") {
		t.Fatalf("code %+v", st)
	}
}

func TestOutputSchemaCompilesForGoinfer(t *testing.T) {
	str := &spec.Decl{Type: "string"}
	steps := []*spec.Step{{Out: map[string]*spec.Decl{
		"text": str,
		"pick": {Type: "enum", Values: []string{"x", "y"}},
		"ok":   {Type: "bool"},
		"n":    {Type: "int"},
		"f":    {Type: "float"},
		"rows": {Type: "list", Items: map[string]*spec.Decl{"name": str, "size": {Type: "int"}}},
	}}, {}}
	for i, s := range steps {
		schema, err := OutputSchema(s)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := constrain.JSONSchema(schema); err != nil {
			t.Errorf("step %d: %s: %v", i, schema, err)
		}
	}
	free, err := OutputSchema(&spec.Step{Out: map[string]*spec.Decl{"any": {Type: "list"}}})
	if err != nil || string(free) != string(localagent.AnyJSON) {
		t.Errorf("a list with no items gets %s, %v", free, err)
	}
}
