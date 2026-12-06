# Setting up agents

This page covers getting each agent backend looprail can prompt working: what to install, how a looprail names it, a file that loads, how to check it, and what it cannot do. The fields themselves are in [Agents](../LRPS/agents.md) and [Providers](../LRPS/providers.md).

## Before any backend

- An `agent` or `agent-gate` [step](glossary.md#step) names a named agent, `agent = { name = "<name>" }`, and the agent's `[[agents.<name>.llm]]` rows name its backend. [Agents](../LRPS/agents.md) sets this out.
- A `provider` is a name looprail resolves to a [harness](glossary.md#harness) it starts and talks [ACP](glossary.md#acp) to. looprail calls no backend itself.
- Login, keys and accounts are each tool's own. Set them up with the tool before a run; the file never holds a key.
- `looprail doctor <looprail>` starts each harness and model the file names, as [Checking with doctor](#checking-with-doctor) says. It opens a session and sets the model and `config`, but sends no prompt, so an account with no usage left still passes.
- To check every backend below at once, run the [`hello-providers`](examples.md#hello-providers) example. It has each one write a file and read it back, and reports which passed, failed or were skipped. A backend added to this page needs a row and a step in it, or its test fails.
- Check every file with `looprail validate` first, as in [validate](../reference/cli/validate.md). Each file below loads with any `brief.md` beside it, such as one that says `Say hello.`

## claude

- **Install.** The [Claude ACP adapter](https://github.com/agentclientprotocol/claude-agent-acp), so that `claude-agent-acp` is on `PATH`. Its README says each release attaches archives that hold it and the Claude CLI. Log in with Claude itself.
- **Picked up as.** Provider `claude`, which resolves to `claude-agent-acp`. Write it on an llm row.
- **Model.** An alias the adapter offers: `default`, `opus`, `fable`, `sonnet` or `haiku`. A versioned id, such as `claude-opus-5-5`, which pins that version, as [LLM rows](../LRPS/agents.md#llm-rows) says.

```toml
[metadata]
spec_version = "1.0.0"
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
  - Its steps count against the `agent.claude-agent-acp` [limit](../LRPS/limits.md).
  - A usage limit on a named agent moves it to its next row, as [Sessions](../LRPS/agents.md#sessions) says.

## codex

- **Install.** The [Codex ACP adapter](https://github.com/agentclientprotocol/codex-acp), so that `codex-acp` is on `PATH`. Its README installs it with `npm install -g @agentclientprotocol/codex-acp`, and the package brings a Codex it works with. Log in with Codex itself.
- **Picked up as.** Provider `codex`, which resolves to `codex-acp`. Write it on an llm row.
- **Model.** A name the adapter offers. Unset, its default applies.

```toml
[metadata]
spec_version = "1.0.0"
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
  - Session options, such as `effort = "high"`, go in an llm row's `config`. See [LLM fields](../LRPS/agents.md#llm-fields).
  - Its steps count against the `agent.codex-acp` [limit](../LRPS/limits.md).

## grok

- **Install.** The grok CLI, from [xAI's docs](https://docs.x.ai/build/cli/headless-scripting#acp), so that `grok` is on `PATH`. It speaks ACP itself, so there is no adapter. Log in with `grok login`, or set `XAI_API_KEY`, as those docs say.
- **Picked up as.** Provider `grok`, which resolves to `grok agent stdio`. Write it on an llm row.
- **Model.** A name the CLI offers. Unset, its default applies.

```toml
[metadata]
spec_version = "1.0.0"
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
  - Its steps count against the `agent.grok` [limit](../LRPS/limits.md), as the argv starts with `grok`.

## pi

- **Install.** Two programs, both on `PATH`: pi itself and the [pi ACP adapter](https://github.com/svkozak/pi-acp). The adapter's README installs them with `npm install -g @earendil-works/pi-coding-agent` and `npm install -g pi-acp`, on Node.js 22 or later. Set up pi's providers and keys in pi itself.
  - In this repo, `nix develop` puts both on `PATH`. Its `pi-acp` starts pi with [Command Code's provider](https://github.com/patlux/pi-commandcode-provider) loaded, which reads its key from pi's login or `COMMAND_CODE_API_KEY`. The `pi` on `PATH` does not load it.
- **Picked up as.** Provider `pi`, which resolves to `pi-acp`. Write it on an llm row.
- **Model.** A name the adapter offers, `<pi provider>/<model>`, such as `commandcode/z-ai/glm-5.3-flash`. Unset, its default applies.
- **Config.** `thought_level`, pi's thinking level, such as `config = { thought_level = "high" }`.

```toml
[metadata]
spec_version = "1.0.0"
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
  - Its steps count against the `agent.pi-acp` [limit](../LRPS/limits.md).
  - pi-acp 0.0.35 drops the MCP servers looprail gives the session, so pi has none of their tools. pi cannot be the [operator](../LRPS/operator.md), whose tools are an MCP server.

## goose

- **Install.** [goose](https://goose-docs.ai/), so that `goose` is on `PATH`. It speaks ACP itself, so there is no adapter. Its install page gives `curl -fsSL https://github.com/aaif-goose/goose/releases/download/stable/download_cli.sh | bash`, or `brew install block-goose-cli` on macOS. Set up its provider with `goose configure`.
- **Picked up as.** Provider `goose`, which resolves to `goose acp`. Write it on an llm row.
- **Model.** A name goose offers. Unset, its default applies.

```toml
[metadata]
spec_version = "1.0.0"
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
  - Its steps count against the `agent.goose` [limit](../LRPS/limits.md).

## Other

- **Another ACP harness.** Install it as its own docs say, then name it in one of two ways:
  - a `[harnesses.<name>]` table with its `command`, then `provider = "<name>"` on an llm row, as [Harnesses](../LRPS/providers.md#harnesses) says;
  - `command` on an llm row, which replaces the provider's own harness.
- **Command Code's own harness.** `cmd acp`, from the [`command-code`](https://www.npmjs.com/package/command-code) npm package, written as `command = ["cmd", "acp"]` with a Command Code `model`, such as `z-ai/glm-5.3-flash`. In this repo, `nix develop` puts `cmd` on `PATH`. Log in with `cmd` itself.
- **A local model or another API.** It runs through an ACP harness, `pi` or `goose`, set up in that tool. looprail calls no model itself, and [Removed providers](../LRPS/providers.md#removed-providers) says what a file written for an older spec must change.

```toml
[metadata]
spec_version = "1.0.0"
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

- **Check.** `doctor` starts every harness the file names, as for the built-in ones.
- **Limits.**
  - A `[harnesses]` provider's steps count against `agent.<command[0]>`, here `agent.amp-acp`. See [Limits](../LRPS/limits.md).

## Decision models

A `decision-model` step runs on no harness: looprail calls the decision model's provider itself, over HTTP. Each `llm` row names a preset or a `[decision-providers.<name>]` of the file, and a `model`, as [Decision-model providers](../LRPS/kinds/decision-model.md#decision-model-providers) says.

- **Keys.** Set the key of each preset a file names in looprail's environment: `TYPESAFE_API_KEY`, `COMMAND_CODE_API_KEY`, `OPENCODE_API_KEY`, `OPENROUTER_API_KEY`, `OPENAI_API_KEY` or `GEMINI_API_KEY`. A row whose key is not set is passed over for the next.
- **Google.** The `google` preset is built from Google's documentation and has not been checked against the live service.
- **Check.** `doctor` calls no provider. It says which preset keys are set, and fails a decision-model step none of whose rows has its key.

## Checking with doctor

[`looprail doctor`](../reference/cli/doctor.md) checks the harnesses and models a looprail names, as its page says. This is what it checks of each agent, and what `--json` holds.

- It checks every `llm` row of each named agent the file, its overrides and the looprails it runs name, after `--set @<name>` pins. A row pinned out by `llm=<index>` is not checked.
- Each harness, model, config and env is started once, however many rows and steps share it.
- A step's line (`step <name>`) names the row it starts on, as a run picks it: the first in order that starts. A Claude row also shows its pinned version with its alias. Each row's result is on its own line under its agent's line, not one line per agent.
- It warns of deprecated fields as `validate` does, and a warning never fails it. With no looprail, it reads the project's `.agents/looprails`.
- Without `--json`, it can print the [telemetry notice](../reference/telemetry.md#the-first-run-notice) on stderr.
- It says whether a newer looprail release is out once the [update check](looprail-install.md#knowing-a-newer-release-is-out) knows, and an [`install` line](looprail-install.md#keeping-the-install-current) says whether the global or the project install is outdated. Neither ever fails it.

Without `--json`, doctor prints a checklist:

- It starts every harness at once, each bounded by the same 2 minutes. The exit code is as before.
- A named agent's line has its `llm` rows under it, then each step that names an agent gets a line. With no looprail, each harness gets a line, and the decision-model keys fold onto one line of those set and one of those not.
- On a terminal, each line shows a spinner, its phase and a clock, then resolves in place with its time: `✓` ok, `✗` failed, `○` skipped. A summary closes it, with the counts and the time the probes took at once against one after another.
- The summary counts each check once. An agent's line and a step's line follow from their rows and are not counted, so a broken row that fails them too counts as 1 failure.
- On a terminal, a harness's line names its first 8 models and how many more it offers; `--verbose` names them all.
- Piped, or with `NO_COLOR` set, it prints ASCII. Each line prints once when its probe ends, with the `ok`, `FAIL` or `-` prefix `grep` reads. A harness's line names every model it offers.
- A harness's own log never shows. `--verbose` prints it under the harness's line, with its path, its time and the raw error; with `--json`, it prints the log on stderr.
- A failed line gives a few words and the one command that fixes it, as the table below says. `--json` keeps every error as the harness gave it.

| The harness's error | The line says | Its fix |
| ------------------- | ------------- | ------- |
| `{"code":-32000,...}`, or `Authentication required` alone or as a JSON-RPC message | not signed in | `claude auth login`, `codex login`, `grok login`, `goose configure`, or for pi, `/login` typed in `pi` |
| `Configuration value not found: GOOSE_PROVIDER` | no provider set | `goose configure` |
| Not on `PATH` | not installed | None: with no looprail, a skip |
| No answer within 2 minutes | no answer within 2m0s | `looprail doctor --verbose` |
| Any other JSON-RPC error | its message | `looprail doctor --verbose` |

`--json` prints the same checks as one object:

- `harnesses` lists the built-in providers, then each harness the file names.
- A step that names an agent has `agent`, and once a row starts, `llm`, its index, and `pinned`, the Claude version it runs on.
- `named_agents` lists each named agent by name, with `lifetime`, `steps` (as `--set` names them, `run/fix` for a child's step), `ok`, `error`, and `row`, the row its first step starts on.
- Its `llm` lists every row, `--set` applied: `index`, `provider`, `model`, `pinned`, `command` (the harness it resolves to), `config`, `checked`, `ok`, `error` and `note`.
- A row has `ok` only when `checked` is true. A row `--set @<name> llm=<index>` leaves out has no `ok` and no `error`, and its `note` names the pin.
- `nix` has one entry per tool, with `tool`, `found` and, when found, `path`.
- `config` has `path`, `ok`, `managed`, `error` and `fix`. A config file that fails the owner and mode check, or does not parse, fails doctor (exit 1) with its fix, as in [Configuration](configuration.md#who-may-read-and-write-it).
- `latest` is the latest release the update check knows, and `outdated` whether this build is older. Both are left out until a check has answered.
- `providers` lists each decision-model preset with `name`, `implemented`, `env`, the variable of its key, `key_set` and, when the key is not set, `note`.
- A decision-model step has `env`, the key variables of its rows, and once a row has its key, `provider` and `model` of the first such row.

## When a harness compacts

A [harness](glossary.md#harness) compacts a long session's conversation by itself. looprail asks for no compaction and sets nothing, and a read-only session, such as the [operator](operator.md#its-sessions)'s, goes on through one. Each compaction is a `looprail: compaction ...` line in the step's log, or in the operator's `harness.log`. A harness that sends a compaction's figures after its end, as claude-agent-acp does, gets one more line there, `looprail: compaction figures ...`, with them. The operator's turn shows one line for the compaction, which gains the figures when they come.

| Harness | How looprail learns of a compaction | The harness's own setting |
| ------- | ----------------------------------- | ------------------------- |
| claude | The `compact` call of claude-agent-acp, with its trigger, the tokens before and after, and its duration | `DISABLE_AUTO_COMPACT`, in [Claude Code's environment variables](https://code.claude.com/docs/en/env-vars) |
| codex | The `Compact conversation` call of codex-acp, with the same figures | `model_auto_compact_token_limit`, the token threshold, in the [Codex config reference](https://developers.openai.com/codex/config-reference). It documents no key that turns auto-compaction off |
| grok | grok's `_x.ai/session_notification` extension: `auto_compact_started`, then `auto_compact_completed` with the tokens before and after, `auto_compact_failed` with its error, or `auto_compact_cancelled`. grok 1.0.77 sends no context size at all | None the docs of [grok](https://docs.x.ai/build/cli/headless-scripting) document |
| goose | Unverified. Only a fall in the context size it reports, and no contract run has passed: with the `claude-acp` provider, goose 1.51.0 answered that `/compact` is not available | `GOOSE_AUTO_COMPACT_THRESHOLD`, the share of the model's window, `0.0` turns it off, in goose's [smart context management](https://goose-docs.ai/docs/guides/sessions/smart-context-management) |
| pi | Unverified. Only a fall in the context size it reports, and its contract test has never run, as `pi-acp` was not on PATH | `compaction.enabled`, `compaction.reserveTokens` and `compaction.keepRecentTokens` in `~/.pi/agent/settings.json`, as [pi's compaction doc](https://github.com/earendil-works/pi-mono/blob/main/packages/coding-agent/docs/compaction.md) says |

- A grok compaction shows as `looprail: compaction started`, then `looprail: compaction completed: <before> to <after> tokens`, with its duration when grok gives one, or `looprail: compaction failed: <error>`. grok gives no trigger, and `cancelled` is the error of a cancelled one.
- A fall in the context size that no compaction the harness reported covers counts as a compaction too: a report under two thirds of the one before, and at least 10000 tokens lower. A fall while a reported compaction runs, or at the first report after it ends, is that compaction's. One seen this way shows as `looprail: compaction seen: the context fell from <before> to <after> tokens`. It has no duration and no trigger, and looprail does not see it start.
- goose and pi are listed as unverified because only that context-size rule covers them, and no contract test has shown that they report a context size that falls when they compact. [The harness contract tests](../contributing/checks.md#harness-contract-tests) have what each harness sent.
- pi's and codex's own plain-text notices of a compaction are kept out of a step's last message, so they never reach its outputs.
- A `[harnesses.<name>]` row is covered by the context-size rule only, whatever its harness does.
- A step sets a harness's variable through its [`env`](../LRPS/steps.md), such as `env = { DISABLE_AUTO_COMPACT = "1" }` for claude.

## A tool call that waits for a person

A tool such as `ask_human` blocks the agent's turn inside one MCP tool call until a person answers, for minutes or hours. Looprail sets no cap of its own, so any cap on the call is the harness's own; on grok its own `ask_human` server answers a call still waiting with `pending` before the cap, as [Agent questions](agent-questions.md#blocking) says. The `*BlockingTool` [contract tests](../contributing/checks.md#harness-contract-tests) prove how long each harness lets the call run.

| Harness | Its cap on one MCP tool call | What looprail configures | 65-minute run |
| ------- | ---------------------------- | ------------------------ | ------------- |
| claude-agent-acp 0.100.0, Claude Code 2.1.322 | 30 minutes in which a stdio server sends no response and no progress notification, `CLAUDE_CODE_MCP_TOOL_IDLE_TIMEOUT`. 1e8 ms, almost 28 hours, on the whole call, `MCP_TOOL_TIMEOUT` | `CLAUDE_CODE_MCP_TOOL_IDLE_TIMEOUT=0`, which turns the idle cap off, unless the step's environment sets it | Passed. Without the setting, the call failed at 30 minutes |
| codex-acp 2.8.0, Codex 0.171.0 | 300 seconds on the whole call, Codex's default `tool_timeout_sec`, which a progress notification does not extend. It is set per server only, and codex-acp gives Codex a server from `session/new` without it | Each MCP server of the session goes to Codex in `CODEX_CONFIG`, added to what the step sets, with a `tool_timeout_sec` of a week. `session/new` gets none | Passed. Without the setting, the call failed at 5 minutes |
| grok 1.0.77 | 6000 seconds, 100 minutes, on the whole call: the default of `tool_timeout_sec` in grok's own docs, not measured. `MCP_TOOL_TIMEOUT` does not change it, and the `GROK_CONFIG` overlay cannot set `mcp_servers` | Nothing | Passed |

What the tool server of `ask_human` must build in:

- With claude-agent-acp and codex-acp, nothing: the call may block until the person answers, within almost 28 hours and a week.
- With grok, answer the call with `pending` before 6000 seconds pass, and send the person's answer as a follow-up prompt in the same session. A wait that long was not run here.
- Whether a progress notification extends grok's cap is not known. grok sends a progress token, but its cap could not be lowered to test it.
