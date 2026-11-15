package harness

import (
	"fmt"
	"strings"
	"unicode/utf8"

	acp "github.com/coder/acp-go-sdk"
)

// Change is what one finished tool call did: the lines its diffs added and
// removed and the files they changed, for a call of kind read the files it
// read, and for a call of kind execute the command it ran.
type Change struct {
	Added, Removed int
	Edited         []string
	Read           []string
	Commands       []string
}

// toolCall is what the session heard of a tool call so far: an update
// replaces only the fields it holds.
type toolCall struct {
	title     string
	kind      acp.ToolKind
	content   []acp.ToolCallContent
	locations []acp.ToolCallLocation
	rawInput  any
}

// toolEvent is what one session update says about a tool call: that it
// started, or that it ended, with what it did and the start of each file
// it wrote or read.
type toolEvent struct {
	started, ended, failed bool
	title                  string
	change                 Change
	files                  []string
}

// fileExcerpt caps how much of a file a tool call wrote or read a live
// line carries.
const fileExcerpt = 3000

// toolEvent records a tool call's announcement or update. A call ends once,
// when its status turns completed or failed; a failed call changed and read
// nothing, though a command it ran still counts.
func (c *client) toolEvent(u acp.SessionUpdate) toolEvent {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.calls == nil {
		c.calls = map[acp.ToolCallId]*toolCall{}
	}
	var id acp.ToolCallId
	var title *string
	var kind *acp.ToolKind
	var content []acp.ToolCallContent
	var locations []acp.ToolCallLocation
	var status *acp.ToolCallStatus
	var rawInput any
	switch {
	case u.ToolCall != nil:
		tc := u.ToolCall
		id, title, kind, content, locations, status, rawInput = tc.ToolCallId, &tc.Title, &tc.Kind, tc.Content, tc.Locations, &tc.Status, tc.RawInput
	case u.ToolCallUpdate != nil:
		tc := u.ToolCallUpdate
		id, title, kind, content, locations, status, rawInput = tc.ToolCallId, tc.Title, tc.Kind, tc.Content, tc.Locations, tc.Status, tc.RawInput
	default:
		return toolEvent{}
	}
	tc := c.calls[id]
	terminal := status != nil && (*status == acp.ToolCallStatusCompleted || *status == acp.ToolCallStatusFailed)
	if tc == nil && u.ToolCallUpdate != nil && terminal {
		// The call already ended: a repeated end says nothing new.
		return toolEvent{}
	}
	e := toolEvent{started: tc == nil}
	if tc == nil {
		tc = &toolCall{}
		c.calls[id] = tc
	}
	if title != nil && *title != "" {
		tc.title = *title
	}
	if kind != nil && *kind != "" {
		tc.kind = *kind
	}
	if content != nil {
		tc.content = content
	}
	if locations != nil {
		tc.locations = locations
	}
	if rawInput != nil {
		tc.rawInput = rawInput
	}
	e.title = tc.title
	if e.title == "" {
		e.title = "tool call " + string(id)
	}
	if !terminal {
		return e
	}
	delete(c.calls, id)
	e.ended, e.failed = true, *status == acp.ToolCallStatusFailed
	if e.failed {
		e.change.Commands = tc.commands()
	} else {
		e.change, e.files = tc.change(), tc.files()
	}
	return e
}

// counts reports whether the call ended having changed or read files or run
// a command.
func (e toolEvent) counts() bool { return e.ended && !e.change.empty() }

// line is how a live view shows the event: the call as it starts, and as
// it ends with what it changed.
func (e toolEvent) line() string {
	switch {
	case e.failed:
		return "failed: " + e.title
	case e.ended:
		if e.change.Added > 0 || e.change.Removed > 0 {
			return fmt.Sprintf("done: %s (+%d -%d)", e.title, e.change.Added, e.change.Removed)
		}
		return "done: " + e.title
	case e.started:
		return "call: " + e.title
	}
	return ""
}

func (tc *toolCall) change() Change {
	var ch Change
	for _, ct := range tc.content {
		if d := ct.Diff; d != nil {
			old := ""
			if d.OldText != nil {
				old = *d.OldText
			}
			added, removed := lineDiff(old, d.NewText)
			ch.Added += added
			ch.Removed += removed
			if d.Path != "" {
				ch.Edited = append(ch.Edited, d.Path)
			}
		}
	}
	if tc.kind == acp.ToolKindRead {
		for _, l := range tc.locations {
			if l.Path != "" {
				ch.Read = append(ch.Read, l.Path)
			}
		}
	}
	ch.Commands = tc.commands()
	return ch
}

// commands is the command an execute call ran, from its raw input when the
// agent sends one there and from its title otherwise.
func (tc *toolCall) commands() []string {
	if tc.kind != acp.ToolKindExecute {
		return nil
	}
	cmd := ""
	if in, ok := tc.rawInput.(map[string]any); ok {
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
	if cmd = strings.TrimSpace(cmd); cmd == "" {
		cmd = strings.TrimSpace(strings.Trim(tc.title, "`"))
	}
	if cmd == "" {
		return nil
	}
	return []string{cmd}
}

// files is the path and start of each file the call wrote, and of the
// text a read returned: "path" on the first line, the text after it.
func (tc *toolCall) files() []string {
	var out []string
	for _, ct := range tc.content {
		switch {
		case ct.Diff != nil:
			out = append(out, ct.Diff.Path+"\n"+excerpt(ct.Diff.NewText))
		case ct.Content != nil && ct.Content.Content.Text != nil && tc.kind == acp.ToolKindRead:
			path := tc.title
			if len(tc.locations) > 0 && tc.locations[0].Path != "" {
				path = tc.locations[0].Path
			}
			out = append(out, path+"\n"+excerpt(ct.Content.Content.Text.Text))
		}
	}
	return out
}

func excerpt(s string) string {
	if len(s) <= fileExcerpt {
		return s
	}
	cut := fileExcerpt
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "\n…"
}

func (ch Change) empty() bool {
	return ch.Added == 0 && ch.Removed == 0 && len(ch.Edited) == 0 && len(ch.Read) == 0 && len(ch.Commands) == 0
}

// lcsCells caps the table lineDiff builds. Past it, the lines between the
// common start and end all count as removed and added.
const lcsCells = 4 << 20

// lineDiff counts the lines a change from before to after adds and removes, as a
// line diff would: the lines outside the longest common subsequence.
func lineDiff(before, after string) (added, removed int) {
	a, b := splitLines(before), splitLines(after)
	for len(a) > 0 && len(b) > 0 && a[0] == b[0] {
		a, b = a[1:], b[1:]
	}
	for len(a) > 0 && len(b) > 0 && a[len(a)-1] == b[len(b)-1] {
		a, b = a[:len(a)-1], b[:len(b)-1]
	}
	if len(a) == 0 || len(b) == 0 || len(a)*len(b) > lcsCells {
		return len(b), len(a)
	}
	prev, cur := make([]int, len(b)+1), make([]int, len(b)+1)
	for i := range a {
		for j := range b {
			switch {
			case a[i] == b[j]:
				cur[j+1] = prev[j] + 1
			case prev[j+1] >= cur[j]:
				cur[j+1] = prev[j+1]
			default:
				cur[j+1] = cur[j]
			}
		}
		prev, cur = cur, prev
	}
	common := prev[len(b)]
	return len(b) - common, len(a) - common
}

func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
}
