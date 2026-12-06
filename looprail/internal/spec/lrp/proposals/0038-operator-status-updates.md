---
lrp: 38
title: Operator status updates
author: Ariel Sosnovsky
status: implemented
type: feature
since: 1.1.2
supersedes:
migration:
---

## Motivation

[LRP-0025](#lrp-0025-the-operator) has the operator write a note when something happens: a step ends, a step fails, a step goes quiet for `stuck_after`. Between those, a person watching a long run sees nothing new, and has to work out alone how far along it is and how long it has left. They ask the operator, and ask again.

This LRP has the operator post a status update of the run on its own, at an interval the file sets: what is happening, what worries it, and how much time is likely left. The estimate's numbers come from the run's own timings, so an update never guesses a time looprail did not compute.

## Specification

### `status_every`

`[operator]` takes one more field:

| Field | Type | Default | Meaning |
| --- | --- | --- | --- |
| `status_every` | string | `10m` | How often the operator posts a status update without being asked: a duration as `stuck_after` takes it, more than zero, such as `5m` or `1h`, or `"off"`. |

`"off"` turns the routine status updates off, and changes nothing else of the operator: it still writes its notes, investigates failures, proposes answers and answers questions.

### A status update

Every `status_every`, for as long as the run goes, the operator posts a status update without being asked. It holds:

- a headline of one line;
- a paragraph of detail;
- what worries it, if anything;
- an estimate of the time left: a range with a confidence, `high`, `medium` or `low`, or that the estimate is unknown.

looprail computes the estimate's numbers from the run's own timings. The operator adds its judgement and the confidence, and never gives a number looprail did not compute.

### When one is posted

- An update is skipped when nothing changed in the run since the last one.
- None is posted while the run waits only for a person, nor after the run ended.
- At most one update is in progress at a time.
- An update is bounded on its own, apart from `[operator.budget]`, and its turns spend none of that budget. An update that runs out of its bound posts nothing.

### What it does on each event

This row is added to the table of [LRP-0025](#lrp-0025-the-operator):

| Event | What the operator does |
| --- | --- |
| every `status_every` | Posts a status update of the run, unless nothing changed since the last one, the run waits only for a person, or the run ended. |

### Load rules

A file fails to load when `status_every` is neither `"off"` nor a duration above zero, such as `0s`, `unlimited` or `soon`, with the rule `operator-status-every`: `operator.status_every: "soon" is neither "off" nor a duration above zero, such as 10m or 1h`. A value that is not a string fails as any field of the wrong type does.

## Examples

An operator that posts a status update every five minutes:

```toml
[metadata]
spec_version = "1.1.2"
name = "tests"

[agents.watcher]
lifetime = "run"

[[agents.watcher.llm]]
provider = "claude"

[operator]
agent = { name = "watcher" }
status_every = "5m"

[[step.test]]
kind = "shell"
description = "Runs the tests."
run = ["make test"]
```

The same in JSON:

```json
{
  "metadata": { "spec_version": "1.1.2", "name": "tests" },
  "agents": { "watcher": { "lifetime": "run", "llm": [{ "provider": "claude" }] } },
  "operator": { "agent": { "name": "watcher" }, "status_every": "5m" },
  "step": {
    "test": [{ "kind": "shell", "description": "Runs the tests.", "run": ["make test"] }]
  }
}
```

Forty minutes into the run, with three of its eight steps done, an update could read: "Tests running, 3 of 8 steps done. `test` has taken twice as long as `build`, which is usual for this loop. Nothing worries me. About 25 to 40 minutes left, medium confidence."

An operator that posts no routine update, and still does everything else:

```toml
[operator]
agent = { name = "watcher" }
status_every = "off"
```

```json
{
  "operator": { "agent": { "name": "watcher" }, "status_every": "off" }
}
```

## Compatibility

Adds one optional field, and every file that loads today still loads. A file with an `[operator]` table gets a status update every ten minutes with no edit, and sets `status_every = "off"` to keep its operator as it was. A file without `[operator]` runs exactly as before. A file that sets `status_every` needs `spec_version` 1.1.2, and fails to load on an older looprail, as any newer field does.
