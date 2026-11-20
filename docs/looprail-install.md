# Installing looprail

<img src="../assets/looprails.jpg" alt="LoopRail" width="160" align="right">

This page covers getting the `looprail` binary, wiring it into a harness so an agent can run looprails, and upgrading old files. Its commands are in [Command line](cli.md).

The binary stands alone: a machine that only runs looprails needs no systemd-nspawn, btrfs or Slack.

## Get the binary

| How |

CI builds x86_64-linux. The other two platforms are the release assets.

### Latest release

Install LoopRail in `~/.local/bin` on Linux or Apple silicon macOS. The installer verifies the download. Add that directory to your `PATH` to run `looprail` by name.

```sh
curl -fsSL https://looprails.skyg.ca/install.sh | sh
```

Download LoopRail for your platform below. We plan to open source LoopRail. For now, prebuilt binaries are available here.

| System       | Binary                                                                       |
| ------------ | ---------------------------------------------------------------------------- |
| Linux x86_64 | [looprail](https://looprails.skyg.ca/downloads/looprail-linux-amd64)         |
| Linux arm64  | [looprail](https://looprails.skyg.ca/downloads/looprail-linux-arm64)         |
| macOS arm64  | [looprail-darwin](https://looprails.skyg.ca/downloads/looprail-darwin-arm64) |
| Checksums    | [SHA256SUMS](https://looprails.skyg.ca/downloads/SHA256SUMS)                 |

Check the download with `sha256sum -c --ignore-missing SHA256SUMS`, then `chmod +x` it.

Put it on `PATH`, with whatever your shell steps run and the harnesses your looprails name: the built-in `claude`, `codex`, `grok`, `goose`, `pi`, or one the file adds under `[harnesses]`.

## Check it

```
looprail version   # YYYY.MM.DD-HHMMSS-<short commit> (spec <spec version>)
looprail doctor    # which of claude, codex, grok, goose and pi are installed, and the models they offer
looprail spec      # the index of the looprail file format; looprail spec <page> for one page
```

## Let an agent run looprails

```
looprail install            # this project
looprail install --global   # your home directory
```

`install`:

- registers the MCP server.
- writes the `looprail` skill for each harness below.
- for Claude Code, also adds a progress hook and a status line ([below](#claude-code)).

Restart the harness session afterwards. `--dir path` installs into another project, and `--json` prints what was written.

| Harness     | Project config       | Global config                 | Skills folder     |
| ----------- | -------------------- | ----------------------------- | ----------------- |
| Claude Code | `.mcp.json`          | `~/.claude.json`              | `.claude/skills/` |
| Codex       | `.codex/config.toml` | `$CODEX_HOME/config.toml`     | `.agents/skills/` |
| Grok        | `.grok/config.toml`  | `$GROK_HOME/config.toml`      | `.claude/skills/` |
| goose       | none                 | `~/.config/goose/config.yaml` | `.agents/skills/` |
| pi          | `.pi/mcp.json`       | `<agent-dir>/mcp.json`        | `.agents/skills/` |

- **Defaults.** `$CODEX_HOME` is `~/.codex` and `$GROK_HOME` is `~/.grok` when unset. pi's `<agent-dir>` is `$PI_CODING_AGENT_DIR`, or `~/.pi/agent`.
- **Grok's entry** is a `[mcp_servers.looprail]` table, as Codex's is.
- **Finding Grok.** `install` writes for Grok only when it finds `grok` on `PATH` or its folder (`$GROK_HOME` or `~/.grok/`). Otherwise it says `Grok not found, skipped` (the `skipped` list in `--json`). pi is found the same way ([below](#pi)).
- **Project scope** runs `looprail` from `PATH`, so start the harness from the project root.
- **From your home directory,** a project config can also be the global one: Codex's `~/.codex/config.toml`, Grok's `~/.grok/config.toml`. `install` leaves it to `install --global`, and says so.
- **Global scope** runs the binary you installed with. Run `install --global` again after you move or upgrade it.
- **Existing files** are merged. Other servers, keys and comments stay.
- goose's `enabled` and `timeout` stay on an existing `looprail` entry. A new entry gets `true` and `300`.
- The CRLF line ends of a Codex, Grok or goose file stay.
- **A file that changes during `install`**, as `~/.claude.json` does under a running Claude Code session, is merged again, up to three times. Then `install` reports it failed.

### Claude Code

`install` also writes `.claude/settings.json` in the project, or `~/.claude/settings.json` with `--global`, so you see a run's progress without the model reporting it:

**A PostToolUse hook** runs `looprail hook post-tool-use`.

- Its matcher is `mcp__looprail__(start_looprail|get_looprail_status|provide_looprail_input)`.
- After each of those calls it shows the run's state and one line per step: status, name, elapsed time, model.
- When the call named no run, it shows a line per active run.
- It is merged into `hooks.PostToolUse` beside your own hooks. Every other key stays.

**A status line**, `{"type": "command", "command": "looprail statusline"}`, shows the active runs under the prompt.

- One run: `⚙ single-ticket 3/9 · review (claude-agent-acp sonnet) 2m10s · 160.0k tok · +1231 -123, 42 files read`.
- Several: `⚙ 2 runs: single-ticket 3/9, docs-sync 1/3`.
- None active: nothing.
- It is set only when the file sets none. In a project, `~/.claude/settings.json` must also set none, or looprail's own, because the project's line would hide your global one.

Both run the same `looprail` as the MCP registration: the bare name in a project, the installed binary's path with `--global`.

If you already have a status line, `install` leaves it alone and prints a note. To show both, have your script pass its stdin to `looprail statusline` too:

```sh
#!/bin/sh
input=$(cat)
mine=$(printf '%s' "$input" | ~/.claude/my-statusline.sh)
runs=$(printf '%s' "$input" | looprail statusline)
echo "$mine${runs:+  $runs}"
```

`looprail statusline` and `looprail hook post-tool-use` read Claude Code's JSON on stdin and the run folders, and never call the MCP server. The hook prints `{"systemMessage": ...}`. On any error they print nothing and exit 0, so they never break Claude Code's prompt or a tool call.

### pi

- **Finding pi.** `install` writes for pi only when it finds `pi` on `PATH` or its agent folder (`$PI_CODING_AGENT_DIR` or `~/.pi/agent/`). Otherwise it says `pi not found, skipped` (the `skipped` list in `--json`).
- **Exposure.** pi's entry gets `"exposure": "direct"`, so the model sees the tools without codemode. An entry that already sets an exposure keeps it.
- `install` also writes the looprail pi extension into `.pi/extensions/looprail/` (project) or `<agent-dir>/extensions/looprail/` (global).
- Its source is `looprail/internal/install/pi/`.
- To load it from a checkout, run `pi -e looprail/internal/install/pi`.

In pi, the extension:

- registers the `looprail mcp` server for the session, unless an `mcp.json` entry of that name exists
- shows active runs and their steps above the editor, in at most 16 lines, and counts them in the footer, as in `lr: 1 running · 1 needs input`
- follows the runs the looprail tools report, and unfinished runs in the runs folder (`LOOPRAIL_RUN_DIR`, by default `.tmp/agents/looprail/runs`) that changed in the last 15 minutes
- draws `start_looprail`, `resume_looprail` and `get_looprail_status` calls as step tables, and `cancel_looprail` and `provide_looprail_input` as one line each
- tells the model when a run it started or resumed in this session ends, so it need not long-poll `get_looprail_status`
- tells you and the model when a run asks a question. The model asks you in the chat, then answers with `provide_looprail_input`

| Command                      | What it does                                                                                             |
| ---------------------------- | -------------------------------------------------------------------------------------------------------- |
| `/looprail`                  | Lists the project's runs (`looprail runs --json`), to pick one and act on it.                            |
| `/looprail start [looprail]` | Picks a looprail and asks for its inputs.                                                                |
| `/looprail answer [run]`     | Opens a dialog to answer a question. No dialog opens by itself.                                          |
| `/looprail resume <run>`     | Resumes a run.                                                                                           |
| `/looprail cancel <run>`     | Cancels a run.                                                                                           |
| `/looprail details <run>`    | Opens the step table and the end of the running step's log: its `stderr`, `result` and `output` records. |

- A pi command can't call an MCP tool. So `/looprail start`, `resume`, `cancel` and the answer dialog ask the model to make the call.
- The MCP server is pi's child process. When pi exits, the server stops its runs.
- Each run keeps its checkpoint, its record of what finished. `/looprail resume <run>` in a new pi session continues it.
- The server's tools are in the [MCP reference](../looprail/MCP.md).
- After upgrading looprail, run `looprail install` again: the pi extension reads the [logs](run-folder.md#the-logs) in their new layout.

## Upgrading from `[[run]]` blocks

A `[[run]]` block is now a step of kind `looprail`. A file that still has `[[run]]` fails to load with `unknown field`. There is no fallback, so convert each block:

| `[[run]]` block                        | Looprail step                                                                         |
| -------------------------------------- | ------------------------------------------------------------------------------------- |
| `[[run]]`                              | `[[step.<name>]]` with `kind = "looprail"`                                            |
| `name = "<name>"`                      | the `<name>` in `[[step.<name>]]`                                                     |
| no `name` (`run`, `run-1`, `run-2`, …) | pick a name, and use it in every `needs` and `steps.` reference that used the old one |
|                                        | `description`, required as on every step                                              |
| `looprail`, `needs`, `for_each`        | unchanged                                                                             |
| `[[run.override]]`                     | `[[step.<name>.override]]`, after its step                                            |

Before:

```toml
[[run]]
name = "code"
looprail = ".agents/looprails/code.toml"
needs = ["ticket"]
for_each = "{{ steps.ticket.outputs.items }}"

[[run.override]]
match = { type = "bug" }
agent = { command = ["claude-agent-acp"], model = "sonnet" }
```

After:

```toml
[[step.code]]
kind = "looprail"
description = "Builds the change in the worktree."
looprail = ".agents/looprails/code.toml"
needs = ["ticket"]
for_each = "{{ steps.ticket.outputs.items }}"

[[step.code.override]]
match = { type = "bug" }
agent = { command = ["claude-agent-acp"], model = "sonnet" }
```

- A looprail step's own steps keep their names, `<name>/<step>` or `<name>[<item>]/<step>`.
- `looprail doctor` names an override `step.<name>.override[<i>]`, not `run[<i>].override[<i>]`.
- A looprail step sets no `when`, `cwd`, `failover`, `on_fail`, `max_loops` or `max_retries`, as a `[[run]]` block couldn't.
- Put the step where it falls in the pipeline: with every node under `step`, the file's tables stay in order.

## Upgrading to `[metadata]`

The root `name` and `description` moved into a `[metadata]` table, next to a required `spec_version`. [Migrating to 0.1.0](spec/migrations/0.1.0.md) has the steps.
