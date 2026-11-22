---
lrp: 25
title: The operator
author: Ariel Sosnovsky
status: implemented
type: feature
since: 0.3.0
supersedes:
migration:
---

## Motivation

When a step fails and nothing in the file handles it, the run asks a person a question: the error, the end of the log, a short summary, and the choices `retry`, `skip`, `stop`, `feedback` and `ask`. The slow part is the gap before the answer. Most of that gap is diagnosis: opening the run folder, reading the logs, working out whether the failure is the step's fault or the loop's. While the run goes, "what is going on?", "is a step stuck?" and "why is it slow?" have the same cost. When the run ends, nothing looks back at it to say how the loop could be faster or more reliable.

An operator is one more agent in a run that does that work. It watches the run, writes a short note after each step, investigates each failure, recommends an answer, can propose a fix as a new step, answers a person's questions, and reflects on the loop when the run ends. It proposes; a person decides. It never answers a question, cancels or resumes on its own.

The goal it is measured on is time to resolution: from a failure question being posted to the run moving again.

## Specification

### The `[operator]` table

A file opts in with a top-level `[operator]` table. A file without it has no operator.

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `enabled` | bool | | Off turns the operator off for this file. On when the table is present and the field is left out. |
| `agent` | agent | yes | Harness and model, in the shape of a step's `agent`: an inline agent or `{ name = "<name>" }` for a named agent. |
| `brief` | string | | A brief file next to the looprail. Its text is added to the default brief that ships with looprail; it does not replace it. |
| `stuck_after` | duration | | How long a running step may go without an event before the operator checks on it. `30m` when unset. |
| `budget` | budget | | Caps on one turn of the operator, in the fields below. |

#### Operator budget fields

Written as `[operator.budget]`.

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `max_turn_seconds` | int | | Wall time for one investigation, answer or reflection. 300 when unset. |
| `max_tokens_per_investigation` | int | | Tokens one investigation may spend. 200000 when unset. |

Nothing is added to a step. There are no tiers, no per-step access lists, no per-step opt-outs and no list of events to react to: the operator sees every step the same way and every event wakes it.

### How the operator runs

- It is declared like a step's agent and runs like one: in the run's working folder, with the run's environment. It differs from a step in three ways: it is not in the step order, it has its own slot, and it writes only to its own folder.
- It takes a slot of its own limit key, `operator`, one per run. It takes none of the agent slots the steps share, and its tokens are not added to the run's totals or limits.
- Beyond the budget, it makes one investigation per failure, one short turn per note, and proposes at most one fix step per failure. When a turn runs out of budget, the operator's `give_up` is called for it with what it has so far.
- It starts when the run starts and stops when the run ends, or after a reflection. It listens for the run's events; it does not poll. The run never waits for it: a note lands when it is ready, and an investigation runs while the failure question is open, so other steps keep going.
- It takes one turn at a time. Events queue. Several failures at once are investigated one after another, newest first, with one response when the causes match.
- It is not a step and has no `on_fail`. When it fails, the run writes one `operator.failed` event, the status shows it, and the failure question stands as it does today. It never investigates the failure of a fix step it proposed.
- One operator covers a run and every looprail step in it, however deep: the one the `[operator]` table of the top run's file declares. A child looprail, one a looprail step runs, starts none of its own. Its `[operator]` table is checked at load but never runs, even when the top file has none, and then the run has no operator. It takes effect only when that file is the top run.
- Secrets are handled as today: `{{ env.<NAME> }}` values are hidden from everything the run writes, so from everything the operator reads.

### What it does on each event

| Event | What the operator does |
| --- | --- |
| run started | Reads the file and briefs. Writes a "run started" note. |
| step ended | Reads the step's log. Writes one short paragraph and a list of issues it saw to `operator/notes.md`, and emits `operator.note` with the step's name. Status shows the note on the step's line, up to 300 characters. No note when a step starts. |
| failure question posted | Investigates, then responds in fixed sections: what happened; likely cause and how sure; recommended answer with feedback text; a fix step, when one helps; access it did not have; what else would help. The response is attached to the question. |
| step outcome `limited` | Writes a note with the reset time and recommends resume once it has passed. |
| no event for `stuck_after` | Checks capacity and the log tail. Writes a note if the step is stuck. It never cancels. |
| a person asks a question | Answers from status, notes and logs. |
| run ended | Writes a final note. A reflection becomes available. |

"Stuck" is judged from the live run only: time since the step's last event, whether it waits for a slot, whether its agent session is idle or still producing output, and the log tail. No history is kept across runs; run folders are pruned as today.

### Fix steps

- `propose.fix_step` writes `operator/proposals/<n>.toml`: a `shell` step with its commands or an `agent` step with its brief, and a description. The open question gains the choice `fix`, and the full command or brief is part of the question.
- Answering `fix` adds a step `fix-<n>` to this run only. It is written to `state.json` and `events.jsonl` and gets its own log folder. The file is unchanged, so the checkpoint stays valid. Answering `fix` with text runs an edited version: the text replaces the command or brief, and the run records it as edited by a person.
- The fix step runs like any step: same working folder, same environment. If it passes, the failure question is asked again with `retry` recommended, and a person answers it; nothing retries on its own. If it fails, the person gets its log, and the operator does not investigate it.

### Reflection

- On any ended run whose folder still exists, `looprail reflect <run>` and the MCP tool `reflect` run one turn of the operator over its notes and the run folder.
- It writes `operator/reflection.md` and returns it: a table per step (time, loops, retries, tokens), what went well, what was slow or broke, proposed edits to the file and briefs as a diff, and which fix steps of this run to promote into the file. Fix steps are proposed for promotion only here.
- It needs no git and opens no pull request. A loop change always means a new run, since a resume is refused when the file changed, and the reflection says so.

### Asking the operator

`looprail ask <run> "<question>"` and the MCP tool `ask_operator` put a question to the operator of a running or ended run. The answer is written to `operator/answers/<n>.md` and returned. Each run mode (the TUI, the web page, and `--std` with the MCP server) shows the notes, the response to a failure, the `fix` choice, the question and the reflection in its own way; the files in the run folder are the one source.

### Tools

The operator gets every tool below; a file cannot narrow the list. Every result is capped in size: a tool returns a page, never a whole file. It has no shell. `read` tools read the run or the working folder, `own` tools write only inside `operator/`, and `propose` tools attach something to the run for a person to see.

| Tool | Kind | Returns |
| --- | --- | --- |
| `run.status`, `run.events`, `run.question`, `run.capacity`, `run.inputs`, `run.outputs`, `run.file`, `run.brief` | read | The run's state and steps, its events, the open question, slots in use, inputs as recorded, a step's outputs, the file as loaded, a step's brief. |
| `log.read`, `log.search`, `log.summary`, `log.fix` | read | Log lines by range (at most 500 a call), matching lines, the failure summary, a fix step's log. |
| `repo.list`, `repo.read` | read | Files under a path; a file's lines by range. |
| `repo.git_status`, `repo.git_log`, `repo.git_diff` | read | Only when the working folder is a git repo; absent otherwise, and the brief says so. Nothing that changes the repo. |
| `session.transcript` | read | What a step's agent said and did, from the harness's transcript. |
| `notes.read`, `notes.write` | own | The notes so far; append a note for a step. |
| `script.write`, `script.run`, `script.list` | own | Validate and save a script to `operator/scripts/<name>.star`; run it with a JSON input; list scripts and their past runs. |
| `propose.answer` | propose | Marks one of the question's choices as recommended, with feedback text and evidence. |
| `propose.fix_step` | propose | Writes a proposal and adds the `fix` choice. |
| `propose.loop_change` | propose | In a reflection only: a diff and its reason. |
| `request_access` | propose | One line in the response's "access I did not have". The section always appears, "none" when empty. |
| `give_up` | propose | Ends an investigation as "no answer": what it looked at, ruled out, and what would help. Not counted as resolved. |
| `respond` | propose | Ends an investigation or answer with the fixed sections. |

### Analysis in a sandbox

For analysis of what it collected, the operator writes Starlark scripts and runs them. The engine is a copy of `safeg/scripting` from safety-harness: no modules are registered, the script sees only the language's built-ins, and the data arrives as the one argument of `main(input)`. A script can reach no file, network or clock. `script.write` validates first and returns problems with line and column. `script.run` runs in looprail's process under the engine's limits (2 seconds, 10 million steps, 1 MiB of output, 64 KiB of prints) and records the input and result next to the script.

### On the record

Everything the operator does is an event in `events.jsonl`: `operator.started`, `operator.note`, `operator.investigation` with tokens, time and verdict, `operator.script`, `operator.proposal`, `operator.gave_up`, `operator.reflect` and `operator.failed`. Its transcripts are under `operator/turns/<n>/`. Status marks text the operator wrote. Two times are recorded per failure, from the question being posted to the answer, and from the failure to the run moving again, with whether the recommended answer was the one given.

## Examples

The spec's `change` example with an operator. The steps do not change.

```toml
[metadata]
spec_version = "0.3.0"
name = "change"
description = "One change, coded, reviewed and fixed."

[inputs.static]
issue = { type = "int", description = "The issue.", min = 1 }

[operator]
agent = { command = ["claude-agent-acp"], model = "sonnet" }
brief = "briefs/operator.md"
stuck_after = "30m"

[operator.budget]
max_turn_seconds = 300
max_tokens_per_investigation = 200000

[[step.code]]
kind = "agent"
description = "An agent fixes the issue."
agent = { command = ["claude-agent-acp"], model = "opus" }
brief = "briefs/code.md"

[[step.test]]
kind = "shell-gate"
description = "Passes when the tests pass."
needs = ["code"]
run = ["make test"]
accept_exit = [0]
on_fail = "code"
max_loops = 2
```

When `test` fails twice and the run asks a person, the operator reads the test log, finds a fixture that was never copied, and attaches to the question: what happened, the likely cause, `retry` as the recommended answer, and a fix step `cp testdata/fixture.json .tmp/` as the choice `fix`. The person answers `fix`, then `retry`.

`briefs/operator.md`, added to the default brief:

```markdown
This repo's tests need the fixtures in testdata/. A test that cannot find one
is a setup problem, not a code problem.
```

## Compatibility

Adds a top-level table and changes the meaning of no 0.2.0 file. A file without `[operator]` runs exactly as before. A file with it fails to load on a looprail older than the version that implements this LRP, naming the field, as any newer field does.
