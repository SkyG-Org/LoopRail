package kinds

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/SkyG-Org/LoopRail/looprail/internal/run/engine"
)

type chatServer struct {
	*httptest.Server
	mu       sync.Mutex
	messages [][]map[string]string
}

// serveChat answers every chat completion with reply.
func serveChat(t *testing.T, reply string) *chatServer {
	t.Helper()
	c := &chatServer{}
	c.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model    string              `json:"model"`
			Messages []map[string]string `json:"messages"`
		}
		if r.URL.Path != "/v1/chat/completions" || json.NewDecoder(r.Body).Decode(&body) != nil || body.Model != "qwen3" {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		c.mu.Lock()
		c.messages = append(c.messages, body.Messages)
		c.mu.Unlock()
		content, _ := json.Marshal(reply)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"id":"c","object":"chat.completion","created":1,"model":"qwen3","choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":%s}}],"usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5}}`, content)
	}))
	t.Cleanup(c.Close)
	return c
}

func (c *chatServer) requests() [][]map[string]string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([][]map[string]string(nil), c.messages...)
}

const ollamaCoder = `
[agents.coder]
lifetime = "run"

[[agents.coder.llm]]
provider = "ollama"
model = "qwen3"
endpoint = %q
`

func TestAnOllamaAgentPassesTheStepOverHTTP(t *testing.T) {
	c := serveChat(t, "Done.\n"+`{"message":"done"}`)
	r := runAgents(t, fmt.Sprintf(ollamaCoder, c.URL+"/v1")+namedCode+`
[[step.again]]
kind = "agent"
description = "Runs again."
needs = ["code"]
agent = { name = "coder" }
brief = "brief.md"

[step.again.outputs]
message = { type = "string", description = "The message." }
`, nil)
	for _, name := range []string{"code", "again"} {
		if st := r.st.get(name); r.code != 0 || st.Status != engine.Passed || st.Outputs["message"] != "done" {
			t.Fatalf("exit %d, %s %+v\n%s", r.code, name, st, r.output)
		}
	}
	reqs := c.requests()
	if len(reqs) != 2 {
		t.Fatalf("%d requests, want 2", len(reqs))
	}
	if len(reqs[0]) != 1 || len(reqs[1]) != 3 || reqs[1][1]["role"] != "assistant" || !strings.Contains(reqs[1][0]["content"], "Fix issue 7.") {
		t.Errorf("the run's session did not carry its conversation: %v", reqs)
	}
}

func TestAMissingAuthEnvFailsTheStepWithItsName(t *testing.T) {
	c := serveChat(t, `{"message":"done"}`)
	t.Setenv("LOOPRAIL_TEST_OLLAMA_KEY", "")
	r := runAgents(t, fmt.Sprintf(ollamaCoder, c.URL+"/v1")+`auth_env = "LOOPRAIL_TEST_OLLAMA_KEY"
`+namedCode, nil)
	if st := r.st.get("code"); r.code == 0 || st.Status == engine.Passed || !strings.Contains(st.Error, "LOOPRAIL_TEST_OLLAMA_KEY") {
		t.Fatalf("exit %d, %+v\n%s", r.code, st, r.output)
	}
	if len(c.requests()) != 0 {
		t.Error("the step sent a request without its key")
	}
}
