# Worked examples

This page walks through the looprails in [`docs/examples/`](../examples/), each in a folder with its [briefs](glossary.md#brief). Every one loads: `looprail-dev gen` fails on one that does not, and copies each file into this page, so what you read here is the file.

## tidy

[`tidy`](../examples/tidy/tidy.toml) formats a folder, then has an [agent-gate](glossary.md#agent-gate) check the result. Its file is shown in [How a looprail runs](../../README.md#how-a-looprail-runs), and [Your first looprail](quickstart.md) runs it. Its brief asks for a verdict:

<!-- BEGIN generated file ../examples/tidy/briefs/check.md -->
```markdown
The Go files in `{{ inputs.target }}` were just formatted with `gofmt -w`.

Read them, and change nothing. Look for what a formatter cannot fix: unused imports, names that do not follow Go's conventions, and comments that no longer match the code.

End your reply with a JSON object whose `verdict` is `clean` when you found nothing, and `dirty` when you found something. Say what you found before the JSON.
```
<!-- END generated file ../examples/tidy/briefs/check.md -->

- **When it passes.** Both steps pass and the run exits 0. The quickstart shows [the lines `--std` prints](quickstart.md#run-it-as-a-program).
- **When it fails.** Give it a file with an unused import, which `gofmt` leaves alone. The agent answers `dirty`, so `check` fails with `verdict=dirty`. The step names no [`on_fail`](glossary.md#on_fail), so its [failover](glossary.md#failover), a person by default, is asked to retry it, skip it or stop. `stop` exits 1.
- **When it cannot start.** Without `gofmt` on `PATH`, `format` fails with `run[0] (gofmt -w {{ inputs.target }}) exited 127` and `check` never starts. With a harness that is not signed in, `check` fails on its first prompt with `Authentication required`. `looprail doctor docs/examples/tidy/tidy.toml` finds that before a run.
- **Changing it.** Add `on_fail = "format"` and `max_loops = 2` to `check`, and a rejection runs the formatter and the check again, at most twice, before the run fails.

## implement-review

[`implement-review`](../examples/implement-review/implement-review.toml) shows how to implement and review a change. After a shell step clears what an earlier run left, a coder implements a task. Tests that fail send it back to the coder, and a reviewer's must-fix findings send it back once more, after which a person decides.

<img src="../../assets/diagrams/implement-review.svg" alt="The implement-review steps: clear, then code, then checks, then review, each needing the one before. Failed tests go back to code up to 5 times, must-fix findings go back once, and a second rejection asks a person. A return to code never runs clear again.">

<!-- BEGIN generated file ../examples/implement-review/implement-review.toml -->
```toml
[metadata]
spec_version = "1.0.0"
name = "implement-review"
description = "Clears what an earlier run left, then a coder implements a task, checks send failures back to it, a reviewer sends must-fix findings back once, and then a person decides."

[inputs.static]
task = {
  description = "What to build or fix.",
  schema = { type = "string", minLength = 1 }
}

# One coder session for the whole run: when a check or the review sends the
# run back, the coder still remembers what it did.
[agents.coder]
lifetime = "run"
llm = [{ provider = "claude", model = "opus" }]

# A fresh reviewer for each review, so it judges the change and not its own
# earlier verdict.
[agents.reviewer]
lifetime = "step"
llm = [{ provider = "claude", model = "sonnet" }]

# A return to code reruns code and what needs it, never clear, so what this
# run's checks and review wrote still reaches the coder.
[[step.clear]]
kind = "shell"
description = "Removes the findings and the test log an earlier run left in .looprail/, so the coder starts on the new task."
run = ["rm -f .looprail/findings.md .looprail/checks.log"]

[[step.code]]
kind = "agent"
description = "The coder implements the task, or fixes what this run's checks or review left in .looprail/."
needs = ["clear"]
agent = { name = "coder" }
brief = "briefs/code.md"

[step.code.outputs]
summary = {
  description = "What the coder changed and why.",
  schema = { type = "string", minLength = 1 }
}

[[step.checks]]
kind = "shell-gate"
description = "Runs the tests, keeps their output for the coder when they fail, and sends a failure back to it up to 5 times."
needs = ["code"]
run = [
  "mkdir -p .looprail",
  "go test ./... > .looprail/checks.log 2>&1 && rm .looprail/checks.log"
]
accept_exit = [0]
on_fail = "code"
max_loops = 5

[[step.review]]
kind = "agent-gate"
description = "A reviewer reads the change, writes its must-fix findings to .looprail/findings.md, and sends them back to the coder once; a second rejection asks a person."
needs = ["checks"]
agent = { name = "reviewer" }
brief = "briefs/review.md"
accept = "accept"
on_fail = "code"
max_loops = 1
```
<!-- END generated file ../examples/implement-review/implement-review.toml -->

The two briefs pass work between the loops through files in `.looprail/`, since a step can read only the steps it [`needs`](glossary.md#needs), and the coder runs before the review. The coder trusts those files, so `clear` removes any that a stopped run left behind. A return to `code` runs `code` and what needs it but not `clear`, as [Going back with on_fail](../LRPS/failure.md#going-back-with-on_fail) says, so this run's files still reach the coder:

<!-- BEGIN generated file ../examples/implement-review/briefs/code.md -->
```markdown
Your task: {{ inputs.task }}

- If `.looprail/findings.md` exists, the task is already done and a review found problems. Fix only what it names, then delete the file.
- If `.looprail/checks.log` exists, the tests failed. Fix what it reports.
- Otherwise, implement the task.

Never weaken or delete a test to make it pass. End your reply with a JSON object holding `summary`: a sentence or two on what you changed and why.
```
<!-- END generated file ../examples/implement-review/briefs/code.md -->

<!-- BEGIN generated file ../examples/implement-review/briefs/review.md -->
```markdown
A coder worked on this task: {{ inputs.task }}

The coder says: {{ steps.code.outputs.summary }}

Review the uncommitted change (`git diff`) and change no file but `.looprail/findings.md`. A finding is must-fix when it breaks the change or what it is for; leave out matters of taste.

- With no must-fix finding, end your reply with `{"verdict": "accept"}`.
- Otherwise, write each must-fix finding to `.looprail/findings.md`, with a title and what to change, and end your reply with `{"verdict": "reject"}`.
```
<!-- END generated file ../examples/implement-review/briefs/review.md -->

Run it in a Go project, from its top folder, with the example's path:

```
looprail run path/to/docs/examples/implement-review/implement-review.toml '{"task": "Add a --json flag to the list command"}'
```

- **When it passes.** `clear`, `code`, `checks` and `review` each pass once, and the run exits 0. The change is left uncommitted for you.
- **When the tests fail.** `checks` fails and the run goes back to `code`, which reads `.looprail/checks.log`. After five returns, the next failure goes to failover, which asks a person.
- **When the review rejects.** The run goes back to `code` once, which fixes what `.looprail/findings.md` names, then `checks` and `review` run again. A second rejection has used up `max_loops`, so failover, a person by default, is asked to retry the review, skip it, or stop.
- **Why the lifetimes differ.** The coder's [lifetime](glossary.md#lifetime) is `run`, so each return lands in the same conversation. The reviewer's is `step`, so each review starts fresh.

## hello-providers

[`hello-providers`](../examples/hello-providers/hello-providers.toml) asks every backend [Setting up agents](agent-setup.md) sets up, all at once, to write a file under the run's `TMPDIR` and read it back. It is the first thing to run on a new machine, after `looprail doctor`, to see which backends work.

- **How it runs.** A shell step per backend, with no `needs`, runs [`hello.sh`](../examples/hello-providers/hello.sh). It checks the backend with `looprail doctor --json`, which it reads with `jq`, then runs [`hello-provider.toml`](../examples/hello-providers/hello-provider.toml), below, as a run of its own, pinned to that backend's row with `--set @hello llm=<index>`.
- **Why a run of its own.** A failed agent step goes to its [failover](glossary.md#failover), and a failure failover cannot fix stops the run. So each backend runs apart, and its step always passes, with `status` and `reason` as its outputs. `report` then needs every step.
- **The file.** `[config.tmpdirs]` gives the run a `TMPDIR` of its own, which each backend's run inherits and which is removed when the run ends, as [Temp folders](../LRPS/tmpdirs.md) says.

<!-- BEGIN generated file ../examples/hello-providers/hello-provider.toml -->
```toml
[metadata]
spec_version = "1.0.0"
name = "hello-provider"
description = "One agent backend writes a file under $TMPDIR and reads it back. hello-providers runs it once per backend, pinning that backend's row."

# One row per agent backend docs/guide/agent-setup.md sets up, in its order, each on
# the harness's default model. A run pins one row with --set @hello
# llm=<index>, so it never moves on to the next.
[agents.hello]
lifetime = "step"

[[agents.hello.llm]]
provider = "claude"

[[agents.hello.llm]]
provider = "codex"

[[agents.hello.llm]]
provider = "grok"

[[agents.hello.llm]]
provider = "goose"

[[agents.hello.llm]]
provider = "cmd"
command = ["cmd", "acp"]

[[step.hello]]
kind = "agent"
description = "The agent writes a file under $TMPDIR, reads it back and says whether the two match."
agent = { name = "hello" }
brief = "briefs/hello.md"
failover = "agent"

[step.hello.outputs]
wrote = {
  description = "Whether the agent wrote the file.",
  schema = { type = "boolean" }
}
read_back = {
  description = "Whether the agent read the file back.",
  schema = { type = "boolean" }
}
matches = {
  description = "Whether what the agent read is what it wrote.",
  schema = { type = "boolean" }
}
note = {
  description = "The file's path, or what went wrong.",
  schema = { type = "string", minLength = 1 }
}

[[step.verify]]
kind = "shell"
description = "Fails with the agent's note unless it wrote the file, read it back and found the two match."
needs = ["hello"]
run = [
  "[ {{ steps.hello.outputs.wrote }}{{ steps.hello.outputs.read_back }}{{ steps.hello.outputs.matches }} = truetruetrue ] || { echo {{ steps.hello.outputs.note }} >&2; exit 1; }"
]
```
<!-- END generated file ../examples/hello-providers/hello-provider.toml -->

Run it from the top folder of this repository, or pass `{"dir": "<the folder>"}` from anywhere else. `--unattended` lets the failed report end the run rather than ask a person:

```
looprail run --unattended docs/examples/hello-providers/hello-providers.toml
```

- **What it prints.** `report` prints a table of each backend's `passed`, `failed` or `skipped`, and why.
- **Skipped.** A backend `looprail doctor` cannot start, as it is not on `PATH` or not signed in, is `skipped`, with the error `doctor --json` gives for its row, such as that its harness is not found on `PATH`. It does not fail the run.
- **Failed.** A backend that starts but whose run fails, such as one with no credits left, or whose agent's file did not match, is `failed`, with the error and the run folder of its run, which `looprail status --dir <folder>` reads.
- **A broken check.** When the check itself breaks, as `looprail` or `jq` is not on `PATH`, `hello-provider.toml` does not load or `--set` is rejected, every backend is `failed`, with doctor's exit code, its error output and the errors of its report, never `skipped`.
- **The exit code.** 0 when every backend passed or was skipped. Otherwise `report` fails and the run exits 1.
- **Checking again.** After you fix a backend, run the command again with `--fresh`, or check that backend alone with `--continue --redo <backend>`. Each check of a backend starts its run over in the same folder, so an earlier check's checkpoint never stands in for the new result.
- **The models.** Each row names no model, so each harness uses its default.
