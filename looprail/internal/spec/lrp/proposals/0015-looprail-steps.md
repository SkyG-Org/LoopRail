---
lrp: 15
title: Looprail steps
author: Ariel Sosnovsky
status: implemented
type: feature
since: 0.1.0
supersedes:
migration:
---

## Motivation

Loops are built from loops: a wave of tickets runs the single-ticket loop once per ticket. A file needs to run another looprail as one of its nodes, once or once per item, and to swap the agents it uses without copying it.

## Specification

- `kind = "looprail"` needs `looprail`, the path of the file it runs, relative to the directory looprail was started in. It may set `override`, and of the common fields only `needs` and `for_each`. It declares no outputs.
- The looprail, and every file it runs, is loaded and validated before anything runs, and a file may not run itself, directly or through others. Each is checked against its own `spec_version`. Its steps show as `<step>/<its step>`, or `<step>[<item>]/<its step>` with `for_each`.
- Without `for_each`, the looprail gets this run's inputs of the same names. With it, it runs once per item, and an item's fields named as the looprail's static inputs are its inputs; an item that is not an object is the field `item`.
- `[[step.<name>.override]]` has only `match`, the fields of the `for_each` item it applies to, and `agent`, which replaces the agent of every agent and agent-gate step of the looprail for the items it matches. `match` reads the item, which comes from the list `for_each` goes over, never the looprail it runs, so an item may carry fields that are not that looprail's inputs for `match` alone. Without `for_each` there is no item, and an override never applies. A later override that matches wins. An override on a looprail with no agent step fails at load.
- A looprail step takes no slot of the limits, but the looprail's steps share this run's slots. It passes when every run of the looprail passes.

The full text is [`looprail` steps](#looprail-steps) and [Rules for looprail steps](#rules-for-looprail-steps).

## Examples

```toml
[[step.tickets]]
kind = "looprail"
description = "Runs the change looprail once per ticket."
for_each = "{{ steps.plan.outputs.tickets }}"
looprail = "looprails/change.toml"

[[step.tickets.override]]
match = { size = "small" }
agent = { provider = "claude", model = "sonnet" }
```

## Compatibility

This LRP records a part of the format as it stood in 0.1.0, the first versioned spec, and changes no file. Unversioned files from before 0.1.0 used it the same way; only the `[metadata]` table of [LRP-0001](#lrp-0001-spec-versioning) is new.
