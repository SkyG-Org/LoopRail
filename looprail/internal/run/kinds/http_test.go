package kinds

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/SkyG-Org/LoopRail/looprail/internal/agent/harness"
	"github.com/SkyG-Org/LoopRail/looprail/internal/run/engine"
)

type chatServer struct {
	*httptest.Server
	mu       sync.Mutex
	messages [][]map[string]string
}

// serveChat answers the i-th chat completion with replies[i], and every one
// after the last with the last. Each reply reports 3 prompt tokens, 1 of
// them cached, and 2 completion tokens.
func serveChat(t *testing.T, replies ...string) *chatServer {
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
		n := len(c.messages)
		c.messages = append(c.messages, body.Messages)
		c.mu.Unlock()
		content, _ := json.Marshal(replies[min(n, len(replies)-1)])
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"id":"c","object":"chat.completion","created":1,"model":"qwen3","choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":%s}}],"usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5,"prompt_tokens_details":{"cached_tokens":1}}}`, content)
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
	t.Setenv("COMMAND_CODE_API_KEY", "")
	for _, tc := range []struct{ name, row, want string }{
		{"ollama", fmt.Sprintf(ollamaCoder, c.URL+"/v1") + "auth_env = \"LOOPRAIL_TEST_OLLAMA_KEY\"\n", "ollama: auth_env LOOPRAIL_TEST_OLLAMA_KEY is not set"},
		{"commandcode", strings.Replace(fmt.Sprintf(ollamaCoder, c.URL+"/v1"), `provider = "ollama"`, `provider = "commandcode"`, 1), "commandcode: auth_env COMMAND_CODE_API_KEY is not set"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := runAgents(t, tc.row+namedCode, nil)
			if st := r.st.get("code"); r.code == 0 || st.Status == engine.Passed || !strings.Contains(st.Error, tc.want) {
				t.Fatalf("exit %d, %+v, want an error with %q\n%s", r.code, st, tc.want, r.output)
			}
		})
	}
	if len(c.requests()) != 0 {
		t.Error("a step sent a request without its key")
	}
}

func TestAnOllamaRowTakesNoConfig(t *testing.T) {
	c := serveChat(t, `{"message":"done"}`)
	r := runAgents(t, fmt.Sprintf(ollamaCoder, c.URL+"/v1")+`config = { temp = 0.1, effort = "high" }
`+namedCode, nil)
	want := "provider ollama takes no config, but has effort, temp"
	if st := r.st.get("code"); r.code == 0 || st.Status == engine.Passed || !strings.Contains(st.Error, want) {
		t.Fatalf("exit %d, %+v, want an error with %q\n%s", r.code, st, want, r.output)
	}
	if n := len(c.requests()); n != 0 {
		t.Errorf("a row with config sent %d requests", n)
	}
}

func TestAnHTTPTurnsUsageIsRecorded(t *testing.T) {
	c := serveChat(t, `{"message":"done"}`)
	r := runAgents(t, fmt.Sprintf(ollamaCoder, c.URL+"/v1")+namedCode, nil)
	if st := r.st.get("code"); r.code != 0 || st.Status != engine.Passed {
		t.Fatalf("exit %d, %+v\n%s", r.code, st, r.output)
	}
	b, err := os.ReadFile(filepath.Join(r.runDir, "steps", "code", "1", "usage.json"))
	if err != nil {
		t.Fatal(err)
	}
	var got harness.Usage
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatalf("usage.json: %v\n%s", err, b)
	}
	// The fake reports 3 prompt tokens, 1 of them cached, and 2 completion
	// tokens.
	if want := (harness.Usage{InputTokens: 2, OutputTokens: 2, CachedRead: 1, TotalTokens: 5}); got != want {
		t.Errorf("usage %+v, want %+v", got, want)
	}
}

// failThenPass is the replies of a step whose first try never ends with its
// JSON: the try and its JSON fixes, the summary of its failure, then the
// next try's answer.
func failThenPass() []string {
	return append(slices.Repeat([]string{"not json"}, 1+jsonFixes), "The agent never wrote the JSON.", `{"message":"second try"}`)
}

func TestAnHTTPStepTakesTheRetry(t *testing.T) {
	c := serveChat(t, failThenPass()...)
	r := runAgentsAnswering(t, fmt.Sprintf(ollamaCoder, c.URL+"/v1")+namedCode, nil, "retry|End with the message field.")
	st := r.st.get("code")
	if r.code != 0 || st.Status != engine.Passed || st.Outputs["message"] != "second try" || st.Retry != 1 {
		t.Fatalf("exit %d, %+v\n%s", r.code, st, r.output)
	}
	reqs := c.requests()
	if len(reqs) != len(failThenPass()) {
		t.Fatalf("%d requests, want the try, %d fixes, the summary and the retry", len(reqs), jsonFixes)
	}
	// The run's session keeps every turn: each request before the last adds
	// a user and an assistant message to the conversation.
	last := reqs[len(reqs)-1]
	if len(last) != 2*len(reqs)-1 {
		t.Fatalf("the retry sent %d messages, want the %d turns before it and its own", len(last), len(reqs)-1)
	}
	if last[1]["role"] != "assistant" || last[1]["content"] != "not json" {
		t.Errorf("the retry's conversation does not hold the first reply: %v", last[1])
	}
	if text := last[len(last)-1]["content"]; !strings.Contains(text, failedMarker) || !strings.Contains(text, "A person reviewed the failure and says: End with the message field.") {
		t.Errorf("the retry's prompt:\n%s", text)
	}
}

func TestAnHTTPRowFailsOverToANewSession(t *testing.T) {
	c := serveChat(t, append(slices.Repeat([]string{"not json"}, 1+jsonFixes), `{"message":"second try"}`)...)
	step := strings.Replace(namedCode, `brief = "brief.md"`, "brief = \"brief.md\"\nfailover = \"agent\"", 1)
	r := runAgents(t, fmt.Sprintf(ollamaCoder, c.URL+"/v1")+step, nil)
	st := r.st.get("code")
	if r.code != 0 || st.Status != engine.Passed || st.Outputs["message"] != "second try" || st.Failover == "" {
		t.Fatalf("exit %d, %+v\n%s", r.code, st, r.output)
	}
	reqs := c.requests()
	// A failover asks the old session for no summary.
	if len(reqs) != 1+jsonFixes+1 {
		t.Fatalf("%d requests, want the try, its %d fixes and the failover", len(reqs), jsonFixes)
	}
	last := reqs[len(reqs)-1]
	if len(last) != 1 || !strings.Contains(last[0]["content"], failedMarker) {
		t.Errorf("the failover did not start a new conversation: %v", last)
	}
	if prev := reqs[len(reqs)-2]; strings.Contains(prev[len(prev)-1]["content"], failedMarker) {
		t.Errorf("the failure went to the old session: %v", prev)
	}
}

// commandcodeCoder is ollamaCoder's row on commandcode, posting to endpoint.
func commandcodeCoder(endpoint string) string {
	return strings.Replace(fmt.Sprintf(ollamaCoder, endpoint), `provider = "ollama"`, `provider = "commandcode"`, 1)
}

func refusingChat(t *testing.T, status int, body string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// TestAProviderLimitIsTheLimitedOutcome: Command Code's 403
// upgrade_required and any 429 end the step limited, with the provider's
// message in its error; another refusal is a plain failure.
func TestAProviderLimitIsTheLimitedOutcome(t *testing.T) {
	t.Setenv("COMMAND_CODE_API_KEY", "sk-cc")
	const plan = "You're on the Go plan, which has no API access. Upgrade to GOAT or higher to use the API."
	for _, tc := range []struct {
		name    string
		status  int
		body    string
		want    string
		outcome string
	}{
		{"403 upgrade_required", http.StatusForbidden, `{"error":{"message":"` + plan + `","type":"permission_error","code":"upgrade_required"}}`, "commandcode refused the request: Forbidden: " + plan + " (upgrade_required)", engine.Limited},
		{"429", http.StatusTooManyRequests, `{"error":{"message":"Rate limit exceeded.","type":"rate_limit_error"}}`, "commandcode refused the request: Too Many Requests: Rate limit exceeded. (rate_limit_error)", engine.Limited},
		{"422 cmd_zdr_no_providers", http.StatusUnprocessableEntity, `{"error":{"message":"No zero data retention provider serves this model.","code":"cmd_zdr_no_providers"}}`, "commandcode answered 422 Unprocessable Entity: No zero data retention provider serves this model. (cmd_zdr_no_providers)", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := refusingChat(t, tc.status, tc.body)
			r := runAgents(t, commandcodeCoder(srv.URL+"/v1")+namedCode, nil)
			st := r.st.get("code")
			if st.Status != engine.Failed || st.Outcome != tc.outcome || !strings.Contains(st.Error, tc.want) {
				t.Fatalf("%+v, want a failure with outcome %q and an error with %q\n%s", st, tc.outcome, tc.want, r.output)
			}
			if strings.Contains(st.Error, "POST") {
				t.Errorf("the error dumps the request: %s", st.Error)
			}
		})
	}
}
