package oprun

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
)

//go:embed brief.md
var defaultBrief string

// The headings that open each kind of turn's prompt.
const (
	headRunStarted    = "## Run started"
	headStepEnded     = "## Step ended: "
	headStepLimited   = "## Step limited: "
	headStuck         = "## Stuck check: "
	headInvestigation = "## Failure: "
	headQuestion      = "## Question"
	headRunEnded      = "## Run ended"
	headReflection    = "## Reflection"
)

// brief is what every turn starts with: the default brief, the file's own
// operator brief, and where the operator works.
func (o *Operator) brief() string {
	var b strings.Builder
	b.WriteString(defaultBrief)
	if op := o.cfg.File.Operator; op != nil && strings.TrimSpace(op.BriefText) != "" {
		fmt.Fprintf(&b, "\n## The brief of this looprail\n\n%s\n", strings.TrimSpace(op.BriefText))
	}
	fmt.Fprintf(&b, "\n## Where you work\n\n- The run folder is %s.\n- The working folder is %s.\n", o.dir, o.cwd)
	if !isGitRepo(o.cwd) {
		b.WriteString("- The working folder is no git repository, so the repo.git_* tools are absent.\n")
	}
	return b.String()
}

func isGitRepo(dir string) bool {
	for d := dir; ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			return true
		}
		if filepath.Dir(d) == d {
			return false
		}
	}
}

func runStartedPrompt() string {
	return headRunStarted + `

The run just started. Read the file and the briefs with run.file and
run.brief, and the run's inputs with run.inputs. Set the run's title with
notes.title: a few words, on one line, that say what this run is doing, as
"Fix flaky V2 trail test" or "Issue #123: named agents". Then write a "run
started" note on the run, naming no step, with notes.write. End the turn.
`
}

func stepEndedPrompt(ev engine.Event) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s%s\n\nStep %s ended %s after %d loop(s).", headStepEnded, ev.Step, ev.Step, ev.Status, ev.Loops)
	if ev.Error != "" {
		fmt.Fprintf(&b, " Its error: %s", ev.Error)
	}
	b.WriteString(`

Read its log with log.summary and log.read. Then write one note on the
step with notes.write: one short paragraph and the issues you saw. Keep it
short. End the turn.
`)
	return b.String()
}

// resetText finds when a usage limit resets in the error the harness gave.
var resetText = regexp.MustCompile(`(?i)\bresets?\b[^.\n]*`)

func stepLimitedPrompt(ev engine.Event) string {
	reset := "unknown: the error does not say"
	if m := resetText.FindString(ev.Error); m != "" {
		reset = m
	}
	return fmt.Sprintf(`%s%s

Step %s hit a usage, rate or billing limit of its provider. Its error: %s
When the limit resets: %s.

Write a note on the step with notes.write that gives the reset time and
recommends resuming the run once it has passed. End the turn.
`, headStepLimited, ev.Step, ev.Step, ev.Error, reset)
}

func stuckPrompt(step string, quiet time.Duration) string {
	return fmt.Sprintf(`%s%s

Step %s is running and has had no event for %s. Check run.capacity, whether
it waits for a slot, and the tail of its log with log.read. When it looks
stuck, write a note on the step with notes.write saying why. When it is
working, write nothing. Never cancel anything. End the turn.
`, headStuck, step, step, quiet.Round(time.Second))
}

func investigationPrompt(q engine.Question, tokens int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s%s\n\nThe run asks a person about the failure of step %s:\n\n%s\n\nChoices: %s\n",
		headInvestigation, q.Step, q.Step, q.Ask, strings.Join(q.Choices, ", "))
	if f := q.Failure; f != nil {
		fmt.Fprintf(&b, "\nError: %s\n", f.Error)
		if f.Output != "" {
			fmt.Fprintf(&b, "\nEnd of its output:\n\n%s\n", f.Output)
		}
		if f.Log != "" {
			fmt.Fprintf(&b, "\nIts log folder: %s\n", f.Log)
		}
		if f.Summary != "" {
			fmt.Fprintf(&b, "\nWhat the step's agent said of it: %s\n", f.Summary)
		}
	}
	fmt.Fprintf(&b, `
Investigate while the question stays open. Find what happened and its
likely cause, and how sure you are. Mark the answer you recommend with
propose.answer, and propose a fix step with propose.fix_step when one
helps. End with respond, in its sections, or with give_up when you find no
answer. You have %d tokens for this.
`, tokens)
	return b.String()
}

func questionPrompt(question string) string {
	return fmt.Sprintf(`%s

A person asks:

%s

Answer from the run's status, your notes and the logs. End with respond, or
with your answer as your last message.
`, headQuestion, question)
}

func runEndedPrompt(code int) string {
	return fmt.Sprintf(`%s

The run ended with exit code %d. Write a final note on the run, naming no
step, with notes.write. End the turn.
`, headRunEnded, code)
}

func reflectionPrompt() string {
	return headReflection + `

The run has ended. Look back at it over your notes and the run folder, and
write a reflection in Markdown as your last message, with:

- a table per step: its time, loops, retries and tokens;
- what went well;
- what was slow or broke;
- the edits you propose to the file and its briefs, as a diff, each also
  given to propose.loop_change with its reason;
- which fix steps of this run to promote into the file;
- the sentence: a change to the loop means a new run, since a resume is
  refused once the file changed.

Use no git and open no pull request.
`
}
