package kinds

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/SkyG-Org/LoopRail/looprail/bgtask"
	"github.com/SkyG-Org/LoopRail/looprail/internal/engine"
	"github.com/SkyG-Org/LoopRail/looprail/internal/harness"
	"github.com/SkyG-Org/LoopRail/looprail/internal/looprail"
)

// summariseOwn asks a failed step's own session, before it closes, what
// failed and why. It gives up after t.SummaryWait, when the summary is
// engine.NoSummary.
func summariseOwn(ctx context.Context, t *engine.Task, s *harness.Session, failure error) string {
	ctx, cancel := context.WithTimeout(ctx, t.SummaryWait)
	defer cancel()
	turn, err := s.Prompt(ctx, ownSummaryPrompt(failure))
	u := turn.Usage
	spend(t, engine.Spend{In: u.InputTokens + u.CachedRead + u.CachedWrite, Out: u.OutputTokens, Ended: true})
	text := strings.TrimSpace(turn.Text)
	if err == nil && text == "" {
		err = errors.New("the agent wrote nothing")
	}
	if err == nil {
		err = engine.WriteFailureSummary(t.Dir, text)
	}
	if err != nil {
		fmt.Fprintf(t.Output, "looprail: step %s: no summary of its failure: %v\n", t.Step.Name, err)
		return engine.NoSummary
	}
	return text
}

func ownSummaryPrompt(failure error) string {
	return fmt.Sprintf("This step failed: %v\n\n%s", failure, summaryAsk)
}

const summaryAsk = "Do not try to fix it, and change nothing: edit, write and delete no file, and run no command that changes one. " +
	"In at most four sentences of plain text, with no JSON, say what failed and the likely cause, " +
	"for the person who now decides whether to retry the step, skip it, stop the run or investigate.\n"

// summarisable reports whether a step's own session should summarise its
// failure: one the engine will ask a person about, that came from neither
// a usage limit nor a rejection a gate sends ahead, and whose turn did not
// end waiting on background tasks, which a new prompt would wait on again.
func summarisable(ctx context.Context, t *engine.Task, res engine.Result) bool {
	var idle *bgtask.IdleError
	switch {
	case res.Err == nil || t.SummaryWait <= 0 || ctx.Err() != nil:
		return false
	case res.Limited, res.Rejected && t.Step.Ahead, errors.As(res.Err, &idle):
		return false
	}
	return true
}

// Summarise asks the live session, in place, why step failed, which needs
// the session's step, failed.
func (l *live) Summarise(ctx context.Context, t *engine.Task, failed *looprail.Step, failure error) (string, error) {
	return l.ask(ctx, t, UpstreamSummaryPrompt(t.Step.Name, failed.Name, failure))
}

// Investigate asks the live session, in place, to look into another
// step's failure and report, or with inv.Fix to fix what made it fail.
func (l *live) Investigate(ctx context.Context, t *engine.Task, inv engine.Investigation) (string, error) {
	runDir, err := filepath.Abs(t.RunDir)
	if err != nil {
		return "", err
	}
	cwd, err := filepath.Abs(t.Cwd)
	if err != nil {
		return "", err
	}
	if inv.StepDir, err = filepath.Abs(inv.StepDir); err != nil {
		return "", err
	}
	return l.ask(ctx, t, InvestigationPrompt(t.Step.Name, inv, runDir, cwd))
}

// ask sends prompt in the session, bound to t until the turn ends, and
// keeps the prompt and the reply in t.Dir.
func (l *live) ask(ctx context.Context, t *engine.Task, prompt string) (string, error) {
	if err := os.WriteFile(filepath.Join(t.Dir, "prompt.md"), []byte(prompt), 0o644); err != nil {
		return "", err
	}
	log, err := os.Create(filepath.Join(t.Dir, "harness.log"))
	if err != nil {
		return "", err
	}
	defer log.Close()
	tasks := &taskLog{path: filepath.Join(t.Dir, TasksFile)}
	defer tasks.close()
	l.b.bind(&unit{t: t, log: log, tasks: tasks})
	defer l.b.bind(nil)
	turn, err := l.Prompt(ctx, prompt)
	u := turn.Usage
	spend(t, engine.Spend{In: u.InputTokens + u.CachedRead + u.CachedWrite, Out: u.OutputTokens, Ended: true})
	os.WriteFile(filepath.Join(t.Dir, "reply.md"), []byte(turn.Text), 0o644)
	if err != nil {
		return "", err
	}
	return turn.Text, nil
}

// UpstreamSummaryPrompt is what the session of agent step agent is sent
// about the failure of the step failed, which needs it.
func UpstreamSummaryPrompt(agent, failed string, failure error) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Step %s of this looprail failed after you, as step %s, did your work. A person needs to know why.\n\n", failed, agent)
	fmt.Fprintf(&b, "## How step %s failed\n\n%s\n\n", failed, strings.TrimRight(failure.Error(), "\n"))
	b.WriteString(summaryAsk)
	return b.String()
}

// InvestigationPrompt is what the session of agent step agent is sent to
// investigate, or fix, the failure of the step inv.Failed.
func InvestigationPrompt(agent string, inv engine.Investigation, runDir, cwd string) string {
	var b strings.Builder
	failed := inv.Failed
	if inv.Fix {
		fmt.Fprintf(&b, "Step %s of this looprail failed, and a person asked for it to run again. Before it does, fix what made it fail.\n\n", failed.Name)
	} else {
		fmt.Fprintf(&b, "Step %s of this looprail failed. A person asked you to investigate the failure before they decide whether to retry the step, skip it or stop the run.\n\n", failed.Name)
	}
	if agent != failed.Name {
		fmt.Fprintf(&b, "## Step %s\n\n%s\n", failed.Name, failed.Description)
		if len(failed.Run) > 0 {
			b.WriteString("\nIt runs:\n\n")
			for _, c := range failed.Run {
				fmt.Fprintf(&b, "    %s\n", c)
			}
		}
		fmt.Fprintf(&b, "\nIt needs your work as step %s.\n\n", agent)
	}
	f := inv.Failure
	fmt.Fprintf(&b, "## How step %s failed\n\n%s\n\n", failed.Name, strings.TrimRight(f.Error, "\n"))
	if f.Output != "" {
		fmt.Fprintf(&b, "The end of its output:\n\n```\n%s\n```\n\n", strings.TrimRight(f.Output, "\n"))
	}
	if f.Log != "" {
		fmt.Fprintf(&b, "Its full log: %s\n\n", f.Log)
	}
	if f.Summary != "" {
		fmt.Fprintf(&b, "## A summary of the failure\n\n%s\n\n", strings.TrimRight(f.Summary, "\n"))
	}
	if f.Investigation != "" && inv.Fix {
		fmt.Fprintf(&b, "## The report of an earlier investigation\n\n%s\n\n", strings.TrimRight(f.Investigation, "\n"))
	}
	if inv.Fix {
		fmt.Fprintf(&b, "## What the person says\n\n%s\n\n", strings.TrimRight(inv.Text, "\n"))
	} else {
		text := inv.Text
		if text == "" {
			text = "nothing in particular; find the cause."
		}
		fmt.Fprintf(&b, "## What the person asks you to look at\n\n%s\n\n", strings.TrimRight(text, "\n"))
	}
	fmt.Fprintf(&b, "## Where to look\n\nThe run folder, with every step's prompts, replies and logs: %s\nThe step's folder: %s\nThe step's working directory: %s\n\n", runDir, inv.StepDir, cwd)
	if inv.Fix {
		b.WriteString("Change what the step needs to pass, in its working directory, and nothing else. The step runs again as soon as you finish. " +
			"End with a few sentences of plain text, with no JSON, saying what you changed.\n")
	} else {
		b.WriteString("You may read files and search to find the cause. Do not try to fix it, and change nothing: edit, write and delete no file, and run no command that changes one. " +
			"Write a report in plain Markdown, with no JSON: what failed, the cause and the evidence for it, and what a retry would need to pass.\n")
	}
	return b.String()
}
