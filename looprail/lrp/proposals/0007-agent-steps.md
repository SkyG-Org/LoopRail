---
lrp: 7
title: Agent steps
author: Ariel Sosnovsky
status: implemented
type: feature
since: 0.1.0
supersedes:
migration:
---

## Motivation

Most of the work a looprail does is done by coding agents. A step needs to start one, hand it a prompt written beside the looprail, and get back typed outputs the steps after it can read, while the agent keeps working on background tasks it started.

## Specification

- `kind = "agent"` needs `agent` and `brief` ([LRP-0016](#lrp-0016-agents)), and may set `env` ([LRP-0006](#lrp-0006-steps)) and `idle_limit`. It declares outputs ([LRP-0017](#lrp-0017-outputs)) and may set `failover = "agent"`.
- The step starts its agent, sends the rendered brief as the prompt with a note listing the fields the final JSON must hold, and takes its outputs from the JSON object the last message ends with. When that message has none, the JSON does not parse or it does not match the outputs, the step asks again in the same session, with the reason, up to 2 times before it fails. A turn that ends for any reason but the end of the turn fails the step.
- With a harness that reports background tasks, the step goes on until no task and no autonomous turn is live, and the last message is the last one the agent wrote.
- `idle_limit` is how long the step may wait for its background tasks with no update from the harness: a duration such as `30m`, or `unlimited`. Unset, it is `1h`. When the wait runs out, a step whose last message ends with its JSON stops the tasks and goes on to its outputs, and one whose last message has none fails.

The full text is [`agent` steps](#agent-steps).

## Examples

```toml
[[step.code]]
kind = "agent"
description = "An agent fixes the issue."
agent = {
  provider = "claude",
  model = "opus"
}
brief = "briefs/code.md"
idle_limit = "2h"

[step.code.outputs]
summary = {
  type = "string",
  description = "What the agent changed.",
  min_length = 1
}
```

## Compatibility

This LRP records a part of the format as it stood in 0.1.0, the first version of the spec, and changes no file.
