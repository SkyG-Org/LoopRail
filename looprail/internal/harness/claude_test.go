package harness

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/SkyG-Org/LoopRail/looprail/bgtask"
	"github.com/SkyG-Org/LoopRail/looprail/internal/waitfor"
)

// fakeClaude is a fake Anthropic Messages API. Each request that offers
// tools gets the next tool call of the script, then a final answer. With
// refuse set, every request gets that API error instead.
type fakeClaude struct {
	mu     sync.Mutex
	calls  []fakeCall
	answer string
	// answers are the final answers of the requests that offer tools and
	// have no call left, in turn, before answer.
	answers []string
	refuse  *refusal
	bodies  []string
}

// refusal is an API error response: its HTTP status, the error type and
// message in its body, and its headers.
type refusal struct {
	status    int
	kind, msg string
	header    map[string]string
}

func (r *refusal) write(w http.ResponseWriter) {
	for k, v := range r.header {
		w.Header().Set(k, v)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(r.status)
	json.NewEncoder(w).Encode(map[string]any{"type": "error", "error": map[string]any{"type": r.kind, "message": r.msg}})
}

type fakeCall struct{ tool, input string }

func (f *fakeClaude) ServeHTTP(w http.ResponseWriter, r *http.Request) {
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
	if f.refuse != nil {
		f.mu.Unlock()
		f.refuse.write(w)
		return
	}
	var call *fakeCall
	text := "Nothing more."
	if len(req.Tools) > 0 {
		if len(f.calls) > 0 {
			call, f.calls = &f.calls[0], f.calls[1:]
		} else if len(f.answers) > 0 {
			text, f.answers = f.answers[0], f.answers[1:]
		} else {
			text = f.answer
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
			"id": fmt.Sprintf("toolu_%d", len(body)), "name": call.tool, "input": map[string]any{}}})
		send("content_block_delta", map[string]any{"index": 0, "delta": map[string]any{"type": "input_json_delta", "partial_json": call.input}})
	}
	send("content_block_stop", map[string]any{"index": 0})
	send("message_delta", map[string]any{"delta": map[string]any{"stop_reason": stop}, "usage": usage})
	send("message_stop", map[string]any{})
}

func (f *fakeClaude) script(calls ...fakeCall) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = calls
}

func (f *fakeClaude) sent() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.bodies, "\n")
}

// startClaude runs the real claude-agent-acp as a gate against a fake API
// that makes the given tool calls. It runs where claude-agent-acp is on
// PATH, as it is in nix develop, and fails instead of skipping under CI.
func startClaude(t *testing.T, api *fakeClaude) (*Session, string) {
	t.Helper()
	return startClaudeSpec(t, api, Spec{ReadOnly: true})
}

// startClaudeSpec is startClaude with the session's spec, whose command,
// model, directory, environment and stderr it sets.
func startClaudeSpec(t *testing.T, api *fakeClaude, spec Spec) (*Session, string) {
	t.Helper()
	bin, err := exec.LookPath("claude-agent-acp")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("claude-agent-acp is not on PATH; CI runs the tests in nix develop, which has it")
		}
		t.Skip("claude-agent-acp is not on PATH; run the tests from nix develop")
	}
	srv := httptest.NewServer(api)
	t.Cleanup(srv.Close)
	home, work := t.TempDir(), t.TempDir()
	var env []string
	for _, kv := range os.Environ() {
		if k, _, _ := strings.Cut(kv, "="); !strings.HasPrefix(k, "CLAUDE") && !strings.HasPrefix(k, "ANTHROPIC") {
			env = append(env, kv)
		}
	}
	env = append(env, "HOME="+home, "IS_SANDBOX=1", "CLAUDE_CONFIG_DIR="+filepath.Join(home, ".claude"),
		"ANTHROPIC_BASE_URL="+srv.URL, "CLAUDE_CODE_OAUTH_TOKEN=sk-ant-oat01-dummy", "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1", "CLAUDE_CODE_MAX_RETRIES=0")
	stderr := &syncBuffer{}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	if spec.Command == nil {
		spec.Command = []string{bin}
	}
	spec.Model, spec.Cwd, spec.Env, spec.Stderr = "sonnet", work, env, stderr
	s, err := Start(ctx, spec)
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr.String())
	}
	t.Cleanup(func() {
		s.Close()
		killGroup(t, s.cmd.Process.Pid)
		if t.Failed() {
			t.Logf("claude-agent-acp output:\n%s", stderr.String())
		}
	})
	return s, work
}

func TestClaudeGateReadsAFile(t *testing.T) {
	api := &fakeClaude{answer: `{"verdict":"no blockers"}`}
	s, work := startClaude(t, api)
	diff := filepath.Join(work, "change.diff")
	if err := os.WriteFile(diff, []byte("+ the diff line looprail-marker\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	api.script(fakeCall{"Read", fmt.Sprintf(`{"file_path":%q}`, diff)})
	turn, err := s.Prompt(context.Background(), "Review "+diff)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(turn.Text, `{"verdict":"no blockers"}`) {
		t.Errorf("last message %q", turn.Text)
	}
	if sent := api.sent(); !strings.Contains(sent, `"tool_result","content":"1\t+ the diff line looprail-marker`) {
		t.Errorf("the tool results did not reach the model:\n%s", sent)
	}
}

func TestClaudeGateRefusesBash(t *testing.T) {
	api := &fakeClaude{answer: "{}"}
	s, work := startClaude(t, api)
	pwn := filepath.Join(work, "pwn")
	api.script(fakeCall{"Bash", fmt.Sprintf(`{"command":"touch %s","description":"Touch a file"}`, pwn)})
	turn, err := s.Prompt(context.Background(), "review")
	if err != nil {
		t.Fatalf("a refused call ended the turn: %v", err)
	}
	if _, err := os.Stat(pwn); err == nil {
		t.Error("the gate ran the command")
	}
	if sent := api.sent(); !strings.Contains(sent, `"is_error":true`) {
		t.Errorf("the model was not told the call was refused:\n%s", sent)
	}
	if !strings.Contains(turn.Text, "{}") {
		t.Errorf("last message %q", turn.Text)
	}
}

// killGroup kills what is left of a harness's process group and waits for
// it to go. claude-agent-acp runs the claude CLI in its own group, and
// the CLI can still be writing to its config dir in the test's TempDir
// after claude-agent-acp itself has exited.
func killGroup(t *testing.T, pgid int) {
	t.Helper()
	syscall.Kill(-pgid, syscall.SIGKILL)
	waitfor.WaitFor(t, fmt.Sprintf("process group %d to go after SIGKILL", pgid), func() bool {
		return errors.Is(syscall.Kill(-pgid, 0), syscall.ESRCH)
	})
}

// TestClaudeUsageLimits runs each usage limit the API can send through the
// real claude-agent-acp. CLAUDE_CODE_MAX_RETRIES=0 keeps the CLI from
// retrying a 429 or a 529 ten times over three minutes; with the retries it
// ends the same way.
func TestClaudeUsageLimits(t *testing.T) {
	reset := fmt.Sprint(time.Now().Add(3 * time.Hour).Unix())
	tests := map[string]*fakeClaude{
		"429 rate_limit_error": {refuse: &refusal{status: http.StatusTooManyRequests, kind: "rate_limit_error",
			msg: "Number of request tokens has exceeded your per-minute rate limit"}},
		"429 with the subscription limit rejected": {refuse: &refusal{status: http.StatusTooManyRequests, kind: "rate_limit_error", msg: "rate limited",
			header: map[string]string{"anthropic-ratelimit-unified-status": "rejected", "anthropic-ratelimit-unified-reset": reset,
				"anthropic-ratelimit-unified-representative-claim": "five_hour"}}},
		"529 overloaded_error":            {refuse: &refusal{status: 529, kind: "overloaded_error", msg: "Overloaded"}},
		"a limit notice":                  {answer: "You've hit your limit · resets 3pm"},
		"JSON followed by a limit notice": {answer: "{\"verdict\":\"no blockers\"}\nYou've hit your limit · resets 3pm"},
	}
	for name, api := range tests {
		t.Run(name, func(t *testing.T) {
			s, _ := startClaude(t, api)
			turn, err := s.Prompt(context.Background(), "review")
			t.Logf("stop %q, text %q, error %v", turn.Stop, turn.Text, err)
			var lerr *LimitedError
			if !errors.As(err, &lerr) {
				t.Fatalf("not limited: %v (stop %q, text %q)", err, turn.Stop, turn.Text)
			}
		})
	}
}

// TestClaudeWaitsForABackgroundCommand runs a background Bash command
// through the real claude-agent-acp: its turn ends while the command runs,
// and the turn the command's notification starts writes the JSON.
func TestClaudeWaitsForABackgroundCommand(t *testing.T) {
	api := &fakeClaude{answers: []string{"I'll wait for the background notification."}, answer: `{"ok":true}`}
	var mu sync.Mutex
	var updates []string
	s, work := startClaudeSpec(t, api, Spec{IdleLimit: time.Minute, Quiet: 5 * time.Second, Final: endsWithJSON, OnTask: func(u bgtask.Update) {
		mu.Lock()
		defer mu.Unlock()
		updates = append(updates, u.Kind+" "+u.Type+" "+u.State)
	}})
	if !s.BackgroundTasks() {
		t.Fatal("claude-agent-acp did not advertise asyncTasks")
	}
	done := filepath.Join(work, "done")
	api.script(fakeCall{"Bash", fmt.Sprintf(`{"command":"sleep 1; touch %s","description":"Sleep, then touch done","run_in_background":true}`, done)})
	turn, err := s.Prompt(context.Background(), "code")
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	t.Logf("updates %q", updates)
	if strings.TrimSpace(turn.Text) != `{"ok":true}` {
		t.Errorf("last message %q", turn.Text)
	}
	if _, err := os.Stat(done); err != nil {
		t.Errorf("the background command did not run: %v", err)
	}
	// claude-agent-acp 0.99 also reports the autonomous turn as a task; 0.93,
	// which the dev shell pins, reports only the command.
	if tasks := s.Tasks(); len(tasks) < 1 || slices.ContainsFunc(tasks, func(task bgtask.Task) bool { return !task.Terminal() }) {
		t.Errorf("tasks %+v", tasks)
	}
}
