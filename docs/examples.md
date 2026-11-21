# Worked examples

This page walks through the looprails in [`docs/examples/`](examples/), one folder each with its briefs: what each file does, what a run prints, and how it fails. Every one loads with `looprail validate`, and a test keeps it so.

## The tidy example

`docs/examples/tidy/` holds the looprail of [How a looprail runs](../README.md#how-a-looprail-runs): a `shell` step formats a folder, then an [agent-gate](glossary.md#term-agent-gate) checks the result. The [quickstart](quickstart.md) runs it step by step. Its [brief](glossary.md#term-brief), `briefs/check.md`, is the agent's whole prompt:

```markdown
The formatter has just run over the folder `{{ inputs.target }}`. Check the result, and change no file.

- Run `git diff -- {{ inputs.target }}` to see what the formatter changed.
- Run `gofmt -l {{ inputs.target }}`: it lists the files that are still not formatted.

Your verdict is `clean` when `gofmt -l` lists nothing and the change only moves whitespace. Otherwise it is `dirty`: say which file is wrong and why.
```

`{{ inputs.target }}` is filled in before the agent sees it. A brief may name only inputs and the outputs of steps its step [needs](glossary.md#term-needs), and a brief that names anything else fails the file at load.

### What a good tidy run prints

This list is illustrative, written by hand in the layout of a real run's list, because no real run here had a logged-in harness. The ELAPSED and MODEL columns are left out: times vary, and the model is as in the quickstart.

```
  STATUS     STEP
  ok passed  format
  ok passed  check
```

Then the outputs, the `S U C C E S S F U L L Y` `F I N I S H E D` box, and exit 0.

### How the tidy run fails

Both of these are from real runs, with columns and the log folder line left out. When `gofmt` is not on `PATH`, the first step fails, and `check` never starts:

```
  STATUS      STEP    ELAPSED  MODEL
  !! failed   format  0s       -
     pending  check   -        claude-agent-acp sonnet
format failed: run[0] (gofmt -w {{ inputs.target }}) exited 127
sh: line 1: gofmt: command not found
Choose retry, skip, stop, or type an answer.
```

When the harness starts but is not logged in, `check` fails on its first prompt. `looprail doctor docs/examples/tidy/tidy.toml` finds that before a run.

```
check failed: session/prompt: {"code":-32000,"message":"Authentication required"}
Explanation: could not generate summary
Choose retry, skip, stop, or type an answer.
```

Answer `stop` and the run ends with `looprail: exit 1, a step failed`. Fix the cause, then answer `retry` in place of `stop`, or [resume](glossary.md#term-resume) the stopped run later.

## The implement and review example

`docs/examples/implement-review/` is a cut-down version of the looprails this repo builds its own changes with. A coder implements a task, the checks send a failure back to it, and a review's must-fix findings go back to it once before a person is asked. It runs in the checkout you start it from, and assumes the checkout has a `make check`: change the `checks` step's `run` to your own command.

```toml
[metadata]
spec_version = "0.1.0"
name = "implement-review"
description = "An agent implements a task, the checks send a failure back to it, and a review's must-fix findings go back to it once before a person is asked."

# A cut-down version of the repo's own implement, review and code looprails.
# The checks and the review pass what they found to the coder in files under
# .tmp/ of the checkout, which the coder's brief tells it to read.

[inputs.static]
task = {
  type = "string",
  description = "What to build or fix.",
  min_length = 1
}

# lifetime = "step": the coder keeps one session through every time the
# checks or the review send the run back to it.
[agents.coder]
lifetime = "step"
llm = [{
  provider = "claude",
  model = "opus"
}]

[agents.reviewer]
lifetime = "step"
llm = [{
  provider = "claude",
  model = "sonnet"
}]

[[step.init]]
kind = "shell"
description = "Clears what an earlier run's checks and review left."
run = ["mkdir -p .tmp && rm -f .tmp/checks.log .tmp/findings.md"]

[[step.code]]
kind = "agent"
description = "The coder implements the task, or fixes what the checks or the review found."
needs = ["init"]
agent = {
  name = "coder"
}
brief = "briefs/code.md"

[step.code.outputs]
summary = {
  type = "string",
  description = "What the coder changed and why.",
  min_length = 1
}

[[step.checks]]
kind = "shell-gate"
description = "Runs the checks, keeps their output when they fail, and sends a failure back to the coder up to 5 times."
needs = ["code"]
run = ["make check > .tmp/checks.log 2>&1 && rm .tmp/checks.log"]
accept_exit = [0]
on_fail = "code"
max_loops = 5

[[step.review]]
kind = "agent"
description = "An agent reviews the change and writes its must-fix findings to .tmp/findings.md, changing nothing else."
needs = ["checks"]
agent = {
  name = "reviewer"
}
brief = "briefs/review.md"

[step.review.outputs]
clean = {
  type = "bool",
  description = "Whether the review found nothing that must be fixed."
}

[[step.reviewed]]
kind = "shell-gate"
description = "Passes when the review left no findings, and otherwise sends them back to the coder once; past that, a person is asked."
needs = ["review"]
run = ["test ! -s .tmp/findings.md"]
accept_exit = [0]
on_fail = "code"
max_loops = 1
```

Each step needs the one before it, and the two gates' [`on_fail`](glossary.md#term-on_fail) send the run back to `code`, which `looprail render docs/examples/implement-review/implement-review.toml` also draws:

<img src="../assets/needs-graph.svg" alt="The needs graph of implement-review, with the two paths on_fail sends the run back on">

- **Why files.** A step may read only the outputs of steps it [needs](glossary.md#term-needs), and `code` runs before the gates. So `briefs/code.md` tells the coder to read `.tmp/checks.log` and `.tmp/findings.md` when they exist.
- **Why one session.** The coder's [lifetime](glossary.md#term-lifetime) is `step`, so each time a gate sends the run back, the same session takes the next prompt and remembers what it did.
- **Why the review is not a gate.** An agent-gate is asked to change nothing, and the review writes `.tmp/findings.md`. A `shell-gate` then judges the file, as the repo's own `code.toml` does.

### What an implement and review run prints

Start it with the task as its input:

```sh
looprail run docs/examples/implement-review/implement-review.toml '{"task": "Add a --version flag"}'
```

The list below is illustrative, not copied from a run: it is what the file's rules give when the checks fail once and the review is clean. Every row ends passed, and `loops` in the `--std` step events would show that `code` and `checks` ran twice, and `review` once.

```
  STATUS     STEP
  ok passed  init
  ok passed  code
  ok passed  checks
  ok passed  review
  ok passed  reviewed
```

### How the implement and review run fails

When the second review still leaves findings, `reviewed` is past its `max_loops = 1`. Nothing handles the failure, so its [failover](glossary.md#term-failover), a person by default, is asked. The first line of that question, below, is put together from looprail's error message for a failed command, not copied from a run:

```
reviewed failed: run[0] (test ! -s .tmp/findings.md) exited 1
```

The choices are `retry`, `skip` and `stop`, with `feedback` and `ask` too while the coder's session is live. Read `.tmp/findings.md`, then answer `skip` to accept the change as it is, or `stop`. Checks that still fail after 5 returns to the coder ask the same way, naming `checks`.
