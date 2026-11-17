package httpagent

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/SkyG-Org/LoopRail/looprail/internal/looprail"
)

const chatPath = "/v1/chat/completions"

type captured struct {
	method, path, auth, contentType string
	body                            map[string]any
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// fakeServer answers POST /v1/chat/completions with reply and anything else
// with 404, the way ollama and OpenAI do, and hands each request it gets to
// the returned channel.
func fakeServer(t *testing.T, reply []byte) (*httptest.Server, <-chan captured) {
	t.Helper()
	got := make(chan captured, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c := captured{method: r.Method, path: r.URL.Path, auth: r.Header.Get("Authorization"), contentType: r.Header.Get("Content-Type")}
		data, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(data, &c.body); err != nil {
			t.Errorf("request body is not JSON: %v\n%s", err, data)
		}
		got <- c
		if r.Method != http.MethodPost || r.URL.Path != chatPath {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write(reply)
	}))
	t.Cleanup(srv.Close)
	return srv, got
}

func noEnv(t *testing.T) func(string) string {
	return func(name string) string {
		t.Errorf("looked up %s, but the provider takes no key", name)
		return ""
	}
}

func envOf(vars map[string]string) func(string) string {
	return func(name string) string { return vars[name] }
}

var conversation = []Message{
	{Role: "system", Content: "End your reply with one JSON object."},
	{Role: "user", Content: "Check the change."},
}

func chat(t *testing.T, c *Client) string {
	t.Helper()
	reply, err := c.Chat(context.Background(), conversation)
	if err != nil {
		t.Fatalf("Chat: %v", err)
	}
	return reply
}

// assertRequest checks the request carries what Chat claims to send: the
// method, path, model and messages.
func assertRequest(t *testing.T, c captured, model string) {
	t.Helper()
	if c.method != http.MethodPost || c.path != chatPath {
		t.Errorf("request %s %s, want POST %s", c.method, c.path, chatPath)
	}
	if !strings.HasPrefix(c.contentType, "application/json") {
		t.Errorf("Content-Type %q, want application/json", c.contentType)
	}
	if c.body["model"] != model {
		t.Errorf("model %v, want %q", c.body["model"], model)
	}
	var want []any
	for _, m := range conversation {
		want = append(want, map[string]any{"role": m.Role, "content": m.Content})
	}
	if !reflect.DeepEqual(c.body["messages"], want) {
		t.Errorf("messages %v, want %v", c.body["messages"], want)
	}
}

func TestOllamaContract(t *testing.T) {
	srv, got := fakeServer(t, fixture(t, "ollama_reply.json"))
	c, err := New(looprail.LLM{Provider: "ollama", Model: "qwen2.5:0.5b", Endpoint: srv.URL + "/v1"}, noEnv(t))
	if err != nil {
		t.Fatal(err)
	}
	if reply := chat(t, c); reply != "Done.\n{\"verdict\":\"ok\"}" {
		t.Errorf("reply %q", reply)
	}
	req := <-got
	assertRequest(t, req, "qwen2.5:0.5b")
	if req.auth != "" {
		t.Errorf("ollama got Authorization %q, want none", req.auth)
	}
}

func TestOllamaDefaultsToTheLocalDaemon(t *testing.T) {
	c, err := New(looprail.LLM{Provider: "ollama", Model: "m"}, noEnv(t))
	if err != nil {
		t.Fatal(err)
	}
	if c.Endpoint != "http://127.0.0.1:11434/v1" {
		t.Errorf("endpoint %q", c.Endpoint)
	}
}

func TestOpenAICompatibleContract(t *testing.T) {
	srv, got := fakeServer(t, fixture(t, "openai_compatible_reply.json"))
	llm := looprail.LLM{Provider: looprail.EndpointRequired, Model: "gpt-4o-mini", Endpoint: srv.URL + "/v1/", AuthEnv: "COMPAT_KEY"}
	c, err := New(llm, envOf(map[string]string{"COMPAT_KEY": "sk-test"}))
	if err != nil {
		t.Fatal(err)
	}
	if reply := chat(t, c); reply != `{"verdict":"ok"}` {
		t.Errorf("reply %q", reply)
	}
	req := <-got
	assertRequest(t, req, "gpt-4o-mini")
	if req.auth != "Bearer sk-test" {
		t.Errorf("Authorization %q, want Bearer sk-test", req.auth)
	}
}

func TestOpenAICompatibleNeedsAnEndpoint(t *testing.T) {
	_, err := New(looprail.LLM{Provider: looprail.EndpointRequired, Model: "m"}, envOf(nil))
	if err == nil || !strings.Contains(err.Error(), "endpoint") {
		t.Fatalf("err %v, want one about the endpoint", err)
	}
}

func TestAMissingKeyNamesItsVariable(t *testing.T) {
	llm := looprail.LLM{Provider: looprail.EndpointRequired, Model: "m", Endpoint: "http://127.0.0.1:1/v1", AuthEnv: "COMPAT_KEY"}
	_, err := New(llm, envOf(nil))
	if err == nil || !strings.Contains(err.Error(), "COMPAT_KEY") {
		t.Fatalf("err %v, want one naming COMPAT_KEY", err)
	}
}

func TestOpenAICompatibleSendsNoBearerWithoutAKey(t *testing.T) {
	srv, got := fakeServer(t, fixture(t, "openai_compatible_reply.json"))
	c, err := New(looprail.LLM{Provider: looprail.EndpointRequired, Model: "m", Endpoint: srv.URL + "/v1"}, noEnv(t))
	if err != nil {
		t.Fatal(err)
	}
	chat(t, c)
	if req := <-got; req.auth != "" {
		t.Errorf("Authorization %q without auth_env, want none", req.auth)
	}
}

// TestChatFailsOnABrokenReply proves the contract tests can fail: a server
// off the path, or a reply without choices[0].message.content, is an error.
func TestChatFailsOnABrokenReply(t *testing.T) {
	for _, tc := range []struct{ name, endpoint, reply string }{
		{name: "wrong path", endpoint: "/v2"},
		{name: "no choices", endpoint: "/v1", reply: `{"id":"x","choices":[]}`},
		{name: "not JSON", endpoint: "/v1", reply: `<html>gone</html>`},
		{name: "choices of the wrong type", endpoint: "/v1", reply: `{"choices":{"message":"hi"}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reply := []byte(tc.reply)
			if tc.reply == "" {
				reply = fixture(t, "ollama_reply.json")
			}
			srv, got := fakeServer(t, reply)
			c, err := New(looprail.LLM{Provider: "ollama", Model: "m", Endpoint: srv.URL + tc.endpoint}, noEnv(t))
			if err != nil {
				t.Fatal(err)
			}
			if reply, err := c.Chat(context.Background(), conversation); err == nil {
				t.Errorf("Chat returned %q, want an error", reply)
			}
			<-got
		})
	}
}

func TestChatReportsTheStatus(t *testing.T) {
	srv, got := fakeServer(t, nil)
	c, err := New(looprail.LLM{Provider: "ollama", Model: "m", Endpoint: srv.URL + "/v2"}, noEnv(t))
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.Chat(context.Background(), conversation)
	<-got
	var status *StatusError
	if !errors.As(err, &status) || status.Code != http.StatusNotFound {
		t.Fatalf("err %v, want a 404 StatusError", err)
	}
}
