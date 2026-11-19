---
lrp: 17
title: Outputs
author: LoopRail maintainers
status: implemented
type: feature
since: 0.1.0
supersedes:
migration:
---

## Motivation

A step's result has to reach the steps after it in a form they can rely on. Declaring each output with a type lets the loader check every reference to it, tells an agent exactly what JSON to end with, and fails the step that produces a wrong value rather than the one that reads it.

## Specification

- Agent, agent-gate, shell, shell-gate, api and mcp steps declare their outputs in `[step.<name>.outputs]`, one key per output, each with a `type` ([LRP-0005](#lrp-0005-types)), including `list`, and a `description`. An output has no `default`.
- A step must set exactly the outputs it declares: a missing output, an undeclared one, a value of the wrong type or out of bounds fails the step. An api or mcp step picks them out of an answer that may hold more.
- A shell step writes them to the file named by `$LOOPRAIL_OUTPUTS`, as `KEY=value` lines, a later line winning, or one JSON object; a `list` must be JSON. An agent step's last message ends with one JSON object holding them.
- Some outputs are set by the kind and never declared: a human step's `answer`, an agent-gate's `verdict`, a decision-model step's per question, an api step's `status_code` and `body`, and an mcp step's `text`.
- Later steps read an output as `{{ steps.<name>.outputs.<output> }}`.

The full text is [Outputs](#outputs).

## Examples

```toml
[[step.count]]
kind = "shell"
description = "Counts the open issues."
run = ["echo open=$(gh issue list --json number --jq length) >> \"$LOOPRAIL_OUTPUTS\""]

[step.count.outputs]
open = { type = "int", description = "How many issues are open.", min = 0 }
```

## Compatibility

This LRP records a part of the format as it stood in 0.1.0, the first versioned spec, and changes no file. Unversioned files from before 0.1.0 used it the same way; only the `[metadata]` table of [LRP-0001](#lrp-0001-spec-versioning) is new.
