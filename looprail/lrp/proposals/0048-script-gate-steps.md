---
lrp: 48
title: Script-gate steps
author: Ariel Sosnovsky
status: draft
type: feature
since:
supersedes:
migration:
---

## Motivation

A shell step has a gate twin, `shell-gate`, and a script step ([LRP-0047](#lrp-0047-script-steps)) has none. A check over JSON data, such as "no file is over budget", can only fail a script step, and a failure is an error rather than a rejection that `on_fail` and `when` can act on. Writing it as a shell-gate loses the named runtime and the typed input.

## Specification

- `kind = "script-gate"` has `runtime` and one of `script` or `file`, and may set `input`, `timeout`, `retries` and `retry_delay`. Each means what it does on a script step, under the same load rules. It has no `outputs`, `state_update`, `accept_exit`, `accept`, `agent` or `brief`.
- Its script receives `input` as a script step's does and returns one JSON boolean, in every runtime, builtin or external. The gate passes, with `{{ steps.<name>.accepted }}` true, when the result is `true`, and rejects when it is `false`.
- A gate that rejects fails like any step, unless its `on_fail` names a step downstream of it and sends its rejection ahead ([LRP-0022](#lrp-0022-failure)).
- An attempt that returns no boolean is an error, not a rejection: a result of another type, anything that fails a script step, such as an external runtime that does not exit 0, or a timeout. An error that remains after the retries skips `on_fail` and asks a person, as `failover = "human"` does.
- `retries` runs a rejected or errored attempt again, as on a shell-gate ([LRP-0026](#lrp-0026-step-timeouts-and-retries)), and the last attempt decides.
- It takes a slot of `[limits.script]`, and naming a `[runtimes.<name>]` counts as using that runtime.

## Examples

A gate that sends the run back to `trim` while any file is over budget:

```toml
[[step.budget]]
kind = "script-gate"
description = "Passes when no file is over budget."
needs = ["measure"]
runtime = "jq"
input = { sizes = "{{ steps.measure.outputs.sizes }}" }
script = '.sizes | all(. <= 1000)'
on_fail = "trim"
retries = 2
```

`budget` rejects when a size is over 1000. If all three attempts reject, `on_fail` sends the run back to `trim`. If the last attempt errors, the run asks a person and `trim` does not run again.

## Compatibility

This is a `feature` and bumps the PATCH version; every file that does not use `kind = "script-gate"` loads and means the same. A file that uses it fails on an older looprail naming the unknown kind. No migration is needed.
