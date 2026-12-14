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
	name      string
	kind      acp.ToolKind
	content   []acp.ToolCallContent
	locations []acp.ToolCallLocation
	rawInput  any
	// shape is the call as a gate sees it, which says the MCP server its
	// tool is of.
	shape callShape
}

// ToolState is where a tool call stands in a ToolEvent.
type ToolState string

const (
	ToolStarted ToolState = "started"
	ToolEnded   ToolState = "ended"
	ToolFailed  ToolState = "failed"
)

// ToolEvent is what one session update says about a tool call: that it
// started, or that it ended or failed. A call the agent announces already
// finished gives only its end. Added and Removed are the lines the call's
// diffs changed, set once it ended. Error is the text a failed call
// returned, whole, and empty when it returned none. The step's log cuts it
// only once it has hidden the step's secrets in it, so no cut splits a
// secret and lets its start through.
type ToolEvent struct {
	ID    string
	Title string
	// Name is the tool's name when the agent sends one, and its ACP kind
	// otherwise.
	Name           string
	State          ToolState
	Added, Removed int
	Error          string
}

// Line is how a live view shows the event: the call as it starts, and as
// it ends with what it changed.
func (e ToolEvent) Line() string {
	switch e.State {
	case ToolFailed:
		return "failed: " + e.Title
	case ToolEnded:
		if e.Added > 0 || e.Removed > 0 {
			return fmt.Sprintf("done: %s (+%d -%d)", e.Title, e.Added, e.Removed)
		}
		return "done: " + e.Title
	case ToolStarted:
		return "call: " + e.Title
	}
	return ""
}

// FileAccess is what a tool call did to a file.
type FileAccess string

const (
	FileRead   FileAccess = "read"
	FileEdited FileAccess = "edited"
)

// FileEvent is a file a finished tool call wrote or read: its path and the
// start of the text it wrote, or of the text the read returned.
type FileEvent struct {
	Path    string
	Excerpt string
	Access  FileAccess
}

// Text is how a live view shows the file: the path on the first line, the
// excerpt after it.
func (f FileEvent) Text() string { return f.Path + "\n" + f.Excerpt }

// toolEvent is what one session update says about a tool call, with what
// it did once it ended and the start of each file it wrote or read. A zero
// tool says the update was about no tool call.
type toolEvent struct {
	tool   ToolEvent
	change Change
	files  []FileEvent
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
	var meta map[string]any
	switch {
	case u.ToolCall != nil:
		tc := u.ToolCall
		id, title, kind, content, locations, status, rawInput, meta = tc.ToolCallId, &tc.Title, &tc.Kind, tc.Content, tc.Locations, &tc.Status, tc.RawInput, tc.Meta
	case u.ToolCallUpdate != nil:
		tc := u.ToolCallUpdate
		id, title, kind, content, locations, status, rawInput, meta = tc.ToolCallId, tc.Title, tc.Kind, tc.Content, tc.Locations, tc.Status, tc.RawInput, tc.Meta
	default:
		return toolEvent{}
	}
	tc := c.calls[id]
	terminal := status != nil && (*status == acp.ToolCallStatusCompleted || *status == acp.ToolCallStatusFailed)
	if tc == nil && u.ToolCallUpdate != nil && terminal {
		// The call already ended: a repeated end says nothing new.
		return toolEvent{}
	}
	fresh := tc == nil
	e := toolEvent{tool: ToolEvent{ID: string(id), State: ToolStarted}}
	if fresh {
		tc = &toolCall{}
		c.calls[id] = tc
	}
	if title != nil && *title != "" {
		tc.title = *title
	}
	if kind != nil && *kind != "" {
		tc.kind = *kind
	}
	if name := toolName(meta); name != "" {
		tc.name = name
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
	tc.shape.merge(kind, title, meta, rawInput)
	e.tool.Title, e.tool.Name = tc.title, tc.name
	if e.tool.Title == "" {
		e.tool.Title = "tool call " + string(id)
	}
	if e.tool.Name == "" {
		e.tool.Name = string(tc.kind)
	}
	if !terminal {
		if !fresh {
			// A call that already started says nothing new until it ends.
			return toolEvent{}
		}
		return e
	}
	delete(c.calls, id)
	if *status == acp.ToolCallStatusFailed {
		e.tool.State = ToolFailed
		e.tool.Error = tc.errorText()
		e.change.Commands = tc.commands()
	} else {
		e.tool.State = ToolEnded
		e.change, e.files = tc.change(), tc.files()
		e.tool.Added, e.tool.Removed = e.change.Added, e.change.Removed
	}
	if err := c.repeated(tc, e.tool); err != nil {
		c.logf("looprail: %v, so the turn ends\n", err)
		if c.refuse != nil {
			c.refuse(err)
		}
	}
	return e
}

// toolName is the tool's own name, from the metadata a harness such as
// Claude Code's adapter sends with a call, when it sends one.
func toolName(meta map[string]any) string {
	cc, _ := meta["claudeCode"].(map[string]any)
	name, _ := cc["toolName"].(string)
	return name
}

// counts reports whether the call ended having changed or read files or run
// a command.
func (e toolEvent) counts() bool {
	return e.tool.State != "" && e.tool.State != ToolStarted && !e.change.empty()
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
	cmd := commandText(tc.rawInput, tc.title, true)
	if cmd == "" {
		return nil
	}
	return []string{cmd}
}

// files is the path and start of each file the call wrote, and of the
// text a read returned.
func (tc *toolCall) files() []FileEvent {
	var out []FileEvent
	for _, ct := range tc.content {
		switch {
		case ct.Diff != nil:
			out = append(out, FileEvent{Path: ct.Diff.Path, Excerpt: excerpt(ct.Diff.NewText), Access: FileEdited})
		case ct.Content != nil && ct.Content.Content.Text != nil && tc.kind == acp.ToolKindRead:
			path := tc.title
			if len(tc.locations) > 0 && tc.locations[0].Path != "" {
				path = tc.locations[0].Path
			}
			out = append(out, FileEvent{Path: path, Excerpt: excerpt(ct.Content.Content.Text.Text), Access: FileRead})
		}
	}
	return out
}

// errorText is the text a failed call returned: its text parts, joined by
// newlines and trimmed.
func (tc *toolCall) errorText() string {
	var parts []string
	for _, ct := range tc.content {
		if ct.Content != nil && ct.Content.Content.Text != nil {
			parts = append(parts, ct.Content.Content.Text.Text)
		}
	}
	return strings.TrimSpace(strings.Join(parts, "\n"))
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
