---
lrp: 6
title: Steps
author: LoopRail maintainers
status: implemented
type: feature
since: 0.1.0
supersedes:
migration:
---

## Motivation

A looprail is a graph of work. Each node needs a name, a kind that says what it does, a sentence on why it is there, and the steps it waits for, so independent work runs at the same time and a step reads only what has already happened.

## Specification

- A step is a table in the array `step.<name>`, written `[[step.<name>]]` with its sub-tables after it. Two steps may not share a name.
- Every step sets `kind`, one of `agent`, `shell`, `agent-gate`, `shell-gate`, `decision-model`, `human`, `api`, `mcp` or `looprail`, each set out by an LRP of its own, and `description`, one sentence that must not be blank.
- `needs` lists the steps that must settle before this one starts. Each name must exist, appear once and not be the step itself, and the needs may not form a cycle. A step runs once every step it needs has passed or been skipped, and steps that are ready run at the same time, up to the limits.
- `cwd` is the directory the step's commands or agent run in: a template rendered as plain text, relative to the directory looprail was started in, which is also its default. A `looprail` step has none.
- `env` sets environment variables for the harness of an agent or agent-gate step, or the server an mcp step starts, merged over looprail's own. Values are taken as written, with no references. `PATH`, `PWD` and `LOOPRAIL_*` are reserved.
- A step has no `provider`: it belongs on an `llm` row.
- A step that sets a field its kind does not have fails, naming it, and so does one that leaves out a field its kind needs.

The common fields `when` ([LRP-0019](#lrp-0019-conditional-steps)), `for_each` ([LRP-0020](#lrp-0020-for-each)), and `on_fail`, `failover`, `max_loops` and `max_retries` ([LRP-0022](#lrp-0022-failure)) have LRPs of their own. The full text is [Steps](#steps), [Rules for steps](#rules-for-steps) and [Rules for needs and loops](#rules-for-needs-and-loops).

## Examples

```toml
[[step.build]]
kind = "shell"
description = "Builds the binary."
run = ["make"]

[[step.test]]
kind = "shell"
description = "Runs the tests."
needs = ["build"]
cwd = "looprail"
run = ["go test ./..."]
```

## Compatibility

This LRP records a part of the format as it stood in 0.1.0, the first versioned spec, and changes no file. Unversioned files from before 0.1.0 used it the same way; only the `[metadata]` table of [LRP-0001](#lrp-0001-spec-versioning) is new.
