# Setting up agents

This page covers what looprail needs of each agent backend it can prompt: the provider names, the harness each starts, its models, its limit key, what `doctor` checks and what a harness cannot do. To install and log in to one, and name it in a file, follow [Pick a harness](../docs/#harness). The fields themselves are in [Agents](../../docs/LRPS/agents.md) and [Providers](../../docs/LRPS/providers.md).

## Before any backend

- An `agent` or `agent-gate` [step](glossary.md#step) names a [named agent](glossary.md#named-agent), `agent = { name = "<name>" }`, and the agent's `[[agents.<name>.llm]]` rows name its backend. [Agents](../../docs/LRPS/agents.md) sets this out.
- A `provider` is a name looprail resolves to a [harness](glossary.md#harness) it starts and talks [ACP](glossary.md#acp) to. looprail calls no backend itself.
- Login, keys and accounts are each tool's own, and the file never holds a key. A run asks you to sign in to a harness that needs it, through the form, and [`looprail login`](harness-sign-in.md#looprail-login) signs in with no step run, as [Signing in to agent harnesses](harness-sign-in.md) says.
- `looprail doctor <looprail>` starts each harness and model the file names, as [Checking with doctor](#checking-with-doctor) says. It opens a session and sets the model and `config`, but sends no prompt, so an account with no usage left still passes. `looprail doctor` with no file lists the models each harness offers.
- To check every backend below at once, run the [`hello-providers`](examples.md#hello-providers) example. It has each one write a file and read it back, and reports which passed, failed or were skipped. A backend added to this page needs a row and a step in it, or its test fails.
- **When a provider fails.** A usage limit, or an API error with a 4xx or 5xx status, moves a named agent to its next llm row in the same step, and no one is asked. That covers a paused model or a server error, whatever the message says, as [Sessions](../../docs/LRPS/agents.md#sessions) says.
  - The step's output and session say `llm[0] (<model>) hit a usage limit or an API error, so it runs on llm[1] (<model>)`. The next row gets the brief, the error and a note that another model stopped.
  - The failed row is skipped for the rest of the run. After the last row, the step fails as `limited`.
  - An error with no API status, such as a harness that exits, fails the step as before.

## claude

- **Picked up as.** Provider `claude`, which resolves to `claude-agent-acp`, the [Claude ACP adapter](https://github.com/agentclientprotocol/claude-agent-acp).
- **Model.** An alias the adapter offers: `default`, `opus`, `fable`, `sonnet` or `haiku`. A versioned id, such as `claude-opus-5-5`, pins that version, as [LLM rows](../../docs/LRPS/agents.md#llm-rows) says. `doctor` shows a pinned row's version with its alias.
- **Mode.** looprail starts the session in the adapter's `default` mode, in which Claude Code asks looprail before a tool call its rules do not allow. With no mode set, claude-agent-acp 0.112.0 starts in `auto`, which settles those calls itself, so a read-only step's refusals do not reach the model. A row's `config` that sets `mode` wins.
- **Limit key.** `agent.claude-agent-acp`, as [Limits](../../docs/LRPS/limits.md) says.

## codex

- **Picked up as.** Provider `codex`, which resolves to `codex-acp`, the [Codex ACP adapter](https://github.com/agentclientprotocol/codex-acp).
- **Model.** A name the adapter offers. Unset, its default applies. Session options, such as `effort = "high"`, go in an llm row's `config`, as [LLM fields](../../docs/LRPS/agents.md#llm-fields) says.
- **Limit key.** `agent.codex-acp`.

## grok

- **Picked up as.** Provider `grok`, which resolves to `grok agent stdio`. The grok CLI, from [xAI](https://docs.x.ai/build/cli/headless-scripting#acp), speaks ACP itself, so there is no adapter.
- **Model.** A name the CLI offers. Unset, its default applies.
- **Limit key.** `agent.grok`, as the argv starts with `grok`.

## goose

- **Picked up as.** Provider `goose`, which resolves to `goose acp`. [goose](https://goose-docs.ai/) speaks ACP itself, so there is no adapter.
- **Model.** A name goose offers. Unset, its default applies.
- **Limit key.** `agent.goose`.

## Other

- **Another ACP harness.** Name it in one of two ways:
  - a `[harnesses.<name>]` table with its `command`, then `provider = "<name>"` on an llm row, as [Harnesses](../../docs/LRPS/providers.md#harnesses) says;
  - `command` on an llm row, which replaces the provider's own harness.
- **Command Code's own harness.** `cmd acp`, written as `command = ["cmd", "acp"]` with a Command Code `model`, such as `z-ai/glm-5.3-flash`. In this repo, `nix develop` puts `cmd` on `PATH`. [Pick a harness](../docs/#harness) installs it and opencode.
- **A local model or another API.** It runs through an ACP harness, such as `goose`, set up in that tool. looprail calls no model itself, and [Removed providers](../../docs/LRPS/providers.md#removed-providers) says what a file written for an older spec must change.
- **Limit key.** A `[harnesses]` provider's steps count against `agent.<command[0]>`, such as `agent.amp-acp` for `command = ["amp-acp"]`. `doctor` starts every harness the file names, as for the built-in ones.

## Decision models

A `decision-model` step runs on no harness: looprail calls the decision model's provider itself, over HTTP. Each `llm` row names a preset or a `[decision-providers.<name>]` of the file, and a `model`, as [Decision-model providers](../../docs/LRPS/kinds/decision-model.md#decision-model-providers) says. [Use a decision model](../docs/#decision) lists each preset's key.

- **Keys.** A row whose key is not set in looprail's environment is passed over for the next.
- **Google.** The `google` preset is built from Google's documentation and has not been checked against the live service.
- **Check.** `doctor` calls no provider. It says which preset keys are set, and fails a decision-model step none of whose rows has its key.

## Checking with doctor

[`looprail doctor`](../../docs/reference/cli/doctor.md) checks the harnesses and models a looprail names, as its page says. This is what it checks of each agent, and what `--json` holds.

- It checks every `llm` row of each named agent the file, its overrides and the looprails it runs name, after `--set @<name>` pins. A row pinned out by `llm=<index>` is not checked.
- Each harness, model, config and env is started once, however many rows and steps share it.
- A step's line (`step <name>`) names the row it starts on, as a run picks it: the first in order that starts. A Claude row also shows its pinned version with its alias. Each row's result is on its own line under its agent's line, not one line per agent.
- It warns of deprecated fields as `validate` does, and a warning never fails it. With no looprail, it reads the project's `.agents/looprails`.
- Without `--json`, it can print the [telemetry notice](../../docs/reference/telemetry.md#the-first-run-notice) on stderr.
- It says whether a newer looprail release is out once the [update check](install.md#keep-it-current) knows, and an [`install` line](install.md#keep-it-current) says whether the global or the project install is outdated. Neither ever fails it.

Without `--json`, doctor prints a checklist:

- It starts every harness at once, each bounded by the same 2 minutes. The exit code is as before.
- A named agent's line has its `llm` rows under it, then each step that names an agent gets a line. With no looprail, each harness gets a line, and the decision-model keys fold onto one line of those set and one of those not.
- On a terminal, the live frame shows a title naming the version and a `N/M probes · elapsed` clock, and redraws the checklist in place, grouped under the headings Agents, Steps, Harnesses, Decision-model keys and Setup. Each line shows a spinner and its phase, then resolves in place: `✓` ok, `✗` failed, `○` skipped. A summary closes it, with the counts and the time the probes took at once against one after another.
- The summary counts each check once. An agent's line and a step's line follow from their rows and are not counted, so a broken row that fails them too counts as 1 failure.
- In the live frame, while the probes run, a harness's line names its first 8 models and how many more it offers. The final checklist on a terminal, piped output and `--json` name every model.
- Piped, it prints nothing until every probe has ended, then the whole checklist once, in the terminal's layout, with the `ok`, `FAIL`, `-` and `old` prefixes `grep` reads. `NO_COLOR` only turns the colour off: a terminal still redraws live.
- A harness's own log never shows. `--verbose` prints it under the harness's line, with its path, its time and the raw error; with `--json`, it prints the log on stderr.
- A failed line gives a few words only; the fixes of the failed lines are hints under the checklist, `-> command  reason`, each command once. A failed check without `--verbose` adds the hint `looprail doctor --verbose <file>`, which shows the raw errors and the harnesses' logs. `--json` keeps every error as the harness gave it.

| The harness's error | The line says | Its fix |
| ------------------- | ------------- | ------- |
| ACP's `auth_required`, `{"code":-32000,...}`, or `Authentication required` | not signed in | `looprail login <provider>`, or `looprail login -- <command>` for a `command` row |
| `Configuration value not found: GOOSE_PROVIDER` | no provider set | `goose configure` |
| Not on `PATH` | not installed | None: with no looprail, a skip |
| No answer within 2 minutes | no answer within 2m0s | `looprail doctor --verbose` |
| Any other JSON-RPC error | its message | `looprail doctor --verbose` |

`--json` prints the same checks as one object:

- `harnesses` lists the built-in providers, then each harness the file names. Each has `auth_methods`, the ways it advertised to sign in, once it started.
- Each harness it starts leaves a record of whether it was signed in, which `looprail list` reads, as [What looprail keeps](harness-sign-in.md#what-looprail-keeps) says.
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

- A grok compaction shows as `looprail: compaction started`, then `looprail: compaction completed: <before> to <after> tokens`, with its duration when grok gives one, or `looprail: compaction failed: <error>`. grok gives no trigger, and `cancelled` is the error of a cancelled one.
- A fall in the context size that no compaction the harness reported covers counts as a compaction too: a report under two thirds of the one before, and at least 10000 tokens lower. A fall while a reported compaction runs, or at the first report after it ends, is that compaction's. One seen this way shows as `looprail: compaction seen: the context fell from <before> to <after> tokens`. It has no duration and no trigger, and looprail does not see it start.
- goose is listed as unverified because only that context-size rule covers it, and no contract test has shown that it reports a context size that falls when it compacts. [The harness contract tests](../../docs/contributing/checks.md#harness-contract-tests) include a compaction test of each harness.
- codex's own plain-text notices of a compaction are kept out of a step's last message, so they never reach its outputs.
- A `[harnesses.<name>]` row is covered by the context-size rule only, whatever its harness does.
- A step sets a harness's variable through its [`env`](../../docs/LRPS/steps.md), such as `env = { DISABLE_AUTO_COMPACT = "1" }` for claude.

## A tool call that waits for a person

A tool such as `ask_human` blocks the agent's turn inside one MCP tool call until a person answers, for minutes or hours. Looprail sets no cap of its own, so any cap on the call is the harness's own; on grok its own `ask_human` server answers a call still waiting with `pending` before the cap, as [Agent questions](agent-questions.md#blocking) says. The `*BlockingTool` [contract tests](../../docs/contributing/checks.md#harness-contract-tests) prove how long each harness lets the call run.

| Harness | Its cap on one MCP tool call | What looprail configures | 65-minute run |
| ------- | ---------------------------- | ------------------------ | ------------- |
| claude-agent-acp 0.100.0, Claude Code 2.1.322 | 30 minutes in which a stdio server sends no response and no progress notification, `CLAUDE_CODE_MCP_TOOL_IDLE_TIMEOUT`. 1e8 ms, almost 28 hours, on the whole call, `MCP_TOOL_TIMEOUT` | `CLAUDE_CODE_MCP_TOOL_IDLE_TIMEOUT=0`, which turns the idle cap off, unless the step's environment sets it | Passed. Without the setting, the call failed at 30 minutes |
| codex-acp 2.8.0, Codex 0.171.0 | 300 seconds on the whole call, Codex's default `tool_timeout_sec`, which a progress notification does not extend. It is set per server only, and codex-acp gives Codex a server from `session/new` without it | Each MCP server of the session goes to Codex in `CODEX_CONFIG`, added to what the step sets, with a `tool_timeout_sec` of a week. `session/new` gets none | Passed. Without the setting, the call failed at 5 minutes |
| grok 1.0.77 | 6000 seconds, 100 minutes, on the whole call: the default of `tool_timeout_sec` in grok's own docs, not measured. `MCP_TOOL_TIMEOUT` does not change it, and the `GROK_CONFIG` overlay cannot set `mcp_servers` | Nothing | Passed |

What the tool server of `ask_human` must build in:

- With claude-agent-acp and codex-acp, nothing: the call may block until the person answers, within almost 28 hours and a week.
- With grok, answer the call with `pending` before 6000 seconds pass, and send the person's answer as a follow-up prompt in the same session. A wait that long was not run here.
- Whether a progress notification extends grok's cap is not known. grok sends a progress token, but its cap could not be lowered to test it.
