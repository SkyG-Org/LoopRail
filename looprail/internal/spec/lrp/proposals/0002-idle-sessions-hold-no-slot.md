---
lrp: 2
title: Idle sessions hold no slot
author: LoopRail maintainers
status: implemented
type: change
since: 0.1.0
supersedes:
migration:
---

## Motivation

`limits.agent.<command>.max_parallel` caps how many agents work at once. A named agent's session used to take its slot when the session started and hold it for as long as the session was live, idle between steps included. With `lifetime = "item"` or `"run"`, a session paused while a later step runs kept its slot. When every slot was held by such a session, the steps that would let those sessions end could never start, and the run hung with no error until `max_run_time`.

A for_each over tickets shows it: each item's coder session stays live so a review can send findings back to it, and each review's agent waits for a slot the paused coders hold. Any for_each of more than half `max_parallel` items deadlocked, so looprails sized `max_parallel` at two per item, which only shrank the real capacity.

## Specification

A step that names an agent takes its slot when it starts and gives it back when it settles, as a step with an inline harness does. Between steps its session stays live and holds no slot.

- A step that resumes a live session waits for a free slot like any other step, and once it has one, it gets the same session, with its conversation.
- One unit at a time still uses a session: a unit waiting for a session that another unit uses holds no slot while it waits.
- The session's `lifetime` is unchanged: it still says when the session closes, but no longer when a slot is given back.
- A session idle between steps does not count among the running agent steps the kind limits and `get_looprail_capacity` report.

## Examples

A for_each of 8 items whose coder session lives through each item's review:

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

Before, the first 4 items' coders held all 4 slots while paused, the reviewers waited for a slot forever, and the run hung. Now each coder gives its slot back when its step settles, the reviewers take them, and the run finishes with at most 4 agents working at once.

## Compatibility

Spec 0.1.0 is still being finalized, so this change amends it in place, with no new spec version. Every file that loaded still loads and means the same, except that a run of it may now run more named-agent steps over its life than before, never more than `max_parallel` working at once. A file that sized `max_parallel` at two per item to leave room for paused sessions may lower it.
