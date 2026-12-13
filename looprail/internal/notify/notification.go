package notify

import (
	"fmt"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// AppName is the application name every notification carries.
const AppName = "Looprail"

// detailMax is the most characters of a question or an error the body
// shows with detail on.
const detailMax = 300

// Notification is one notification, as data: the built-in sinks format it,
// and a sink that writes it out can write it unchanged.
type Notification struct {
	Key   string `json:"key"`
	Group string `json:"group"`
	// Title is the run's title, Looprail the looprail's file name.
	Title    string `json:"title,omitempty"`
	Looprail string `json:"looprail,omitempty"`
	RunID    string `json:"run_id,omitempty"`
	RunDir   string `json:"run_dir,omitempty"`
	// Started is how the run was started: detached, web, tui or std.
	Started string `json:"started"`
	Step    string `json:"step,omitempty"`
	Item    *int   `json:"item,omitempty"`
	// Failed is the step that failed, on done.failed.
	Failed  string          `json:"failed,omitempty"`
	Resume  string          `json:"resume,omitempty"`
	Changes *events.Changes `json:"changes,omitempty"`
	// Count is how many notifications a summary of a rate limit's window
	// stands for.
	Count int `json:"count,omitempty"`
	// Detail is the first line of the question or the error, with detail
	// on.
	Detail string `json:"detail,omitempty"`
	// WebURL is the run's page, which a click opens. It holds the page's
	// token, so it is never written out.
	WebURL string `json:"-"`

	// ref names what a later notification replaces or closes, such as a
	// question's id.
	ref string
	// close asks the sinks to close ref's notification, and shows nothing.
	close bool
	// revise replaces ref's notification, and is dropped where it cannot.
	revise bool
	// hold holds the notification back a while, and cancel drops a held
	// one that has any of its keys: a failed step's notification gives way
	// to its question.
	hold   []string
	cancel []string
	// replaces is the id of the sink's notification this one replaces.
	replaces uint32
}

// runEnd says whether the notification says how the run ended, a `done.`
// key: a full queue keeps room for it, and the rate limit lets it through.
func (n Notification) runEnd() bool { return strings.HasPrefix(n.Key, "done.") }

// RunName is how the notification names the run: its title, else the
// looprail's file name.
func (n Notification) RunName() string {
	if n.Title != "" {
		return n.Title
	}
	if n.Looprail != "" {
		return n.Looprail
	}
	return "a run"
}

// Summary is the notification's one line: the group and the run.
func (n Notification) Summary() string {
	if n.Key == keyTest {
		return AppName + ": notifications work"
	}
	run := n.RunName()
	if n.Count > 0 {
		return AppName + ": " + countText(n.Group, n.Count, run)
	}
	return AppName + ": " + run + " " + whatText(n.Key)
}

func countText(group string, count int, run string) string {
	switch group {
	case GroupNeedsInput:
		return fmt.Sprintf("%d more %s wait in %s", count, plural(count, "question", "questions"), run)
	case GroupError:
		return fmt.Sprintf("%d more %s failed in %s", count, plural(count, "step", "steps"), run)
	case GroupDone:
		return fmt.Sprintf("%d more %s finished in %s", count, plural(count, "step", "steps"), run)
	}
	return fmt.Sprintf("%d more %s in %s", count, plural(count, "update", "updates"), run)
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// whatText is what happened, after the run's name.
func whatText(key string) string {
	switch key {
	case "step.failed":
		return "has a failed step"
	case "step.limited":
		return "hit a usage limit or an API error"
	case "step.rejected":
		return "has a gate that did not accept"
	case "step.item-failed":
		return "has a failed item"
	case "error.older-spec":
		return "could not start"
	case "error.reply":
		return "refused a reply"
	case "done.invalid":
		return "could not start: the file or the invocation is wrong"
	case "operator.failed":
		return "has an operator that failed"
	case "operator.gave-up":
		return "has an operator that gave up"
	case "operator.proposal":
		return "has a proposal from its operator"
	case "step.session-replaced":
		return "gave an agent a new session"
	case "done.passed":
		return "passed"
	case "done.failed":
		return "failed"
	case "done.cancelled":
		return "was cancelled"
	case "done.interrupted":
		return "was interrupted"
	case "step.passed":
		return "has a step that passed"
	case "step.retry":
		return "retries a step"
	case "run.paused":
		return "is paused"
	case "run.started":
		return "started"
	case "migrated":
		return "updated its files"
	}
	if text, ok := operatorText[key]; ok {
		return text
	}
	if groupOf(key) == GroupNeedsInput {
		return "needs an answer"
	}
	return key
}

// startedText is how the body says the run was started.
func startedText(started string) string {
	switch started {
	case StartedDetached:
		return "started with --detach"
	case StartedWeb:
		return "started with --web"
	case StartedTUI:
		return "started with --tui"
	}
	return "started with --std"
}

// BodyLines is the notification's body, a line each: the step, how the run
// was started and its id, its folder, what a done adds, how to respond and,
// with detail on, the first line of the question or the error.
func (n Notification) BodyLines() []string {
	if n.Key == keyTest {
		return []string{"sent by looprail notify test"}
	}
	var lines []string
	if n.Step != "" {
		step := "step " + n.Step
		if n.Item != nil {
			step += fmt.Sprintf(", item %d", *n.Item)
		}
		lines = append(lines, step)
	}
	if n.Failed != "" {
		lines = append(lines, "failed at step "+n.Failed)
	}
	started := startedText(n.Started)
	if n.RunID != "" {
		started += ", run " + n.RunID
	}
	lines = append(lines, started)
	if n.RunDir != "" {
		lines = append(lines, n.RunDir)
	}
	if c := n.Changes; c != nil && (c.Added > 0 || c.Removed > 0 || c.FilesEdited > 0) {
		lines = append(lines, fmt.Sprintf("+%d -%d, %d %s", c.Added, c.Removed, c.FilesEdited, plural(c.FilesEdited, "file", "files")))
	}
	switch {
	case n.Resume != "":
		lines = append(lines, n.Resume)
	case n.RunID != "":
		lines = append(lines, "looprail runs status "+n.RunID)
	}
	if n.Detail != "" {
		lines = append(lines, n.Detail)
	}
	return lines
}

// Body is BodyLines joined.
func (n Notification) Body() string { return strings.Join(n.BodyLines(), "\n") }

// firstLine is the first line of s that is not blank, cut to detailMax
// characters.
func firstLine(s string) string {
	for line := range strings.SplitSeq(s, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if r := []rune(line); len(r) > detailMax {
			return string(r[:detailMax-1]) + "…"
		}
		return line
	}
	return ""
}

// operatorText is what the run's operator did, after the run's name.
var operatorText = map[string]string{
	"operator.note":          "has a note from its operator",
	"operator.title":         "has a title from its operator",
	"operator.investigation": "has an investigation from its operator",
	"operator.script":        "has a script its operator ran",
	"operator.reflect":       "has a reflection from its operator",
	"operator.fix":           "ran its operator's fix",
	"operator.started":       "started its operator",
	"operator.replaced":      "replaced a session of its operator",
}
