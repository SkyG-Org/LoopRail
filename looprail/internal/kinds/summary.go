package kinds

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/SkyG-Org/LoopRail/looprail/bgtask"
	"github.com/SkyG-Org/LoopRail/looprail/internal/engine"
	"github.com/SkyG-Org/LoopRail/looprail/internal/harness"
	"github.com/SkyG-Org/LoopRail/looprail/internal/looprail"
)

// replyLimit caps how much of an agent's reply a summary session is given.
const replyLimit = 20000

// summariseOwn asks a failed step's own session, before it closes, what
// failed and why. It gives up after t.SummaryWait, and an empty summary
// means none.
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
		return ""
	}
	return text
}

func ownSummaryPrompt(failure error) string {
	return fmt.Sprintf("This step failed: %v\n\n%s", failure, summaryAsk)
}

const summaryAsk = "Do not try to fix it, and change nothing: edit, write and delete no file, and run no command that changes one. " +
	"In a few sentences of plain text, with no JSON, say what failed and the likely cause, " +
	"for the person who now decides whether to retry the step, skip it, stop the run or investigate.\n"

// Summarise asks a new read-only session of t's agent step, with its
// harness and model, why the step failed failed. It is given the agent
// step's brief, the reply it left in from, and the failure with the end of
// its output.
func (a Agent) Summarise(ctx context.Context, t *engine.Task, from string, failed *looprail.Step, failure error) (string, error) {
	brief, err := t.Step.BriefT.Plain(t.Scope)
	if err != nil {
		brief = fmt.Sprintf("(its brief could not be rendered: %v)", err)
	}
	prompt := UpstreamSummaryPrompt(t.Step.Name, brief, lastReply(from), failed.Name, failure)
	if err := os.WriteFile(filepath.Join(t.Dir, "prompt.md"), []byte(prompt), 0o644); err != nil {
		return "", err
	}
	log, err := os.Create(filepath.Join(t.Dir, "harness.log"))
	if err != nil {
		return "", err
	}
	defer log.Close()
	runDir, err := filepath.Abs(t.RunDir)
	if err != nil {
		return "", err
	}
	if err := startable(t.Step); err != nil {
		return "", err
	}
	model, err := AllowedModel(t.Step.Agent.Model)
	if err != nil {
		return "", err
	}
	s, err := harness.Start(ctx, harness.Spec{
		Command: t.Step.Agent.Command, Model: model, Cwd: t.Cwd, ReadOnly: true, Stderr: log,
		Env: append(harness.MergeEnv(os.Environ(), t.Step.Env), looprail.EnvPair(RunDirEnv, runDir)...),
	})
	if err != nil {
		return "", fmt.Errorf("%s: %w", t.Step.Agent.Command[0], err)
	}
	defer s.Close()
	turn, err := s.Prompt(ctx, prompt)
	os.WriteFile(filepath.Join(t.Dir, "reply.md"), []byte(turn.Text), 0o644)
	if err != nil {
		return "", err
	}
	return turn.Text, nil
}

// UpstreamSummaryPrompt is what a summary session of agent step agent is
// sent about the failure of the step failed, which needs it.
func UpstreamSummaryPrompt(agent, brief, reply, failed string, failure error) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Step %s of this looprail failed after step %s, an agent step it needs, did its work. You are looking into why, for a person.\n\n", failed, agent)
	fmt.Fprintf(&b, "## The brief step %s was given\n\n%s\n\n", agent, strings.TrimRight(brief, "\n"))
	if reply == "" {
		reply = "(none recorded)"
	}
	fmt.Fprintf(&b, "## The last reply of step %s\n\n%s\n\n", agent, strings.TrimRight(reply, "\n"))
	fmt.Fprintf(&b, "## How step %s failed\n\n%s\n\n", failed, strings.TrimRight(failure.Error(), "\n"))
	b.WriteString("You may read files and search to find the cause. ")
	b.WriteString(summaryAsk)
	return b.String()
}

// lastReply is the reply an agent step left in its folder: its own, or
// those of its for_each items.
func lastReply(dir string) string {
	if b, err := os.ReadFile(filepath.Join(dir, "reply.md")); err == nil {
		return clipEnd(string(b))
	}
	items, _ := filepath.Glob(filepath.Join(dir, "items", "*", "reply.md"))
	var b strings.Builder
	for _, p := range items {
		text, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		fmt.Fprintf(&b, "### Item %s\n\n%s\n\n", filepath.Base(filepath.Dir(p)), strings.TrimRight(string(text), "\n"))
	}
	return clipEnd(b.String())
}

// clipEnd keeps the end of text, where an agent's reply says what it did.
func clipEnd(text string) string {
	if len(text) <= replyLimit {
		return text
	}
	start := len(text) - replyLimit
	for start < len(text) && !utf8.RuneStart(text[start]) {
		start++
	}
	return "…" + text[start:]
}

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

// Investigate runs a new session of t's agent step, with its harness and
// model, on another step's failure: read-only, to write a report for the
// person, or with inv.Fix able to change files, to fix what made the step
// fail before it runs again.
func (a Agent) Investigate(ctx context.Context, t *engine.Task, inv engine.Investigation) (string, error) {
	brief, err := t.Step.BriefT.Plain(t.Scope)
	if err != nil {
		brief = fmt.Sprintf("(its brief could not be rendered: %v)", err)
	}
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
	prompt := InvestigationPrompt(t.Step.Name, brief, lastReply(inv.From), inv, runDir, cwd)
	if err := os.WriteFile(filepath.Join(t.Dir, "prompt.md"), []byte(prompt), 0o644); err != nil {
		return "", err
	}
	log, err := os.Create(filepath.Join(t.Dir, "harness.log"))
	if err != nil {
		return "", err
	}
	defer log.Close()
	if err := startable(t.Step); err != nil {
		return "", err
	}
	model, err := AllowedModel(t.Step.Agent.Model)
	if err != nil {
		return "", err
	}
	s, err := harness.Start(ctx, harness.Spec{
		Command: t.Step.Agent.Command, Model: model, Cwd: t.Cwd, ReadOnly: !inv.Fix, Stderr: log,
		Env:       append(harness.MergeEnv(os.Environ(), t.Step.Env), looprail.EnvPair(RunDirEnv, runDir)...),
		OnContext: func(used int) { spend(t, engine.Spend{Context: used}) },
		OnChange: func(c harness.Change) {
			if t.Changed != nil {
				t.Changed(engine.Change{Added: c.Added, Removed: c.Removed, Edited: c.Edited, Read: c.Read, Commands: c.Commands})
			}
		},
	})
	if err != nil {
		return "", fmt.Errorf("%s: %w", t.Step.Agent.Command[0], err)
	}
	defer s.Close()
	turn, err := s.Prompt(ctx, prompt)
	u := turn.Usage
	spend(t, engine.Spend{In: u.InputTokens + u.CachedRead + u.CachedWrite, Out: u.OutputTokens, Ended: true})
	os.WriteFile(filepath.Join(t.Dir, "reply.md"), []byte(turn.Text), 0o644)
	if err != nil {
		return "", err
	}
	return turn.Text, nil
}

// InvestigationPrompt is what an investigate or fix session of agent step
// agent is sent about the failure of the step inv.Failed.
func InvestigationPrompt(agent, brief, reply string, inv engine.Investigation, runDir, cwd string) string {
	var b strings.Builder
	failed := inv.Failed
	if inv.Fix {
		fmt.Fprintf(&b, "Step %s of this looprail failed, and a person asked for it to run again. Before it does, fix what made it fail.\n\n", failed.Name)
	} else {
		fmt.Fprintf(&b, "Step %s of this looprail failed. A person asked you to investigate the failure before they decide whether to retry the step, skip it or stop the run.\n\n", failed.Name)
	}
	if agent == failed.Name {
		fmt.Fprintf(&b, "## The brief step %s was given\n\n%s\n\n", agent, strings.TrimRight(brief, "\n"))
	} else {
		fmt.Fprintf(&b, "## Step %s\n\n%s\n", failed.Name, failed.Description)
		if len(failed.Run) > 0 {
			b.WriteString("\nIt runs:\n\n")
			for _, c := range failed.Run {
				fmt.Fprintf(&b, "    %s\n", c)
			}
		}
		fmt.Fprintf(&b, "\nIt needs step %s, an agent step, whose session you continue.\n\n", agent)
		fmt.Fprintf(&b, "## The brief step %s was given\n\n%s\n\n", agent, strings.TrimRight(brief, "\n"))
	}
	if reply != "" {
		fmt.Fprintf(&b, "## The last reply of step %s\n\n%s\n\n", agent, strings.TrimRight(reply, "\n"))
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
	fmt.Fprintf(&b, "## Where to look\n\nThe run folder, with every step's prompts, replies and logs: %s\nThe step's folder: %s\nThe step's working directory, where you are: %s\n\n", runDir, inv.StepDir, cwd)
	if inv.Fix {
		b.WriteString("Change what the step needs to pass, in its working directory, and nothing else. The step runs again as soon as you finish. " +
			"End with a few sentences of plain text, with no JSON, saying what you changed.\n")
	} else {
		b.WriteString("You may read files and search to find the cause. Do not try to fix it, and change nothing: edit, write and delete no file, and run no command that changes one. " +
			"Write a report in plain Markdown, with no JSON: what failed, the cause and the evidence for it, and what a retry would need to pass.\n")
	}
	return b.String()
}
