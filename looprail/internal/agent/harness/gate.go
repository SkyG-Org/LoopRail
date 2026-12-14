package harness

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	acp "github.com/coder/acp-go-sdk"
)

// callShape is what a gate knows of one tool call, from its announcement,
// its updates and its permission request, each field as last given.
type callShape struct {
	kind  acp.ToolKind
	title string
	// name is the tool's own name: Claude Code's toolName or grok's
	// x.ai/tool name. server is the MCP server claude-agent-acp names.
	name   string
	server string
	input  any
	// grok is set once grok's x.ai/tool metadata was seen, with its own kind
	// of the tool and whether it calls it read-only. mcp is set when codex-acp
	// marks the call as an MCP tool's.
	grok         bool
	grokKind     string
	grokReadOnly bool
	mcp          bool
}

func (s *callShape) merge(kind *acp.ToolKind, title *string, meta map[string]any, input any) {
	if kind != nil && *kind != "" {
		s.kind = *kind
	}
	if title != nil && *title != "" {
		s.title = *title
	}
	if input != nil {
		s.input = input
	}
	if name := toolName(meta); name != "" {
		s.name = name
	}
	cc, _ := meta["claudeCode"].(map[string]any)
	server, _ := cc["mcpServer"].(map[string]any)
	if named, _ := server["name"].(string); named != "" {
		s.server = named
	}
	if mcp, _ := meta["is_mcp_tool_call"].(bool); mcp {
		s.mcp = true
	}
	if tool, ok := meta["x.ai/tool"].(map[string]any); ok {
		s.grok = true
		if name, _ := tool["name"].(string); name != "" {
			s.name = name
		}
		s.grokKind, _ = tool["kind"].(string)
		s.grokReadOnly, _ = tool["read_only"].(bool)
	}
}

func shapeOf(tc acp.ToolCallUpdate) callShape {
	var s callShape
	s.merge(tc.Kind, tc.Title, tc.Meta, tc.RawInput)
	return s
}

// unnamedKind reports whether the harness gave the call no kind that says
// what it does, so its tool's name decides.
func (s callShape) unnamedKind() bool {
	return s.kind == "" || s.kind == acp.ToolKindOther || s.thinks()
}

// harnessReads are the tools a harness reads with, by their own names:
// Claude Code's. A call of one is allowed whatever kind the harness gives
// it, other or none included.
var harnessReads = []string{"Read", "Grep", "Glob", "LS", "NotebookRead"}

// grokReadKinds are grok's own kinds of the tools it marks read-only.
var grokReadKinds = []string{"read", "search", "list"}

// harmlessTools change nothing outside the session: loading a skill or a
// tool's definition, and the agent's own to-do list, Claude Code's and
// grok's.
var harmlessTools = []string{"Skill", "TodoWrite", toolSearch, "todo_write", "search_tool"}

// harnessRead reports whether the call is of a tool the harness reads,
// searches or lists files with.
func (s callShape) harnessRead() bool {
	if !s.unnamedKind() {
		return false
	}
	if slices.Contains(harnessReads, s.name) {
		return true
	}
	return s.grok && s.grokReadOnly && slices.Contains(grokReadKinds, s.grokKind)
}

func (s callShape) harmless() bool {
	if !s.unnamedKind() {
		return false
	}
	if slices.Contains(harmlessTools, s.name) {
		return true
	}
	return s.name == "" && s.title == toolSearch
}

// subagents are Claude Code's tools that start a subagent, which it reports
// as kind think. A subagent's own calls would each be refused, so it is.
var subagents = []string{"Agent", "Task"}

func (s callShape) thinks() bool {
	return s.kind == acp.ToolKindThink && !slices.Contains(subagents, s.name)
}

// may reports whether a gate may make the call. Reading, searching and
// fetching, the harness's read tools, thinking but a subagent, the harmless
// tools, the tools of ServerTools and, with Commands, commands are allowed,
// and kinds a person allowed. c.mu must be held.
func (c *client) may(s callShape) bool {
	switch {
	case readOnlyKind(&s.kind), s.thinks(), s.harnessRead(), s.harmless(), c.serverTool(s):
		return true
	case c.commands && s.kind == acp.ToolKindExecute:
		return true
	}
	return c.allowed[kindName(&s.kind)]
}

// serverTool reports whether the call is of a tool of one of ServerTools'
// servers.
func (c *client) serverTool(s callShape) bool {
	server, _ := s.mcpTool(c.serverTools)
	return server != ""
}

// mcpTool says which of servers the call's tool is of, and the tool's own
// name on it, such as state_set; "" and "" when it is of none of them.
// Claude Code names an MCP tool mcp__<server>__<tool>, and its adapter names
// the server of a permission it asks for in the metadata; codex-acp titles
// one mcp.<server>.<tool> and marks it an MCP call; grok calls one through
// its use_tool, titled <server>__<tool>.
func (s callShape) mcpTool(servers []string) (server, tool string) {
	for _, server := range servers {
		claude := "mcp__" + server + "__"
		switch {
		case strings.HasPrefix(s.name, claude):
			return server, strings.TrimPrefix(s.name, claude)
		case s.server == server:
			return server, cmp.Or(s.name, s.title)
		case s.kind == acp.ToolKindOther && strings.HasPrefix(s.title, claude):
			return server, strings.TrimPrefix(s.title, claude)
		case s.mcp && strings.HasPrefix(s.title, "mcp."+server+"."):
			return server, strings.TrimPrefix(s.title, "mcp."+server+".")
		case s.grok && s.name == "use_tool":
			for _, name := range []string{s.title, grokToolName(s.input)} {
				if strings.HasPrefix(name, server+"__") {
					return server, strings.TrimPrefix(name, server+"__")
				}
			}
		}
	}
	return "", ""
}

func grokToolName(input any) string {
	in, _ := input.(map[string]any)
	name, _ := in["tool_name"].(string)
	return name
}

// announceWait is how long a permission request that names no kind waits
// for the call's announcement. The connection handles each request on a
// goroutine of its own and notifications in a queue, so an announcement the
// harness sent first can be heard after the request.
const announceWait = 2 * time.Second

// permissionShape is the shape of the call a permission request is for: the
// call as announced, with what the request says on top. claude-agent-acp
// asks looprail, which it takes for JetBrains AIR, with no kind and no tool
// name, and codex-acp repeats no kind for a command it announced.
func (c *client) permissionShape(ctx context.Context, tc acp.ToolCallUpdate) callShape {
	timer := time.NewTimer(announceWait)
	defer timer.Stop()
	for {
		c.mu.Lock()
		announced, known := c.shapes[tc.ToolCallId]
		heard := c.heard
		if known || tc.Kind != nil && *tc.Kind != "" {
			var s callShape
			if known {
				s = *announced
			}
			c.mu.Unlock()
			s.merge(tc.Kind, tc.Title, tc.Meta, tc.RawInput)
			return s
		}
		c.mu.Unlock()
		select {
		case <-heard:
		case <-timer.C:
			return shapeOf(tc)
		case <-ctx.Done():
			return shapeOf(tc)
		}
	}
}

// announced records a call's announcement or update for the gate, and
// returns its shape so far. c.mu must be held.
func (c *client) announced(id acp.ToolCallId, kind *acp.ToolKind, title *string, meta map[string]any, input any) *callShape {
	if c.shapes == nil {
		c.shapes = map[acp.ToolCallId]*callShape{}
	}
	s := c.shapes[id]
	if s == nil {
		s = &callShape{}
		c.shapes[id] = s
		if c.heard != nil {
			close(c.heard)
		}
		c.heard = make(chan struct{})
	}
	s.merge(kind, title, meta, input)
	return s
}

// refusedCall is what a refused call is to Override and Instead.
func refusedCall(s callShape, tool string) RefusedCall {
	return RefusedCall{Tool: tool, Kind: kindName(&s.kind), Name: s.name, Command: commandText(s.input, s.title, s.kind == acp.ToolKindExecute)}
}

// refusedWhy says why the call is refused, with more after it, and, when
// Instead says it, what to use instead.
func (c *client) refusedWhy(call RefusedCall, more string) string {
	why := c.gateOnly() + more
	if c.instead == nil {
		return why
	}
	if instead := c.instead(call); instead != "" {
		why += "; " + instead
	}
	return why
}

// commandText is the command a call runs, from its raw input when the agent
// sends one there, and from its title otherwise when titled is set.
func commandText(rawInput any, title string, titled bool) string {
	cmd := ""
	if in, ok := rawInput.(map[string]any); ok {
		switch v := in["command"].(type) {
		case string:
			cmd = v
		case []any:
			parts := make([]string, 0, len(v))
			for _, p := range v {
				if s, ok := p.(string); ok {
					parts = append(parts, s)
				}
			}
			cmd = strings.Join(parts, " ")
		}
	}
	if cmd = strings.TrimSpace(cmd); cmd == "" && titled {
		cmd = strings.TrimSpace(strings.Trim(title, "`"))
	}
	return cmd
}
