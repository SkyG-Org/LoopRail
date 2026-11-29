---
lrp: 35
title: Deprecate the non-ACP providers
author: Ariel Sosnovsky
status: draft
type: change
since:
supersedes:
migration:
---

## Motivation

An llm row's `provider` names who runs the model: an ACP harness, or a backend looprail calls itself. The backends have no tools, take no `config`, cannot run the operator, give an agent step no state tools and take no limit slot, and `goinfer` also loads weights into looprail's own process. An ACP harness has all of that, and `pi` and `goose` reach the same models. The format is moving to ACP harnesses only.

That takes two LRPs, so that a file author is warned before a file stops loading. This LRP is the first: it marks the non-ACP providers deprecated. Files still load and mean the same; a warning is the only difference. The second LRP removes them, as a `breaking` change in the next major, tracked in #486. [LRP-0030](#lrp-0030-deprecate-inline-agents) does the same for inline agents, and this LRP reads like it.

## Specification

### What is deprecated

A provider is a non-ACP provider when an llm row sets it and sets no `command` ([LRP-0016](#lrp-0016-agents)). Deprecated, in `[[agents.<name>.llm]]` and anywhere else `provider` sets one of these names:

| Deprecated                         | Use instead                                                                      |
| ---------------------------------- | -------------------------------------------------------------------------------- |
| `provider = "ollama"`              | an ACP harness: `pi` or `goose`, or a `[harnesses.<name>]` table                 |
| `provider = "openai"`              | the same                                                                         |
| `provider = "openrouter"`          | the same                                                                         |
| `provider = "openai-compatible"`   | the same                                                                         |
| `provider = "commandcode"`         | the same                                                                         |
| `provider = "goinfer"`             | the same                                                                         |
| `endpoint`                         | nothing: an ACP harness takes none, and its own configuration says where it calls |
| `auth_env`                         | nothing: an ACP harness reads its key where its own configuration says           |
| `model` as the path to a `.gguf` file | `model` as the ACP harness names it                                           |

The three fields go with the providers because only they use them: `endpoint` and `auth_env` are set on these rows and on no other, and the `.gguf` meaning of `model` is `goinfer`'s alone. `model` itself stays on every row, and so does the meaning every ACP harness gives it.

An llm row that sets `command` runs that harness, and its `provider` is only a label ([LRP-0016](#lrp-0016-agents)). Such a row is not deprecated by this LRP, whatever the label says.

### What stays

- The ACP harnesses `claude`, `codex`, `grok`, `pi` and `goose`, and `provider` set to one of them.
- `[harnesses.<name>]`, and `provider` set to a name it adds.
- `command` on an llm row, and on an inline agent.
- The `api` step kind. It calls an HTTP API a step names, and is no LLM provider.
- The decision-model providers of [LRP-0011](#lrp-0011-decision-model-steps), such as `jev`, which a `decision-model` step names and an llm row never sets.
- Everything [LRP-0030](#lrp-0030-deprecate-inline-agents) deprecates stays deprecated by that LRP alone. An inline `agent` already fails to load with one of these providers, since none is a harness, so this LRP adds no inline case.

### The warning

No load rule changes. A file that sets a deprecated provider or field loads and runs as before: the same backend, the same replies, the same limits. The rules that reject a bad one reject it as before.

The new behaviour is a warning, the one [LRP-0030](#lrp-0030-deprecate-inline-agents) gives for inline agents and in the same shape. Checking a file reports each deprecated provider and field it sets, once per place it is set, in a line of the form:

```text
warning: <place> is deprecated since <version> (LRP-0035); use <what>
```

- `<place>` is where it is set, as every load error names a place, such as `agents.local.llm[0].provider`.
- `<version>` is the spec version that implemented this LRP.
- `<what>` is the replacement of the table above.

A provider's warning names the provider, and points to an ACP harness, `pi` or `goose`, or a `[harnesses]` table:

```text
warning: agents.local.llm[0].provider "ollama" is deprecated since 0.8.0 (LRP-0035); use an ACP harness: pi or goose, or a [harnesses.<name>] table
```

`endpoint` and `auth_env` each get a line of their own, which says an ACP harness takes none. A `model` that is a `.gguf` path on a `goinfer` row gets one too; a `model` on any other row gets none.

- It shows wherever checking a file shows the warning of LRP-0030: the checks that say whether a file loads, the check of a project's looprails and the one of a single file. A warning for a file a `looprail` step runs names that file.
- A run that starts shows no more than it did, and is never refused or delayed because of it.
- A warning never fails a file and cannot be silenced. No field or setting turns it off; moving the row to an ACP harness is what removes it.

The field tables of the generated pages mark each **Deprecated**, removed in the next major, as [Versions](#versions) already sets out. The pages of providers and agents, and the setup page, say the providers are deprecated and point at `pi`, `goose` and `[harnesses]`. They keep saying what each does.

No field's version changes: they entered the format in 0.1.0. This LRP removes nothing. Removing the providers, `endpoint`, `auth_env` and the `.gguf` meaning of `model` is the next LRP, a `breaking` one, tracked in #486.

### Version

Nothing is added. No field, kind or load rule changes, and a file declares no new version to keep loading. The type is `change`, since it deprecates a part the format already has and keeps it working, so under [LRP-0033](#lrp-0033-version-bump-by-type) it bumps the MINOR.

The implementing pull request bumps the MINOR of the spec version that is current when it merges, sets this LRP `implemented` with that version as `since`, and marks the providers and fields deprecated at it. With the spec at 0.7.0 that is 0.8.0; if LRP-0030 is implemented first, which under LRP-0033 is a MINOR bump as well, it is 0.9.0. The example below names 0.8.0, which holds when this LRP goes first. The two LRPs do not depend on each other, so either may go first. The warning names the version as when the providers were deprecated, not as a version a file must declare.

## Examples

Deprecated once this LRP is implemented, a named agent on `ollama`:

```toml
[agents.local]
lifetime = "step"

[[agents.local.llm]]
provider = "ollama"
model = "gemma4"
endpoint = "http://127.0.0.1:11434/v1"

[[step.hello]]
kind = "agent"
description = "Says hello."
agent = { name = "local" }
brief = "briefs/hello.md"
```

The file loads and runs as before. Checking it warns, with the spec at 0.7.0 and this the first LRP implemented:

```text
warning: agents.local.llm[0].provider "ollama" is deprecated since 0.8.0 (LRP-0035); use an ACP harness: pi or goose, or a [harnesses.<name>] table
warning: agents.local.llm[0].endpoint is deprecated since 0.8.0 (LRP-0035); use an ACP harness, which takes no endpoint
```

The same agent on `pi`, warning of nothing:

```toml
[agents.local]
lifetime = "step"

[[agents.local.llm]]
provider = "pi"
model = "ollama/gemma4"

[[step.hello]]
kind = "agent"
description = "Says hello."
agent = { name = "local" }
brief = "briefs/hello.md"
```

Or on `goose`, with `provider = "goose"` and the model name goose offers. Or on a harness of the file's own:

```toml
[harnesses.amp]
command = ["amp-acp"]

[agents.local]
lifetime = "step"

[[agents.local.llm]]
provider = "amp"
```

A `.gguf` row moves the same way. This one warns of its provider and of its `model`:

```toml
[[agents.local.llm]]
provider = "goinfer"
model = "models/qwen3-0.6b-q8_0.gguf"
```

The JSON form of any of these differs only in syntax.

## Compatibility

Every file that loads today loads and means the same, and no file that loads today stops loading. A file with a deprecated provider gets a warning and nothing else. A file that uses only ACP harnesses, `[harnesses]` or `command`, or that sets no agent, is unchanged, as is a file that uses an `api` step or a decision model. The warning applies to a file of any version this looprail loads.
