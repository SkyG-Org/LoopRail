---
lrp: 43
title: Wait for a command
author: Ariel Sosnovsky
status: draft
type: feature
since:
supersedes:
migration:
---

## Motivation

Many waits already have a command that blocks until the thing has happened: a script that watches CI on a pull request, a client that waits for a deploy, a tool that waits for a lock.

A `shell` step ([LRP-0008](#lrp-0008-shell-steps)) can run such a command, but the run then shows a command at work for hours, the step holds a `[limits.shell]` slot throughout, and its time counts as work.

This LRP adds the condition `until.command` to the `wait` kind of [LRP-0041](#lrp-0041-wait-steps). It runs one command as a shell step does, and takes it that the command blocks. It is a `feature`.

## Specification

### The field

| Field | Type | Holds |
| ----- | ---- | ----- |
| `until.command` | string | One shell command, which blocks until what it waits for has happened. A template under the shell quoting rules. |

### Load rules

| Rule | Fails when |
| ---- | ---------- |
| `wait-until-command` | `until.command` is no string, or is blank. A list of commands fails too: the field is one command. |

### How the command runs

- The command runs once, when the step starts. It is not run again: there is no polling, and the step waits for the command to end.
- It runs through `sh -c` in the step's `cwd`, with stdin closed, as an entry of a shell step's `run` does ([LRP-0008](#lrp-0008-shell-steps)).
- It is rendered under the shell quoting rules ([LRP-0021](#lrp-0021-shell-quoting)), once, when the step starts. A reference with no value skips the step.
- Its exit code decides the step, as on a shell step:

| The command | The step |
| ----------- | -------- |
| Exits `0` | Passes, and its outputs are read. |
| Exits with any other code, is killed, or cannot start | Fails at once, naming the code or the cause. |

- The command gets `$LOOPRAIL_CURRENT_RUN_DIR`, `$LOOPRAIL_OUTPUTS` and `$LOOPRAIL_STATE`. It gets no `$LOOPRAIL_STATE_UPDATES`, as a shell-gate gets none ([LRP-0029](#lrp-0029-run-state)).
- A command still running when the step's `timeout` runs out is stopped as a timed-out command is ([LRP-0026](#lrp-0026-step-timeouts-and-retries)), and the step fails as timed out.
- The command takes no `[limits.shell]` slot, however long it runs, as [LRP-0041](#lrp-0041-wait-steps) says of every wait.

### Outputs

- A step on `until.command` may declare outputs ([LRP-0017](#lrp-0017-outputs)). The command writes them to the file `$LOOPRAIL_OUTPUTS` names, as a shell step does.
- They are read when the command exits 0, and it must set exactly the outputs the step declares.
- `state_update` ([LRP-0032](#lrp-0032-state-from-outputs)) may name them.

### Resuming

- A run stopped while the command runs stops the command. Resumed, the step runs the command again from the start, with an empty outputs file.
- So the command should be safe to run twice: it waits for a state of the outside world, and changes nothing itself.

### Beside a shell step

A `wait` step on `until.command` and a `shell` step run a command the same way. They differ in what the run makes of it:

| | `shell` step | `wait` step on `until.command` |
| - | ------------ | ------------------------------ |
| Shown as | A command at work. | Waiting for its `description`. |
| `[limits.shell]` | Takes a slot. | Takes none. |
| Its time | Counts as work. | Counted apart, as waiting. |
| Commands | A list, `run`. | One. |
| `retries`, `retry_delay`, `env` | May set them. | Has none. |

## Examples

CI on a pull request. GitHub CI stands here for any outside system: the format holds no logic for it, `ci-wait.sh` is a script of the project's, and looprail sees its exit code.

```toml
[[step.ci]]
kind = "wait"
description = "CI on the pull request"
needs = ["push"]
timeout = "90m"
on_fail = "code"
max_loops = 3
until = {
  command = "sh ci-wait.sh {{ steps.push.outputs.pr }}",
}
```

- `ci-wait.sh` blocks until every check has ended. It exits 0 when all are green, and with another code when one is red.
- Red CI fails the step at once and sends the run back to `code`, three times at most. So does a wait of 90 minutes.
- The run shows "waiting for: CI on the pull request", and the step holds no shell slot.

Files that fail to load:

- `until = { command = "" }`, and `until = { command = ["a", "b"] }`: the command is one string.

## Compatibility

Every file that loads today still loads and means the same. `until` is a field of the `wait` kind alone, which [LRP-0041](#lrp-0041-wait-steps) adds, so no file used `until.command`.

## Open questions

The text above takes the first option of each.

- **One command or a list.** `until.command` is one string, as above. Or it is a list, as a shell step's `run` is, run in order.
- **A command that does not block.** The step takes it that the command blocks, as above, and a command that returns early with a code other than 0 fails the step. A script that must look again and again loops inside itself.
