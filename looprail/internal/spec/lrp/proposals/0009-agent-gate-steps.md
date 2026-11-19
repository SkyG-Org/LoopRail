---
lrp: 9
title: Agent-gate steps
author: LoopRail maintainers
status: implemented
type: feature
since: 0.1.0
supersedes:
migration:
---

## Motivation

A loop often needs a judgment rather than a change: is this diff ready, does it fix the issue. An agent can make that call, and the loop needs it as a pass or a rejection that `on_fail` and `when` can act on.

## Specification

- `kind = "agent-gate"` needs `agent`, `brief` and `accept`, and may set `env`, `allow_commands` and `idle_limit`. It declares outputs, and sets `verdict`, a string, itself; it may not declare `verdict`.
- It prompts its agent as an agent step does ([LRP-0007](#lrp-0007-agent-steps)), and its prompt tells it to change no file. Its JSON also holds `verdict`, and the gate passes, with `{{ steps.<name>.accepted }}` true, when the verdict equals `accept`. Any other verdict rejects it.
- `allow_commands` says the gate runs commands such as `git diff`. For now no gate is limited in its tool calls, so it changes nothing.
- A gate that rejects fails like any step, unless its `on_fail` names a step downstream of it and sends its rejection ahead ([LRP-0022](#lrp-0022-failure)).

The full text is [`agent-gate` steps](#agent-gate-steps).

## Examples

```toml
[[step.review]]
kind = "agent-gate"
description = "An agent reviews the change."
needs = ["code"]
agent = { provider = "claude", model = "sonnet" }
brief = "briefs/review.md"
accept = "accept"
on_fail = "code"
max_loops = 3
```

## Compatibility

This LRP records a part of the format as it stood in 0.1.0, the first versioned spec, and changes no file. Unversioned files from before 0.1.0 used it the same way; only the `[metadata]` table of [LRP-0001](#lrp-0001-spec-versioning) is new.
