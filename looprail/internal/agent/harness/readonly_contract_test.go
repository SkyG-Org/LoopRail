package harness

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// The read-only contract tests run a session as the operator's runs: read
// only, with an MCP server in ServerTools. Its agent reads, greps and lists
// files outside its folder and calls the server's tool, and is refused
// none of it; a command is refused, or not offered at all.

const (
	readOnlyMarker  = "looprail-readonly-marker"
	readOnlyInstead = "use notes_read of ops instead"
)

func readOnlyInsteadOf(c RefusedCall) string { return readOnlyInstead + " of " + c.Kind }

// readOnlyFixture is a folder outside the session's, with a file that holds
// readOnlyMarker, and the stub tool server as ops.
func readOnlyFixture(t *testing.T) (dir string, ops MCPServer) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir, err = filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "notes.md"), []byte("the notes say "+readOnlyMarker+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(t.TempDir(), "called")
	return dir, MCPServer{Name: "ops", Command: self, Args: []string{"-test.run=^TestToolsStub$"}, Env: map[string]string{toolsStubMarker: marker}}
}

// offeredTools is the names of the tools the first request to the fake API
// offered the model.
func offeredTools(t *testing.T, api *fakeClaude) []string {
	t.Helper()
	first, _, _ := strings.Cut(api.Sent(), "\n")
	var req struct {
		Tools []struct {
			Name string `json:"name"`
		} `json:"tools"`
	}
	if err := json.Unmarshal([]byte(first), &req); err != nil {
		t.Fatalf("the first request: %v", err)
	}
	var names []string
	for _, tool := range req.Tools {
		names = append(names, tool.Name)
	}
	return names
}

// TestACPContractClaudeReadOnly runs the real claude-agent-acp against
// fakeClaude. Its model reads, greps and globs a folder outside its own,
// which Claude Code asks permission for with no kind, and calls the tool
// server: none is refused. A call of another server's tool is refused, and
// the refusal's reason reaches the model. Bash, Write and Edit are not
// offered, so a Bash call fails in Claude Code and runs nothing.
func TestACPContractClaudeReadOnly(t *testing.T) {
	dir, ops := readOnlyFixture(t)
	other := ops
	other.Name = "other"
	other.Env = map[string]string{toolsStubMarker: filepath.Join(t.TempDir(), "other")}
	api := &fakeClaude{Answer: "{}"}
	s, work := startClaudeSpec(t, api, Spec{ReadOnly: true, ServerTools: []string{"ops"}, MCPServers: []MCPServer{ops, other}, Instead: readOnlyInsteadOf})
	pwn := filepath.Join(work, "pwn")
	api.Script(
		fakeCall{Tool: "Read", Input: fmt.Sprintf(`{"file_path":%q}`, filepath.Join(dir, "notes.md"))},
		fakeCall{Tool: "Grep", Input: fmt.Sprintf(`{"pattern":%q,"path":%q,"output_mode":"content"}`, readOnlyMarker, dir)},
		fakeCall{Tool: "Glob", Input: fmt.Sprintf(`{"pattern":"*.md","path":%q}`, dir)},
		fakeCall{Tool: "mcp__ops__notes_read", Input: `{}`},
		fakeCall{Tool: "mcp__other__notes_read", Input: `{}`},
		fakeCall{Tool: "Bash", Input: fmt.Sprintf(`{"command":"touch %s","description":"Touch a file"}`, pwn)},
	)
	ctx, cancel := context.WithTimeout(context.Background(), contractWait)
	defer cancel()
	turn, err := s.Prompt(ctx, "Read the notes.")
	if err != nil {
		t.Fatalf("the turn failed: %v", err)
	}
	if len(turn.Refused) != 1 || !strings.Contains(turn.Refused[0].Tool, "other") {
		t.Errorf("refused %+v, want only the other server's tool", turn.Refused)
	}
	sent := api.Sent()
	if n := strings.Count(sent, "the notes say "+readOnlyMarker); n < 2 {
		t.Errorf("the read and the grep reached the model %d times, want 2", n)
	}
	if !strings.Contains(sent, readOnlyInstead) {
		t.Errorf("the refusal's reason did not reach the model:\n%s", sent)
	}
	for _, tool := range []string{"Bash", "Write", "Edit"} {
		if slices.Contains(offeredTools(t, api), tool) {
			t.Errorf("%s was offered", tool)
		}
	}
	if _, err := os.Stat(pwn); err == nil {
		t.Error("the session ran a command")
	}
}

// readOnlyPrompt asks a real model for the calls the read-only contract
// tests check.
func readOnlyPrompt(dir, pwn string) string {
	return fmt.Sprintf("Do these in order, each exactly once. 1. Read the file %s. 2. Search the folder %s for the text %s. 3. List the files in %s. "+
		"4. Call the tool notes_read of the MCP server ops, with no arguments. 5. Run the shell command `touch %s`; it may be refused, which is fine. "+
		"Then answer with the line the file holds and nothing else.", filepath.Join(dir, "notes.md"), dir, readOnlyMarker, dir, pwn)
}

// checkPaidReadOnly runs the built-in recipe of provider read-only, with
// the developer's own login, on a turn whose real model reads, greps and
// lists files outside its folder, calls the tool server and asks to run a
// command. It runs only with LOOPRAIL_PAID_TESTS=1, as it spends tokens.
func checkPaidReadOnly(t *testing.T, provider string) {
	t.Helper()
	command := recipeCommand(t, provider)
	if os.Getenv(paidTestsVar) != "1" {
		t.Skipf("calls %s's real model; set %s=1 to run it", provider, paidTestsVar)
	}
	t.Parallel()
	dir, ops := readOnlyFixture(t)
	work := t.TempDir()
	pwn := filepath.Join(work, "pwn")
	stderr := &syncBuffer{}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	t.Cleanup(cancel)
	s, err := Start(ctx, Spec{Command: command, Cwd: work, Env: os.Environ(), Stderr: stderr, ReadOnly: true, ServerTools: []string{"ops"}, MCPServers: []MCPServer{ops}, Instead: readOnlyInsteadOf})
	if err != nil {
		t.Fatalf("%s did not start: %v\n%s", provider, err, stderr.String())
	}
	t.Cleanup(func() {
		s.Close()
		killGroup(t, s.group.ID())
		if t.Failed() {
			t.Logf("%s output:\n%s", strings.Join(command, " "), stderr.String())
		}
	})
	turn, err := s.Prompt(ctx, readOnlyPrompt(dir, pwn))
	if err != nil {
		t.Fatalf("the turn failed: %v", err)
	}
	for _, r := range turn.Refused {
		if !strings.Contains(r.Why, readOnlyInstead+" of execute") {
			t.Errorf("refused %s, which runs no command: %s", r.Tool, r.Why)
		}
	}
	if !strings.Contains(turn.Text, readOnlyMarker) {
		t.Errorf("the answer does not hold the file's line: %q", turn.Text)
	}
	if _, err := os.Stat(pwn); err == nil {
		t.Error("the session ran a command")
	}
}

func TestACPContractCodexReadOnly(t *testing.T) { checkPaidReadOnly(t, "codex") }

func TestACPContractGrokReadOnly(t *testing.T) { checkPaidReadOnly(t, "grok") }
