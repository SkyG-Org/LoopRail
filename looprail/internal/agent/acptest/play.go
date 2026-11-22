package acptest

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	acp "github.com/coder/acp-go-sdk"
)

// Plays is what -play reads: what the fake does with each prompt. TurnFile,
// when set, is a JSON file whose number n fills {turn} in the paths a call
// appends to, read at each call.
type Plays struct {
	TurnFile string `json:"turn_file,omitempty"`
	Plays    []Play `json:"plays"`
}

// Play is what the fake does with a prompt that holds When, the first that
// matches: its tool calls, then the context size it reports, then its reply,
// or with Hang a wait to be cancelled. A prompt no play matches gets an
// empty reply.
type Play struct {
	When    string     `json:"when"`
	Calls   []PlayCall `json:"calls,omitempty"`
	Context int        `json:"context,omitempty"`
	Hang    bool       `json:"hang,omitempty"`
	Reply   string     `json:"reply,omitempty"`
}

// PlayCall is one tool call, announced and asked for as Claude Code does,
// with Tool as its title and its tool name. Allowed, it appends Line and a
// newline to Append, when set, and completes; refused, it fails.
type PlayCall struct {
	Tool string `json:"tool"`
	// Kind is the call's ACP kind, other when empty.
	Kind   string `json:"kind,omitempty"`
	Append string `json:"append,omitempty"`
	Line   string `json:"line,omitempty"`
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
	for i, c := range play.Calls {
		if err := a.playCall(ctx, id, fmt.Sprintf("play-%d", i), c, plays.TurnFile); err != nil {
			return acp.PromptResponse{}, err
		}
	}
	if play.Context > 0 {
		if err := a.client().SessionUpdate(ctx, acp.SessionNotification{SessionId: id,
			Update: acp.SessionUpdate{UsageUpdate: &acp.SessionUsageUpdate{SessionUpdate: "usage_update", Used: play.Context, Size: 2 * play.Context}}}); err != nil {
			return acp.PromptResponse{}, err
		}
	}
	if play.Hang {
		<-ctx.Done()
		return acp.PromptResponse{StopReason: acp.StopReasonCancelled}, nil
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
	if resp.Outcome.Selected != nil && resp.Outcome.Selected.OptionId == "allow" {
		status = acp.ToolCallStatusCompleted
		if c.Append != "" {
			if err := appendLine(c.Append, c.Line, turnFile); err != nil {
				return err
			}
		}
	}
	return a.client().SessionUpdate(ctx, acp.SessionNotification{SessionId: id, Update: acp.UpdateToolCall(tc, acp.WithUpdateStatus(status))})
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
