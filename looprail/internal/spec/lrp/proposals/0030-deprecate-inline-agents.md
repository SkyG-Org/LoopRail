---
lrp: 30
title: Deprecate inline agents
author: Ariel Sosnovsky
status: draft
type: change
since:
supersedes:
migration:
---

## Motivation

An inline agent, `provider` or `command` on the step, starts a fresh session per prompt, has no llm rows, and is gone when a failure needs a summary. A named agent has both, and steps can share its session. New files should use named agents. This LRP marks the inline form deprecated. Files still load and mean the same; a warning is the only difference.

## Specification

An inline agent is an `agent` table that sets `provider`, `command` or both, and no `name`. It stands on a step, on a `looprail` step's override ([LRP-0015](#lrp-0015-looprail-steps)) and on `[operator].agent` ([LRP-0025](#lrp-0025-the-operator)).

Deprecated, in each of those places:

| Place            | Use instead                      |
| ---------------- | -------------------------------- |
| `agent.provider` | a row of the named agent's `llm` |
| `agent.command`  | a row of the named agent's `llm` |
| `agent.model`    | `model` on a row of that `llm`   |

`agent.model` goes with the other two: it exists only on an inline agent, and a step that sets `name` may not set it. `agent.name`, `[agents.<name>]`, llm rows and `[harnesses]` stay. `lifetime = "step"` is the fresh session per prompt.

The replacement is `agent = { name = "<name>" }` with an `[agents.<name>]` table, as [LRP-0016](#lrp-0016-agents) requires. The inline `provider`, `command` and `model` move onto one `llm` row.

No load rule changes. A file that sets an inline agent loads and runs as before: the same harness, the same session, the same `agent.<command[0]>` limit. The rules that reject a bad one reject it as before.

The new behaviour is a warning. `looprail validate` and `looprail doctor` print one line per deprecated field and exit as they would without it:

```text
warning: step.code.agent.provider is deprecated since 0.3.1 (LRP-0030); use a named agent, agent = { name = "<name>" } with an [agents.<name>] table, instead
```

A warning for a file a `looprail` step runs names that file. `validate --json` prints warnings on stderr. A warning never fails `doctor`.

`spec.DeprecatedTable` is keyed by the place `SinceTable` already uses, so one entry covers the step, the override and the operator:

| Key              | Use                                                                          |
| ---------------- | ---------------------------------------------------------------------------- |
| `agent.provider` | a named agent, `agent = { name = "<name>" }` with an `[agents.<name>]` table |
| `agent.command`  | a named agent, `agent = { name = "<name>" }` with an `[agents.<name>]` table |
| `agent.model`    | `model` on a row of that agent's `llm`                                       |

The field tables mark each **Deprecated**, removed in the next major, as [Versions](#versions) already sets out. Pages that present an inline agent as a form to write say it is deprecated and point at named agents. They keep saying what one does.

No `SinceTable` entry changes: the fields entered in 0.1.0. Removing them is a later breaking LRP, in the next major, with a migration guide. This LRP removes nothing.

### Version

Nothing is added. No field, kind, type or load rule changes, and a file declares no new version to keep loading. A minor bump is for something a file of an older minor never uses ([Versions](#versions)); there is nothing here to use. The warning is a check that changes no valid file, which that page classes as a patch.

[LRP-0000](#lrp-0000-spec-proposals) bumps the minor for a change. This one bumps the patch: the change adds no field a file is written for. The implementing pull request bumps 0.3.0 to 0.3.1, sets this LRP `implemented` with `since: 0.3.1`, and registers the three places above at that version. The warning names 0.3.1 as when the fields were deprecated, not as a version a file must declare.

## Examples

Deprecated once this LRP is implemented:

```toml
[[step.code]]
kind = "agent"
description = "An agent fixes the issue."
agent = { provider = "claude", model = "opus" }
brief = "briefs/code.md"
```

```text
warning: step.code.agent.provider is deprecated since 0.3.1 (LRP-0030); use a named agent, agent = { name = "<name>" } with an [agents.<name>] table, instead
warning: step.code.agent.model is deprecated since 0.3.1 (LRP-0030); use model on a row of that agent's llm instead
```

The same step, warning of nothing:

```toml
[agents.coder]
lifetime = "step"

[[agents.coder.llm]]
provider = "claude"
model = "opus"

[[step.code]]
kind = "agent"
description = "An agent fixes the issue."
agent = { name = "coder" }
brief = "briefs/code.md"
```

An override and an operator move the same way, each pointing at a named agent of its own.

## Compatibility

Every file that loads today loads and means the same. A file with an inline agent gets a warning and nothing else. A file that uses named agents, or sets no agent, is unchanged. The warning applies to a file of any version this looprail loads.

`--set` still overrides an inline agent for one run. Those are flags, not fields, so this LRP does not deprecate them.
