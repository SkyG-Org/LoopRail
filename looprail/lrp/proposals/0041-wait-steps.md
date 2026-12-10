---
lrp: 41
title: Wait steps
author: Ariel Sosnovsky
status: implemented
type: feature
since: 1.2.2
supersedes:
migration:
---

## Motivation

A run sometimes has to wait for something outside it: CI on a pull request, a shared device queue, a deploy window. The format has two ways to park a run there, and both mislead:

- A `human` step ([LRP-0012](#lrp-0012-human-steps)) that an outside driver answers. It shows as a question, so a person who answers it moves the run on before the condition holds, and its time counts as waiting for a person.
- A `shell` step ([LRP-0008](#lrp-0008-shell-steps)) that loops until a file appears. It shows as a command at work for hours, and holds a `[limits.shell]` slot throughout.

This LRP adds the kind `wait` and the parts every wait shares. What a step waits for is its condition, and each condition has an LRP of its own:

| Condition | Waits for | LRP |
| --------- | --------- | --- |
| `until.file` | A file to exist. | [LRP-0042](#lrp-0042-wait-for-a-file) |
| `until.command` | A command that blocks to end. | [LRP-0043](#lrp-0043-wait-for-a-command) |
| `until.signal` | A signal sent to the run from outside. | [LRP-0044](#lrp-0044-wait-for-a-signal) |
| `until.api` | An answer from an HTTP API that is asked again and again. | [LRP-0045](#lrp-0045-wait-for-an-api) |

It is a `feature`: no file that loads today uses the kind, so by the table of [LRP-0000](#lrp-0000-spec-proposals) it bumps the PATCH.

## Specification

### The fields

`kind = "wait"` needs `until` and may set `timeout`, `retries` and `retry_delay`.

| Field | Type | Default | Holds |
| ----- | ---- | ------- | ----- |
| `until` | table | Required | The condition: exactly one of `file`, `command`, `signal` and `api`. |
| `timeout` | duration | unset: no timeout | How long one attempt of the step may wait. More than `0s`. |
| `retries` | integer | `0`: one attempt | How many more times the step waits when an attempt fails. `0` to `100`. |
| `retry_delay` | duration | unset: no pause | The pause between two attempts. More than `0s`, and needs `retries` of 1 or more. |

- `timeout`, `retries` and `retry_delay` are the step fields of [LRP-0026](#lrp-0026-step-timeouts-and-retries), written the same way and with the same rules, which this LRP extends to the kind. They sit on the step, as on a `shell` or `api` step.
- The step also takes the fields of every step: `description`, `needs`, `cwd`, `when`, `for_each`, `on_fail`, `max_loops`, `failover`, `max_retries` and `state_update`.
- `description` is what the step is shown as waiting for, so it should name the thing awaited.
- No field sets how often a condition is checked, but for `until.api`, which has a `poll` of its own.
- In a JSON file `until` is an object with the same keys.

### Load rules

Each of these fails at load, with a message that names the field and what is wrong:

| Rule | Fails when |
| ---- | ---------- |
| `wait-until` | `until` is unset or no table; it holds none of `file`, `command`, `signal` and `api`, or more than one; or it holds another key. |
| `wait-timeout` | `timeout`, `retries` or `retry_delay` would fail on a shell step. |
| `wait-outputs` | The step declares outputs and its condition has none, as the condition's LRP says. |

These fail by the rule that a step may not set a field its kind does not have ([LRP-0006](#lrp-0006-steps)):

- `idle_limit`, `env`, `run`, `accept_exit` and `ask`.
- `failover = "agent"`, which only an agent or agent-gate step may set ([LRP-0022](#lrp-0022-failure)).
- `until` on a step of another kind.

### How a wait ends

A `wait` step starts as any step does: once its `needs` have settled, and when its `when` is true. One attempt of it then waits until one of four things happens.

| What happens | The step |
| ------------ | -------- |
| The condition holds | Passes. |
| The condition reports a failure, where its LRP has one | The attempt fails at once, not at the timeout. |
| `timeout` runs out | The attempt fails as timed out. |
| The run is stopped | Stops waiting. See [Resuming](#resuming-lrp-0041). |

A failed attempt is followed by another while the step has `retries` left, as [Retries](#retries-lrp-0041) says. The last attempt's result is the step's.

A `wait` step is not a gate: it sets no `accepted`, and it passes or fails.

### Retries

Retries work as on a shell step ([LRP-0026](#lrp-0026-step-timeouts-and-retries)):

- A step makes up to `retries + 1` attempts. An attempt that fails, timed out or not, is followed by another, after `retry_delay` when set, until one passes or the attempts run out.
- Each attempt waits afresh on the same condition, and gets the whole `timeout` of its own. `retry_delay` is not under the timeout.
- So a step with `timeout = "90m"` and `retries = 2` may wait up to 270 minutes, and the pauses between.
- Only after the last attempt fails do `on_fail`, `failover` and the rest of [LRP-0022](#lrp-0022-failure) apply.
- Retries count toward neither `max_loops` nor `max_retries`. Each time `on_fail` sends the run back to the step, or a person answers `retry`, the step gets its attempts afresh.
- A `for_each` step retries each item on its own.

### With the other fields

| Field or rule | On a `wait` step |
| ------------- | ---------------- |
| `needs` | As on any step. The wait starts once every step it needs has passed or been skipped. A step that needs the wait starts once it passes. |
| `when` | As on any step. A step whose `when` is false is skipped, and never waits. |
| `for_each` | Each item waits on its own, with its own `timeout`. |
| `on_fail`, `max_loops` | A failed wait, timed out or not, sends the run back as any failed step does ([LRP-0022](#lrp-0022-failure)). It may name the step itself. Each loop waits afresh, with the whole `timeout`. |
| `failover`, `max_retries` | When `on_fail` does not apply, a person is asked to `retry`, `skip` or `stop`, as for any step. `retry` waits afresh. That question is a wait for a person, and the wait before it is not. |
| `timeout` | Caps one attempt, measured from when the attempt starts to wait. A step with none waits until its condition holds, its condition reports a failure, or the run is stopped. |
| `retries`, `retry_delay` | As on a shell step. See [Retries](#retries-lrp-0041). |
| `[limits]` | A `wait` step never takes a slot and counts against no limit of [LRP-0023](#lrp-0023-limits), whatever its condition. |
| `idle_limit` | Not a field of the kind, and no idle limit applies: a wait with no update for hours is in order. Only `timeout`, and a cap on the whole run when it has one, end it. |
| Outputs | A condition has outputs only where its LRP says so. The kind sets none of its own. |

### What a run shows

- A `wait` step that is waiting is shown as **waiting for: `<description>`**, on every front end. It is shown neither as a question nor as a step at work.
- No front end offers an answer to it. A person cannot end the wait the way a question is answered.
- A front end may send a signal to a step that waits on `until.signal` ([LRP-0044](#lrp-0044-wait-for-a-signal)), to release it or fail it. No other wait can be ended by hand.
- A front end that lists what a run waits on lists each waiting step apart from the questions for a person, and says when the step began to wait.
- The time a step spends waiting is counted apart: not as time the run waited for a person, and not as time a step was at work. No estimate treats it as either.
- A run whose only unsettled steps are waiting is shown as waiting, not as running and not as asking.

### Resuming

- A run stopped while a `wait` step waits leaves the step unsettled. Resumed, the step goes back to waiting on the same condition.
- What a condition does on resume is in its LRP.
- `timeout` carries on over a resume. The time the attempt under way waited before the run was stopped still counts, and the time the run was stopped does not. A step with `timeout = "12h"` that waited 5 hours has 7 hours left when its run resumes.
- The attempts already made still count too: a resumed step has the `retries` it had left.

## Examples

A step that waits, with the shared fields. The condition here is a file ([LRP-0042](#lrp-0042-wait-for-a-file)):

```toml
[[step.devqueue]]
kind = "wait"
description = "Waiting for the next batch device test"
needs = ["build"]
timeout = "12h"
on_fail = "build"
max_loops = 3
until = {
  file = ".looprail/device_result.json",
}
```

- The run shows "waiting for: Waiting for the next batch device test", with no answer to press.
- With no file in 12 hours the step fails as timed out, and the run goes back to `build`, three times at most.

Files that fail to load:

- A `wait` step with no `until`, or `until = {}`.
- `until = { file = "done", signal = true }`: a wait has exactly one condition.
- `until = { socket = "/tmp/s" }`: `socket` is no condition.
- `timeout = "0s"`, and `retry_delay = "1m"` with no `retries`.

## Compatibility

Every file that loads today still loads and means the same. `wait` was not a kind, so no file used it, and `until` is a field of this kind alone.

A file that names the kind and declares an earlier version fails under the since rule of [LRP-0001](#lrp-0001-spec-versioning), naming the kind and both versions.

This LRP sets no condition of its own, so it is implemented together with at least one of [LRP-0042](#lrp-0042-wait-for-a-file) to [LRP-0045](#lrp-0045-wait-for-an-api). A condition whose LRP is not implemented fails at load as an unknown key of `until`.

The page on steps ([LRP-0006](#lrp-0006-steps)), which lists the kinds, and the pages on timeouts ([LRP-0026](#lrp-0026-step-timeouts-and-retries)) and limits ([LRP-0023](#lrp-0023-limits)) gain the kind when this LRP is implemented. Implemented on spec 1.2.1 together with [LRP-0042](#lrp-0042-wait-for-a-file), it makes 1.2.2, and the kind and `until` are since that version.
