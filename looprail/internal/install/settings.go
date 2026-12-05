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
	hooks, err := top.child("hooks")
	if err != nil {
		return nil, false, err
	}
	groups, err := hooks.array("PostToolUse")
	if err != nil {
		return nil, false, err
	}
	groups, changed, err := mergeHook(groups, command)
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
		kept = !runsStatusline(sl.Command, command)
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

// runsStatusline says whether a status line's command runs looprail's,
// command being how this build starts looprail.
func runsStatusline(line, command string) bool {
	return line == command+" statusline" || strings.Contains(line, "looprail") && strings.Contains(line, "statusline")
}

// ownHook says whether a hook's command, in a group with matcher, runs
// looprail's hook: one that names looprail, the one this build's command
// runs, or any post-tool-use hook in a group with install's own matcher, so
// a binary not named looprail is found again once its path changes.
func ownHook(cmd, matcher, command string) bool {
	hook := strings.HasSuffix(strings.TrimSpace(cmd), "hook post-tool-use")
	return cmd == command+" hook post-tool-use" || hook && (strings.Contains(cmd, "looprail") || matcher == HookMatcher)
}

// settingsPart is the part of a Claude Code settings file install owns: the
// matcher and command of looprail's hook, and whether the status line runs
// looprail's. found is false when it has neither.
func settingsPart(data []byte, command string) (map[string]any, bool, error) {
	top, err := parseObject(data)
	if err != nil {
		return nil, false, err
	}
	hooks, err := top.child("hooks")
	if err != nil {
		return nil, false, err
	}
	groups, err := hooks.array("PostToolUse")
	if err != nil {
		return nil, false, err
	}
	part := map[string]any{"hook": nil, "status_line": false}
	if matcher, cmd, ok := findHook(groups, command); ok {
		part["hook"] = map[string]any{"matcher": matcher, "command": cmd}
	}
	switch line := statusLine(top); {
	case line == nil:
	case runsStatusline(*line, command):
		part["status_line"] = true
	}
	return part, part["hook"] != nil || part["status_line"] == true, nil
}

// settingsWant is the part settingsPart reads that install writes into
// data: its hook, and its status line when data has looprail's, or has none
// and addLine is set.
func settingsWant(data []byte, command string, addLine bool) map[string]any {
	line := addLine
	if top, err := parseObject(data); err == nil {
		if have := statusLine(top); have != nil {
			line = runsStatusline(*have, command)
		}
	}
	return map[string]any{
		"hook":        map[string]any{"matcher": HookMatcher, "command": command + " hook post-tool-use"},
		"status_line": line,
	}
}

// statusLine is the command of the file's status line, nil when it sets
// none.
func statusLine(top object) *string {
	line, ok := top.get("statusLine")
	if !ok || string(line) == "null" {
		return nil
	}
	var sl struct {
		Command string `json:"command"`
	}
	json.Unmarshal(line, &sl)
	return &sl.Command
}

// findHook is the matcher and command of looprail's hook in groups.
func findHook(groups []json.RawMessage, command string) (string, string, bool) {
	for _, raw := range groups {
		group, err := parseObject(raw)
		if err != nil {
			continue
		}
		list, err := group.array("hooks")
		if err != nil {
			continue
		}
		matcher, _ := group.decode()["matcher"].(string)
		for _, h := range list {
			hook, err := parseObject(h)
			if err != nil {
				continue
			}
			cmd, _ := hook.decode()["command"].(string)
			if ownHook(cmd, matcher, command) {
				return matcher, cmd, true
			}
		}
	}
	return "", "", false
}

// mergeHook finds the group that runs looprail's hook and brings its matcher
// and command to the ones wanted, or adds a group when none runs it. A group
// whose matcher differs and that runs other hooks too keeps its matcher, and
// looprail's hook moves to a group of its own.
func mergeHook(groups []json.RawMessage, looprail string) ([]json.RawMessage, bool, error) {
	command := looprail + " hook post-tool-use"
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
			matcher, _ := group.decode()["matcher"].(string)
			if !ownHook(cmd, matcher, looprail) {
				continue
			}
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
