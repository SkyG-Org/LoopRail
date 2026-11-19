---
lrp: 12
title: Human steps
author: LoopRail maintainers
status: implemented
type: feature
since: 0.1.0
supersedes:
migration:
---

## Motivation

Some decisions belong to a person: whether to merge, which option to take. A loop needs to stop, ask, and carry the answer on to the steps after it, from whichever front end the person is using.

## Specification

- `kind = "human"` needs `ask`, a template rendered as plain text, and may set `choices`, a non-empty list of answers, none blank or listed twice. It declares no outputs, and sets `answer`, a string: the reply.
- The terminal UI, the `--web` page, a `question` event in `--std` mode or an MCP client asks the person. A front end shows `choices` as buttons, and an answer that names one with `action` sets `answer` to it; a person may still answer with text.
- The reply `stop`, in any case, ends the run at once, with no failover.

The full text is [`human` steps](#human-steps).

## Examples

```toml
[[step.merge]]
kind = "human"
description = "Asks a person whether to merge."
needs = ["review"]
ask = "Merge {{ inputs.branch }}?"
choices = ["merge", "wait"]
```

## Compatibility

This LRP records a part of the format as it stood in 0.1.0, the first versioned spec, and changes no file. Unversioned files from before 0.1.0 used it the same way; only the `[metadata]` table of [LRP-0001](#lrp-0001-spec-versioning) is new.
