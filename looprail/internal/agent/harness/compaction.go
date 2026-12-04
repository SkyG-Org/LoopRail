package harness

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	acp "github.com/coder/acp-go-sdk"
)

// CompactionStatus is where a compaction stands.
type CompactionStatus string

const (
	CompactionStarted   CompactionStatus = "started"
	CompactionCompleted CompactionStatus = "completed"
	CompactionFailed    CompactionStatus = "failed"
)

// Compaction is one compaction of the session's context the harness made,
// as it started or as it ended. Trigger, Before and After (in tokens),
// Duration and Error are what the harness gave, zero when it gave none.
// Inferred is set for a compaction seen only in the context size falling.
// Update is set on a report that gives the figures, or a failure's error,
// of an end already reported without them, with the same ID: a reader
// replaces that entry with it.
type Compaction struct {
	ID       string
	Status   CompactionStatus
	Trigger  string
	Before   int
	After    int
	Duration time.Duration
	Error    string
	Inferred bool
	Update   bool
}

// Line is how every reader shows the compaction, on one line.
func (c Compaction) Line() string {
	if c.Inferred {
		return fmt.Sprintf("compaction seen: the context fell from %d to %d tokens", c.Before, c.After)
	}
	return "compaction " + string(c.Status) + c.details()
}

// FiguresLine is the line of an Update: its figures alone, never read as a
// second end of the compaction.
func (c Compaction) FiguresLine() string {
	return "compaction figures" + c.details()
}

// details is what Line puts after the status.
func (c Compaction) details() string {
	var line string
	if c.Trigger != "" {
		line += " (" + c.Trigger + ")"
	}
	switch c.Status {
	case CompactionFailed:
		if c.Error != "" {
			line += ": " + c.Error
		}
	case CompactionCompleted:
		if c.Before > 0 || c.After > 0 {
			line += fmt.Sprintf(": %d to %d tokens", c.Before, c.After)
		}
		if c.Duration > 0 {
			line += fmt.Sprintf(" in %.1fs", c.Duration.Seconds())
		}
	}
	return line
}

const (
	// compactTool is the tool name claude-agent-acp gives its compaction
	// call in _meta.claudeCode.toolName.
	compactTool = "compact"
	// compactTitle is the title codex-acp gives its compaction call, which
	// carries no tool name.
	compactTitle = "Compact conversation"
)

// isCompaction reports whether a tool call is the harness compacting its
// context: claude-agent-acp's and codex-acp's synthetic call of kind think,
// which they announce running and never ask permission for.
func isCompaction(kind *acp.ToolKind, title string, meta map[string]any) bool {
	if kind == nil || *kind != acp.ToolKindThink {
		return false
	}
	name := toolName(meta)
	return name == compactTool || name == "" && (title == compactTitle || airCompaction(meta) != nil)
}

// airCompaction is _meta.jetbrains.air.contextCompaction, nil when the
// update has none. claude-agent-acp takes looprail, which declares AIR's
// _meta for its asyncTasks, for JetBrains AIR, and gives its compaction call
// no tool name and no rawOutput: its figures are there instead, in the
// shape rawOutput has.
func airCompaction(meta map[string]any) any {
	jetbrains, _ := meta["jetbrains"].(map[string]any)
	air, _ := jetbrains["air"].(map[string]any)
	return air["contextCompaction"]
}

// compactionFigures are the figures of an update of a compaction call: its
// rawOutput, or else its airCompaction.
func compactionFigures(raw any, meta map[string]any) any {
	if raw != nil {
		return raw
	}
	return airCompaction(meta)
}

// figured reports whether the harness gave any of the compaction's figures.
func (c Compaction) figured() bool {
	return c.Trigger != "" || c.Before > 0 || c.After > 0 || c.Duration > 0 || c.Error != ""
}

// compactionEnd is the end of a compaction call, from the figures of the
// update that ended it, as compactionFigures finds them: {trigger,
// preTokens, postTokens, durationMs, error}. None, or figures of another
// shape, give zero figures.
func compactionEnd(id acp.ToolCallId, status acp.ToolCallStatus, raw any) Compaction {
	type output struct {
		Trigger    string  `json:"trigger"`
		PreTokens  float64 `json:"preTokens"`
		PostTokens float64 `json:"postTokens"`
		DurationMs float64 `json:"durationMs"`
		Error      any     `json:"error"`
	}
	var out output
	if b, err := json.Marshal(raw); err != nil || json.Unmarshal(b, &out) != nil {
		out = output{}
	}
	c := Compaction{ID: string(id), Status: CompactionCompleted, Trigger: out.Trigger, Before: int(out.PreTokens), After: int(out.PostTokens),
		Duration: time.Duration(out.DurationMs * float64(time.Millisecond)), Error: errorText(out.Error)}
	if status == acp.ToolCallStatusFailed || c.Error != "" {
		c.Status = CompactionFailed
	}
	return c
}

// errorText is an error a harness gave as a string, or as any other JSON
// value, which it is written as.
func errorText(e any) string {
	switch e := e.(type) {
	case nil:
		return ""
	case string:
		return e
	}
	b, err := json.Marshal(e)
	if err != nil {
		return ""
	}
	return string(b)
}

// grokNotification is the extension notification grok sends its own
// session updates in, those of its compactions among them.
const grokNotification = "_x.ai/session_notification"

// grokCompaction is the compaction the params of a grokNotification report,
// and false when they report none. grok 1.0.77 reports a compaction, a
// /compact's too, only this way: auto_compact_started, then
// auto_compact_completed with tokens_before, tokens_after and elapsed_ms,
// auto_compact_failed with its error, or auto_compact_cancelled. It sends no
// usage_update, so a fall of its context is never seen either.
func grokCompaction(params json.RawMessage) (Compaction, bool) {
	var n struct {
		Update struct {
			Kind      string  `json:"sessionUpdate"`
			Before    float64 `json:"tokens_before"`
			After     float64 `json:"tokens_after"`
			ElapsedMs float64 `json:"elapsed_ms"`
			Error     any     `json:"error"`
		} `json:"update"`
	}
	if json.Unmarshal(params, &n) != nil {
		return Compaction{}, false
	}
	u := n.Update
	switch u.Kind {
	case "auto_compact_started":
		return Compaction{Status: CompactionStarted}, true
	case "auto_compact_completed":
		return Compaction{Status: CompactionCompleted, Before: int(u.Before), After: int(u.After),
			Duration: time.Duration(u.ElapsedMs * float64(time.Millisecond))}, true
	case "auto_compact_failed":
		return Compaction{Status: CompactionFailed, Error: errorText(u.Error)}, true
	case "auto_compact_cancelled":
		return Compaction{Status: CompactionFailed, Error: "cancelled"}, true
	}
	return Compaction{}, false
}

const (
	// contextFallShare is the share of the last context size under which a
	// new one counts as a compaction: a turn's context only grows, and a
	// cache or rounding difference moves it by far less than a third.
	contextFallShare = 2.0 / 3
	// contextFallTokens is how many tokens the context must fall at the
	// least to count as a compaction, so a small context that moves by a
	// third is not one.
	contextFallTokens = 10000
)

// compactedTo reports whether the context falling from before to after is a
// compaction.
func compactedTo(before, after int) bool {
	return before > 0 && float64(after) < float64(before)*contextFallShare && before-after >= contextFallTokens
}

// noticeLine matches a whole line that a harness sends as an ordinary
// message about its compaction: pi's notices as it starts and ends one, and
// codex-acp's for a client that does not take session notices.
var noticeLine = regexp.MustCompile(`^(Context nearing limit, running automatic compaction(\.\.\.|…)|Automatic compaction finished;.*|\*Context compacted to fit the model's context window\.\*)$`)

func isNotice(s string) bool {
	s = strings.TrimSpace(s)
	return s != "" && noticeLine.MatchString(s)
}

// message is the agent's last message as it streams, without the
// compaction notices: a chunk that is a notice whole is dropped, and so is
// each line that is one, once the line is complete.
type message struct {
	text strings.Builder
	// line is the text since the last newline, held until it is complete.
	line string
}

func (m *message) reset() {
	m.text.Reset()
	m.line = ""
}

func (m *message) write(chunk string) {
	if isNotice(chunk) {
		return
	}
	m.line += chunk
	for {
		i := strings.IndexByte(m.line, '\n')
		if i < 0 {
			return
		}
		if l := m.line[:i+1]; !isNotice(l) {
			m.text.WriteString(l)
		}
		m.line = m.line[i+1:]
	}
}

func (m *message) String() string {
	if isNotice(m.line) {
		return m.text.String()
	}
	return m.text.String() + m.line
}
