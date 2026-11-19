---
lrp: 11
title: Decision-model steps
author: LoopRail maintainers
status: implemented
type: feature
since: 0.1.0
supersedes:
migration:
---

## Motivation

Some choices in a loop are small typed judgments, such as which of three routes to take or how risky a change is, where a full agent session is slow and its answer hard to parse. A decision model answers set questions about a piece of state with typed values and confidences that `when` can compare.

## Specification

- `[decision-models.<name>]` defines a decision model with one field, `llm`: the models it may call, in order, each `[[decision-models.<name>.llm]]` with a `provider`, which must be `jev`, and a `model`, `jev-latest` when unset. A decision model must be named by a step of the file or of a looprail it runs, may not share its name with a named agent, and a looprail that defines the name again must give it the same rows.
- `kind = "decision-model"` needs `decision-model`, `{ name = "<name>" }`, `state`, a template rendered as plain text, and `questions`, a non-empty table of `[step.<name>.questions.<question>]`. It declares no outputs.
- A question has a `type`: `choice`, with `criteria` mapping each value to what it means; `yes-no`; or `score`, with 2 to 10 `levels`, lowest first. It may set `instructions`, and a `choice` or `score` may set `probabilities`.
- Each question sets an output of its name: a `choice` an enum of its criteria keys, `yes-no` a float from 0 to 1, `score` a float from 0 to the index of its last level. A `choice` and a `score` also set `<question>_confidence`, and with `probabilities = true` `<question>_probabilities`.
- No provider is built yet, so the step fails when it runs.

The full text is [`decision-model` steps](#decision-model-steps) and [Rules for decision models](#rules-for-decision-models).

## Examples

```toml
[[decision-models.judge.llm]]
provider = "jev"

[[step.route]]
kind = "decision-model"
description = "Judges how risky the change is."
needs = ["code"]
decision-model = { name = "judge" }
state = "{{ steps.code.outputs.summary }}"

[step.route.questions.risk]
type = "score"
levels = ["low", "medium", "high"]
```

## Compatibility

This LRP records a part of the format as it stood in 0.1.0, the first versioned spec, and changes no file. Unversioned files from before 0.1.0 used it the same way; only the `[metadata]` table of [LRP-0001](#lrp-0001-spec-versioning) is new.
