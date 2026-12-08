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

- It is declared like a step's agent and runs like one: in the run's working folder, with the run's environment. It differs from a step in three ways: it is not in the step order, it has its own slot, and it writes only to a place of its own, never to the working folder.
- Its turns take slots of its own limit key, `operator`. They take none of the agent slots the steps share, and its tokens are not added to the run's totals or limits.
- Beyond the budget, it makes one investigation per failure and proposes at most one fix step per failure, or two when the first failed ([LRP-0037](#lrp-0037-operator-reach-commands-and-a-second-fix-step)). When a turn runs out of budget, it gives up with what it has so far.
- It starts when the run starts and stops when the run ends, or after a reflection. The run never waits for it: a note lands when it is ready, and an investigation runs while the failure question is open, so other steps keep going.
- Several failures at once are investigated newest first, with one response when the causes match.
- It is not a step and has no `on_fail`. When it fails, the run says so and the failure question stands as it would with no operator. It never investigates the failure of a fix step it proposed.
- One operator covers a run and every looprail step in it, however deep: the one the `[operator]` table of the top run's file declares. A child looprail, one a looprail step runs, starts none of its own. Its `[operator]` table is checked at load but never runs, even when the top file has none, and then the run has no operator. It takes effect only when that file is the top run.
- Secrets are handled as for every step: `{{ env.<NAME> }}` values are hidden from everything the run records, so from everything the operator reads and writes.

### What it does on each event

| Event | What the operator does |
| --- | --- |
| run started | Reads the file and briefs. Writes a "run started" note. |
| step ended | Reads the step's log. Writes one short paragraph and a list of issues it saw, which the run shows on the step. No note when a step starts. |
| failure question posted | Investigates, then responds in fixed sections: what happened; likely cause and how sure; recommended answer with feedback text; a fix step, when one helps; access it did not have; what else would help. The response is attached to the question. |
| step outcome `limited` | Writes a note that says whether a usage limit or a 4xx or 5xx API error stopped the step. For a limit, it gives the reset time and recommends resume once it has passed. For an API error, it recommends resume once the provider recovers, or a fix to the request. |
| no event for `stuck_after` | Checks the step and writes a note if it is stuck. It never cancels. |
| a person asks a question | Answers from the run's state, its notes and the logs. |
| run ended | Writes a final note. A reflection becomes available. |

"Stuck" is judged from the live run only. No history is kept across runs.

### Fix steps

- A fix step is a `shell` step with its commands or an `agent` step with its brief, and a description. Proposing one adds the choice `fix` to the open question, and the question shows the full command or brief.
- Answering `fix` adds a step `fix-<n>` to this run only. The file is unchanged, so the run can still be resumed. Answering `fix` with text runs an edited version: the text replaces the command or brief, and the run records it as edited by a person.
- The fix step runs like any step: same working folder, same environment. If it passes, the failure question is asked again with `retry` recommended, and a person answers it; nothing retries on its own. If it fails, the person gets its log, and the operator may investigate the failure again, as [LRP-0037](#lrp-0037-operator-reach-commands-and-a-second-fix-step) says.

### Reflection and questions

- On any ended run, a person can ask for a reflection: one turn of the operator over its notes and the run. It gives a table per step (time, loops, retries, tokens), what went well, what was slow or broke, proposed edits to the file and briefs as a diff, and which fix steps of this run to promote into the file. Fix steps are proposed for promotion only here. A loop change always means a new run, and the reflection says so.
- A person can put a question to the operator of a running or ended run, and gets its answer.

### What it can reach

- It reads the run and the working folder, a page at a time, and nothing that changes the repo. It has no shell. A file cannot narrow what it reaches.
- What it writes stays in its own place in the run, and what it proposes is attached to the run for a person to see.
- It may analyse what it collected in a sandbox that reaches no file, network or clock.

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
