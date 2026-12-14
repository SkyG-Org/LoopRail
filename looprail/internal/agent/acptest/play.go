package acptest

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	acp "github.com/coder/acp-go-sdk"
)

// Plays is what -play reads: what the fake does with each prompt. TurnFile,
// when set, is a JSON file whose number n fills {turn} in the paths a call
// appends to, read at each call. Each {mcp:NAME} in TurnFile is the value
// session/new gave the variable NAME in the environment of a stdio MCP
// server, so each session reads a file of its own.
type Plays struct {
	TurnFile string `json:"turn_file,omitempty"`
	Plays    []Play `json:"plays"`
}

// Play is what the fake does with a prompt that holds When, the first that
// matches: with Wait, it waits for that file to exist; with Fail, it fails
// with an error, as a harness does, every time; with FailOnce, a prompt that
// does not find that file makes it and fails so; then its tool calls, then
// the message Say, then the context size it reports,
// with the window size Window, twice Context by default, then its reply,
// or with Hang a wait to be cancelled. Hang, or Cancelled alone, ends the turn
// with the stop reason cancelled, and with no usage, or usage all 0 when
// Cancelled is "zero", as a harness answers session/cancel. A prompt no play
// matches gets an empty reply.
type Play struct {
	When      string     `json:"when"`
	Wait      string     `json:"wait,omitempty"`
	Fail      bool       `json:"fail,omitempty"`
	FailOnce  string     `json:"fail_once,omitempty"`
	Calls     []PlayCall `json:"calls,omitempty"`
	Say       string     `json:"say,omitempty"`
	Context   int        `json:"context,omitempty"`
	Window    int        `json:"window,omitempty"`
	Hang      bool       `json:"hang,omitempty"`
	Cancelled string     `json:"cancelled,omitempty"`
	Reply     string     `json:"reply,omitempty"`
}

// PlayCall is one tool call, announced and asked for as Claude Code does,
// with Tool as its title and its tool name and Input as its raw input.
// Allowed, it appends Line and a newline to Append, when set, and completes,
// or fails with Fail as its text when Fail is set; refused, it fails.
type PlayCall struct {
	Tool string `json:"tool"`
	// Kind is the call's ACP kind, other when empty.
	Kind   string         `json:"kind,omitempty"`
	Input  map[string]any `json:"input,omitempty"`
	Append string         `json:"append,omitempty"`
	Line   string         `json:"line,omitempty"`
	Fail   string         `json:"fail,omitempty"`
}

// WritePlays writes p to path for -play.
func WritePlays(t testing.TB, path string, p Plays) {
	t.Helper()
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func (a *agent) playPrompt(ctx context.Context, id acp.SessionId, text string) (acp.PromptResponse, error) {
	b, err := os.ReadFile(a.opt.play)
	if err != nil {
		return acp.PromptResponse{}, err
	}
	var plays Plays
	if err := json.Unmarshal(b, &plays); err != nil {
		return acp.PromptResponse{}, fmt.Errorf("-play: %w", err)
	}
	var play Play
	for _, p := range plays.Plays {
		if strings.Contains(text, p.When) {
			play = p
			break
		}
	}
	if play.Wait != "" {
		if err := waitFile(ctx, play.Wait); err != nil {
			return acp.PromptResponse{}, err
		}
	}
	if play.Fail {
		return acp.PromptResponse{}, &acp.RequestError{Code: -32603, Message: "Internal error: the play fails"}
	}
	if play.FailOnce != "" {
		if _, err := os.Stat(play.FailOnce); errors.Is(err, os.ErrNotExist) {
			if err := os.WriteFile(play.FailOnce, nil, 0o644); err != nil {
				return acp.PromptResponse{}, err
			}
			return acp.PromptResponse{}, &acp.RequestError{Code: -32603, Message: "Internal error: the play fails once"}
		}
	}
	for i, c := range play.Calls {
		if err := a.playCall(ctx, id, fmt.Sprintf("play-%d", i), c, a.mcpExpand(plays.TurnFile)); err != nil {
			return acp.PromptResponse{}, err
		}
	}
	if play.Say != "" {
		if err := a.say(ctx, id, play.Say); err != nil {
			return acp.PromptResponse{}, err
		}
	}
	if play.Context > 0 {
		if err := a.client().SessionUpdate(ctx, acp.SessionNotification{SessionId: id,
			Update: acp.SessionUpdate{UsageUpdate: &acp.SessionUsageUpdate{SessionUpdate: "usage_update", Used: play.Context, Size: cmp.Or(play.Window, 2*play.Context)}}}); err != nil {
			return acp.PromptResponse{}, err
		}
	}
	if play.Hang {
		<-ctx.Done()
	}
	if play.Hang || play.Cancelled != "" {
		resp := acp.PromptResponse{StopReason: acp.StopReasonCancelled}
		if play.Cancelled == "zero" {
			resp.Usage = &acp.Usage{CachedReadTokens: new(0)}
		}
		return resp, nil
	}
	if play.Reply != "" {
		if err := a.say(ctx, id, play.Reply); err != nil {
			return acp.PromptResponse{}, err
		}
	}
	return acp.PromptResponse{StopReason: acp.StopReasonEndTurn, Usage: &acp.Usage{InputTokens: 10, OutputTokens: 5, TotalTokens: 15}}, nil
}

func (a *agent) playCall(ctx context.Context, id acp.SessionId, callID string, c PlayCall, turnFile string) error {
	kind := acp.ToolKind(c.Kind)
	if kind == "" {
		kind = acp.ToolKindOther
	}
	meta := map[string]any{"claudeCode": map[string]any{"toolName": c.Tool}}
	tc := acp.ToolCallId(callID)
	start := acp.StartToolCall(tc, c.Tool, acp.WithStartKind(kind), acp.WithStartStatus(acp.ToolCallStatusPending))
	start.ToolCall.Meta = meta
	if c.Input != nil {
		start.ToolCall.RawInput = c.Input
	}
	if err := a.client().SessionUpdate(ctx, acp.SessionNotification{SessionId: id, Update: start}); err != nil {
		return err
	}
	title := c.Tool
	resp, err := a.client().RequestPermission(ctx, acp.RequestPermissionRequest{
		SessionId: id,
		ToolCall:  acp.ToolCallUpdate{ToolCallId: tc, Title: &title, Kind: &kind, Meta: meta},
		Options: []acp.PermissionOption{
			{OptionId: "allow", Name: "Allow", Kind: acp.PermissionOptionKindAllowOnce},
			{OptionId: "reject", Name: "Reject", Kind: acp.PermissionOptionKindRejectOnce},
		},
	})
	if err != nil {
		return err
	}
	status := acp.ToolCallStatusFailed
	var opts []acp.ToolCallUpdateOpt
	if resp.Outcome.Selected != nil && resp.Outcome.Selected.OptionId == "allow" {
		status = acp.ToolCallStatusCompleted
		if c.Append != "" {
			if err := appendLine(c.Append, c.Line, turnFile); err != nil {
				return err
			}
		}
		if c.Fail != "" {
			status = acp.ToolCallStatusFailed
			opts = append(opts, acp.WithUpdateContent([]acp.ToolCallContent{acp.ToolContent(acp.TextBlock(c.Fail))}))
		}
	}
	opts = append(opts, acp.WithUpdateStatus(status))
	return a.client().SessionUpdate(ctx, acp.SessionNotification{SessionId: id, Update: acp.UpdateToolCall(tc, opts...)})
}

func appendLine(path, line, turnFile string) error {
	if strings.Contains(path, "{turn}") {
		b, err := os.ReadFile(turnFile)
		if err != nil {
			return fmt.Errorf("-play turn file: %w", err)
		}
		var turn struct {
			N int `json:"n"`
		}
		if err := json.Unmarshal(b, &turn); err != nil {
			return fmt.Errorf("-play turn file: %w", err)
		}
		path = strings.ReplaceAll(path, "{turn}", strconv.Itoa(turn.N))
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(line + "\n"); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// mcpVar is a {mcp:NAME} in a TurnFile.
var mcpVar = regexp.MustCompile(`\{mcp:([A-Za-z0-9_]+)\}`)

// mcpExpand fills each {mcp:NAME} of s from the MCP servers' environment.
func (a *agent) mcpExpand(s string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return mcpVar.ReplaceAllStringFunc(s, func(m string) string { return a.mcpEnv[mcpVar.FindStringSubmatch(m)[1]] })
}

// waitFile waits for path to exist, or for ctx.
func waitFile(ctx context.Context, path string) error {
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for {
		if _, err := os.Stat(path); err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
	}
}
