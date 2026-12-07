package harness

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	acp "github.com/coder/acp-go-sdk"
)

// ClaudeCommand is the argv[0] of the Claude harness.
const ClaudeCommand = "claude-agent-acp"

// claudeToolIdle is the variable of Claude Code's idle timeout on an MCP
// tool call: a call with no response and no progress notification for that
// many milliseconds fails, 30 minutes for a stdio server. 0 turns it off.
// A tool that waits for a person blocks longer, and its server sends
// nothing while it waits.
const claudeToolIdle = "CLAUDE_CODE_MCP_TOOL_IDLE_TIMEOUT"

// claudeEnv is env as it is, unless command starts claude-agent-acp. Then it
// is env, or the process's own environment when env is nil, with
// claudeToolIdle=0 added when it does not set it. Claude Code's limit on a
// whole tool call, MCP_TOOL_TIMEOUT, is almost 28 hours by default, and
// stays as it is.
func claudeEnv(command, env []string) []string {
	if len(command) == 0 || filepath.Base(command[0]) != ClaudeCommand {
		return env
	}
	if env == nil {
		env = os.Environ()
	}
	if slices.ContainsFunc(env, func(kv string) bool { return strings.HasPrefix(kv, claudeToolIdle+"=") }) {
		return env
	}
	return append(slices.Clip(env), claudeToolIdle+"=0")
}

// claudeUnusable are the Claude Code tools that run commands or edit files,
// which a read-only session with no Commands is refused every call of.
var claudeUnusable = []string{"Bash", "BashOutput", "KillShell", "KillBash", "PowerShell", "Edit", "MultiEdit", "Write", "NotebookEdit"}

// claudeSessionMeta is the _meta of session/new: for a claude-agent-acp
// session that is ReadOnly with no Commands, the tools of claudeUnusable as
// claudeCode.options.disallowedTools, so the model is not offered them, and
// nil otherwise.
func claudeSessionMeta(spec Spec) map[string]any {
	if !spec.ReadOnly || spec.Commands || !IsClaude("", spec.Command) {
		return nil
	}
	return map[string]any{"claudeCode": map[string]any{"options": map[string]any{"disallowedTools": slices.Clone(claudeUnusable)}}}
}

// claudeMode is the mode a claude-agent-acp session starts in unless its
// config sets one: default, in which Claude Code asks the client before a
// tool call its rules do not allow. With no mode set, claude-agent-acp starts
// a session in auto, which settles those calls with a check of its own
// instead of asking looprail, so a read-only session's refusals do not reach
// the model.
const claudeMode = "default"

// claudeConfig is the config session/set_config_option sets for spec, given
// the session's options: spec.Config, with mode=claudeMode added for a
// claude-agent-acp session whose config sets no mode, when its mode option
// offers claudeMode and is not on it already.
func claudeConfig(spec Spec, options []acp.SessionConfigOption) map[string]string {
	if !IsClaude("", spec.Command) {
		return spec.Config
	}
	if _, ok := spec.Config["mode"]; ok {
		return spec.Config
	}
	for _, o := range options {
		if o.Select == nil || o.Select.Id != "mode" {
			continue
		}
		if string(o.Select.CurrentValue) == claudeMode || !slices.Contains(optionValues(o.Select), claudeMode) {
			return spec.Config
		}
		config := maps.Clone(spec.Config)
		if config == nil {
			config = map[string]string{}
		}
		config["mode"] = claudeMode
		return config
	}
	return spec.Config
}

// ClaudeFamilies are the model families claude-agent-acp offers an alias for
// whose version Claude Code reads from ANTHROPIC_DEFAULT_<FAMILY>_MODEL.
var ClaudeFamilies = []string{"opus", "sonnet", "haiku"}

// claudeVersioned matches a versioned Claude model id, claude-opus-5-5, and
// its short form, opus-5-5.
var claudeVersioned = regexp.MustCompile(`^(?:claude-)?([a-z]+)-([0-9]+(?:-[0-9]+)*)$`)

// IsClaude reports whether an llm row starts claude-agent-acp: its provider
// is claude and it has no command, or its command starts claude-agent-acp.
func IsClaude(provider string, command []string) bool {
	if len(command) > 0 {
		return filepath.Base(command[0]) == ClaudeCommand
	}
	return provider == "claude"
}

// ClaudeModel is the model of a claude-agent-acp session. Alias is the value
// the session's model option selects. ID, set when the model names a
// version, is the versioned id the alias is pinned to.
type ClaudeModel struct {
	Alias string
	ID    string
}

// UnknownFamilyError is a versioned Claude model id of a family with no
// alias to select.
type UnknownFamilyError struct {
	Model  string
	Family string
}

func (e *UnknownFamilyError) Error() string {
	return fmt.Sprintf("model %s is of the family %s, which claude-agent-acp has no alias for; use one of %s", e.Model, e.Family, strings.Join(ClaudeFamilies, ", "))
}

// ParseClaudeModel reads the model of a claude-agent-acp row. A versioned
// id, claude-<family>-<version> or <family>-<version>, selects its family's
// alias and pins it to claude-<family>-<version>. Any other model is the
// alias itself.
func ParseClaudeModel(model string) (ClaudeModel, error) {
	m := claudeVersioned.FindStringSubmatch(model)
	if m == nil {
		return ClaudeModel{Alias: model}, nil
	}
	if !slices.Contains(ClaudeFamilies, m[1]) {
		return ClaudeModel{}, &UnknownFamilyError{Model: model, Family: m[1]}
	}
	return ClaudeModel{Alias: m[1], ID: "claude-" + m[1] + "-" + m[2]}, nil
}

// EnvName is the variable that pins the alias, or "" for an alias with
// none.
func (m ClaudeModel) EnvName() string {
	if !slices.Contains(ClaudeFamilies, m.Alias) {
		return ""
	}
	return "ANTHROPIC_DEFAULT_" + strings.ToUpper(m.Alias) + "_MODEL"
}

// Env is what the row adds to its harness's environment: the pin, when the
// model names a version.
func (m ClaudeModel) Env() map[string]string {
	if m.ID == "" {
		return nil
	}
	return map[string]string{m.EnvName(): m.ID}
}

// Pinned is the version the session runs on with the step's env on top of
// the row's: the step's pin wins. It is "" when nothing pins the alias.
func (m ClaudeModel) Pinned(env map[string]string) string {
	if name := m.EnvName(); name != "" && env[name] != "" {
		return env[name]
	}
	return m.ID
}

// Text says the model for a person: the pinned version and its alias, or
// the alias alone.
func (m ClaudeModel) Text(env map[string]string) string {
	pinned := m.Pinned(env)
	if pinned == "" {
		return m.Alias
	}
	return pinned + " (alias " + m.Alias + ")"
}
