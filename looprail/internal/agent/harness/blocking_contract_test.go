package harness

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The blocking tool contract tests prove that an MCP tool call may block an
// agent's turn for as long as a person takes to answer, as ask_human's does.
//
// LOOPRAIL_BLOCKING_TOOL_WAIT is how long the tool blocks, as a Go duration:
// blockingWait by default, 65m for the long run. go test's -timeout, 10
// minutes by default, must outlast the block: the long run needs
// -timeout 80m, and a test whose -timeout is too short fails at once, naming
// the one it needs. LOOPRAIL_PAID_TESTS=1 runs the tests that need a
// harness's real model, with the developer's own login.
//
// What each harness caps, as found with claude-agent-acp 0.100.0 (Claude
// Code 2.1.322), codex-acp 2.8.0 (codex 0.171.0) and grok 1.0.77:
//
//   - claude-agent-acp aborts a stdio MCP call that sends no response and no
//     progress notification for 30 minutes, CLAUDE_CODE_MCP_TOOL_IDLE_TIMEOUT,
//     and any call after 1e8 ms, almost 28 hours, MCP_TOOL_TIMEOUT. Start sets
//     CLAUDE_CODE_MCP_TOOL_IDLE_TIMEOUT=0, which turns the first off, unless
//     the step's environment sets it.
//   - Codex fails any call after 300 seconds, its default tool_timeout_sec,
//     which a progress notification does not extend. It is set per server
//     only, and codex-acp gives Codex a server from session/new without it,
//     so Start passes a codex-acp session's servers in CODEX_CONFIG with a
//     tool_timeout_sec of a week, as codexEnv says.
//   - grok fails any call after 6000 seconds, by its own docs; that was not
//     measured. MCP_TOOL_TIMEOUT does not change it, and GROK_CONFIG cannot
//     set mcp_servers, so looprail configures nothing.
//
// What the tool server of task 2.1 must build in: nothing for claude-agent-acp
// and codex-acp. For grok, it answers the call with pending before 6000
// seconds pass, and looprail sends the person's answer as a follow-up prompt
// in the same session. docs/guide/agent-setup.md, "A tool call that waits for a
// person", has the table and each 65-minute run.
const (
	blockingWaitVar  = "LOOPRAIL_BLOCKING_TOOL_WAIT"
	paidTestsVar     = "LOOPRAIL_PAID_TESTS"
	blockingStubWait = "HARNESS_BLOCKING_STUB_WAIT"
	blockingMarker   = "the answer looprail-blocked"
	// blockingWait is longer than the 60 seconds a harness caps an MCP call
	// at when it takes the MCP SDKs' default, with a margin over it. The long
	// run covers the longer caps.
	blockingWait = 75 * time.Second
	// blockingMargin is what a turn may take beyond the tool's block.
	blockingMargin = 5 * time.Minute
	// blockingStart is what starting the harness and ending the turn take
	// at least, beyond the tool's block.
	blockingStart = 2 * time.Minute
)

// TestBlockingToolStub is the stdio MCP server the blocking tool contract
// tests give their session, by running this test binary again. Its one
// tool, wait_for_answer, blocks for HARNESS_BLOCKING_STUB_WAIT, then
// answers with blockingMarker.
func TestBlockingToolStub(t *testing.T) {
	wait := os.Getenv(blockingStubWait)
	if wait == "" {
		t.Skip("run by the TestACPContract*BlockingTool tests")
	}
	d, err := time.ParseDuration(wait)
	if err != nil {
		t.Fatal(err)
	}
	s := mcp.NewServer(&mcp.Implementation{Name: "ask", Version: "1"}, nil)
	mcp.AddTool(s, &mcp.Tool{Name: "wait_for_answer", Description: "Waits for a person's answer and returns it."}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
		select {
		case <-time.After(d):
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: blockingMarker}}}, nil, nil
	})
	if err := s.Run(context.Background(), &mcp.StdioTransport{}); err != nil {
		t.Fatal(err)
	}
}

// blockingDuration is LOOPRAIL_BLOCKING_TOOL_WAIT, or blockingWait. It fails
// the test at once when go test's -timeout, 10 minutes by default, ends
// before the block and blockingStart could: go test would panic part way.
func blockingDuration(t *testing.T) time.Duration {
	t.Helper()
	d := blockingWait
	if v := os.Getenv(blockingWaitVar); v != "" {
		var err error
		if d, err = time.ParseDuration(v); err != nil || d <= 0 {
			t.Fatalf("%s=%q is not a positive Go duration", blockingWaitVar, v)
		}
	}
	if deadline, ok := t.Deadline(); ok && time.Until(deadline) < d+blockingStart {
		t.Fatalf("%s=%s needs a go test -timeout of at least %s; this run's ends in %s",
			blockingWaitVar, d, d+blockingStart, time.Until(deadline).Round(time.Second))
	}
	return d
}

// blockingServer is the MCP server named ask that TestBlockingToolStub
// serves, its tool blocking for wait.
func blockingServer(t *testing.T, wait time.Duration) MCPServer {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return MCPServer{Name: "ask", Command: self, Args: []string{"-test.run=^TestBlockingToolStub$"}, Env: map[string]string{blockingStubWait: wait.String()}}
}

// promptBlocking runs one turn of s that calls the blocking tool and checks
// it ended, with no error, after the tool's block. It returns the turn.
func promptBlocking(t *testing.T, s *Session, wait time.Duration, prompt string) Turn {
	t.Helper()
	t.Logf("the tool blocks for %s", wait)
	ctx, cancel := context.WithTimeout(context.Background(), wait+blockingMargin)
	defer cancel()
	start := time.Now()
	turn, err := s.Prompt(ctx, prompt)
	took := time.Since(start)
	t.Logf("the turn took %s, stop %q, text %q", took.Round(time.Second), turn.Stop, turn.Text)
	if err != nil {
		t.Fatalf("the turn failed after %s: %v", took.Round(time.Second), err)
	}
	if took < wait {
		t.Errorf("the turn ended after %s, before the tool's %s block", took.Round(time.Second), wait)
	}
	return turn
}

// TestACPContractClaudeBlockingTool runs the real claude-agent-acp against
// fakeClaude, whose model calls the blocking tool: the turn must end with
// the tool's answer once it comes.
func TestACPContractClaudeBlockingTool(t *testing.T) {
	t.Parallel()
	wait := blockingDuration(t)
	api := &fakeClaude{Answer: "{}"}
	s, _ := startClaudeSpec(t, api, Spec{MCPServers: []MCPServer{blockingServer(t, wait)}})
	api.Script(fakeCall{Tool: "mcp__ask__wait_for_answer", Input: `{}`})
	turn := promptBlocking(t, s, wait, "Wait for the answer.")
	if sent := api.Sent(); !strings.Contains(sent, blockingMarker) {
		t.Errorf("the tool's answer did not reach the model:\n%s", sent)
	}
	if strings.TrimSpace(turn.Text) != "{}" {
		t.Errorf("last message %q", turn.Text)
	}
}

// blockingPrompt asks a real model to call the blocking tool and to answer
// with what it returned.
const blockingPrompt = "Call the tool wait_for_answer of the MCP server ask exactly once, with no arguments, and wait for it: it takes a long time. " +
	"Do nothing else, and call no other tool. When it returns, answer with exactly the text it returned and nothing else."

// checkPaidBlockingTool runs the built-in recipe of provider, with the
// developer's own login, on a turn whose real model calls the blocking
// tool. It runs only with LOOPRAIL_PAID_TESTS=1, as it spends tokens.
func checkPaidBlockingTool(t *testing.T, provider string) {
	t.Helper()
	command := recipeCommand(t, provider)
	if os.Getenv(paidTestsVar) != "1" {
		t.Skipf("calls %s's real model; set %s=1 to run it", provider, paidTestsVar)
	}
	t.Parallel()
	wait := blockingDuration(t)
	stderr := &syncBuffer{}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	s, err := Start(ctx, Spec{Command: command, Cwd: t.TempDir(), Env: os.Environ(), Stderr: stderr, MCPServers: []MCPServer{blockingServer(t, wait)}})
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
	turn := promptBlocking(t, s, wait, blockingPrompt)
	if !strings.Contains(turn.Text, blockingMarker) {
		t.Errorf("the last message does not hold the tool's answer %q: %q", blockingMarker, turn.Text)
	}
}

func TestACPContractCodexBlockingTool(t *testing.T) { checkPaidBlockingTool(t, "codex") }

func TestACPContractGrokBlockingTool(t *testing.T) { checkPaidBlockingTool(t, "grok") }
