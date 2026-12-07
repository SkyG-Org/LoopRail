---
lrp: 39
title: API errors switch llm rows
author: Ariel Sosnovsky
status: implemented
type: change
since: 1.2.0
supersedes:
migration:
---

## Motivation

[LRP-0016](#lrp-0016-agents) moves a named agent to its next llm row when a row fails at a usage limit. Any other failure of the provider, such as a model that is paused or an API that answers with a server error, fails the step and asks a person. A `retry` runs the same row again, which fails again until the provider recovers, and the rows after it are never tried.

A list of rows is there to keep a run going when one provider fails. Every provider words its errors its own way, but each one gives the HTTP status of its API. This LRP has a 4xx or 5xx API error switch rows the same way a usage limit does.

## Specification

### What switches rows

A prompt fails as `limited` when its row's harness reports either of these:

- a usage limit, as before;
- an API error: the provider's API answered with an HTTP status from 400 to 599, whatever the error's message says.

A failure with no API status, such as a harness that exits, an error that names no status, or a status below 400, is an ordinary failure, as before.

### What a limited failure does

Nothing else changes. An API error does everything a usage limit does under [LRP-0016](#lrp-0016-agents) and [LRP-0022](#lrp-0022-failure):

- The session closes, and its row is exhausted for the rest of the run.
- The next row that `LOOPRAIL_MODELS` allows starts, with the original brief, the failure and a note that another model stopped at a usage limit or an API error.
- Switching counts toward neither loops nor `max_retries`, and a limited failure does not loop.
- After the last row, the step fails as `limited` and failover applies.
- A person's `retry` runs the last limited row again.

### Text it changes

Implementing this LRP edits these pages, and no field or load rule:

- Agents: the Sessions rule for a usage limit, and the description of `llm`.
- Failure: the rules that name a usage-limit failure.

## Examples

An agent whose first row is a model behind `cmd acp`, with Claude after it:

```toml
[metadata]
spec_version = "1.2.0"
name = "docs"

[agents.investigator]

[[agents.investigator.llm]]
command = ["cmd", "acp"]
model = "z-ai/glm-5.3-flash"

[[agents.investigator.llm]]
provider = "claude"
model = "sonnet"

[[step.investigate]]
kind = "agent"
description = "Finds the docs to change."
agent = { name = "investigator" }
brief = "briefs/investigate.md"
```

The same in JSON:

```json
{
  "metadata": { "spec_version": "1.2.0", "name": "docs" },
  "agents": {
    "investigator": {
      "llm": [
        { "command": ["cmd", "acp"], "model": "z-ai/glm-5.3-flash" },
        { "provider": "claude", "model": "sonnet" }
      ]
    }
  },
  "step": {
    "investigate": [
      {
        "kind": "agent",
        "description": "Finds the docs to change.",
        "agent": { "name": "investigator" },
        "brief": "briefs/investigate.md"
      }
    ]
  }
}
```

When the GLM model is paused and its API answers with a 500, `investigate` starts the Sonnet row in the same step, told of the failure, and asks no one. Before this LRP, the step failed and asked a person, and `retry` ran the GLM row again.

## Compatibility

Every file that loads today still loads, and its fields are unchanged. A file with one llm row per agent sees a step that failed with an API error now fail as `limited`, not as an ordinary failure: it does not loop, and failover applies. A file with more rows moves on to the next row where it used to stop. Nothing in a file has to change.
