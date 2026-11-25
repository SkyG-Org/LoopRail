package harness

import (
	"errors"
	"maps"
	"os"
	"slices"
	"testing"
)

func TestParseClaudeModel(t *testing.T) {
	for _, tt := range []struct {
		model, alias, id string
	}{
		{model: "claude-opus-5-5", alias: "opus", id: "claude-opus-5-5"},
		{model: "opus-5-5", alias: "opus", id: "claude-opus-5-5"},
		{model: "claude-haiku-4-5-20251001", alias: "haiku", id: "claude-haiku-4-5-20251001"},
		{model: "sonnet", alias: "sonnet"},
		{model: "default", alias: "default"},
		{model: "", alias: ""},
	} {
		m, err := ParseClaudeModel(tt.model)
		if err != nil || m.Alias != tt.alias || m.ID != tt.id {
			t.Errorf("%q: %+v, %v; want alias %q, id %q", tt.model, m, err, tt.alias, tt.id)
		}
	}
	var unknown *UnknownFamilyError
	if _, err := ParseClaudeModel("claude-foo-1-0"); !errors.As(err, &unknown) || unknown.Family != "foo" {
		t.Errorf("claude-foo-1-0: %v", err)
	}
}

func TestClaudeModelPin(t *testing.T) {
	m, _ := ParseClaudeModel("opus-5-5")
	if want := map[string]string{"ANTHROPIC_DEFAULT_OPUS_MODEL": "claude-opus-5-5"}; !maps.Equal(m.Env(), want) {
		t.Errorf("env %v, want %v", m.Env(), want)
	}
	if got := m.Text(nil); got != "claude-opus-5-5 (alias opus)" {
		t.Errorf("text %q", got)
	}
	if got := m.Text(map[string]string{"ANTHROPIC_DEFAULT_OPUS_MODEL": "claude-opus-5-1"}); got != "claude-opus-5-1 (alias opus)" {
		t.Errorf("a step's env does not win: %q", got)
	}
	alias, _ := ParseClaudeModel("sonnet")
	if alias.Env() != nil || alias.Text(nil) != "sonnet" {
		t.Errorf("an alias pins nothing: %v, %q", alias.Env(), alias.Text(nil))
	}
	if !IsClaude("claude", nil) || !IsClaude("x", []string{"/bin/claude-agent-acp"}) || IsClaude("claude", []string{"codex-acp"}) || IsClaude("codex", nil) {
		t.Error("IsClaude")
	}
}

func TestStartEnvTurnsClaudesToolIdleTimeoutOff(t *testing.T) {
	t.Setenv(claudeToolIdle, "")
	os.Unsetenv(claudeToolIdle)
	for _, tt := range []struct {
		name    string
		command []string
		env     []string
		want    []string
	}{
		{name: "claude", command: []string{"/nix/bin/claude-agent-acp"}, env: []string{"A=1"}, want: []string{"A=1", claudeToolIdle + "=0"}},
		{name: "a step that sets it", command: []string{"claude-agent-acp"}, env: []string{claudeToolIdle + "=60000"}, want: []string{claudeToolIdle + "=60000"}},
		{name: "another harness", command: []string{"codex-acp"}, env: []string{"A=1"}, want: []string{"A=1"}},
		{name: "another harness with no env", command: []string{"codex-acp"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := claudeEnv(tt.command, tt.env); !slices.Equal(got, tt.want) {
				t.Errorf("claudeEnv(%q, %q) = %q, want %q", tt.command, tt.env, got, tt.want)
			}
		})
	}
	t.Run("claude with no env", func(t *testing.T) {
		got := claudeEnv([]string{"claude-agent-acp"}, nil)
		if want := append(os.Environ(), claudeToolIdle+"=0"); !slices.Equal(got, want) {
			t.Errorf("claudeEnv with no env = %q, want the process's environment and %s=0", got, claudeToolIdle)
		}
	})
}
