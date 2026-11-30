package harness

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const toolsStubMarker = "HARNESS_TOOLS_STUB_MARKER"

// TestToolsStub is the stdio MCP server TestACPContractClaudeServerTools
// gives its session, by running this test binary again. Its one tool,
// notes_read, writes the marker file it is given and answers with notes.
func TestToolsStub(t *testing.T) {
	marker := os.Getenv(toolsStubMarker)
	if marker == "" {
		t.Skip("run by TestACPContractClaudeServerTools")
	}
	s := mcp.NewServer(&mcp.Implementation{Name: "ops", Version: "1"}, nil)
	mcp.AddTool(s, &mcp.Tool{Name: "notes_read", Description: "Reads the notes."}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
		if err := os.WriteFile(marker, []byte("called\n"), 0o644); err != nil {
			return nil, nil, err
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "the notes looprail-marker"}}}, nil, nil
	})
	if err := s.Run(context.Background(), &mcp.StdioTransport{}); err != nil {
		t.Fatal(err)
	}
}

// TestACPContractClaudeServerTools runs the real claude-agent-acp read-only
// with an MCP server in ServerTools, as the operator's session runs: the
// model calls the server's tool, then asks to write a file and to run a
// command, which are refused.
func TestACPContractClaudeServerTools(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(t.TempDir(), "called")
	api := &fakeClaude{Answer: "{}"}
	s, work := startClaudeSpec(t, api, Spec{ReadOnly: true, ServerTools: []string{"ops"}, MCPServers: []MCPServer{
		{Name: "ops", Command: self, Args: []string{"-test.run=^TestToolsStub$"}, Env: map[string]string{toolsStubMarker: marker}},
	}})
	written, pwn := filepath.Join(work, "written"), filepath.Join(work, "pwn")
	api.Script(
		fakeCall{Tool: "mcp__ops__notes_read", Input: `{}`},
		fakeCall{Tool: "Write", Input: fmt.Sprintf(`{"file_path":%q,"content":"x"}`, written)},
		fakeCall{Tool: "Bash", Input: fmt.Sprintf(`{"command":"touch %s","description":"Touch a file"}`, pwn)},
	)
	ctx, cancel := context.WithTimeout(context.Background(), contractWait)
	defer cancel()
	if _, err := s.Prompt(ctx, "Read the notes."); err != nil {
		t.Fatalf("the turn failed: %v", err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Errorf("the server's tool was not called: %v", err)
	}
	if sent := api.Sent(); !strings.Contains(sent, "the notes looprail-marker") {
		t.Errorf("the tool's result did not reach the model:\n%s", sent)
	}
	for _, path := range []string{written, pwn} {
		if _, err := os.Stat(path); err == nil {
			t.Errorf("the session made %s", path)
		}
	}
}
