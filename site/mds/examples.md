# Worked examples

This page walks through the looprails in [`docs/examples/`](../../docs/examples/), each in a folder with its [briefs](glossary.md#brief). Every one loads: the site's build fails on one that does not, and reads each file into this page as it builds, so what you read here is the file.

## tidy

[`tidy`](../../docs/examples/tidy/tidy.toml) formats a folder, then has an [agent-gate](glossary.md#agent-gate) check the result. [Quick start](../docs/#quickstart) shows its file and its brief, then writes, checks and runs it.

- **When it passes.** Both steps pass and the run exits 0. [The stdio protocol](../../docs/reference/protocol/README.md) lists the lines `--std` prints.
- **When it fails.** Give it a file with an unused import, which `gofmt` leaves alone. The agent answers `dirty`, so `check` fails with `verdict=dirty`. The step names no [`on_fail`](glossary.md#on_fail), so its [failover](glossary.md#failover), a person by default, is asked to retry it, skip it or stop. `stop` exits 1.
- **When it cannot start.** Without `gofmt` on `PATH`, `format` fails with `run[0] (gofmt -w {{ inputs.target }}) exited 127` and `check` never starts. With a harness that is not signed in, `check` fails on its first prompt with `Authentication required`. `looprail doctor docs/examples/tidy/tidy.toml` finds that before a run.
- **Changing it.** Add `on_fail = "format"` and `max_loops = 2` to `check`, and a rejection runs the formatter and the check again, at most twice, before the run fails.

## implement-review

[`implement-review`](../../docs/examples/implement-review/implement-review.toml) shows how to implement and review a change. After a shell step clears what an earlier run left, a coder implements a task. Tests that fail send it back to the coder, and a reviewer's must-fix findings send it back once more, after which a person decides.

<img src="../../assets/diagrams/implement-review.svg" alt="The implement-review steps: clear, then code, then checks, then review, each needing the one before. Failed tests go back to code up to 5 times, must-fix findings go back once, and a second rejection asks a person. A return to code never runs clear again.">

<div data-file="../../docs/examples/implement-review/implement-review.toml"></div>

The two briefs pass work between the loops through files in `.looprail/`, since a step can read only the steps it [`needs`](glossary.md#needs), and the coder runs before the review. The coder trusts those files, so `clear` removes any that a stopped run left behind. A return to `code` runs `code` and what needs it but not `clear`, as [Going back with on_fail](../../docs/LRPS/failure.md#going-back-with-on_fail) says, so this run's files still reach the coder:

<div data-file="../../docs/examples/implement-review/briefs/code.md"></div>

<div data-file="../../docs/examples/implement-review/briefs/review.md"></div>

Run it in a Go project, from its top folder, with the example's path:

```
looprail run path/to/docs/examples/implement-review/implement-review.toml '{"task": "Add a --json flag to the list command"}'
```

- **When it passes.** `clear`, `code`, `checks` and `review` each pass once, and the run exits 0. The change is left uncommitted for you.
- **When the tests fail.** `checks` fails and the run goes back to `code`, which reads `.looprail/checks.log`. After five returns, the next failure goes to failover, which asks a person.
- **When the review rejects.** The run goes back to `code` once, which fixes what `.looprail/findings.md` names, then `checks` and `review` run again. A second rejection has used up `max_loops`, so failover, a person by default, is asked to retry the review, skip it, or stop.
- **Why the lifetimes differ.** The coder's [lifetime](glossary.md#lifetime) is `run`, so each return lands in the same conversation. The reviewer's is `step`, so each review starts fresh.

## hello-providers

[`hello-providers`](../../docs/examples/hello-providers/hello-providers.toml) asks every backend [Setting up agents](agent-setup.md) sets up, all at once, to write a file under the run's `TMPDIR` and read it back. It is the first thing to run on a new machine, after `looprail doctor`, to see which backends work.

- **How it runs.** A shell step per backend, with no `needs`, runs [`hello.sh`](../../docs/examples/hello-providers/hello.sh). It checks the backend with `looprail doctor --json`, which it reads with `jq`, then runs [`hello-provider.toml`](../../docs/examples/hello-providers/hello-provider.toml), below, as a run of its own, pinned to that backend's row with `--set @hello llm=<index>`.
- **Why a run of its own.** A failed agent step goes to its [failover](glossary.md#failover), and a failure failover cannot fix stops the run. So each backend runs apart, and its step always passes, with `status` and `reason` as its outputs. `report` then needs every step.
- **The file.** `[config.tmpdirs]` gives the run a `TMPDIR` of its own, which each backend's run inherits and which is removed when the run ends, as [Temp folders](../../docs/LRPS/tmpdirs.md) says.

<div data-file="../../docs/examples/hello-providers/hello-provider.toml"></div>

Run it from the top folder of this repository, or pass `{"dir": "<the folder>"}` from anywhere else. `--unattended` lets the failed report end the run rather than ask a person:

```
looprail run --unattended docs/examples/hello-providers/hello-providers.toml
```

- **What it prints.** `report` prints a table of each backend's `passed`, `failed` or `skipped`, and why.
- **Skipped.** A backend `looprail doctor` cannot start, as it is not on `PATH` or not signed in, is `skipped`, with the error `doctor --json` gives for its row, such as that its harness is not found on `PATH`. It does not fail the run.
- **Failed.** A backend that starts but whose run fails, such as one with no credits left, or whose agent's file did not match, is `failed`, with the error and the run folder of its run, which `looprail runs status <folder>` reads.
- **A broken check.** When the check itself breaks, as `looprail` or `jq` is not on `PATH`, `hello-provider.toml` does not load or `--set` is rejected, every backend is `failed`, with doctor's exit code, its error output and the errors of its report, never `skipped`.
- **The exit code.** 0 when every backend passed or was skipped. Otherwise `report` fails and the run exits 1.
- **Checking again.** After you fix a backend, run the command again with `--fresh`, or check that backend alone with `--continue --redo <backend>`. Each check of a backend starts its run over in the same folder, so an earlier check's checkpoint never stands in for the new result.
- **The models.** Each row names no model, so each harness uses its default.

## triage

[`triage`](../../docs/examples/triage/triage.toml) lists the TODO and FIXME comments of a folder and has an agent sort them into worth fixing now and not. A person picks the ones to fix, and a looprail of its own fixes each pick. It is the use case of a `human` step's [typed question](glossary.md#typed-question), whose rules are in [Input](../../docs/LRPS/kinds/human.md#input).

<div data-file="../../docs/examples/triage/triage.toml"></div>

- **The list.** A shell step runs [`list.sh`](../../docs/examples/triage/list.sh), which finds the comments with `grep` and writes them as a JSON list with `jq`. A shell step stands in for a tracker here, so the example needs no login.
- **The options.** The agent writes an option per comment: an `id`, a `label`, a `group` it is shown under and `selected` when it is worth fixing now. Its `file`, `line` and `text` are shown to nobody, and ride along to the answer.
- **The pick.** `pick` is a `multi_choice` over `sort`'s list, so the person sees the comments under their two groups, the agent's picks already ticked. An empty reply takes those picks. Its `answer` is the options the person kept, whole, in the list's order.
- **The fixes.** `fix` runs [`fix.toml`](../../docs/examples/triage/fix.toml) once per option in `answer`. Each option's `file`, `line` and `text` are its static inputs, and its other fields are left out, as [Inputs of the looprail](../../docs/LRPS/kinds/looprail.md#inputs-of-the-looprail) says.
- **One at a time.** The items of a `for_each` start together, so `[limits.agent.claude-agent-acp]` lets one agent run at a time, and two fixes never edit a file at once.

<div data-file="../../docs/examples/triage/briefs/sort.md"></div>

Run it from the top folder of this repository, since `list.sh`'s path and `fix.toml`'s are from where the run starts:

```
looprail run docs/examples/triage/triage.toml '{"target": "looprail/internal"}'
```

- **When it passes.** `list` and `sort` pass, `pick` waits for you, and `fix[0]`, `fix[1]` and so on each fix one comment you picked. The changes are left uncommitted for you.
- **When there is nothing to pick.** A folder with no comment gives `sort` an empty list. `pick` then asks nobody and sets `answer = []`, and `fix` is skipped. Picking none does the same.

## tally

[`tally`](../../docs/examples/tally/tally.toml) lists the TODO and FIXME comments of a folder, then counts them by file with a Python script. It is the use case of a [script step](../../docs/LRPS/kinds/script.md): a short computation over JSON, with a typed input and a checked result, where a shell step would give only an exit status and a text file.

<div data-file="../../docs/examples/tally/tally.toml"></div>

<div data-file="../../docs/examples/tally/tally.py"></div>

- **The runtime.** `[runtimes.python]` runs the script with `python3 -I`, adding the saved script's path as the last argument, as [Runtimes](../../docs/LRPS/runtimes.md) says.
- **The input.** `input` is one JSON value on the script's standard input. `"{{ steps.list.outputs.comments }}"` is one reference alone, so the script gets the list, not its text.
- **The result.** The script prints one JSON object holding exactly the outputs `count` declares, each checked by its schema. `state_update` then sets `total` in the run's state.
- **The file.** `tally.py` is read when the looprail loads. A run continued with `--continue` runs the text it first loaded, even after the file changed.

Run it from the top folder of this repository, with `python3` on `PATH`:

```
looprail run docs/examples/tally/tally.toml '{"target": "looprail/internal"}'
```

- **When it passes.** `list` and `count` pass, and `count`'s outputs hold the total and the count for each file.
- **When it fails.** Without `python3` on `PATH`, `count` fails, naming the runtime's command. A script that prints anything besides its one JSON object fails `count` too, and the error says which.
