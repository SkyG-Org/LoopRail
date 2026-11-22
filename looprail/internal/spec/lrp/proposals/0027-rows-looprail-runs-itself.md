---
lrp: 27
title: Rows looprail runs itself
author: Ariel Sosnovsky
status: draft
type: change
since:
supersedes:
migration:
---

## Motivation

An `llm` row with no `command` whose provider is an HTTP provider (`openrouter`, `openai`, `openai-compatible`, `ollama`, `commandcode`) or `goinfer` is a row looprail runs itself, with no harness. Two things about such rows are only found out at run time, or never.

A step whose agent uses such a row takes no limit slot, because the slot key comes from the harness command and these rows have none. So `[limits.agent.ollama] max_parallel = 1` loads, and every step on a local Ollama still runs at once.

Such a row's `config` is only checked when its session starts. A goinfer row takes one option, `max_tokens`, a positive whole number, and an HTTP row takes none, but `looprail validate` accepts `config = { max_token = 64 }` and the step fails later.

## Specification

- A step that names an agent counts against `agent.<provider>` when its agent's pinned `llm` row, or its first row, is a row looprail runs itself: no `command`, a provider in the HTTP providers or `goinfer`, and no `[harnesses.<provider>]` of the same name. Any other row counts against `agent.<command[0]>`, as before. A `--set @<agent>=provider=<p>` pin moves the step to the pinned row's key.
- `[limits.agent.<provider>]` caps those steps as any agent limit does. A key nobody sets has no cap.
- A `goinfer` row with no `command` takes only `config.max_tokens`, a positive whole number: an integer, a whole-number float, or a string of one. Another key, or another value, fails the load rule `llm-config-option`.
- A row of an HTTP provider with no `command` takes no `config`. Any key fails `llm-config-option`.
- A row with a `command` runs a harness and takes any `config`, as before. A `config` given through `--set` is checked when the session starts.

## Examples

```toml
[agents.local]
lifetime = "step"

[[agents.local.llm]]
provider = "ollama"
model = "qwen3:8b"

[limits.agent.ollama]
max_parallel = 1
```

A for_each of 10 items whose steps use `local` now runs one item at a time, where before all 10 started at once.

```toml
[[agents.small.llm]]
provider = "goinfer"
model = "models/small.gguf"
config = { max_token = 64 }
```

fails at load: `agents.small.llm[0].config.max_token: goinfer has no option "max_token"; it takes max_tokens`. `config = { max_tokens = 0 }` fails with `max_tokens 0 is not a positive whole number`.

## Compatibility

Every file that could run still loads. One whose row looprail runs itself sets a `config` it never took, which failed when its session started, now fails at load instead. A file that sets `[limits.agent.<provider>]` for such a provider now gets the cap it names.
