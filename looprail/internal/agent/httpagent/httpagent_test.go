package httpagent

import (
	"context"
	"encoding/json"
	"fmt"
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
	for _, spec := range []Spec{
		{Provider: "openrouter", Model: "m", Getenv: env(nil)},
		{Provider: "openai-compatible", Model: "m", Endpoint: "http://127.0.0.1:1/v1", AuthEnv: "GROQ_API_KEY", Getenv: env(map[string]string{"GROQ_API_KEY": ""})},
	} {
		_, err := Start(spec)
		want := "OPENROUTER_API_KEY"
		if spec.AuthEnv != "" {
			want = spec.AuthEnv
		}
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err %v, want one naming %s", spec.Provider, err, want)
		}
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
