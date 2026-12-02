package install

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// HookMatcher is the PostToolUse matcher of the hook install adds: the
// looprail tools whose answers name a run, a looprail's own tools among
// them.
const HookMatcher = "mcp__looprail__(start_looprail|resume_looprail|cancel_looprail|get_looprail_status|provide_looprail_input|looprail_.+)"

// SettingsFormat merges the hook and the status line into a settings
// file's bytes. command starts looprail, as a shell command line. The status
// line is added only when addLine is set. kept says the file already has a
// status line that does not run looprail, which is left as it is.
type SettingsFormat func(old []byte, command string, addLine bool) (out []byte, kept bool, err error)

// ClaudeSettings is Claude Code's settings.json: a PostToolUse hook that
// runs "<command> hook post-tool-use", and a status line that runs
// "<command> statusline" when the file sets none and addLine is set. Every other key, and
// every other hook, keeps its place and value.
func ClaudeSettings(old []byte, command string, addLine bool) ([]byte, bool, error) {
	top, err := parseObject(old)
	if err != nil {
		return nil, false, err
	}
	hookCmd := command + " hook post-tool-use"
	hooks, err := top.child("hooks")
	if err != nil {
		return nil, false, err
	}
	groups, err := hooks.array("PostToolUse")
	if err != nil {
		return nil, false, err
	}
	groups, changed, err := mergeHook(groups, hookCmd)
	if err != nil {
		return nil, false, err
	}
	if changed {
		hooks = hooks.set("PostToolUse", groups)
		top = top.set("hooks", json.RawMessage(hooks.marshal()))
	}
	kept := false
	switch line, ok := top.get("statusLine"); {
	case !ok || string(line) == "null":
		if !addLine {
			break
		}
		top = top.set("statusLine", map[string]string{"type": "command", "command": command + " statusline"})
		changed = true
	default:
		var sl struct {
			Command string `json:"command"`
		}
		json.Unmarshal(line, &sl)
		kept = !runsStatusline(sl.Command)
	}
	if !changed {
		return old, kept, nil
	}
	var out bytes.Buffer
	if err := json.Indent(&out, top.marshal(), "", "  "); err != nil {
		return nil, false, err
	}
	out.WriteByte('\n')
	return out.Bytes(), kept, nil
}

func runsStatusline(command string) bool {
	return strings.Contains(command, "looprail") && strings.Contains(command, "statusline")
}

func ownHook(command string) bool {
	return strings.Contains(command, "looprail") && strings.HasSuffix(strings.TrimSpace(command), "hook post-tool-use")
}

// mergeHook finds the group that runs looprail's hook and brings its matcher
// and command to the ones wanted, or adds a group when none runs it. A group
// whose matcher differs and that runs other hooks too keeps its matcher, and
// looprail's hook moves to a group of its own.
func mergeHook(groups []json.RawMessage, command string) ([]json.RawMessage, bool, error) {
	for i, raw := range groups {
		group, err := parseObject(raw)
		if err != nil {
			continue
		}
		list, err := group.array("hooks")
		if err != nil {
			continue
		}
		for j, h := range list {
			hook, err := parseObject(h)
			if err != nil {
				continue
			}
			have := hook.decode()
			cmd, _ := have["command"].(string)
			if !ownHook(cmd) {
				continue
			}
			matcher, _ := group.decode()["matcher"].(string)
			if cmd == command && have["type"] == "command" && matcher == HookMatcher {
				return groups, false, nil
			}
			own := json.RawMessage(hook.set("type", "command").set("command", command).marshal())
			if matcher == HookMatcher || len(list) == 1 {
				list[j] = own
				groups[i] = json.RawMessage(group.set("matcher", HookMatcher).set("hooks", list).marshal())
				return groups, true, nil
			}
			list = append(list[:j:j], list[j+1:]...)
			groups[i] = json.RawMessage(group.set("hooks", list).marshal())
			add := object{}.set("matcher", HookMatcher).set("hooks", []json.RawMessage{own})
			return append(groups, json.RawMessage(add.marshal())), true, nil
		}
	}
	add := object{}.set("matcher", HookMatcher).set("hooks", []map[string]string{{"type": "command", "command": command}})
	return append(groups, json.RawMessage(add.marshal())), true, nil
}

func (o object) get(key string) (json.RawMessage, bool) {
	for _, m := range o {
		if m.key == key {
			return m.val, true
		}
	}
	return nil, false
}

// array is the JSON array under key, empty when the key is missing or null.
func (o object) array(key string) ([]json.RawMessage, error) {
	val, ok := o.get(key)
	if !ok || string(val) == "null" {
		return nil, nil
	}
	var out []json.RawMessage
	if err := json.Unmarshal(val, &out); err != nil {
		return nil, fmt.Errorf("%q is not a JSON array", key)
	}
	return out, nil
}

// ShellCommand is a command line that runs args, each quoted for the shell
// when it needs it.
func ShellCommand(args []string) string {
	parts := make([]string, len(args))
	for i, a := range args {
		parts[i] = shellQuote(a)
	}
	return strings.Join(parts, " ")
}

func shellQuote(s string) string {
	if s != "" && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_./=:,+@%") == "" {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
