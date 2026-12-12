package harness

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/bgtask"
	"github.com/SkyG-Org/Looprail/looprail/internal/agent/acptest"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// fakeClaude is acptest's fake Anthropic Messages API, and fakeCall one
// tool call its model makes.
type (
	fakeClaude = acptest.Claude
	fakeCall   = acptest.Call
)

// startClaude runs the real claude-agent-acp as a gate against a fake API
// that makes the given tool calls. It runs where claude-agent-acp is on
// PATH, as it is in nix develop, and fails instead of skipping under CI.
func startClaude(t *testing.T, api *fakeClaude) (*Session, string) {
	t.Helper()
	return startClaudeSpec(t, api, Spec{ReadOnly: true})
}

// startClaudeSpec is startClaude with the session's spec, whose command,
// model, directory, environment and stderr it sets. A spec whose stderr is
// a *syncBuffer keeps it.
func startClaudeSpec(t *testing.T, api *fakeClaude, spec Spec) (*Session, string) {
	t.Helper()
	bin := acptest.ClaudeACP(t)
	srv := httptest.NewServer(api)
	t.Cleanup(srv.Close)
	home := t.TempDir()
	// Claude Code resolves its working directory, and asks before it reads
	// a path outside it, so a TMPDIR behind a symlink must be resolved too.
	work, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	env := acptest.ClaudeEnv(home, srv.URL)
	stderr, ok := spec.Stderr.(*syncBuffer)
	if !ok {
		stderr = &syncBuffer{}
	}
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
		killGroup(t, s.group.ID())
		if t.Failed() {
			t.Logf("claude-agent-acp output:\n%s", stderr.String())
		}
	})
	return s, work
}

func TestClaudeGateReadsAFile(t *testing.T) {
	api := &fakeClaude{Answer: `{"verdict":"no blockers"}`}
	s, work := startClaude(t, api)
	diff := filepath.Join(work, "change.diff")
	if err := os.WriteFile(diff, []byte("+ the diff line looprail-marker\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	api.Script(fakeCall{Tool: "Read", Input: fmt.Sprintf(`{"file_path":%q}`, diff)})
	turn, err := s.Prompt(context.Background(), "Review "+diff)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(turn.Text, `{"verdict":"no blockers"}`) {
		t.Errorf("last message %q", turn.Text)
	}
	if sent := api.Sent(); !strings.Contains(sent, `"tool_result","content":"1\t+ the diff line looprail-marker`) {
		t.Errorf("the tool results did not reach the model:\n%s", sent)
	}
}

func TestClaudeGateRefusesBash(t *testing.T) {
	api := &fakeClaude{Answer: "{}"}
	s, work := startClaude(t, api)
	pwn := filepath.Join(work, "pwn")
	api.Script(fakeCall{Tool: "Bash", Input: fmt.Sprintf(`{"command":"touch %s","description":"Touch a file"}`, pwn)})
	turn, err := s.Prompt(context.Background(), "review")
	if err != nil {
		t.Fatalf("a refused call ended the turn: %v", err)
	}
	if _, err := os.Stat(pwn); err == nil {
		t.Error("the gate ran the command")
	}
	if sent := api.Sent(); !strings.Contains(sent, `"is_error":true`) {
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
		"429 rate_limit_error": {Refuse: &acptest.Refusal{Status: http.StatusTooManyRequests, Kind: "rate_limit_error",
			Msg: "Number of request tokens has exceeded your per-minute rate limit"}},
		"429 with the subscription limit rejected": {Refuse: &acptest.Refusal{Status: http.StatusTooManyRequests, Kind: "rate_limit_error", Msg: "rate limited",
			Header: map[string]string{"anthropic-ratelimit-unified-status": "rejected", "anthropic-ratelimit-unified-reset": reset,
				"anthropic-ratelimit-unified-representative-claim": "five_hour"}}},
		"529 overloaded_error":            {Refuse: &acptest.Refusal{Status: 529, Kind: "overloaded_error", Msg: "Overloaded"}},
		"a limit notice":                  {Answer: "You've hit your limit · resets 3pm"},
		"JSON followed by a limit notice": {Answer: "{\"verdict\":\"no blockers\"}\nYou've hit your limit · resets 3pm"},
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
	api := &fakeClaude{Answers: []string{"I'll wait for the background notification."}, Answer: `{"ok":true}`}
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
	api.Script(fakeCall{Tool: "Bash", Input: fmt.Sprintf(`{"command":"sleep 1; touch %s","description":"Sleep, then touch done","run_in_background":true}`, done)})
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

// TestClaudeStopsTheAgentsOwnTurn runs the real claude-agent-acp through an
// abandon of a background command and the agent's own turn at once: the
// prompt's turn starts two background commands, one that sleeps a second
// and one that would sleep ten minutes, and answers with its JSON, then the
// turn the first command's notification starts runs a foreground command
// that would sleep ten minutes. At the idle limit, looprail stops the
// second command and that turn as tasks, the harness says it stopped both,
// and both commands are gone. A turn the harness starts for the command's
// stop would run one more such command; if it does, that one is gone too.
func TestClaudeStopsTheAgentsOwnTurn(t *testing.T) {
	stderr := &syncBuffer{}
	api := &fakeClaude{Answers: []string{`Started. {"ok":true}`}, Answer: "Nothing more."}
	s, work := startClaudeSpec(t, api, Spec{IdleLimit: 3 * time.Second, Final: endsWithJSON, Stderr: stderr})
	sleep := func(name, description string, background bool) fakeCall {
		return fakeCall{Tool: "Bash", Input: fmt.Sprintf(`{"command":"echo $$ > %s; exec sleep 600","description":%q,"run_in_background":%v}`,
			filepath.Join(work, name), description, background)}
	}
	api.Script(fakeCall{Tool: "Bash", Input: `{"command":"sleep 1","description":"Sleep a second","run_in_background":true}`},
		sleep("task", "Sleep ten minutes in the background", true))
	api.Later = []fakeCall{sleep("turn", "Sleep ten minutes", false), sleep("stop-turn", "Sleep ten minutes again", false)}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	turn, err := s.Prompt(ctx, "code")
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(turn.Text) != `Started. {"ok":true}` {
		t.Errorf("last message %q", turn.Text)
	}
	if !slices.ContainsFunc(turn.Abandoned, bgtask.Task.Turn) {
		t.Fatalf("the agent's own turn was not abandoned: %+v", turn.Abandoned)
	}
	if !slices.ContainsFunc(turn.Abandoned, func(task bgtask.Task) bool { return task.Label() == "Sleep ten minutes in the background" }) {
		t.Fatalf("the background command was not abandoned: %+v", turn.Abandoned)
	}
	for _, line := range []string{"looprail: abandoned the agent's own turn: stopped\n",
		"looprail: abandoned background task \"Sleep ten minutes in the background\": stopped\n"} {
		if !strings.Contains(stderr.String(), line) {
			t.Errorf("the log has no %q", line)
		}
	}
	for _, name := range []string{"task", "turn", "stop-turn"} {
		b, err := os.ReadFile(filepath.Join(work, name))
		if name == "stop-turn" && os.IsNotExist(err) {
			continue
		}
		if err != nil {
			t.Fatalf("the %s's command did not run: %v", name, err)
		}
		var pid int
		if _, err := fmt.Sscan(string(b), &pid); err != nil {
			t.Fatalf("pid %q: %v", b, err)
		}
		waitfor.WaitFor(t, "the stopped "+name+"'s command to end", func() bool {
			return syscall.Kill(pid, 0) != nil
		})
	}
}
