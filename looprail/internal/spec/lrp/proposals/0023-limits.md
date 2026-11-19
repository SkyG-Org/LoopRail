---
lrp: 23
title: Limits
author: LoopRail maintainers
status: implemented
type: feature
since: 0.1.0
supersedes:
migration:
---

## Motivation

Steps that are ready run at the same time, and a for_each step can start dozens of agents at once. A harness's rate limits, a machine's cores or a provider's quota need a cap per sort of step that the file can set.

## Specification

- `[limits]` holds `shell`, a limit for shell and shell-gate steps; `agent.<command>`, a limit per harness, keyed by `agent.command[0]` exactly as written; and `decision-model.<provider>`, a limit per decision model provider, which must be `jev`.
- A limit has one field, `max_parallel`, at least 1: how many such steps, or for_each items, of this run run at once. A key nobody sets has no cap. Human and looprail steps take no slot.
- A step that names an agent counts against the harness of its agent's pinned `llm` row, or of its first row; a row over HTTP has no key. A named agent's session holds its slot while it is live, and steps that share a session take no further slot.
- With looprail steps, a key this file sets wins, a key it leaves unset takes the largest value any looprail it runs sets, and `--limit key=N` wins over both. There is one pool of slots per key for the whole run.

The full text is [Limits](#limits) and [Rules for limits](#rules-for-limits).

## Examples

```toml
[limits.shell]
max_parallel = 4

[limits.agent.claude-agent-acp]
max_parallel = 2
```

## Compatibility

This LRP records a part of the format as it stood in 0.1.0, the first versioned spec, and changes no file. Unversioned files from before 0.1.0 used it the same way; only the `[metadata]` table of [LRP-0001](#lrp-0001-spec-versioning) is new.
