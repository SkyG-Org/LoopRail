---
lrp: 20
title: For each
author: LoopRail maintainers
status: implemented
type: feature
since: 0.1.0
supersedes:
migration:
---

## Motivation

A review returns a list of findings, a planner a list of tickets, and each needs the same work done to it, at the same time. A step needs to run once per item of a list it is given, and hand its results on as a list in turn.

## Specification

- `for_each` is one reference to a list: an output of type `list`, or another for_each step's `steps.<name>.outputs`. The step runs once per item, the items at the same time, each taking its own slot of the limits, in item order.
- `{{ each }}` is the item, and `{{ each.<field> }}` one of its fields; `each` is valid only in a step with `for_each`.
- The step's own `steps.<name>.outputs` is the list of its entries: each item's fields plus the outputs the step set for it. An item that is not an object becomes `{"item": <value>}`. A for_each step has no single outputs, so `steps.<name>.outputs.<output>` on one fails at load.
- `each.<field>` is checked at load when the items' shape is known, from a list's `items` or a for_each step's entries, and its type is what `when` checks against.

The full text is [for_each](#for_each) and [Rules for `for_each`](#rules-for-for_each).

## Examples

```toml
[[step.fix]]
kind = "agent"
description = "An agent fixes one finding."
needs = ["review"]
for_each = "{{ steps.review.outputs.findings }}"
agent = { provider = "claude", model = "opus" }
brief = "briefs/fix.md"
```

## Compatibility

This LRP records a part of the format as it stood in 0.1.0, the first versioned spec, and changes no file. Unversioned files from before 0.1.0 used it the same way; only the `[metadata]` table of [LRP-0001](#lrp-0001-spec-versioning) is new.
