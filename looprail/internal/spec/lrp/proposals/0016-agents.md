---
lrp: 16
title: Agents
author: Ariel Sosnovsky
status: implemented
type: feature
since: 0.1.0
supersedes:
migration:
---

## Motivation

Agent and agent-gate steps need to say which agent they prompt and with what. One step may want a fresh harness of its own; several may want to share one session, so the reviewer remembers the code it read, and fall back to another model when the first will not start or a live row hits a usage limit. The prompt itself is long text that belongs in a file of its own, checked like any template.

## Specification

- A step's `agent` is a table that sets `name`, for a named agent, or an inline harness by `provider`, `command` or both, with an optional `model`. An inline harness is started afresh for every prompt and spoken to over ACP. A provider resolves to an argv from the file's `[harnesses.<provider>]` or a built-in harness (`claude`, `codex`, `grok`, `goose`, `pi`), and `command` wins. `model` is a name the harness offers through the session's model option, not an API model id.
- `[harnesses.<name>]` holds `command`, a non-empty argv, and adds a harness a provider may name, or replaces a built-in one in this file.
- `[agents.<name>]` is a named agent with two required fields: `lifetime`, `step`, `item` or `run`, how long its session lives; and `llm`, a non-empty list of `[[agents.<name>.llm]]` rows, the models it may run on, in order. A row sets `provider`, `command` or both, and may set `model`, `endpoint`, `auth_env` and `config`. A claude-agent-acp row's `model` may be a versioned id, `claude-<family>-<version>` or `<family>-<version>`, of the family `opus`, `sonnet` or `haiku`: the session selects the family's alias, and the row's harness alone starts with `ANTHROPIC_DEFAULT_<FAMILY>_MODEL` set to `claude-<family>-<version>`, unless the step's `env` sets it. A provider is an ACP harness, or a backend looprail calls itself (`openrouter`, `openai`, `openai-compatible`, `ollama`, `goinfer` or `commandcode`). Command Code serves its jev, `typesafe/jev` (or a pinned `typesafe/jev-<version>`), at `/provider/v1/systemone`, not at chat completions, so it is no `commandcode` row's `model`: it belongs to the decision models. A session starts on the first row that starts, and stays on it until a usage-limit failure, then the next remaining row: that row is exhausted for the rest of the run, every named agent skips a row with the same `provider`, `model`, and `command` when set, and the new session is prompted with the original brief plus the failure. `--set @<name> llm=<index>` pins one row, which never switches. After the last row, failover applies as [LRP-0022](#lrp-0022-failure).
- A step that names an agent sets neither `provider`, `command`, `model` nor `lifetime`. Every named agent must be named by a step, here or in a looprail this one runs, and a looprail that defines the name again must define it the same.
- `brief` is the path of the step's prompt, relative to the looprail file. It is read at load, its references are checked, and its text, rendered as plain text, is the prompt. Its hash is part of the checkpoint, and a changed brief refuses `--continue`.

The full text is [Agents](#agents), [Rules for named agents](#rules-for-named-agents) and [Rules for briefs](#rules-for-briefs).

## Examples

```toml
[agents.coder]
lifetime = "run"

[[agents.coder.llm]]
provider = "claude"
model = "claude-opus-5-5"
config = {
  effort = "high"
}

[[agents.coder.llm]]
provider = "codex"

[[step.code]]
kind = "agent"
description = "An agent fixes the issue."
agent = {
  name = "coder"
}
brief = "briefs/code.md"
```

## Compatibility

This LRP records a part of the format as it stood in 0.1.0, the first version of the spec, and changes no file.
