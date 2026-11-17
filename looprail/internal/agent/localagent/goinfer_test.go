package localagent

import (
	"context"
	"encoding/json"
	"os"
	"testing"
)

// ModelEnv names a GGUF file the goinfer tests run on. The repository ships
// none and the tests download none, so they skip without it.
const ModelEnv = "LOOPRAIL_TEST_GOINFER_MODEL"

func fixture(t *testing.T) string {
	t.Helper()
	path := os.Getenv(ModelEnv)
	if path == "" {
		t.Skipf("no GGUF fixture: set %s to a .gguf file with its tokenizer and chat template, such as qwen2.5-0.5b-instruct-q4_k_m.gguf", ModelEnv)
	}
	if _, err := os.Stat(path); err != nil {
		t.Skipf("no GGUF fixture: %s: %v", ModelEnv, err)
	}
	return path
}

func TestGoinferAnswersOneJSONTurn(t *testing.T) {
	m, err := Load(fixture(t), map[string]string{"max_tokens": "64"})
	if err != nil {
		t.Fatal(err)
	}
	s := New(m)
	defer s.Close()
	schema := []byte(`{"type":"object","additionalProperties":false,"required":["ok"],"properties":{"ok":{"type":"boolean"}}}`)
	r, err := s.Prompt(context.Background(), `Answer with {"ok": true}.`, schema)
	if err != nil {
		t.Fatal(err)
	}
	var out struct{ OK *bool }
	if err := json.Unmarshal([]byte(r.Text), &out); err != nil || out.OK == nil {
		t.Fatalf("reply %q is not the schema's JSON: %v", r.Text, err)
	}
	if r.In == 0 || r.Out == 0 {
		t.Fatalf("reply counts %d tokens in and %d out", r.In, r.Out)
	}
}

func TestGoinferRefusesAnUnknownOption(t *testing.T) {
	if _, err := Load("unused.gguf", map[string]string{"effort": "high"}); err == nil {
		t.Fatal("Load took an option goinfer does not have")
	}
}
