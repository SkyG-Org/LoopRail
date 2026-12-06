package harness

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	acp "github.com/coder/acp-go-sdk"

	"github.com/SkyG-Org/Looprail/looprail/internal/redact"
	"github.com/SkyG-Org/Looprail/looprail/internal/redact/redacttest"
)

// replayStep is one message a harness sends a read-only session, as it
// sends it: a session update, or the tool call of a permission request and
// whether the gate allows it.
type replayStep struct {
	update     string
	permission string
	allowed    bool
}

const insteadMark = "use the marked tool"

func gateClient(explains bool) *client {
	return &client{readOnly: true, serverTools: []string{"looprail-operator"}, explains: explains, log: io.Discard, heard: make(chan struct{}),
		allowed: map[string]bool{}, permitted: map[acp.ToolCallId]bool{}, banned: map[acp.ToolCallId]bool{},
		instead: func(c RefusedCall) string {
			if c.Kind != string(acp.ToolKindExecute) {
				return ""
			}
			return insteadMark + " for " + c.Command
		}}
}

// replay feeds steps to a read-only session's client, and returns the turn
// they make.
func replay(t *testing.T, c *client, steps []replayStep) Turn {
	t.Helper()
	c.begin("s", func(error) {})
	for i, st := range steps {
		if st.update != "" {
			var u acp.SessionUpdate
			if err := json.Unmarshal([]byte(st.update), &u); err != nil {
				t.Fatalf("step %d: %v", i, err)
			}
			c.update(acp.SessionNotification{SessionId: "s", Update: u})
			continue
		}
		var tc acp.ToolCallUpdate
		if err := json.Unmarshal([]byte(st.permission), &tc); err != nil {
			t.Fatalf("step %d: %v", i, err)
		}
		resp, err := c.RequestPermission(context.Background(), acp.RequestPermissionRequest{SessionId: "s", ToolCall: tc, Options: []acp.PermissionOption{
			{OptionId: "allow", Kind: acp.PermissionOptionKindAllowOnce}, {OptionId: "reject", Kind: acp.PermissionOptionKindRejectOnce},
		}})
		allowed := err == nil && resp.Outcome.Selected != nil && resp.Outcome.Selected.OptionId == "allow"
		if allowed != st.allowed {
			t.Errorf("step %d: permission for %s allowed %v, want %v", i, st.permission, allowed, st.allowed)
		}
	}
	return c.end()
}

func refusedTools(turn Turn) []string {
	var out []string
	for _, r := range turn.Refused {
		out = append(out, r.Tool)
	}
	return out
}

// The shapes below are what each harness sends, as recorded: claude-agent-acp
// 0.100.0 and codex-acp 2.9.0, which take looprail for JetBrains AIR, from
// their renderers, and grok 1.0.77 from its own session records.
func TestAReadOnlySessionMakesEachHarnesssReadCalls(t *testing.T) {
	for _, tc := range []struct {
		name    string
		steps   []replayStep
		refused []string
	}{
		{name: "claude reads outside its folder, greps, globs, loads a skill and keeps a to-do list", steps: []replayStep{
			{update: `{"sessionUpdate":"tool_call","toolCallId":"r","title":"Read /etc/notes.md","kind":"read","status":"pending","rawInput":{"file_path":"/etc/notes.md"},"_meta":{"claudeCode":{"toolName":"Read"}}}`},
			{permission: `{"toolCallId":"r","title":"Read /etc/notes.md","rawInput":{"file_path":"/etc/notes.md"}}`, allowed: true},
			{update: `{"sessionUpdate":"tool_call","toolCallId":"g","title":"grep -n \"needle\" /etc","kind":"search","status":"pending","_meta":{"claudeCode":{"toolName":"Grep"}}}`},
			{permission: `{"toolCallId":"g","title":"grep -n \"needle\" /etc","rawInput":{"pattern":"needle","path":"/etc"}}`, allowed: true},
			{update: `{"sessionUpdate":"tool_call","toolCallId":"f","title":"Find /etc *.md","kind":"search","status":"pending","_meta":{"claudeCode":{"toolName":"Glob"}}}`},
			{permission: `{"toolCallId":"f","title":"Find /etc *.md","rawInput":{"pattern":"*.md","path":"/etc"}}`, allowed: true},
			{update: `{"sessionUpdate":"tool_call","toolCallId":"k","title":"Load skill: review","kind":"other","status":"pending","_meta":{"claudeCode":{"toolName":"Skill"}}}`},
			{permission: `{"toolCallId":"k","title":"Load skill: review","rawInput":{"skill":"review"}}`, allowed: true},
			{update: `{"sessionUpdate":"tool_call","toolCallId":"t","title":"Update TODOs: read","kind":"think","status":"pending","_meta":{"claudeCode":{"toolName":"TodoWrite"}}}`},
			{permission: `{"toolCallId":"t","title":"Update TODOs: read","rawInput":{"todos":[]}}`, allowed: true},
			{update: `{"sessionUpdate":"tool_call","toolCallId":"m","title":"mcp__looprail-operator__fs_read","kind":"other","status":"pending","_meta":{"claudeCode":{"toolName":"mcp__looprail-operator__fs_read"}}}`},
			{permission: `{"toolCallId":"m","title":"mcp__looprail-operator__fs_read","_meta":{"claudeCode":{"mcpServer":{"name":"looprail-operator","source":"config"}}}}`, allowed: true},
		}},
		{name: "claude is refused a command, a subagent and a write", steps: []replayStep{
			{update: `{"sessionUpdate":"tool_call","toolCallId":"b","title":"git log -3","kind":"execute","status":"pending","rawInput":{"command":"git log -3"},"_meta":{"claudeCode":{"toolName":"Bash"}}}`},
			{permission: `{"toolCallId":"b","title":"git log -3","rawInput":{"command":"git log -3","description":"Show commits"}}`},
			{update: `{"sessionUpdate":"tool_call","toolCallId":"a","title":"Explore the code","kind":"think","status":"pending","_meta":{"claudeCode":{"toolName":"Agent"}}}`},
			{permission: `{"toolCallId":"a","title":"Explore the code"}`},
			{update: `{"sessionUpdate":"tool_call","toolCallId":"w","title":"Write /tmp/x","kind":"edit","status":"pending","_meta":{"claudeCode":{"toolName":"Write"}}}`},
			{permission: `{"toolCallId":"w","title":"Write /tmp/x"}`},
		}, refused: []string{`"git log -3"`, `"Explore the code"`, `"Write /tmp/x"`}},
		{name: "codex runs the commands it classes as reads and calls the tool server", steps: []replayStep{
			{update: `{"sessionUpdate":"tool_call","toolCallId":"r","title":"Read file '/etc/notes.md'","kind":"read","status":"in_progress","locations":[{"path":"/etc/notes.md"}]}`},
			{update: `{"sessionUpdate":"tool_call_update","toolCallId":"r","status":"completed"}`},
			{update: `{"sessionUpdate":"tool_call","toolCallId":"s","title":"Search for 'needle' in /etc","kind":"search","status":"in_progress"}`},
			{update: `{"sessionUpdate":"tool_call","toolCallId":"l","title":"List files in '/etc'","kind":"read","status":"in_progress"}`},
			{update: `{"sessionUpdate":"tool_call","toolCallId":"p","title":"Read file '/root/x'","kind":"read","status":"pending"}`},
			{permission: `{"toolCallId":"p","title":"Read file '/root/x'","rawInput":{"command":"cat /root/x","cwd":"/w"}}`, allowed: true},
			{update: `{"sessionUpdate":"tool_call","toolCallId":"m","title":"mcp.looprail-operator.fs_grep","kind":"execute","status":"in_progress","rawInput":{},"_meta":{"is_mcp_tool_call":true}}`},
			{update: `{"sessionUpdate":"tool_call_update","toolCallId":"m","status":"completed"}`},
		}},
		{name: "codex is refused a command it classes as one to run", steps: []replayStep{
			{update: `{"sessionUpdate":"tool_call","toolCallId":"x","title":"git log -3","kind":"execute","status":"in_progress","rawInput":{"command":"git log -3","cwd":"/w"}}`},
			{permission: `{"toolCallId":"y","title":"Search files","kind":"execute","status":"pending","rawInput":{"command":"rg needle; rm -rf /w","cwd":"/w"}}`},
			{update: `{"sessionUpdate":"tool_call","toolCallId":"z","title":"mcp.looprail-operator.fs_grep","kind":"execute","status":"in_progress"}`},
		}, refused: []string{`"git log -3"`, `"Search files"`, `"mcp.looprail-operator.fs_grep"`}},
		{name: "grok reads, greps, lists, plans and calls the tool server", steps: []replayStep{
			{update: `{"sessionUpdate":"tool_call","toolCallId":"r","title":"read_file","rawInput":{"target_file":"/etc/notes.md"},"_meta":{"x.ai/tool":{"version":1,"name":"read_file","kind":"read","namespace":"grok_build","label":"Read","read_only":true}}}`},
			{update: `{"sessionUpdate":"tool_call_update","toolCallId":"r","kind":"read","title":"Read ` + "`/etc/notes.md`" + `","status":"in_progress","_meta":{"x.ai/tool":{"version":1,"name":"read_file","kind":"read","read_only":true}}}`},
			{update: `{"sessionUpdate":"tool_call_update","toolCallId":"r","status":"completed"}`},
			{update: `{"sessionUpdate":"tool_call","toolCallId":"g","title":"grep","rawInput":{"pattern":"needle"},"_meta":{"x.ai/tool":{"version":1,"name":"grep","kind":"search","read_only":true}}}`},
			{permission: `{"toolCallId":"g","title":"grep"}`, allowed: true},
			{update: `{"sessionUpdate":"tool_call","toolCallId":"l","title":"list_dir","rawInput":{"target_directory":"/etc"},"_meta":{"x.ai/tool":{"version":1,"name":"list_dir","kind":"list","read_only":true}}}`},
			{update: `{"sessionUpdate":"tool_call_update","toolCallId":"l","kind":"other","title":"List ` + "`/etc`" + `","status":"in_progress","_meta":{"x.ai/tool":{"version":1,"name":"list_dir","kind":"list","read_only":true}}}`},
			{update: `{"sessionUpdate":"tool_call","toolCallId":"t","title":"todo_write","rawInput":{"todos":[]},"_meta":{"x.ai/tool":{"version":1,"name":"todo_write","kind":"plan","read_only":false}}}`},
			{update: `{"sessionUpdate":"tool_call_update","toolCallId":"t","kind":"think","title":"Updating plan","status":"in_progress"}`},
			{update: `{"sessionUpdate":"tool_call","toolCallId":"u","title":"use_tool","rawInput":{},"_meta":{"x.ai/tool":{"version":1,"name":"use_tool","kind":"use_tool","read_only":false}}}`},
			{update: `{"sessionUpdate":"tool_call_update","toolCallId":"u","kind":"other","title":"looprail-operator__fs_read","rawInput":{"variant":"UseTool","tool_name":"looprail-operator__fs_read","tool_input":{}},"_meta":{"x.ai/tool":{"version":1,"name":"use_tool","kind":"use_tool","read_only":false}}}`},
			{update: `{"sessionUpdate":"tool_call_update","toolCallId":"u","status":"completed"}`},
		}},
		{name: "grok is refused a command and another server's tool", steps: []replayStep{
			{update: `{"sessionUpdate":"tool_call","toolCallId":"x","title":"run_terminal_command","rawInput":{"command":"ps aux","description":"List processes"},"_meta":{"x.ai/tool":{"version":1,"name":"run_terminal_command","kind":"execute","read_only":false}}}`},
			{permission: `{"toolCallId":"x","title":"run_terminal_command"}`},
			{update: `{"sessionUpdate":"tool_call","toolCallId":"u","title":"use_tool","rawInput":{},"_meta":{"x.ai/tool":{"version":1,"name":"use_tool","kind":"use_tool","read_only":false}}}`},
			{update: `{"sessionUpdate":"tool_call_update","toolCallId":"u","kind":"other","title":"other__write","rawInput":{"variant":"UseTool","tool_name":"other__write"}}`},
			{update: `{"sessionUpdate":"tool_call_update","toolCallId":"u","status":"in_progress"}`},
		}, refused: []string{`"run_terminal_command"`, `"other__write"`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			turn := replay(t, gateClient(false), tc.steps)
			if got := refusedTools(turn); !slices.Equal(got, tc.refused) {
				t.Errorf("refused %q, want %q\n%+v", got, tc.refused, turn.Refused)
			}
		})
	}
}

// A refused command says what to use instead, in the refusal the turn lists
// and in the error claude-agent-acp gives its model.
func TestARefusedCommandSaysWhatToUseInstead(t *testing.T) {
	steps := []replayStep{
		{update: `{"sessionUpdate":"tool_call","toolCallId":"b","title":"git log -3","kind":"execute","status":"pending","rawInput":{"command":"git log -3"},"_meta":{"claudeCode":{"toolName":"Bash"}}}`},
		{permission: `{"toolCallId":"b","title":"git log -3","rawInput":{"command":"git log -3"}}`},
		{update: `{"sessionUpdate":"tool_call","toolCallId":"x","title":"Execute ` + "`ps aux`" + `","kind":"execute","status":"in_progress","rawInput":{"variant":"Bash","command":"ps aux"}}`},
	}
	turn := replay(t, gateClient(false), steps)
	if len(turn.Refused) != 2 {
		t.Fatalf("refused %+v", turn.Refused)
	}
	for i, want := range []string{insteadMark + " for git log -3", insteadMark + " for ps aux"} {
		if r := turn.Refused[i]; !strings.Contains(r.Why, "may only read") || !strings.Contains(r.Why, want) {
			t.Errorf("refusal %d says %q, want %q", i, r.Why, want)
		}
	}
	title := "git log -3"
	for _, explains := range []bool{false, true} {
		c := gateClient(explains)
		c.begin("s", func(error) {})
		resp, err := c.RequestPermission(context.Background(), acp.RequestPermissionRequest{
			ToolCall: acp.ToolCallUpdate{ToolCallId: "b", Title: &title, Kind: ptr(acp.ToolKindExecute), RawInput: map[string]any{"command": title}},
			Options:  []acp.PermissionOption{{OptionId: "allow", Kind: acp.PermissionOptionKindAllowOnce}, {OptionId: "reject", Kind: acp.PermissionOptionKindRejectOnce}},
		})
		var rerr *acp.RequestError
		switch {
		case explains && (!errors.As(err, &rerr) || !strings.Contains(rerr.Message, insteadMark+" for git log -3")):
			t.Errorf("claude-agent-acp got %+v, %v, want an error saying what to use instead", resp, err)
		case !explains && (err != nil || resp.Outcome.Selected == nil || resp.Outcome.Selected.OptionId != "reject"):
			t.Errorf("another harness got %+v, %v, want the reject option", resp, err)
		}
	}
}

func ptr[T any](v T) *T { return &v }

// Reading, thinking, loading a skill and the to-do list are never refused,
// so a turn of many of them is never ended by the refusal cap.
func TestHarmlessCallsAreNotCounted(t *testing.T) {
	var steps []replayStep
	for i := range gateRefusals + 3 {
		id := string(rune('a' + i))
		steps = append(steps,
			replayStep{update: `{"sessionUpdate":"tool_call","toolCallId":"k` + id + `","title":"Load skill: x","kind":"other","status":"in_progress","_meta":{"claudeCode":{"toolName":"Skill"}}}`},
			replayStep{update: `{"sessionUpdate":"tool_call","toolCallId":"t` + id + `","title":"Update TODOs","kind":"think","status":"in_progress","_meta":{"claudeCode":{"toolName":"TodoWrite"}}}`},
			replayStep{update: `{"sessionUpdate":"tool_call","toolCallId":"h` + id + `","title":"Thinking","kind":"think","status":"in_progress"}`},
			replayStep{update: `{"sessionUpdate":"tool_call","toolCallId":"r` + id + `","title":"Read","kind":"other","status":"in_progress","_meta":{"claudeCode":{"toolName":"Read"}}}`},
		)
	}
	if turn := replay(t, gateClient(false), steps); len(turn.Refused) != 0 {
		t.Errorf("refused %+v", turn.Refused)
	}
}

func TestPermissionShapeWaitsForTheAnnouncement(t *testing.T) {
	c := gateClient(false)
	c.begin("s", func(error) {})
	title := "Read /etc/notes.md"
	got := make(chan callShape, 1)
	go func() {
		got <- c.permissionShape(context.Background(), acp.ToolCallUpdate{ToolCallId: "r", Title: &title})
	}()
	c.update(acp.SessionNotification{Update: acp.SessionUpdate{ToolCall: &acp.SessionUpdateToolCall{ToolCallId: "r", Title: title, Kind: acp.ToolKindRead,
		Meta: map[string]any{"claudeCode": map[string]any{"toolName": "Read"}}}}})
	select {
	case s := <-got:
		if s.kind != acp.ToolKindRead || s.name != "Read" {
			t.Errorf("shape %+v", s)
		}
	case <-time.After(announceWait + time.Second):
		t.Fatal("the permission's shape never came")
	}
}

func TestClaudeSessionMetaHidesWhatAReadOnlySessionCannotUse(t *testing.T) {
	claude := []string{"/nix/bin/claude-agent-acp"}
	meta := claudeSessionMeta(Spec{Command: claude, ReadOnly: true})
	cc, _ := meta["claudeCode"].(map[string]any)
	options, _ := cc["options"].(map[string]any)
	hidden, _ := options["disallowedTools"].([]string)
	for _, tool := range []string{"Bash", "Edit", "Write", "MultiEdit", "NotebookEdit"} {
		if !slices.Contains(hidden, tool) {
			t.Errorf("%s is offered: %v", tool, meta)
		}
	}
	for _, spec := range []Spec{
		{Command: claude},
		{Command: claude, ReadOnly: true, Commands: true},
		{Command: []string{"codex-acp"}, ReadOnly: true},
		{Command: []string{"grok", "agent", "stdio"}, ReadOnly: true},
	} {
		if meta := claudeSessionMeta(spec); meta != nil {
			t.Errorf("%+v hides %v", spec, meta)
		}
	}
}

func TestReadTextFileRedacts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.txt")
	if err := os.WriteFile(path, []byte(redacttest.Fixture), 0o644); err != nil {
		t.Fatal(err)
	}
	exact := func(s string) string {
		return strings.ReplaceAll(s, redacttest.SecretValue, "[env."+redacttest.SecretName+"]")
	}
	c := &client{redact: func(s string) string { return redact.Text(s, exact) }}
	limit := 3
	for _, req := range []acp.ReadTextFileRequest{{Path: path}, {Path: path, Line: ptr(8), Limit: &limit}} {
		got, err := c.ReadTextFile(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range redacttest.Values {
			if strings.Contains(got.Content, v) {
				t.Errorf("lines from %v hold %q:\n%s", req.Line, v, got.Content)
			}
		}
	}
	if got, _ := c.ReadTextFile(context.Background(), acp.ReadTextFileRequest{Path: path}); !strings.Contains(got.Content, "[env."+redacttest.SecretName+"]") {
		t.Errorf("the run's secret is not named:\n%s", got.Content)
	}
}
