---
lrp: 30
title: Deprecate inline agents
author: Ariel Sosnovsky
status: implemented
type: change
since: 0.9.0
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

The new behaviour is a warning. Checking a file reports each deprecated field it sets, in any of the three places, with the version that deprecated it, this LRP and what to use instead:

```text
warning: step.code.agent.provider is deprecated since 0.9.0 (LRP-0030); use a row of the named agent's llm
```

- It shows wherever a file is checked or run: the checks that say whether a file loads, the check of a project's looprails and the one of a single file, and when a run starts.
- A warning for a file a `looprail` step runs names that file.
- A warning never fails a file, and a run that starts is never refused or delayed because of it. It cannot be silenced: moving the agent to a named one is what removes it.

The field tables mark each **Deprecated**, removed in the next major, as [Versions](#versions) already sets out. Pages that present an inline agent as a form to write say it is deprecated and point at named agents. They keep saying what one does.

No field's version changes: the fields entered in 0.1.0. Removing them is a later breaking LRP, in the next major, with a migration guide. This LRP removes nothing.

### Version

Nothing is added. No field, kind, type or load rule changes, and a file declares no new version to keep loading. The type is `change`, since it deprecates a part the format already has and keeps it working, so under [LRP-0033](#lrp-0033-version-bump-by-type) it bumps the MINOR. Its first text asked for a patch, 0.3.0 to 0.3.1, which [LRP-0033](#lrp-0033-version-bump-by-type) replaces: a deprecation is a `change`, not a check that changes no file.

The implementing pull request bumps the MINOR of the spec version that is current when it merges, sets this LRP `implemented` with that version as `since`, and marks the three fields deprecated at it. With the spec at 0.8.0, the version that implements LRP-0033, that is 0.9.0. The warning names 0.9.0 as when the fields were deprecated, not as a version a file must declare.

## Examples

Deprecated once this LRP is implemented:

```toml
[[step.code]]
kind = "agent"
description = "An agent fixes the issue."
agent = { provider = "claude", model = "opus" }
brief = "briefs/code.md"
```

Checking it warns that `agent.provider` and `agent.model` are deprecated since 0.9.0.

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
