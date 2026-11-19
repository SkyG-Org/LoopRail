---
lrp: 23
title: Limits
author: Ariel Sosnovsky
status: implemented
type: feature
since: 0.1.0
supersedes:
migration:
---

## Motivation

Steps that are ready run at the same time, and a for_each step can start dozens of agents at once. A harness's rate limits, a machine's cores or a provider's quota need a cap per sort of step that the file can set.

A slot counts agents at work, not sessions alive. A session that held its slot while idle between steps, with `lifetime = "item"` or `"run"`, could leave every slot to paused sessions, so the steps that would let them end never started and the run hung until `max_run_time`. A for_each whose coder sessions stay live through each item's review deadlocked with more than half `max_parallel` items.

## Specification

- `[limits]` holds `shell`, a limit for shell and shell-gate steps; `agent.<command>`, a limit per harness, keyed by `agent.command[0]` exactly as written; and `decision-model.<provider>`, a limit per decision model provider, which must be `jev`.
- A limit has one field, `max_parallel`, at least 1: how many such steps, or for_each items, of this run run at once. A key nobody sets has no cap. Human and looprail steps take no slot.
- A step that names an agent counts against the harness of its agent's pinned `llm` row, or of its first row; a row over HTTP has no key. It takes its slot when it starts and gives it back when it settles, as a step with an inline harness does.
- A named agent's session stays live between steps for as long as its `lifetime` says, but holds no slot while idle. A step that resumes a live session waits for a free slot like any other step, then gets the same session, with its conversation. One step at a time uses a session, and a step waiting for a session another step uses holds no slot while it waits. An idle session does not count among the running agent steps the kind limits and `get_looprail_capacity` report.
- With looprail steps, a key this file sets wins, a key it leaves unset takes the largest value any looprail it runs sets, and `--limit key=N` wins over both. There is one pool of slots per key for the whole run.

The full text is [Limits](#limits) and [Rules for limits](#rules-for-limits).

## Examples

```toml
[limits.shell]
max_parallel = 4

[limits.agent.claude-agent-acp]
max_parallel = 2
```

A for_each of 8 items whose coder session lives through each item's review runs to the end with at most 4 agents working at once: each coder gives its slot back when its step settles, and the reviewers take them.

```toml
[agents.coder]
lifetime = "item"

[[agents.coder.llm]]
provider = "claude"

[agents.reviewer]
lifetime = "step"

[[agents.reviewer.llm]]
provider = "claude"

[limits.agent.claude-agent-acp]
max_parallel = 4
```

## Compatibility

This LRP records a part of the format as it stood in 0.1.0, the first versioned spec, and changes no file. Unversioned files from before 0.1.0 used it the same way; only the `[metadata]` table of [LRP-0001](#lrp-0001-spec-versioning) is new.

Before 0.1.0 was final, a named agent's session held its slot while idle. Every file that loaded still loads and means the same, but a run of it may now run more named-agent steps over its life, never more than `max_parallel` at once. A file that sized `max_parallel` at two per item to leave room for paused sessions may lower it.
