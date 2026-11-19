---
lrp: 10
title: Shell-gate steps
author: LoopRail maintainers
status: implemented
type: feature
since: 0.1.0
supersedes:
migration:
---

## Motivation

Many checks are commands whose exit code is the answer: the linter, the tests, `git diff --quiet`. A loop needs them as a gate, so a failing check can send the run back to fix it, rather than as a plain step that only fails.

## Specification

- `kind = "shell-gate"` needs `run` and `accept_exit`, a non-empty list of exit codes. It declares outputs.
- It runs `run` as a shell step does ([LRP-0008](#lrp-0008-shell-steps)), and passes, with `{{ steps.<name>.accepted }}` true, when every command exits with a code in `accept_exit`. Another code rejects it.
- A gate that rejects fails like any step, unless its `on_fail` names a step downstream of it and sends its rejection ahead ([LRP-0022](#lrp-0022-failure)).

The full text is [`shell-gate` steps](#shell-gate-steps).

## Examples

```toml
[[step.clean]]
kind = "shell-gate"
description = "Passes when the tree has no changes."
run = ["git diff --quiet"]
accept_exit = [0]
```

## Compatibility

This LRP records a part of the format as it stood in 0.1.0, the first versioned spec, and changes no file. Unversioned files from before 0.1.0 used it the same way; only the `[metadata]` table of [LRP-0001](#lrp-0001-spec-versioning) is new.
