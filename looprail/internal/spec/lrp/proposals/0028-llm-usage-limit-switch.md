---
lrp: 28
title: Switch llm rows on a usage limit
author: Ariel Sosnovsky
status: draft
type: change
since:
supersedes:
migration:
---

## Motivation

Named agents list models in order so a coder can fall back when the first will not start ([LRP-0016](#lrp-0016-agents)). Once a session is live, a usage, rate or billing limit fails the step and asks a person, even when a later row would run. `failover = "agent"` starts a new session that tries row 0 again, the exhausted one.

The row list should keep the work going when the live model runs out of usage, and only then ask a person.

## Specification

This LRP changes the meaning of a named agent's `llm` rows and of a usage-limit failure on an agent or agent-gate step. It adds no field. Detection of a usage-limit failure is unchanged ([LRP-0022](#lrp-0022-failure), Running a looprail): `errorKind` `rate_limit`, `overloaded`, `billing_error` or `account_on_hold`; a message that starts `API Error: 429` or `API Error: 529`; or a last line that starts like a limit notice. A crash that only mentions a quota further in is still a crash, and does not switch.

### Start and pin

A session still starts on the first llm row that starts, in order. `--set @<name> llm=<index>` still pins one row for the run. A pinned agent never switches; a usage-limit failure on that row goes to failover as today. Exhaustion of that row is still recorded, so other agents skip it.

### Switching

When a named-agent step's live session returns a usage-limit failure:

1. The session closes.
2. The live row is exhausted for the rest of the run. The key is the row as written: `provider`, `model`, and `command` when set. Every named agent in the run skips a row whose key matches an exhausted row, when starting a session and when switching.
3. The next of this agent's rows that is not exhausted, that `LOOPRAIL_MODELS` allows, and that starts, is started, in list order. A row `LOOPRAIL_MODELS` refuses is skipped, as at start.
4. That session is prompted with the original brief plus a note that the previous model hit a usage limit, in the same shape `failover = "agent"` uses for a failure. The new session has none of the previous session's conversation. Files already written on disk remain.
5. The new session is the live session for the agent's remaining lifetime.
6. If that turn is also a usage-limit failure, repeat from step 1.

A turn that completes without a usage-limit failure is the step's result. Usage of every attempt is counted on the step.

If no remaining row starts, the step fails as `limited` with the last usage-limit error. Only then do `on_fail` (which still does not loop on limited) and `failover` apply. The failure is `limited`, not a start failure, so `on_fail` does not loop.

Switching is inside one run of the step. It counts toward neither `steps.<name>.loops` nor `max_retries`.

### Later steps and failover

A later step that names the agent starts on the first of its rows that is not exhausted and that starts. So a `lifetime = "run"` agent whose first row was limited on `code` starts a later step on the next row.

`failover = "agent"`, once every row of that agent is exhausted, starts no session; the failover fails as `limited` with the last error.

### Human retry

A person's `retry` after a limited failure runs the last limited row again, lifting its exhaustion for that one attempt. If it is limited again, the row is exhausted again and any remaining non-exhausted rows of the agent are walked, then failover. A transient rate limit can succeed on retry; a quota that is still empty still walks away.

### What does not switch

- An inline agent, which has no llm list: a usage-limit failure goes to failover as today.
- A decision-model step's llm rows.
- A crash, a JSON mismatch, a gate rejection, or any failure that is not a usage-limit failure.

### Observability

The implementing pull request updates:

- [Agents](#agents): a session starts on the first row that starts, and stays on it until a usage-limit failure, then the next row.
- [Failure](#failure): a usage-limit failure walks remaining llm rows before failover.
- Running a looprail, the usage-limits section, with the same rule.
- The `--std` `step` event: `model` is the live row; `session` names a usage-limit switch when the live session was replaced for that reason.
- The run log records each skipped row and why.

## Examples

A coder that prefers Claude and falls back to Codex:

```toml
[agents.coder]
lifetime = "run"

[[agents.coder.llm]]
provider = "claude"
model = "claude-opus-5-5"

[[agents.coder.llm]]
provider = "codex"
model = "gpt-5.1-codex"

[[step.code]]
kind = "agent"
description = "Implements the task."
agent = { name = "coder" }
brief = "briefs/code.md"

[[step.review]]
kind = "agent-gate"
description = "Reviews the change."
needs = ["code"]
agent = { name = "coder" }
brief = "briefs/review.md"
accept = "accept"
```

If `code`'s Claude turn hits a usage limit, looprail closes that session, marks `claude` / `claude-opus-5-5` exhausted, starts the Codex row, and prompts it with the code brief plus the usage-limit note. `review` then uses the Codex session. A second named agent whose first row is `claude` / `claude-opus-5-5` starts on its next row.

`--set @coder llm=0` keeps the coder on Claude. A usage limit on that row goes to failover. The reviewer, if it names `coder`, is also pinned; another agent with the same Claude row still skips it.

## Compatibility

Every file that loads today still loads. A named agent with one llm row, an inline agent, and `--set @<name> llm=<index>` still go to failover on a usage limit. A named agent with two or more rows that hits a usage limit on an earlier row now continues on a later row instead of asking a person. That is the change. The implementing pull request is a MINOR spec bump.
