package httpagent

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/openai/openai-go"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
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
// the returned channel, which holds a few.
func fixtureServer(t *testing.T, reply []byte) (*httptest.Server, <-chan captured) {
	t.Helper()
	got := make(chan captured, 4)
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

// received waits for the next request the fixture server got. The server
// records every request, the ones it answers 404 too, so a test that never
// reaches it fails with a message instead of hanging.
func received(t *testing.T, got <-chan captured) captured {
	t.Helper()
	var c captured
	waitfor.WaitFor(t, "the fixture server to get a request", func() bool {
		select {
		case c = <-got:
			return true
		default:
			return false
		}
	})
	return c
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

func keys(m map[string]any) []string {
	return slices.Sorted(maps.Keys(m))
}

// assertRequest checks the request carries what Prompt claims to send and
// nothing else: the method, path, model and messages. The key lists are the
// guard: a field Prompt starts to send, such as stream or max_tokens, shows
// up by name.
func assertRequest(t *testing.T, c captured, model string, want []message) {
	t.Helper()
	if c.method != http.MethodPost || c.path != chatPath {
		t.Errorf("request %s %s, want POST %s", c.method, c.path, chatPath)
	}
	if !strings.HasPrefix(c.contentType, "application/json") {
		t.Errorf("Content-Type %q, want application/json", c.contentType)
	}
	if got := keys(c.body); !slices.Equal(got, []string{"messages", "model"}) {
		t.Errorf("body keys %q, want messages and model", got)
	}
	if c.body["model"] != model {
		t.Errorf("model %v, want %q", c.body["model"], model)
	}
	messages, _ := c.body["messages"].([]any)
	if len(messages) != len(want) {
		t.Fatalf("%d messages, want %d: %v", len(messages), len(want), c.body["messages"])
	}
	for i, w := range want {
		m, _ := messages[i].(map[string]any)
		if got := keys(m); !slices.Equal(got, []string{"content", "role"}) {
			t.Errorf("message %d keys %q, want content and role", i, got)
		}
		if m["role"] != w.Role {
			t.Errorf("message %d role %v, want %q", i, m["role"], w.Role)
		}
		if m["content"] != w.Content {
			t.Errorf("message %d content %q, want %q", i, m["content"], w.Content)
		}
	}
}

var asked = []message{{Role: "user", Content: prompt}}

// TestContractReadsEachFixture reads each recorded or documented reply back for its
// text and usage. Usage counts cached tokens apart from the prompt's others.
func TestContractReadsEachFixture(t *testing.T) {
	keyed := env(map[string]string{"OPENROUTER_API_KEY": "sk-or", "COMMAND_CODE_API_KEY": "sk-cc", "COMPAT_KEY": "sk-test"})
	for _, tc := range []struct {
		fixture, provider, auth, text, err string
		usage                              Usage
	}{
		{fixture: "ollama_reply.json", provider: "ollama", text: "Done.\n{\"verdict\":\"ok\"}", usage: Usage{InputTokens: 26, OutputTokens: 9}},
		{fixture: "ollama_reply_no_details.json", provider: "ollama", text: `{"verdict":"ok"}`, usage: Usage{InputTokens: 40, OutputTokens: 6}},
		{fixture: "openai_compatible_reply.json", provider: "openai-compatible", auth: "Bearer sk-test", text: `{"verdict":"ok"}`, usage: Usage{InputTokens: 26, OutputTokens: 6}},
		{fixture: "openrouter_reply.json", provider: "openrouter", auth: "Bearer sk-or", text: "Checked.\n{\"verdict\":\"ok\"}", usage: Usage{InputTokens: 100, OutputTokens: 14, CachedRead: 20}},
		{fixture: "commandcode_reply.json", provider: "commandcode", auth: "Bearer sk-cc", text: `{"verdict":"ok"}`, usage: Usage{InputTokens: 56, OutputTokens: 7, CachedRead: 8}},
		{fixture: "length_reply.json", provider: "openai-compatible", auth: "Bearer sk-test", text: "Done.\n{\"verdict\":\"o", usage: Usage{InputTokens: 30, OutputTokens: 16}},
		{fixture: "refusal_reply.json", provider: "openai-compatible", auth: "Bearer sk-test", err: "chat completion: the model refused: I can't help with that.", usage: Usage{InputTokens: 30, OutputTokens: 8}},
	} {
		t.Run(tc.fixture, func(t *testing.T) {
			srv, got := fixtureServer(t, fixture(t, tc.fixture))
			spec := Spec{Provider: tc.provider, Model: "m", Endpoint: srv.URL + "/v1", Getenv: keyed}
			switch tc.provider {
			case "ollama":
				spec.Getenv = noEnv(t)
			case "openai-compatible":
				spec.AuthEnv = "COMPAT_KEY"
			}
			turn, err := start(t, spec).Prompt(context.Background(), prompt)
			switch {
			case tc.err == "" && err != nil:
				t.Errorf("Prompt: %v", err)
			case tc.err != "" && (err == nil || err.Error() != tc.err):
				t.Errorf("err %v, want %q", err, tc.err)
			}
			if turn.Text != tc.text {
				t.Errorf("text %q, want %q", turn.Text, tc.text)
			}
			if turn.Usage != tc.usage {
				t.Errorf("usage %+v, want %+v", turn.Usage, tc.usage)
			}
			req := received(t, got)
			assertRequest(t, req, "m", asked)
			if req.auth != tc.auth {
				t.Errorf("Authorization %q, want %q", req.auth, tc.auth)
			}
		})
	}
}

// TestContractSendsTheConversation proves a turn sends the conversation and
// nothing else: the reply goes back as the assistant's content, byte for
// byte, without the fixture's reasoning.
func TestContractSendsTheConversation(t *testing.T) {
	srv, got := fixtureServer(t, fixture(t, "ollama_reply.json"))
	s := start(t, Spec{Provider: "ollama", Model: "qwen2.5:0.5b", Endpoint: srv.URL + "/v1", Getenv: noEnv(t)})
	first := reply(t, s)
	reply(t, s)
	assertRequest(t, received(t, got), "qwen2.5:0.5b", asked)
	assertRequest(t, received(t, got), "qwen2.5:0.5b", []message{{Role: "user", Content: prompt}, {Role: "assistant", Content: first}, {Role: "user", Content: prompt}})
}

func TestEachProviderHasItsDefaults(t *testing.T) {
	want := map[string]backend{
		"ollama":            {BaseURL: "http://127.0.0.1:11434/v1"},
		"openai":            {BaseURL: "https://api.openai.com/v1", AuthEnv: "OPENAI_API_KEY"},
		"openrouter":        {BaseURL: "https://openrouter.ai/api/v1", AuthEnv: "OPENROUTER_API_KEY"},
		"commandcode":       {BaseURL: "https://api.commandcode.ai/provider/v1", AuthEnv: "COMMAND_CODE_API_KEY"},
		"openai-compatible": {},
	}
	if !maps.Equal(backends, want) {
		t.Errorf("backends %+v, want %+v", backends, want)
	}
	served := slices.DeleteFunc(slices.Clone(spec.HTTPProviders), func(p string) bool { return p == spec.ProviderGoinfer })
	slices.Sort(served)
	if got := slices.Sorted(maps.Keys(backends)); !slices.Equal(got, served) {
		t.Errorf("httpagent serves %q, but spec.HTTPProviders without goinfer is %q", got, served)
	}
	for _, p := range served {
		if !Serves(p) {
			t.Errorf("Serves(%q) is false", p)
		}
	}
}

// TestPromptFailsOnABrokenReply proves the contract tests can fail: a server
// off the path, or a reply without choices[0].message, is an error.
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
			received(t, got)
		})
	}
}

// TestAnEmptyReplyIsATurn: a model may answer with no content and no
// refusal, as small ollama models do; the step then asks for its JSON again.
func TestAnEmptyReplyIsATurn(t *testing.T) {
	srv, got := fixtureServer(t, []byte(`{"id":"x","choices":[{"index":0,"message":{"role":"assistant","content":null},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":0}}`))
	s := start(t, Spec{Provider: "ollama", Model: "m", Endpoint: srv.URL + "/v1", Getenv: noEnv(t)})
	turn, err := s.Prompt(context.Background(), prompt)
	if err != nil || turn.Text != "" || turn.Usage != (Usage{InputTokens: 5}) {
		t.Errorf("Prompt gave %+v, %v; want an empty turn", turn, err)
	}
	received(t, got)
}

func TestPromptReportsTheStatus(t *testing.T) {
	srv, got := fixtureServer(t, nil)
	s := start(t, Spec{Provider: "ollama", Model: "m", Endpoint: srv.URL + "/v2", Getenv: noEnv(t)})
	_, err := s.Prompt(context.Background(), prompt)
	received(t, got)
	var status *openai.Error
	if !errors.As(err, &status) || status.StatusCode != http.StatusNotFound {
		t.Fatalf("err %v, want a 404 openai.Error", err)
	}
}
