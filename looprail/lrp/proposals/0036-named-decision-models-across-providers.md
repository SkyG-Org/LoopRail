---
lrp: 36
title: Named decision models across providers
author: Ariel Sosnovsky
status: implemented
type: breaking
since: 1.1.0
supersedes:
migration: 1.1.0
---

## Motivation

[LRP-0011](#lrp-0011-decision-model-steps) brought in `decision-model` steps with one provider, `jev`, which was never built: every step that reached it failed. `jev` is also the wrong name, since Jev is a model. TypeSafe serves it, and so do Command Code, opencode and OpenRouter. Two other decision models, GPT 6 Luna and Gemini Decision 1, are served by OpenAI, Google, opencode and OpenRouter. Across those providers there are three wire formats.

This LRP makes decision models run. An llm row names a provider preset or a provider of the file, and a model. Looprail calls the provider itself, and moves on to the next row when the provider is the problem, so a file can fall over from one provider to the next and keep its questions as they are.

## Specification

### An llm row

`[[decision-models.<name>.llm]]` has three fields:

| Field | Type | Required | Holds |
| ----- | ---- | -------- | ----- |
| `provider` | string | yes | A preset, `typesafe`, `commandcode`, `opencode`, `openrouter`, `openai` or `google`, or the name of a `[decision-providers.<name>]` of the same file. |
| `model` | string | yes | The model, as the provider names it. It has no default. |
| `endpoint` | string | no | An `http` or `https` URL that the row's requests go to, in place of its provider's. The provider's key and wire format still apply. |

A row with no `model`, or an empty one, fails to load. So does a row whose `provider` is neither a preset nor a `[decision-providers.<name>]` of the file, and a row whose `endpoint` is not an `http` or `https` URL with a host. `jev` is no longer a provider. A row that names it fails, and the message says it is now `typesafe`.

### A provider of the file

`[decision-providers.<name>]` adds a provider beside the presets:

| Field | Type | Required | Holds |
| ----- | ---- | -------- | ----- |
| `format` | string | yes | The wire format it speaks: `system-one`, `openai-decisions` or `gemini-decisions`. |
| `endpoint` | string | yes | The `http` or `https` URL a request is sent to. |
| `auth_env` | string | no | The environment variable that holds its key, sent as `Authorization: Bearer <key>`. When it is unset, no key is sent. |

- The name must not be empty, hold `"`, `{` or `}`, or be the name of a preset.
- `format` must be one of the three formats, and `endpoint` an `http` or `https` URL with a host.
- `auth_env` must be a variable's name: letters, digits and `_`, not starting with a digit.
- An llm row of the file must name it.

A row of a decision model names a provider of its own file. A looprail that runs another and defines the same decision model must give it the same rows, the providers they name included.

### The presets

| `provider` | Endpoint | Key variable | Format |
| ---------- | -------- | ------------ | ------ |
| `typesafe` | `https://api.typesafe.ai/v1/systemone` | `TYPESAFE_API_KEY` | `system-one` |
| `commandcode` | `https://api.commandcode.ai/provider/v1/systemone` | `COMMAND_CODE_API_KEY` | `system-one` |
| `opencode` | `https://opencode.ai/inference/systemone/v1/systemone` | `OPENCODE_API_KEY` | `system-one` |
| `openrouter` | `https://openrouter.ai/api/v1/systemone` | `OPENROUTER_API_KEY` | `system-one` |
| `openai` | `https://api.openai.com/v1/decisions` | `OPENAI_API_KEY` | `openai-decisions` |
| `google` | `https://generativelanguage.googleapis.com/v1beta/decisions` | `GEMINI_API_KEY` | `gemini-decisions` |

Each preset but `google` sends its key as `Authorization: Bearer <key>`. `google` sends it as `x-goog-api-key`. A preset's key is read from looprail's environment when the row is tried.

These are models each provider was seen serving: Jev as `jev-1.14.0` on `typesafe`, `typesafe/jev` on `commandcode`, `jev-1.14` on `opencode` and `typesafe/jev-1.14` on `openrouter`; GPT 6 Luna as `gpt-6-luna` on `openai`; Gemini Decision 1 as `gemini-decision-1` on `google`. The model names are the provider's, and looprail passes them on as written. OpenRouter also serves the same requests at `https://openrouter.ai/api/alpha/decisions`, which a row may give as its `endpoint`.

The `gemini-decisions` format, and so the `google` preset, are built from Google's documentation and have not been checked against the live service. They may not work as this LRP describes.

### What is sent

The step's `state`, rendered as before, is sent as JSON when it is a JSON object or array, and as text otherwise. Each question is sent with its `instructions`:

| Looprail | `system-one` | `openai-decisions` | `gemini-decisions` |
| -------- | ------------ | ------------------ | ------------------ |
| `state` | `state` | `input` | `input` |
| a `yes-no` question | type `noul` | type `predicate` | type `noul` |
| a `choice`'s `criteria` | a map of value to meaning | a list of `{value, description}` | a map of value to meaning |
| a `score`'s `levels` | a list | a list of `{label}` | a list |

A step's outputs keep the shapes [LRP-0011](#lrp-0011-decision-model-steps) gives them, whichever provider answers. A `choice`'s `<question>_probabilities` list its criteria by value, sorted by name, and a `score`'s list its levels, lowest first. When a provider's answer gives no probabilities for a question that sets `probabilities = true`, that answer does not fit.

### Failover

A step tries the rows of its decision model in order, and moves to the next row when the provider is the problem:

- it cannot be reached;
- it is overloaded, which it may retry a few times before moving on;
- its key is rejected, or the key's variable is not set;
- it does not offer the model;
- its answer does not fit the questions.

The step fails without trying the next row when the provider rejects the request or the model refuses to answer. It also fails when every row has failed. Its error names each row it tried and why that row failed. A key never appears in a step's log, error or outputs.

### Limits

`[limits.decision-model.<provider>]` takes a preset or a `[decision-providers.<name>]` of the file. A call counts against the limit of the provider of the row that makes it. The step takes the slot when it tries the row and gives it back when the call ends, so a step that falls over takes the second row's slot only after the first row's is free.

### Caps checked at load

A provider takes so many questions at once, and so many criteria for a choice. A step's questions are checked at load against the caps of the provider of every row of its decision model, since any row may answer:

| Provider | Questions | Criteria of a choice |
| -------- | --------- | -------------------- |
| `typesafe` | no cap | 255 |
| `commandcode` | 100 | no cap |
| `openai` | 400 | no cap |

A provider of the file has no cap. Every score already needs 2 to 10 `levels`, which each provider takes.

### Version

A file that loaded at 1.0.0 may fail at 1.1.0: a row that names `jev`, a row with no `model`, or a limit keyed by `jev`. So this LRP is `breaking`, with a migration guide. It is implemented as 1.1.0 and not as 2.0.0, a deliberate exception to [LRP-0033](#lrp-0033-version-bump-by-type). No decision-model step could run before it, so the files it breaks were already failing at run time, and every other file still loads and means the same.

### Rules and their messages

- `decision-models-llm-model`: `decision-models.triage.llm[0].model: is required; name the model as the provider names it`.
- `decision-models-llm-provider`: `decision-models.triage.llm[0].provider: "jev" is "typesafe" since spec 1.1.0 (LRP-0036), as the migration guide to 1.1.0 says; or use one of ...`, and `"gpt" is not a provider; use one of ...` for any other name.
- `decision-endpoint`: `"ftp://host" is not an http or https URL`.
- `decision-providers-name`, `decision-providers-format`, `decision-providers-endpoint-required`, `decision-providers-auth-env` and `decision-providers-unused` for a `[decision-providers.<name>]`.
- `questions-provider-cap`: `step.triage.questions: commandcode takes at most 100 questions, and this has 120`.
- `provider`, for a limit: the same message as `decision-models-llm-provider`.

## Examples

```toml
[metadata]
spec_version = "1.1.0"
name = "triage"
description = "Triages a support message."

[inputs.static]
message = { description = "The message.", schema = { type = "string" } }

[[decision-models.triage.llm]]
provider = "typesafe"
model = "jev-1.14.0"

[[decision-models.triage.llm]]
provider = "openrouter"
model = "google/gemini-decision-1"
endpoint = "https://openrouter.ai/api/alpha/decisions"

[[decision-models.triage.llm]]
provider = "openai"
model = "gpt-6-luna"

[[decision-models.triage.llm]]
provider = "local"
model = "jev-latest"

[decision-providers.local]
format = "system-one"
endpoint = "http://localhost:8080/v1/systemone"
auth_env = "LOCAL_KEY"

[limits.decision-model.openrouter]
max_parallel = 20

[[step.triage]]
kind = "decision-model"
description = "Triages the message."
decision-model = { name = "triage" }
state = "{{ inputs.message }}"

[step.triage.questions.is_urgent]
type = "yes-no"
instructions = "Does the message need an answer today?"

[step.triage.questions.dept]
type = "choice"
instructions = "Which team should answer it?"
criteria = { billing = "charges and payments", shipping = "delivery" }
probabilities = true

[step.triage.questions.anger]
type = "score"
instructions = "How angry is the writer?"
levels = ["Calm", "Frustrated", "Very angry"]
```

Given `TYPESAFE_API_KEY`, the step asks TypeSafe first. When TypeSafe cannot be reached, or the key is not set, it asks OpenRouter's alpha route, then OpenAI, then the local server. Whichever row answers, the step sets `is_urgent`, `dept`, `dept_confidence`, `dept_probabilities`, `anger` and `anger_confidence`.

A file at 1.0.0, before:

```toml
[[decision-models.judge.llm]]
provider = "jev"

[limits.decision-model.jev]
max_parallel = 4
```

After, at 1.1.0:

```toml
[[decision-models.judge.llm]]
provider = "typesafe"
model = "jev-latest"

[limits.decision-model.typesafe]
max_parallel = 4
```

The JSON form differs only in syntax.

## Compatibility

A 1.0.0 file with no decision model loads and means the same. A file that names `jev`, leaves out `model`, or keys a limit by `jev` fails to load until it is moved, and once moved it runs where before it always failed. A limit on a decision-model provider now counts each call against the row that makes it, where it counted the step against its first row.

## Migration

Rename `jev` to `typesafe`, in each llm row and in `[limits.decision-model]`. Give each row that names no `model` the model it ran before, `jev-latest`. Set `spec_version` to 1.1.0. The full steps are in the [migration guide to 1.1.0](#migrating-to-110).
