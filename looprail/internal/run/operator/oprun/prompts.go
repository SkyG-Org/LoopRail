package oprun

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/askhuman"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/text"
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
	headProposal      = "## Agent's question: "
	headQuestion      = "## Question"
	headRunEnded      = "## Run ended"
	headReflection    = "## Reflection"
	headStatus        = "## Status update"
	headReport        = "## Progress report"
)

// brief is what the first prompt of every session starts with: the default
// brief, the file's own operator brief, and where the operator works.
func (o *Operator) brief() string {
	var b strings.Builder
	b.WriteString(defaultBrief)
	if op := o.cfg.File.Operator; op != nil && strings.TrimSpace(op.BriefText) != "" {
		fmt.Fprintf(&b, "\n## The brief of this looprail\n\n%s\n", strings.TrimSpace(op.BriefText))
	}
	fmt.Fprintf(&b, "\n## Where you work\n\n- The run folder is %s.\n- The working folder is %s.\n", o.dir, o.cwd)
	if !isGitRepo(o.cwd) {
		b.WriteString("- The working folder is no git repository, so the git.* tools are absent.\n")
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

// runStartedPrompt is the prompt of the run's first turn. With personTitled
// a person's title stands, which the operator may not replace, so the turn
// sets none.
func runStartedPrompt(personTitled bool) string {
	if personTitled {
		return headRunStarted + `

The run just started. Read the file and the briefs with run.file and
run.brief, and the run's inputs with run.inputs. A person set the run's
title, so leave it alone. Write a "run started" note on the run, naming no
step, with notes.write. End the turn.
`
	}
	return headRunStarted + `

The run just started. Read the file and the briefs with run.file and
run.brief, and the run's inputs with run.inputs. Set the run's title with
notes.title: a few words, on one line, that say what this run is doing, as
"Fix flaky trail test" or "Issue #123: named agents". Then write a "run
started" note on the run, naming no step, with notes.write. End the turn.
`
}

// headStepsEnded opens the prompt of a note turn on several steps.
const headStepsEnded = "## Steps ended"

// stepsEndedPrompt is the prompt of a note turn on the steps that ended in
// ends: what a note needs of each, so the turn reads a log only when that
// is not enough.
func (o *Operator) stepsEndedPrompt(ends []engine.Event) string {
	var b strings.Builder
	if len(ends) > 1 {
		names := make([]string, len(ends))
		for i, ev := range ends {
			names[i] = ev.Step
		}
		fmt.Fprintf(&b, "%s: %s\n\n%d steps ended. What a note needs of each is below.\n\n", headStepsEnded, strings.Join(names, ", "), len(ends))
	}
	for _, ev := range ends {
		b.WriteString(o.stepFacts(ev))
		b.WriteString("\n")
	}
	b.WriteString(o.runTitlesText())
	if len(ends) > 1 {
		b.WriteString(`Write one note on each of these steps with notes.write, naming the step:
one short paragraph and the issues you saw. Keep each short.`)
	} else {
		b.WriteString(`Write one note on the step with notes.write: one short paragraph and the
issues you saw. Keep it short.`)
	}
	b.WriteString(` Call log.read or log.summary only when what is above is not enough.
End the turn.
`)
	return b.String()
}

// resetText finds when a usage limit resets in the error the harness gave.
// An API error gives none.
var resetText = regexp.MustCompile(`(?i)\bresets?\b[^.\n]*`)

func stepLimitedPrompt(ev engine.Event) string {
	reset := "unknown: the error does not say"
	if m := resetText.FindString(ev.Error); m != "" {
		reset = m
	}
	return fmt.Sprintf(`%s%s

Step %s was refused by its provider, for a usage, rate or billing limit or
with a 4xx or 5xx API error. Its error: %s
When the limit resets: %s.

Write a note on the step with notes.write that says which it was. For a
limit, give the reset time and recommend resuming the run once it has
passed. An API error has no reset time: recommend resuming the run once the
provider recovers, or fixing the request when the error says it is wrong.
End the turn.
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

// statusPrompt is the prompt of a status turn, wanted for the ends of units
// whys name, or routine when they name none.
func statusPrompt(whys ...string) string {
	why := ""
	if len(whys) > 0 {
		why = "\n" + strings.Join(whys, "\n") + "\nRevise your estimate with what each took.\n"
	}
	return fmt.Sprintf(`%s
%s
Post a status update of the run. Read how far it is with run.progress, how
long its finished steps took with run.timing, what the running step does now
with step.activity, the limits that could delay it with run.limits, and
looprail's own estimate with run.eta. Then post once with status.post: a
headline of one line, a paragraph of detail, what worries you, if anything,
a confidence, high, medium or low, and your own estimate of the time left:
eta_from and eta_to, as durations from now, and eta_basis, what they rest
on. Make that estimate even when run.eta says unknown: judge it from the
finished steps' times, what the running step does, and the names and kinds
of the steps left, and set the confidence to match. Leave the estimate out
only when there is truly nothing to go on, such as no step having finished
and nothing known of the running one; run.eta's range is then saved, or
unknown. When the middles of your range and run.eta's are more than about 3
times apart, say why in the detail. This turn has a budget of its own, %d
seconds and %d tokens: read what you need, post and end the turn. A turn that
runs out posts nothing. Never answer, cancel or resume anything.
`, headStatus, why, int(statusTurn.Seconds()), statusTokens)
}

func investigationPrompt(q engine.Question, seconds, tokens int) string {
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
		b.WriteString(fixFailedText(q.FixFailed))
	}
	fmt.Fprintf(&b, `
Investigate while the question stays open. Find what happened and its
likely cause, and how sure you are. Mark the answer you recommend with
propose.answer, and propose a fix step with propose.fix_step: a shell step
with exact commands, else an agent step with a brief, else say in respond
why no step can fix it. End with respond, in its sections, or with give_up
when you find no answer. You have %d seconds and %d tokens of context for
this. When a tool says the budget is nearly spent, respond now: stop reading
and call respond with what you found.
`, seconds, tokens)
	return b.String()
}

// fixFailedText says which fix step for the failure failed, and whether
// the operator may propose another.
func fixFailedText(ff *engine.FailedFix) string {
	if ff == nil {
		return ""
	}
	var b strings.Builder
	if ff.Step == "" {
		fmt.Fprintf(&b, "\nFix step %d, which you proposed for this failure, could not start: %s\n", ff.Number, ff.Error)
	} else {
		fmt.Fprintf(&b, "\nFix step %d, which you proposed for this failure, ran as %s and failed: %s\n", ff.Number, ff.Step, ff.Error)
	}
	if ff.Log != "" {
		fmt.Fprintf(&b, "Its log folder: %s\n", ff.Log)
	}
	if ff.Tried >= engine.MaxFixSteps {
		b.WriteString("\nThis failure already ran its last fix step: propose none.\n")
		return b.String()
	}
	b.WriteString(`
Investigate the failure again with what the fix step did: read its log,
find why it did not fix the failure, and propose one more fix step when one
helps. It is the last fix step you may propose for this failure: a person
is offered no third.
`)
	return b.String()
}

// shapes say, for each kind of question, the value propose.value gives.
var shapes = map[askhuman.Kind]string{
	askhuman.KindText:        "a string",
	askhuman.KindConfirm:     "true or false",
	askhuman.KindChoice:      "the id of one option",
	askhuman.KindMultiChoice: "a list of option ids",
	askhuman.KindForm:        "an object of the form's fields, which the schema accepts",
}

// proposalPrompt is the prompt of a proposal turn on q, the question a
// step's agent asks a person, as req has it.
func proposalPrompt(q engine.Question, req askhuman.Request, seconds, tokens int) string {
	step := stepKey(q.Step, q.Item)
	kind := req.EffectiveKind()
	var b strings.Builder
	fmt.Fprintf(&b, "%s%s\n\nThe agent of step %s asks a person:\n\n%s\n\nKind: %s\n", headProposal, step, step, req.Prompt, kind)
	if len(req.Options) > 0 {
		b.WriteString("\nOptions:\n\n")
		for _, opt := range req.Options {
			line := "- " + opt.ID
			if opt.Label != "" {
				line += ": " + opt.Label
			}
			if opt.Description != "" {
				line += " (" + opt.Description + ")"
			}
			b.WriteString(line + "\n")
		}
	}
	if len(req.Schema) > 0 {
		fmt.Fprintf(&b, "\nThe form's schema:\n\n%s\n", req.Schema)
	}
	if req.Default != nil {
		fmt.Fprintf(&b, "\nThe agent's default: %s\n", valueText(req.Default))
	}
	fmt.Fprintf(&b, `
Propose the answer the person should give, for them to accept or override:
you never answer it, and the run goes on only once they do. Read what you
need to decide: the step's brief with run.brief, its log with log.read and
log.search, the run with run.status, run.inputs and run.outputs, your notes
with notes.read and the working folder with the fs and git tools. End with
propose.value: the value, %s, a note to answer with when one helps, and the
evidence. A value that does not fit the question is the tool's error: fix it
and call again. End with give_up when you cannot tell. You have %d seconds
and %d tokens of context for this. When a tool says the budget is nearly
spent, respond now: stop reading and call propose.value with what you found,
or give_up.
`, shapes[kind], seconds, tokens)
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

// runEndedPrompt is the final note's prompt. dropped are the steps whose
// notes waited when the run ended and will not be written.
func runEndedPrompt(code int, dropped []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, `%s

The run ended with exit code %d. Write a final note on the run, naming no
step, with notes.write.`, headRunEnded, code)
	if len(dropped) > 0 {
		fmt.Fprintf(&b, ` These steps ended while you had no time left for their notes, which
will not be written: %s. Say so in the final note.`, strings.Join(dropped, ", "))
	}
	b.WriteString(" End the turn.\n")
	return b.String()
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

// inputsShown is how many bytes of a run's inputs runTitlesText shows.
const inputsShown = 400

// runTitlesText asks a note turn to title each for_each item's run of a
// looprail step that runs with no title, from its inputs, and to keep the
// titles of those that run titled true, "" when none runs.
func (o *Operator) runTitlesText() string {
	var untitled, titled []string
	for _, r := range rundir.ItemRuns(o.dir) {
		if r.Status != engine.Running {
			continue
		}
		if r.Title != "" {
			titled = append(titled, fmt.Sprintf("- %s: %q", r.Name, r.Title))
			continue
		}
		inputs := text.ClipBytes(rundir.JSONText(r.Inputs), inputsShown, text.CutBytes)
		if o.hide != nil {
			inputs = o.hide(inputs)
		}
		untitled = append(untitled, fmt.Sprintf("- %s, with the inputs %s", r.Name, inputs))
	}
	var b strings.Builder
	if len(untitled) > 0 {
		fmt.Fprintf(&b, `These runs of looprail steps' items run with no title:

%s

Title each with notes.title, naming it as step: a few words from its inputs
that tell it apart from the runs beside it, as "#1563" for a ticket's issue
or "wave 3" for a wave. The fronts show it in place of the item's index.

`, strings.Join(untitled, "\n"))
	}
	if len(titled) > 0 {
		fmt.Fprintf(&b, `These runs of looprail steps' items run with a title:

%s

When what one of them is on changed, as the wave a run of waves is on, which
its steps' outputs say, title it again with notes.title.

`, strings.Join(titled, "\n"))
	}
	return b.String()
}
