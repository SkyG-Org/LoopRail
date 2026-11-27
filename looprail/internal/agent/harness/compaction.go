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
type Compaction struct {
	ID       string
	Status   CompactionStatus
	Trigger  string
	Before   int
	After    int
	Duration time.Duration
	Error    string
	Inferred bool
}

// Line is how every reader shows the compaction, on one line.
func (c Compaction) Line() string {
	if c.Inferred {
		return fmt.Sprintf("compaction seen: the context fell from %d to %d tokens", c.Before, c.After)
	}
	line := "compaction " + string(c.Status)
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
	return name == compactTool || name == "" && title == compactTitle
}

// compactionEnd is the end of a compaction call, from the rawOutput of the
// update that ended it: {trigger, preTokens, postTokens, durationMs, error}.
// A missing rawOutput, or one of another shape, gives zero figures.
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
		Duration: time.Duration(out.DurationMs * float64(time.Millisecond))}
	switch e := out.Error.(type) {
	case nil:
	case string:
		c.Error = e
	default:
		if b, err := json.Marshal(e); err == nil {
			c.Error = string(b)
		}
	}
	if status == acp.ToolCallStatusFailed || c.Error != "" {
		c.Status = CompactionFailed
	}
	return c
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
