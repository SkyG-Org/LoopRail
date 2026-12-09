---
lrp: 44
title: Wait for a signal
author: Ariel Sosnovsky
status: draft
type: feature
since:
supersedes:
migration:
---

## Motivation

Some waits end when another system says so: a scheduler that has tested a batch, or a CI job that reports its own result. Such a system should be able to release the run directly, with no file to agree on and no command that watches.

Today the only way is a `human` step ([LRP-0012](#lrp-0012-human-steps)) that the system answers. It shows as a question to a person, who can answer it first.

This LRP adds the condition `until.signal` to the `wait` kind of [LRP-0041](#lrp-0041-wait-steps), and says what a signal is. It is a `feature`.

## Specification

### The field

| Field | Type | Holds |
| ----- | ---- | ----- |
| `until.signal` | boolean | `true`: the wait ends only when the step is signalled from outside the run. |

### Load rules

| Rule | Fails when |
| ---- | ---------- |
| `wait-until-signal` | `until.signal` is not `true`. `false` fails: a step with no signal sets another condition. |

A step on `until.signal` declares no outputs.

### A signal

- A signal is sent to a run from outside it. It names one step, and is one of two sorts: a release or a failure. It may carry one line of text.
- A release passes the step. A failure fails it at once, with the text as the reason when one was given.
- An item of a `for_each` step is named as its entry is, `<step>[<index>]`. A signal that names the step alone is refused when the step has `for_each`.
- The step runs nothing, and looks at nothing. Only a signal, its `timeout` or a stop of the run ends the wait.

### Which signals are taken

A signal is taken or refused, and the sender is told which, and why when it is refused.

| The step named is | The signal is |
| ----------------- | ------------- |
| A `wait` step on `until.signal` that is waiting | Taken. It settles the step. |
| That step, already settled by a signal or by its `timeout` | Refused. |
| That step, not yet started | Refused, and not kept. It is not applied when the step later starts to wait. |
| That step, which was waiting when its run was stopped | Kept. See [A stopped run](#a-stopped-run-lrp-0044). |
| Unknown, of another kind, or a wait on another condition | Refused. |
| A step of a run that has ended | Refused. |

- The first signal a waiting step takes settles it. A second one is refused, since the step has settled.
- A refused signal changes nothing.
- A signal can come before the run reaches the step, when the outside system is done first. It is refused, so a sender that may be early sends again until its signal is taken.

### A stopped run

- A signal sent while the run is stopped, to an `until.signal` step that was waiting when it stopped, is kept with the run. The sender is told it is kept and not yet applied.
- A kept signal has settled nothing yet. A later signal to the same step, sent while the run is still stopped, takes its place, and the sender is told it replaced one.
- When the run resumes, the last signal kept is applied before the step waits again: a release passes the step, and a failure fails it.
- A kept signal does not expire. It is applied however long the run stays stopped, and never if the run is not resumed.
- With no kept signal, the step goes back to waiting on resume.

## Examples

A shared emulator queue. The scheduler outside the run releases each build once its batch is tested:

```toml
[[step.devqueue]]
kind = "wait"
description = "Waiting for the next batch device test"
timeout = "24h"
until = {
  signal = true,
}
```

- The scheduler sends a release to `devqueue` after the batch test, and the step passes.
- When the build failed the test, it sends a failure with the reason, and the step fails with it.
- When the run was stopped for the night, the signal is kept, and the step settles when the run resumes.
- With no signal in 24 hours the step fails as timed out.

CI on a pull request, where the last job of the CI workflow sends the signal:

```toml
[[step.ci]]
kind = "wait"
description = "CI on the pull request"
needs = ["push"]
timeout = "90m"
on_fail = "code"
until = {
  signal = true,
}
```

Files that fail to load:

- `until = { signal = false }`.
- `[step.ci.outputs]` on the step: a signal wait declares no outputs.

## Compatibility

Every file that loads today still loads and means the same. `until` is a field of the `wait` kind alone, which [LRP-0041](#lrp-0041-wait-steps) adds, so no file used `until.signal`.

How a signal is sent is not part of the format, by [LRP-0000](#lrp-0000-spec-proposals): the command line, the `--std` protocol and the MCP tools each offer it, and may change with no LRP.

## Open questions

The text above takes the first option of each.

- **Signals to other waits.** Only a step on `until.signal` takes one, as above. Or any `wait` step does, so a file, command or API wait can be released by hand.
- **Outputs.** A signal wait has none, as above. Or a signal carries values, which the step declares as outputs.
