---
lrp: 42
title: Wait for a file
author: Ariel Sosnovsky
status: draft
type: feature
since:
supersedes:
migration:
---

## Motivation

The simplest thing a run can wait for is a file that something outside it writes: a scheduler that drops a result once a shared device has tested a build, or a deploy tool that leaves a marker.

A loop adds a catch. When `on_fail` sends the run back and it reaches the wait again, the file of the last pass is still there, and the wait would end at once. The step needs a way to say when the file is removed.

This LRP adds the condition `until.file` to the `wait` kind of [LRP-0041](#lrp-0041-wait-steps). It is a `feature`.

## Specification

### The fields

| Field | Type | Default | Holds |
| ----- | ---- | ------- | ----- |
| `until.file` | string or table | | A path, or a table with `path` and `delete_file`. A string is the same as `{ path = <string> }`. |
| `until.file.path` | string | Required in the table | The path. A template rendered as plain text. |
| `until.file.delete_file` | list of strings | `[]` | When the step removes the file: any of `on_wait_start`, `on_retry` and `on_success`. |

### Load rules

| Rule | Fails when |
| ---- | ---------- |
| `wait-until-file` | `until.file` is neither a string nor a table, or its path is blank; or the table holds a key other than `path` and `delete_file`. |
| `wait-delete-file` | `delete_file` is no list, holds a value other than `on_wait_start`, `on_retry` and `on_success`, or names one twice. |

A step on `until.file` declares no outputs.

### When the wait ends

- The condition holds when a file or a folder exists at the path, once symlinks are followed. Nothing is read from it.
- A relative path is from the step's `cwd`.
- The path is rendered once, when the step starts. A reference with no value skips the step, as in any template ([LRP-0018](#lrp-0018-templates-and-references)).
- A path that exists when the step starts ends the wait at once.
- The step passes soon after the path comes to exist. No field sets how often the path is looked at, and an author can rely on no interval.
- The step sees a file as soon as it exists, whole or not. A writer should write elsewhere and move the file into place.
- The condition reports no failure. A file wait fails only by its `timeout`.

### Removing the file

By default the step never removes the file, so a step that `on_fail` sends the run back to passes at once while the file of the last pass is still there. `delete_file` lists when the step removes the file at `path`:

| Value | Removes the file |
| ----- | ---------------- |
| `on_wait_start` | Every time the step starts to wait, before it first looks: on its first pass, and on each later one. Only a file written after the wait began ends it. |
| `on_retry` | When the step starts to wait again after an earlier pass of it: a loop that `on_fail` sent back, or a `retry`. The first pass removes nothing, so a file that is there before the step first runs still ends the wait. |
| `on_success` | When the condition holds, before the step passes, so the file is used up. |

- There is no value for a failed wait. A file wait fails only by timing out, and then there is no file to remove.
- A file that is already gone is not an error.
- A file that cannot be removed fails the step, naming the path and the cause.
- Only a file is removed. A folder at the path is left, and fails the step when `delete_file` asks to remove it.

### Resuming

- On resume the path is looked at at once, so a file written while the run was stopped ends the wait.
- A resume is not a start: a step that goes back to waiting when its run is resumed removes nothing, whatever `delete_file` holds.

## Examples

A shared emulator queue. A scheduler outside the run tests each batch of builds on one device:

```toml
[[step.devqueue]]
kind = "wait"
description = "Waiting for the next batch device test"
timeout = "12h"
until = {
  file = {
    path = ".looprail/device_result.json",
    delete_file = ["on_success"],
  },
}
```

- The scheduler moves the result into place once the batch is tested, and the step passes.
- The step then removes the file, so a loop back into this step waits for the next result and does not pass on the old one.

With nothing to remove, the path alone is enough:

```toml
until = {
  file = ".looprail/device_result.json",
}
```

Files that fail to load:

- `until = { file = "" }`, and `until = { file = { delete_file = ["on_success"] } }`, which has no path.
- `until = { file = { path = "done", delete_file = ["on_fail"] } }`: `on_fail` is no such value.
- `[step.devqueue.outputs]` on the step: a file wait declares no outputs.

## Compatibility

Every file that loads today still loads and means the same. `until` is a field of the `wait` kind alone, which [LRP-0041](#lrp-0041-wait-steps) adds, so no file used `until.file`.

## Open questions

The text above takes the first option of each.

- **Outputs.** A file wait has none, as above. Or it reads the file as JSON and picks the declared outputs from it, as an `api` step does from its answer.
- **A folder at the path.** A folder ends the wait, and is never removed, as above. Or only a file ends it.
