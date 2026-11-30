# Setting up agents

This page covers getting each agent backend looprail can prompt working: what to install, how a looprail names it, a file that loads, how to check it, and what it cannot do. The fields themselves are in [Agents](spec/agents.md) and [Providers](spec/providers.md).

## Before any backend

- An `agent` or `agent-gate` [step](glossary.md#step) names its backend inline, as `agent = { ... }`, or through a named agent's `[[agents.<name>.llm]]` rows. [Agents](spec/agents.md) sets out both. The inline form is deprecated since spec 0.9.0, so write the rows.
- A `provider` is a name looprail resolves: to a [harness](glossary.md#harness) it starts and talks [ACP](glossary.md#acp) to, or to a backend it calls itself.
- Login, keys and accounts are each tool's own. Set them up with the tool before a run; the file never holds a key.
- `looprail doctor <looprail>` starts each harness and model the file names, as [doctor](cli.md#doctor) says. It opens a session and sets the model and `config`, but sends no prompt, so an account with no usage left still passes.
- Check every file with `looprail validate` first, as in [validate](cli.md#validate). Each file below loads with any `brief.md` beside it, such as one that says `Say hello.`

## claude

- **Install.** The [Claude ACP adapter](https://github.com/agentclientprotocol/claude-agent-acp), so that `claude-agent-acp` is on `PATH`. Its README says each release attaches archives that hold it and the Claude CLI. Log in with Claude itself.
- **Picked up as.** Provider `claude`, which resolves to `claude-agent-acp`. Write it on an llm row.
- **Model.** An alias the adapter offers: `default`, `opus`, `fable`, `sonnet` or `haiku`. A versioned id, such as `claude-opus-5-5`, only on a named agent's llm row, which pins that version, as [LLM rows](spec/agents.md#llm-rows) says.

```toml
[metadata]
spec_version = "0.1.0"
name = "hello-claude"

[agents.hello]
lifetime = "step"

[[agents.hello.llm]]
provider = "claude"
model = "sonnet"

[[step.hello]]
kind = "agent"
description = "Says hello."
agent = { name = "hello" }
brief = "brief.md"
```

- **Check.** `looprail doctor hello-claude.toml` starts the adapter and sets the model. A pinned row's line shows the version with its alias.
- **Limits.**
  - An inline versioned id loads, then fails the step: inline, the model is an alias. See [Agent fields](spec/agents.md#agent-fields).
  - Its steps count against the `agent.claude-agent-acp` [limit](spec/limits.md).
  - A usage limit on a named agent moves it to its next row, as [Sessions](spec/agents.md#sessions) says.

## codex

- **Install.** The [Codex ACP adapter](https://github.com/agentclientprotocol/codex-acp), so that `codex-acp` is on `PATH`. Its README installs it with `npm install -g @agentclientprotocol/codex-acp`, and the package brings a Codex it works with. Log in with Codex itself.
- **Picked up as.** Provider `codex`, which resolves to `codex-acp`. Write it on an llm row.
- **Model.** A name the adapter offers. Unset, its default applies.

```toml
[metadata]
spec_version = "0.1.0"
name = "hello-codex"

[agents.hello]
lifetime = "step"

[[agents.hello.llm]]
provider = "codex"

[[step.hello]]
kind = "agent"
description = "Says hello."
agent = { name = "hello" }
brief = "brief.md"
```

- **Check.** `looprail doctor hello-codex.toml` starts the adapter. `looprail doctor` with no file lists the models it offers.
- **Limits.**
  - Session options, such as `effort = "high"`, go in an llm row's `config`. An inline agent has none. See [LLM fields](spec/agents.md#llm-fields).
  - Its steps count against the `agent.codex-acp` [limit](spec/limits.md).

## grok

- **Install.** The grok CLI, from [xAI's docs](https://docs.x.ai/build/cli/headless-scripting#acp), so that `grok` is on `PATH`. It speaks ACP itself, so there is no adapter. Log in with `grok login`, or set `XAI_API_KEY`, as those docs say.
- **Picked up as.** Provider `grok`, which resolves to `grok agent stdio`. Write it on an llm row.
- **Model.** A name the CLI offers. Unset, its default applies.

```toml
[metadata]
spec_version = "0.1.0"
name = "hello-grok"

[agents.hello]
lifetime = "step"

[[agents.hello.llm]]
provider = "grok"

[[step.hello]]
kind = "agent"
description = "Says hello."
agent = { name = "hello" }
brief = "brief.md"
```

- **Check.** `looprail doctor hello-grok.toml` starts `grok agent stdio`. `looprail doctor` with no file lists the models it offers.
- **Limits.**
  - Its steps count against the `agent.grok` [limit](spec/limits.md), as the argv starts with `grok`.

## pi

- **Install.** Two programs, both on `PATH`: pi itself and the [pi ACP adapter](https://github.com/svkozak/pi-acp). The adapter's README installs them with `npm install -g @earendil-works/pi-coding-agent` and `npm install -g pi-acp`, on Node.js 22 or later. Set up pi's providers and keys in pi itself.
  - In this repo, `nix develop` puts both on `PATH`. Its `pi-acp` starts pi with [Command Code's provider](https://github.com/patlux/pi-commandcode-provider) loaded, which reads its key from pi's login or `COMMAND_CODE_API_KEY`. The `pi` on `PATH` does not load it.
- **Picked up as.** Provider `pi`, which resolves to `pi-acp`. Write it on an llm row.
- **Model.** A name the adapter offers, `<pi provider>/<model>`, such as `commandcode/thinkingmachines/inkling-2-mini`. Unset, its default applies.
- **Config.** `thought_level`, pi's thinking level, such as `config = { thought_level = "high" }`.

```toml
[metadata]
spec_version = "0.1.0"
name = "hello-pi"

[agents.hello]
lifetime = "step"

[[agents.hello.llm]]
provider = "pi"

[[step.hello]]
kind = "agent"
description = "Says hello."
agent = { name = "hello" }
brief = "brief.md"
```

- **Check.** `looprail doctor hello-pi.toml` starts `pi-acp`. `looprail doctor` with no file lists the models it offers.
- **Limits.**
  - `pi-acp` runs `pi`, so a missing `pi` fails the session's start, not the load.
  - Its steps count against the `agent.pi-acp` [limit](spec/limits.md).
  - pi-acp 0.0.35 drops the MCP servers looprail gives the session, so pi has none of their tools. pi cannot be the [operator](spec/operator.md), whose tools are an MCP server.

## goose

- **Install.** [goose](https://goose-docs.ai/), so that `goose` is on `PATH`. It speaks ACP itself, so there is no adapter. Its install page gives `curl -fsSL https://github.com/aaif-goose/goose/releases/download/stable/download_cli.sh | bash`, or `brew install block-goose-cli` on macOS. Set up its provider with `goose configure`.
- **Picked up as.** Provider `goose`, which resolves to `goose acp`. Write it on an llm row.
- **Model.** A name goose offers. Unset, its default applies.

```toml
[metadata]
spec_version = "0.1.0"
name = "hello-goose"

[agents.hello]
lifetime = "step"

[[agents.hello.llm]]
provider = "goose"

[[step.hello]]
kind = "agent"
description = "Says hello."
agent = { name = "hello" }
brief = "brief.md"
```

- **Check.** `looprail doctor hello-goose.toml` starts `goose acp`. `looprail doctor` with no file lists the models it offers.
- **Limits.**
  - Its steps count against the `agent.goose` [limit](spec/limits.md).

## ollama

- **Deprecated.** The `ollama` provider, like every backend looprail calls itself, is deprecated since spec 0.10.0 ([LRP-0035](spec/proposals/0035.md)): `pi` or `goose` reach the same models. A file that sets it still loads, and checking or running it warns.
- **Install.** [Ollama](https://ollama.com/download), whose page installs it on Linux and macOS with `curl -fsSL https://ollama.com/install.sh | sh`. Keep its server running, and pull the model the row names. It takes no key.
- **Picked up as.** HTTP provider `ollama`: looprail calls the chat completions API at `http://127.0.0.1:11434/v1` itself. `endpoint` points it at another server.
- **Where.** Only on a named agent's llm row. An inline `agent = { provider = "ollama" }` fails the load, since `ollama` is no harness.

```toml
[metadata]
spec_version = "0.1.0"
name = "hello-ollama"

[agents.local]
lifetime = "step"

[[agents.local.llm]]
provider = "ollama"
model = "gemma4"

[[step.hello]]
kind = "agent"
description = "Says hello."
agent = { name = "local" }
brief = "brief.md"
```

- **Check.** `doctor` does not check it: it notes that looprail calls `ollama` itself. A stopped server or a model not pulled shows only in a run.
- **Limits.** [Removed providers](spec/providers.md#removed-providers) has the detail.
  - No tools: the model reads the brief and answers. It cannot read or change files.
  - No `config`.
  - The reply must end with the step's JSON object.
  - It takes no limit slot, as [Named agents and slots](spec/limits.md#named-agents-and-slots) says.
  - It cannot run the [operator](spec/operator.md), which needs MCP servers that only an ACP harness takes.
  - An agent step on it gets no [state](spec/state.md) tools, which are an MCP server too. It reads the state through its brief's references.

## gguf

- **Deprecated.** `goinfer` and a `.gguf` path as a `model` are deprecated since spec 0.10.0 ([LRP-0035](spec/proposals/0035.md)). A file that sets them still loads, and checking or running it warns.
- **Install.** Nothing but a `.gguf` model file. It runs in looprail's own process, with no harness and no network.
- **Picked up as.** Provider `goinfer`, whose `model` is the path to the file: absolute, from `~/`, or from the step's `cwd`.
- **Where.** Only on a named agent's llm row. An inline `agent = { provider = "goinfer" }` fails the load, since `goinfer` is no harness.

```toml
[metadata]
spec_version = "0.1.0"
name = "hello-gguf"

[agents.local]
lifetime = "step"

[[agents.local.llm]]
provider = "goinfer"
model = "models/qwen3-0.6b-q8_0.gguf"
config = { max_tokens = 4096 }

[[step.hello]]
kind = "agent"
description = "Says hello."
agent = { name = "local" }
brief = "brief.md"
```

- **Check.** `validate` does not look for the file, and `doctor` does not load it. A missing file fails the step's start.
- **Limits.** [Removed providers](spec/providers.md#removed-providers) has the detail.
  - One `config` option, `max_tokens`, the most tokens in a reply. Default 2048. Any other option fails the start.
  - The model loads into looprail's memory, and unloads with the session.
  - Each reply is held to the JSON object of the step's outputs.
  - It takes no limit slot, cannot run the [operator](spec/operator.md) and gets no [state](spec/state.md) tools, as for ollama.

## Other

- **Another ACP harness.** Install it as its own docs say, then name it in one of two ways:
  - a `[harnesses.<name>]` table with its `command`, then `provider = "<name>"` on an llm row, as [Harnesses](spec/providers.md#harnesses) says;
  - `command` on an llm row, which replaces the provider's own harness.
- **Command Code's own harness.** `cmd acp`, from the [`command-code`](https://www.npmjs.com/package/command-code) npm package, written as `command = ["cmd", "acp"]` with a Command Code `model`, such as `thinkingmachines/inkling-2-mini`. In this repo, `nix develop` puts `cmd` on `PATH`. Log in with `cmd` itself.
- **Another HTTP backend.** On an llm row only: `openai`, `openrouter`, `openai-compatible`, which needs `endpoint`, or `commandcode`. `auth_env` names the variable that holds the key. [Removed providers](spec/providers.md#removed-providers) lists each default endpoint and key variable, and shows a file with one.

```toml
[metadata]
spec_version = "0.1.0"
name = "hello-other"

[harnesses.amp]
command = ["amp-acp"]

[agents.hello]
lifetime = "step"

[[agents.hello.llm]]
provider = "amp"

[[step.hello]]
kind = "agent"
description = "Says hello."
agent = { name = "hello" }
brief = "brief.md"
```

- **Check.** `doctor` starts every harness the file names, as for the built-in ones. An `openrouter` or `commandcode` row passes when its key is set and the provider lists its model. It does not check an `openai` or `openai-compatible` row.
- **Limits.**
  - A `[harnesses]` provider's steps count against `agent.<command[0]>`, here `agent.amp-acp`. See [Limits](spec/limits.md).
  - An HTTP backend has the limits of ollama: no tools, no `config`, and a reply that ends with the step's JSON.

## When a harness compacts

A [harness](glossary.md#harness) compacts a long session's conversation by itself. looprail asks for no compaction and sets nothing, and a read-only session, such as the [operator](operator.md#its-sessions)'s, goes on through one. Each compaction is a `looprail: compaction ...` line in the step's log, or in the operator's `harness.log`.

| Harness | How looprail learns of a compaction | The harness's own setting |
| ------- | ----------------------------------- | ------------------------- |
| claude | The `compact` call of claude-agent-acp, with its trigger, the tokens before and after, and its duration | `DISABLE_AUTO_COMPACT`, in [Claude Code's environment variables](https://code.claude.com/docs/en/env-vars) |
| codex | The `Compact conversation` call of codex-acp, with the same figures | `model_auto_compact_token_limit`, the token threshold, in the [Codex config reference](https://developers.openai.com/codex/config-reference). It documents no key that turns auto-compaction off |
| grok | grok's `_x.ai/session_notification` extension: `auto_compact_started`, then `auto_compact_completed` with the tokens before and after, `auto_compact_failed` with its error, or `auto_compact_cancelled`. grok 1.0.77 sends no context size at all | None the docs of [grok](https://docs.x.ai/build/cli/headless-scripting) document |
| goose | Unverified. Only a fall in the context size it reports, and no contract run has passed: with the `claude-acp` provider, goose 1.51.0 answered that `/compact` is not available | `GOOSE_AUTO_COMPACT_THRESHOLD`, the share of the model's window, `0.0` turns it off, in goose's [smart context management](https://goose-docs.ai/docs/guides/sessions/smart-context-management) |
| pi | Unverified. Only a fall in the context size it reports, and its contract test has never run, as `pi-acp` was not on PATH | `compaction.enabled`, `compaction.reserveTokens` and `compaction.keepRecentTokens` in `~/.pi/agent/settings.json`, as [pi's compaction doc](https://github.com/earendil-works/pi-mono/blob/main/packages/coding-agent/docs/compaction.md) says |

- A grok compaction shows as `looprail: compaction started`, then `looprail: compaction completed: <before> to <after> tokens`, with its duration when grok gives one, or `looprail: compaction failed: <error>`. grok gives no trigger, and `cancelled` is the error of a cancelled one.
- A fall in the context size that no compaction the harness reported covers counts as a compaction too: a report under two thirds of the one before, and at least 10000 tokens lower. A fall while a reported compaction runs, or at the first report after it ends, is that compaction's. One seen this way shows as `looprail: compaction seen: the context fell from <before> to <after> tokens`. It has no duration and no trigger, and looprail does not see it start.
- goose and pi are listed as unverified because only that context-size rule covers them, and no contract test has shown that they report a context size that falls when they compact. [The harness contract tests](checks.md#harness-contract-tests) have what each harness sent.
- pi's and codex's own plain-text notices of a compaction are kept out of a step's last message, so they never reach its outputs.
- A `[harnesses.<name>]` row is covered by the context-size rule only, whatever its harness does.
- A step sets a harness's variable through its [`env`](spec/steps.md), such as `env = { DISABLE_AUTO_COMPACT = "1" }` for claude.

## A tool call that waits for a person

A tool such as `ask_human` blocks the agent's turn inside one MCP tool call until a person answers, for minutes or hours. Looprail times nothing inside a turn, so any cap on the call is the harness's own. The `*BlockingTool` [contract tests](checks.md#harness-contract-tests) prove how long each harness lets the call run.

| Harness | Its cap on one MCP tool call | What looprail configures | 65-minute run |
| ------- | ---------------------------- | ------------------------ | ------------- |
| claude-agent-acp 0.100.0, Claude Code 2.1.322 | 30 minutes in which a stdio server sends no response and no progress notification, `CLAUDE_CODE_MCP_TOOL_IDLE_TIMEOUT`. 1e8 ms, almost 28 hours, on the whole call, `MCP_TOOL_TIMEOUT` | `CLAUDE_CODE_MCP_TOOL_IDLE_TIMEOUT=0`, which turns the idle cap off, unless the step's environment sets it | Passed. Without the setting, the call failed at 30 minutes |
| codex-acp 2.8.0, Codex 0.171.0 | 300 seconds on the whole call, Codex's default `tool_timeout_sec`, which a progress notification does not extend. It is set per server only, and codex-acp gives Codex a server from `session/new` without it | Each MCP server of the session goes to Codex in `CODEX_CONFIG`, added to what the step sets, with a `tool_timeout_sec` of a week. `session/new` gets none | Passed. Without the setting, the call failed at 5 minutes |
| grok 1.0.77 | 6000 seconds, 100 minutes, on the whole call: the default of `tool_timeout_sec` in grok's own docs, not measured. `MCP_TOOL_TIMEOUT` does not change it, and the `GROK_CONFIG` overlay cannot set `mcp_servers` | Nothing | Passed |

What the tool server of `ask_human` must build in:

- With claude-agent-acp and codex-acp, nothing: the call may block until the person answers, within almost 28 hours and a week.
- With grok, answer the call with `pending` before 6000 seconds pass, and send the person's answer as a follow-up prompt in the same session. A wait that long was not run here.
- Whether a progress notification extends grok's cap is not known. grok sends a progress token, but its cap could not be lowered to test it.
