package acptest

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

// Claude is a fake Anthropic Messages API, for the real claude-agent-acp to
// talk to. Each request that offers tools gets the next tool call of the
// script, then a final answer. With Refuse set, every request gets that API
// error instead.
type Claude struct {
	mu     sync.Mutex
	calls  []Call
	Answer string
	// Answers are the final answers of the requests that offer tools and
	// have no call left, in turn, before Answer.
	Answers []string
	// Later are the tool calls of the requests that offer tools once the
	// calls and Answers are used up, in turn, before Answer: what an
	// autonomous turn does after the prompt's turn answered.
	Later  []Call
	Refuse *Refusal
	bodies []string
}

// Refusal is an API error response: its HTTP status, the error type and
// message in its body, and its headers.
type Refusal struct {
	Status    int
	Kind, Msg string
	Header    map[string]string
}

func (r *Refusal) write(w http.ResponseWriter) {
	for k, v := range r.Header {
		w.Header().Set(k, v)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(r.Status)
	json.NewEncoder(w).Encode(map[string]any{"type": "error", "error": map[string]any{"type": r.Kind, "message": r.Msg}})
}

// Call is a tool call the fake model makes: the tool's name and its input
// as JSON.
type Call struct{ Tool, Input string }

func (f *Claude) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	if r.Method != http.MethodPost || r.URL.Path != "/v1/messages" {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	var req struct {
		Tools []json.RawMessage `json:"tools"`
	}
	_ = json.Unmarshal(body, &req)
	f.mu.Lock()
	f.bodies = append(f.bodies, string(body))
	if f.Refuse != nil {
		f.mu.Unlock()
		f.Refuse.write(w)
		return
	}
	var call *Call
	text := "Nothing more."
	// Claude Code's guess of what the user types next offers the tools too,
	// but it is no turn of the model's, so it takes nothing of the script.
	if len(req.Tools) > 0 && !strings.Contains(string(body), suggestionMode) {
		if len(f.calls) > 0 {
			call, f.calls = &f.calls[0], f.calls[1:]
		} else if len(f.Answers) > 0 {
			text, f.Answers = f.Answers[0], f.Answers[1:]
		} else if len(f.Later) > 0 {
			call, f.Later = &f.Later[0], f.Later[1:]
		} else {
			text = f.Answer
		}
	}
	f.mu.Unlock()

	w.Header().Set("Content-Type", "text/event-stream")
	send := func(event string, data map[string]any) {
		data["type"] = event
		b, _ := json.Marshal(data)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, b)
		w.(http.Flusher).Flush()
	}
	usage := map[string]any{"input_tokens": 10, "output_tokens": 5}
	send("message_start", map[string]any{"message": map[string]any{"id": "msg_1", "type": "message", "role": "assistant",
		"model": "claude-sonnet-5-5", "content": []any{}, "stop_reason": nil, "usage": usage}})
	stop := "end_turn"
	if call == nil {
		send("content_block_start", map[string]any{"index": 0, "content_block": map[string]any{"type": "text", "text": ""}})
		send("content_block_delta", map[string]any{"index": 0, "delta": map[string]any{"type": "text_delta", "text": text}})
	} else {
		stop = "tool_use"
		send("content_block_start", map[string]any{"index": 0, "content_block": map[string]any{"type": "tool_use",
			"id": fmt.Sprintf("toolu_%d", len(body)), "name": call.Tool, "input": map[string]any{}}})
		send("content_block_delta", map[string]any{"index": 0, "delta": map[string]any{"type": "input_json_delta", "partial_json": call.Input}})
	}
	send("content_block_stop", map[string]any{"index": 0})
	send("message_delta", map[string]any{"delta": map[string]any{"stop_reason": stop}, "usage": usage})
	send("message_stop", map[string]any{})
}

// suggestionMode marks the request in which Claude Code asks its model what
// the user might type next.
const suggestionMode = "[SUGGESTION MODE:"

// Script sets the tool calls the fake model makes, in turn.
func (f *Claude) Script(calls ...Call) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = calls
}

// Sent is every request body the fake received, one per line.
func (f *Claude) Sent() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.bodies, "\n")
}

// ClaudeACP is the path of claude-agent-acp. It skips the test when it is
// not on PATH, and fails it under CI, which runs the tests in nix develop.
func ClaudeACP(t testing.TB) string {
	t.Helper()
	bin, err := exec.LookPath("claude-agent-acp")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("claude-agent-acp is not on PATH; CI runs the tests in nix develop, which has it")
		}
		t.Skip("claude-agent-acp is not on PATH; run the tests from nix develop")
	}
	return bin
}

// IsolatedEnv is looprail's environment with an empty home, home, and no
// harness's key or setting. pi's Command Code provider finds no cached
// catalog in an empty home, so pi waits for the live one before it answers
// anything, for up to 10s. The catalog is a closed port here, so pi starts
// without the network and that wait is gone.
func IsolatedEnv(home string) []string {
	var env []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if slices.Contains(homeVars, k) || slices.ContainsFunc(harnessPrefixes, func(p string) bool { return strings.HasPrefix(k, p) }) {
			continue
		}
		env = append(env, kv)
	}
	return append(env, "HOME="+home, "XDG_CONFIG_HOME="+filepath.Join(home, ".config"), "COMMANDCODE_MODELS_URL="+ClosedCatalog)
}

// ClosedCatalog is the Command Code catalog IsolatedEnv gives pi: port 0,
// which nothing listens on, so the fetch fails at once.
const ClosedCatalog = "http://127.0.0.1:0/models"

var (
	homeVars        = []string{"HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME", "AGENT_SUBS_DIR", "USE_GLOBAL_SUBSCRIPTIONS"}
	harnessPrefixes = []string{"ANTHROPIC", "CLAUDE", "OPENAI", "CODEX", "GOOSE", "GROK", "XAI", "PI_", "COMMANDCODE", "COMMAND_CODE"}
)

// ClaudeEnv is the environment of a claude-agent-acp that talks to the fake
// API at url, with home as its empty home.
func ClaudeEnv(home, url string) []string {
	return append(IsolatedEnv(home), "IS_SANDBOX=1", "CLAUDE_CONFIG_DIR="+filepath.Join(home, ".claude"),
		"ANTHROPIC_BASE_URL="+url, "CLAUDE_CODE_OAUTH_TOKEN=sk-ant-oat01-dummy", "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1", "CLAUDE_CODE_MAX_RETRIES=0")
}
