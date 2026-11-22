package httpagent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type request struct {
	Path          string
	Authorization string
	Model         string    `json:"model"`
	Messages      []message `json:"messages"`
}

type fakeServer struct {
	*httptest.Server
	mu       sync.Mutex
	requests []request
}

// serve answers each chat completion with replies in turn.
func serve(t *testing.T, replies ...string) *fakeServer {
	t.Helper()
	f := &fakeServer{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req request
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		req.Path, req.Authorization = r.URL.Path, r.Header.Get("Authorization")
		f.mu.Lock()
		n := len(f.requests)
		f.requests = append(f.requests, req)
		f.mu.Unlock()
		if n >= len(replies) {
			http.Error(w, `{"error":{"message":"no more replies"}}`, http.StatusInternalServerError)
			return
		}
		content, _ := json.Marshal(replies[n])
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"id":"c%d","object":"chat.completion","created":1,"model":%q,"choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":%s}}],"usage":{"prompt_tokens":12,"completion_tokens":5,"total_tokens":17,"prompt_tokens_details":{"cached_tokens":2}}}`, n, req.Model, content)
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeServer) got() []request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]request(nil), f.requests...)
}

func env(vars map[string]string) func(string) (string, bool) {
	return func(name string) (string, bool) {
		v, ok := vars[name]
		return v, ok
	}
}

func TestATurnPostsTheModelAndMessages(t *testing.T) {
	f := serve(t, "Done.\n{}")
	s, err := Start(Spec{Provider: "ollama", Model: "qwen3", Endpoint: f.URL + "/v1", Getenv: env(nil)})
	if err != nil {
		t.Fatal(err)
	}
	turn, err := s.Prompt(context.Background(), "Do the brief.")
	if err != nil {
		t.Fatal(err)
	}
	if turn.Text != "Done.\n{}" {
		t.Errorf("text %q", turn.Text)
	}
	if turn.Usage != (Usage{InputTokens: 10, OutputTokens: 5, CachedRead: 2}) {
		t.Errorf("usage %+v", turn.Usage)
	}
	reqs := f.got()
	if len(reqs) != 1 {
		t.Fatalf("%d requests", len(reqs))
	}
	r := reqs[0]
	if r.Path != "/v1/chat/completions" || r.Model != "qwen3" {
		t.Errorf("request %+v", r)
	}
	if len(r.Messages) != 1 || r.Messages[0] != (message{Role: "user", Content: "Do the brief."}) {
		t.Errorf("messages %+v", r.Messages)
	}
}

func TestOllamaSendsNoAuthorization(t *testing.T) {
	f := serve(t, "{}")
	t.Setenv("OPENAI_API_KEY", "sk-should-not-leak")
	s, err := Start(Spec{Provider: "ollama", Model: "qwen3", Endpoint: f.URL})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Prompt(context.Background(), "hi"); err != nil {
		t.Fatal(err)
	}
	if a := f.got()[0].Authorization; a != "" {
		t.Errorf("Authorization %q, want none", a)
	}
}

func TestTheKeyGoesAsABearerToken(t *testing.T) {
	f := serve(t, "{}", "{}")
	for _, spec := range []Spec{
		{Provider: "openrouter", Model: "m", Endpoint: f.URL, Getenv: env(map[string]string{"OPENROUTER_API_KEY": "sk-or"})},
		{Provider: "ollama", Model: "m", Endpoint: f.URL, AuthEnv: "OLLAMA_KEY", Getenv: env(map[string]string{"OLLAMA_KEY": "sk-ol"})},
	} {
		s, err := Start(spec)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Prompt(context.Background(), "hi"); err != nil {
			t.Fatal(err)
		}
	}
	reqs := f.got()
	if reqs[0].Authorization != "Bearer sk-or" || reqs[1].Authorization != "Bearer sk-ol" {
		t.Errorf("Authorization %q, %q", reqs[0].Authorization, reqs[1].Authorization)
	}
}

func TestAMissingKeyFailsTheStartWithItsName(t *testing.T) {
	for _, tc := range []struct {
		spec Spec
		want string
	}{
		{Spec{Provider: "openrouter", Model: "m", Getenv: env(nil)}, "OPENROUTER_API_KEY"},
		{Spec{Provider: "commandcode", Model: "m", Getenv: env(nil)}, "COMMAND_CODE_API_KEY"},
		{Spec{Provider: "openai-compatible", Model: "m", Endpoint: "http://127.0.0.1:1/v1", AuthEnv: "GROQ_API_KEY", Getenv: env(map[string]string{"GROQ_API_KEY": ""})}, "GROQ_API_KEY"},
	} {
		_, err := Start(tc.spec)
		if want := "auth_env " + tc.want + " is not set"; err == nil || err.Error() != want {
			t.Errorf("%s: err %v, want %q", tc.spec.Provider, err, want)
		}
	}
}

// fakeTransport answers every request with reply and records it, so a test
// sees the default host a provider posts to.
type fakeTransport struct {
	reply []byte
	mu    sync.Mutex
	got   []*http.Request
	body  []request
}

func (f *fakeTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	var req request
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		return nil, err
	}
	f.mu.Lock()
	f.got, f.body = append(f.got, r), append(f.body, req)
	f.mu.Unlock()
	return &http.Response{
		StatusCode: http.StatusOK, Status: "200 OK", Request: r,
		Header: http.Header{"Content-Type": {"application/json"}},
		Body:   io.NopCloser(bytes.NewReader(f.reply)),
	}, nil
}

func TestEachProviderPostsToItsHost(t *testing.T) {
	keys := env(map[string]string{"OPENROUTER_API_KEY": "sk-or", "COMMAND_CODE_API_KEY": "sk-cc", "OPENAI_API_KEY": "sk-oa", "CC_KEY": "sk-proxy"})
	for _, tc := range []struct {
		name, fixture, url, auth string
		spec                     Spec
		usage                    Usage
	}{
		{"openrouter", "openrouter_reply.json", "https://openrouter.ai/api/v1/chat/completions", "Bearer sk-or", Spec{Provider: "openrouter", Model: "anthropic/claude-haiku-5-5"}, Usage{InputTokens: 100, OutputTokens: 14, CachedRead: 20}},
		{"commandcode", "commandcode_reply.json", "https://api.commandcode.ai/provider/v1/chat/completions", "Bearer sk-cc", Spec{Provider: "commandcode", Model: "recursive/flint-v1.0:free"}, Usage{InputTokens: 56, OutputTokens: 7, CachedRead: 8}},
		{"openai", "openai_compatible_reply.json", "https://api.openai.com/v1/chat/completions", "Bearer sk-oa", Spec{Provider: "openai", Model: "gpt-4o-mini"}, Usage{InputTokens: 26, OutputTokens: 6}},
		{"commandcode overridden", "commandcode_reply.json", "https://proxy.example/cc/v1/chat/completions", "Bearer sk-proxy", Spec{Provider: "commandcode", Model: "m", Endpoint: "https://proxy.example/cc/v1", AuthEnv: "CC_KEY"}, Usage{InputTokens: 56, OutputTokens: 7, CachedRead: 8}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeTransport{reply: fixture(t, tc.fixture)}
			tc.spec.Getenv, tc.spec.transport = keys, f
			s, err := Start(tc.spec)
			if err != nil {
				t.Fatal(err)
			}
			turn, err := s.Prompt(context.Background(), "hi")
			if err != nil {
				t.Fatal(err)
			}
			if turn.Usage != tc.usage {
				t.Errorf("usage %+v, want %+v", turn.Usage, tc.usage)
			}
			if len(f.got) != 1 {
				t.Fatalf("%d requests", len(f.got))
			}
			r := f.got[0]
			if r.Method != http.MethodPost || r.URL.String() != tc.url {
				t.Errorf("request %s %s, want POST %s", r.Method, r.URL, tc.url)
			}
			if a := r.Header.Get("Authorization"); a != tc.auth {
				t.Errorf("Authorization %q, want %q", a, tc.auth)
			}
			if m := f.body[0].Model; m != tc.spec.Model {
				t.Errorf("model %q, want %q", m, tc.spec.Model)
			}
		})
	}
}

func TestStartChecksTheSpec(t *testing.T) {
	for _, tc := range []struct {
		spec Spec
		want string
	}{
		{Spec{Provider: "openai-compatible", Model: "m"}, "needs an endpoint"},
		{Spec{Provider: "ollama"}, "needs a model"},
		{Spec{Provider: "goinfer", Model: "m"}, "not reached over HTTP"},
	} {
		if _, err := Start(tc.spec); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%+v: err %v, want %q", tc.spec, err, tc.want)
		}
	}
}

func TestTheConversationGrowsAndAFailedTurnLeavesIt(t *testing.T) {
	f := serve(t, "first", "second")
	s, err := Start(Spec{Provider: "ollama", Model: "m", Endpoint: f.URL})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := s.Prompt(ctx, "one"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Prompt(ctx, "two"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Prompt(ctx, "three"); err == nil {
		t.Fatal("the third turn, with no reply left, did not fail")
	}
	want := []message{{"user", "one"}, {"assistant", "first"}, {"user", "two"}}
	reqs := f.got()
	if got := reqs[1].Messages; fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("second request %+v, want %+v", got, want)
	}
	want = append(want, message{"assistant", "second"}, message{"user", "three"})
	if got := reqs[2].Messages; fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("third request %+v, want %+v", got, want)
	}
	if s.Exited() {
		t.Error("a failed turn closed the session")
	}
	if err := s.Close(); err != nil || !s.Exited() {
		t.Fatalf("close: %v, exited %v", err, s.Exited())
	}
	if _, err := s.Prompt(ctx, "four"); err == nil {
		t.Error("a closed session took a prompt")
	}
	if len(f.got()) != 3 {
		t.Error("a closed session sent a request")
	}
}

func TestCheckModelAsksTheProviderForItsModels(t *testing.T) {
	var paths, auths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths, auths = append(paths, r.Method+" "+r.URL.Path), append(auths, r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"object":"list","data":[{"id":"vendor/a","object":"model","created":0,"owned_by":"v"}]}`)
	}))
	t.Cleanup(srv.Close)
	for _, provider := range []string{"openrouter", "commandcode"} {
		paths, auths = nil, nil
		keys := env(map[string]string{"OPENROUTER_API_KEY": "k1", "COMMAND_CODE_API_KEY": "k2"})
		if err := CheckModel(context.Background(), Spec{Provider: provider, Model: "vendor/a", Endpoint: srv.URL + "/v1", Getenv: keys}); err != nil {
			t.Errorf("%s: %v", provider, err)
		}
		err := CheckModel(context.Background(), Spec{Provider: provider, Model: "vendor/b", Endpoint: srv.URL + "/v1", Getenv: keys})
		if err == nil || err.Error() != "provider "+provider+" does not list the model vendor/b" {
			t.Errorf("%s: an unlisted model: %v", provider, err)
		}
		want := map[string]string{"openrouter": "Bearer k1", "commandcode": "Bearer k2"}[provider]
		if fmt.Sprint(paths) != "[GET /v1/models GET /v1/models]" || auths[0] != want {
			t.Errorf("%s: requests %v, auth %v", provider, paths, auths)
		}
	}
	err := CheckModel(context.Background(), Spec{Provider: "commandcode", Model: "vendor/a", Endpoint: srv.URL + "/v1", Getenv: env(nil)})
	if err == nil || err.Error() != "auth_env COMMAND_CODE_API_KEY is not set" || len(paths) != 2 {
		t.Errorf("a missing key fails before any request: %v", err)
	}
}
