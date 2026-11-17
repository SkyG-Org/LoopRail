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

	"github.com/openai/openai-go"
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

// fixtureServer answers POST /v1/chat/completions with reply and anything else
// with 404, the way ollama and OpenAI do, and hands each request it gets to
// the returned channel.
func fixtureServer(t *testing.T, reply []byte) (*httptest.Server, <-chan captured) {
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

func noEnv(t *testing.T) func(string) (string, bool) {
	return func(name string) (string, bool) {
		t.Errorf("looked up %s, but the provider takes no key", name)
		return "", false
	}
}

const prompt = "Check the change."

func start(t *testing.T, spec Spec) *Session {
	t.Helper()
	s, err := Start(spec)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func reply(t *testing.T, s *Session) string {
	t.Helper()
	turn, err := s.Prompt(context.Background(), prompt)
	if err != nil {
		t.Fatalf("Prompt: %v", err)
	}
	return turn.Text
}

// assertRequest checks the request carries what Prompt claims to send: the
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
	want := []any{map[string]any{"role": "user", "content": prompt}}
	if !reflect.DeepEqual(c.body["messages"], want) {
		t.Errorf("messages %v, want %v", c.body["messages"], want)
	}
}

func TestOllamaContract(t *testing.T) {
	srv, got := fixtureServer(t, fixture(t, "ollama_reply.json"))
	s := start(t, Spec{Provider: "ollama", Model: "qwen2.5:0.5b", Endpoint: srv.URL + "/v1", Getenv: noEnv(t)})
	if reply := reply(t, s); reply != "Done.\n{\"verdict\":\"ok\"}" {
		t.Errorf("reply %q", reply)
	}
	req := <-got
	assertRequest(t, req, "qwen2.5:0.5b")
	if req.auth != "" {
		t.Errorf("ollama got Authorization %q, want none", req.auth)
	}
}

func TestOllamaDefaultsToTheLocalDaemon(t *testing.T) {
	if b := backends["ollama"]; b != (backend{BaseURL: "http://127.0.0.1:11434/v1"}) {
		t.Errorf("ollama backend %+v", b)
	}
}

func TestOpenAICompatibleContract(t *testing.T) {
	srv, got := fixtureServer(t, fixture(t, "openai_compatible_reply.json"))
	s := start(t, Spec{Provider: "openai-compatible", Model: "gpt-4o-mini", Endpoint: srv.URL + "/v1/", AuthEnv: "COMPAT_KEY", Getenv: env(map[string]string{"COMPAT_KEY": "sk-test"})})
	if reply := reply(t, s); reply != `{"verdict":"ok"}` {
		t.Errorf("reply %q", reply)
	}
	req := <-got
	assertRequest(t, req, "gpt-4o-mini")
	if req.auth != "Bearer sk-test" {
		t.Errorf("Authorization %q, want Bearer sk-test", req.auth)
	}
}

func TestOpenAICompatibleSendsNoBearerWithoutAKey(t *testing.T) {
	srv, got := fixtureServer(t, fixture(t, "openai_compatible_reply.json"))
	reply(t, start(t, Spec{Provider: "openai-compatible", Model: "m", Endpoint: srv.URL + "/v1", Getenv: noEnv(t)}))
	if req := <-got; req.auth != "" {
		t.Errorf("Authorization %q without auth_env, want none", req.auth)
	}
}

// TestPromptFailsOnABrokenReply proves the contract tests can fail: a server
// off the path, or a reply without choices[0].message.content, is an error.
func TestPromptFailsOnABrokenReply(t *testing.T) {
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
			srv, got := fixtureServer(t, reply)
			s := start(t, Spec{Provider: "ollama", Model: "m", Endpoint: srv.URL + tc.endpoint, Getenv: noEnv(t)})
			if turn, err := s.Prompt(context.Background(), prompt); err == nil {
				t.Errorf("Prompt returned %q, want an error", turn.Text)
			}
			<-got
		})
	}
}

func TestPromptReportsTheStatus(t *testing.T) {
	srv, got := fixtureServer(t, nil)
	s := start(t, Spec{Provider: "ollama", Model: "m", Endpoint: srv.URL + "/v2", Getenv: noEnv(t)})
	_, err := s.Prompt(context.Background(), prompt)
	<-got
	var status *openai.Error
	if !errors.As(err, &status) || status.StatusCode != http.StatusNotFound {
		t.Fatalf("err %v, want a 404 openai.Error", err)
	}
}
