---
lrp: 4
title: Inputs
author: LoopRail maintainers
status: implemented
type: feature
since: 0.1.0
supersedes:
migration:
---

## Motivation

One looprail runs for many changes, issues or branches. Its caller needs to pass the values that differ between runs, have them checked before anything runs, and derive the values that follow from them, such as a branch name, in one place rather than in every step.

## Specification

- `[inputs.static]` declares the inputs a caller passes, by name, in the order a person is asked for them. Each has a `type` (`string`, `enum`, `bool`, `int` or `float`), a `description`, an optional `default` and the bounds of its type ([LRP-0005](#lrp-0005-types)). An input with no default is required, an input the file does not declare is an error, and an input cannot be a list, so it has no `items`.
- A caller passes them as `run`'s inputs JSON, the `inputs` event in `--std` mode, the questions of the terminal UI or the form `--web` serves, and each is checked against its declaration.
- `[inputs.derived]` maps a name to a template that may reference only static inputs, rendered as plain text before any step runs. A derived input is a string and may not share a name with a static one.
- A step reads either as `{{ inputs.<name> }}`.

The full text is [Inputs](#inputs) and [Rules for inputs](#rules-for-inputs).

## Examples

```toml
[metadata]
spec_version = "0.1.0"
name = "inputs"

[inputs.static]
issue = { type = "int", description = "The number of the issue it fixes.", min = 1 }
label = { type = "enum", description = "The label the pull request gets.", values = ["bug", "chore"], default = "bug" }

[inputs.derived]
branch = "{{ inputs.label }}/{{ inputs.issue }}"

[[step.show]]
kind = "shell"
description = "Prints the branch."
run = ["echo {{ inputs.branch }}"]
```

## Compatibility

This LRP records a part of the format as it stood in 0.1.0, the first versioned spec, and changes no file. Unversioned files from before 0.1.0 used it the same way; only the `[metadata]` table of [LRP-0001](#lrp-0001-spec-versioning) is new.
