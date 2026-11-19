---
lrp: 22
title: Failure
author: LoopRail maintainers
status: implemented
type: feature
since: 0.1.0
supersedes:
migration:
---

## Motivation

A loop exists to recover from failure: a failed test goes back to the coder, a rejected review to the fix. A file needs to say where a failure sends the run, how often, and what happens when nothing in the file handles it.

## Specification

- `on_fail` names the step a failure sends the run back to: the step itself or one upstream of it through `needs`. That step and everything downstream of it go back to pending, and `steps.<name>.loops` counts the runs.
- `max_loops`, at least 1, caps how many times `on_fail` may send the run back; it needs `on_fail`, and unset the loop has no cap.
- A gate without `for_each` may instead name a step downstream of it in `on_fail`, to send its rejection ahead: the gate settles as passed with `accepted = false`, the steps after it run, and once the `on_fail` step settles the gate runs again. Such a gate must set `max_loops`.
- `failover` says what happens when `on_fail` does not apply. `human`, the default, asks a person to `retry`, `skip` or `stop`, and on a failed gate with a live agent session also offers `feedback` and `ask`. `agent` hands the brief and the failure to a new session of the same agent, and only an agent or agent-gate step may set it.
- `max_retries`, at least 0 and 3 when unset, is how many times a person may answer `retry` per loop. Retries count toward neither `loops` nor `max_loops`.
- A `looprail` step sets none of these fields.

The full text is [Failure](#failure) and [Rules for needs and loops](#rules-for-needs-and-loops).

## Examples

```toml
[[step.test]]
kind = "shell-gate"
description = "Passes when the tests pass."
needs = ["code"]
run = ["make test"]
accept_exit = [0]
on_fail = "code"
max_loops = 3
max_retries = 1
```

## Compatibility

This LRP records a part of the format as it stood in 0.1.0, the first versioned spec, and changes no file. Unversioned files from before 0.1.0 used it the same way; only the `[metadata]` table of [LRP-0001](#lrp-0001-spec-versioning) is new.
