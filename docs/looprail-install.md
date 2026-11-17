# Installing looprail

<img src="../assets/looprails.jpg" alt="nBot Looprails" width="160" align="right">

looprail runs looprail files, from a terminal, a browser (`looprail run --web`) or over MCP. Its commands are in the [README](../README.md), and with the file format, the MCP tools and the stdio protocol, as one page you can send, [looprail.html](looprail.html). nbot installs this binary into the containers it starts; installing nbot itself is in the nbot repo's `docs/nbot-install.md`.

The binary stands alone: a machine that only runs looprails needs no systemd-nspawn, btrfs or Slack. A container that nbot starts already has `looprail` on its `PATH`, so there is nothing to install there.

## Get the binary

| How     | Command                                                                                                                             |
| ------- | ----------------------------------------------------------------------------------------------------------------------------------- |
| Nix     | `nix build .#looprail`, or `nix run .#looprail -- version`, from a checkout. Static, for x86_64-linux, aarch64-linux, aarch64-darwin. |
| Release | Each GitHub release carries `looprail-linux-amd64`, `looprail-linux-arm64`, `looprail-darwin-arm64` and `SHA256SUMS`.                  |
| Go      | `go build ./cmd/looprail` from `looprail/`.                                                                                         |

Put it on `PATH`, with the harnesses your looprails name (the built-in `claude`, `codex`, `grok`, `goose`, `pi`, or ones the file adds under `[harnesses]`) and whatever their shell steps run. CI builds x86_64-linux; the other two are the release assets.

## Check it

```
looprail version   # YYYY.MM.DD-HHMMSS-<short commit>
looprail doctor    # which of claude, codex, grok, goose and pi are installed, and the models they offer
looprail spec      # the index of the looprail file format; looprail spec <page> for one page
```

## Let an agent run looprails

```
looprail install            # this project
looprail install --global   # your home directory
```

`install` registers the MCP server and writes the `looprail` skill for each harness below, then you restart the harness session. For Claude Code it also adds a progress hook and a status line to its settings file ([below](#claude-code)). It merges into the files that exist, so other servers stay, and a file that already holds the registration is not written. `--dir path` installs into another project, and `--json` prints what was written.

| Harness     | Project config       | Global config                 | Skills folder     |
| ----------- | -------------------- | ----------------------------- | ----------------- |
| Claude Code | `.mcp.json`          | `~/.claude.json`              | `.claude/skills/` |
| Codex       | `.codex/config.toml` | `$CODEX_HOME/config.toml`     | `.agents/skills/` |
| Grok        | `.grok/config.toml`  | `$GROK_HOME/config.toml`      | `.claude/skills/` |
| goose       | none                 | `~/.config/goose/config.yaml` | `.agents/skills/` |
| pi          | `.pi/mcp.json`       | `<agent-dir>/mcp.json`        | `.agents/skills/` |

`$CODEX_HOME` is `~/.codex` and `$GROK_HOME` is `~/.grok` when they are not set, and pi's `<agent-dir>` is `$PI_CODING_AGENT_DIR`, or `~/.pi/agent` when that is not set: the same folders Codex, Grok and pi read. Grok's entry is a `[mcp_servers.looprail]` table, as Codex's is, and Grok reads its skills from `.claude/skills/`.

`install` writes for Grok only when it finds it: `grok` on `PATH`, or its folder (`$GROK_HOME` or `~/.grok/`). Otherwise it writes nothing for Grok and says `Grok not found, skipped` (the `skipped` list in `--json`). pi is found the same way ([below](#pi)).

- **Project scope** runs `looprail` from `PATH`, so start the harness from the project root. Run from the home directory, a project config that is also the global one (Codex's `~/.codex/config.toml`, Grok's `~/.grok/config.toml`) is left to `install --global`, and `install` says so.
- **Global scope** runs the binary you installed with. Run `install --global` again after you move or upgrade it.
- **What stays**: the other servers, keys and comments, goose's `enabled` and `timeout` on an existing `looprail` entry (a new entry gets `true` and `300`), and the CRLF line ends of a Codex, Grok or goose file. A file that changes while `install` writes it, as `~/.claude.json` does under a running Claude Code session, is read and merged again, up to three times, before `install` reports it failed. Files are replaced with a rename, never written in place.

### Claude Code

For Claude Code, `install` also writes the settings file, `.claude/settings.json` in the project or `~/.claude/settings.json` with `--global`, so you see the runs' progress without the model reporting it:

- a PostToolUse hook for the matcher `mcp__looprail__(start_looprail|get_looprail_status|provide_looprail_input)` that runs `looprail hook post-tool-use`. After each of those calls it shows the run's state and one line per step (status, name, elapsed time, model), or a line per active run when the call named none.
- a status line, `{"type": "command", "command": "looprail statusline"}`, that shows the project's active runs under the prompt, as in `⚙ single-ticket 3/9 · review (claude-agent-acp sonnet) 2m10s · 160.0k tok`, or `⚙ 2 runs: single-ticket 3/9, docs-sync 1/3`, and nothing when none is active.

Both run the same `looprail` the MCP registration runs: the bare name in a project, the installed binary's path with `--global`. The hook is merged into `hooks.PostToolUse` next to your other hooks, and a hook an earlier install added is brought up to date rather than added twice. When you put that hook in a group of your own hooks under another matcher, it moves to a group of its own and yours keeps its matcher. Every other key stays. The status line is set only when the file sets none and, in a project, when `~/.claude/settings.json` sets none either or sets looprail's own, because the project's line would hide your global one. When you already have a status line, `install` leaves it alone and prints a note: to keep yours and add the runs, have your script pass the JSON it reads on stdin to `looprail statusline` too, and print its line after yours:

```sh
#!/bin/sh
input=$(cat)
mine=$(printf '%s' "$input" | ~/.claude/my-statusline.sh)
runs=$(printf '%s' "$input" | looprail statusline)
echo "$mine${runs:+  $runs}"
```

`looprail statusline` and `looprail hook post-tool-use` read only the run folders, never call the MCP server, and print nothing and exit 0 on any error, so they never break Claude Code's prompt or a tool call.

### pi

`install` writes for pi only when it finds it: `pi` on `PATH`, or its agent folder (`$PI_CODING_AGENT_DIR` or `~/.pi/agent/`). Otherwise it writes nothing for pi and says `pi not found, skipped` (the `skipped` list in `--json`). pi's entry gets `"exposure": "direct"`, so the model sees the tools without codemode, unless the entry already sets an exposure.

It also writes the looprail pi extension, a pi package embedded in the binary, into `.pi/extensions/looprail/` (project) or `<agent-dir>/extensions/looprail/` (global). A file that already matches is not written, so a second `install` changes nothing. Its source is `looprail/internal/install/pi/` in this repo: load it from a checkout with `pi -e looprail/internal/install/pi`. In pi it:

- registers the `looprail mcp` server for the session, unless an `mcp.json` entry of that name exists, which wins
- shows each active run above the editor: its id, state, elapsed time and tokens, and each step with its status, model, elapsed time, tokens and one line of output. A finished run collapses to one line after a minute. A long run folds its finished steps into one line, and the widget keeps to 16 lines. The footer counts the runs, as in `lr: 1 running · 1 needs input`. It follows the runs the looprail tools report and the unfinished runs in the runs folder (`LOOPRAIL_RUN_DIR`, by default `.tmp/agents/looprail/runs`) that changed in the last 15 minutes, by watching each run's `state.json` and `events.jsonl`
- draws the `start_looprail`, `resume_looprail` and `get_looprail_status` calls as step tables (expand a call for each step's input, output and error), and `cancel_looprail` and `provide_looprail_input` as one line each
- sends the model a message when a run it started or resumed in this session passes, fails or is cancelled, and tells it that it doesn't need to long-poll `get_looprail_status`: it puts that in place of the server's advice to poll after a start. Runs another session or a terminal owns get a notice only
- when a run asks a question, says so in a notice and tells the model, which asks you in the chat. `/looprail answer [run]` opens a dialog for the answer instead, which the model passes on with `provide_looprail_input`. No dialog opens by itself, so keys you are typing never become an answer
- adds `/looprail`: with no arguments it lists the project's runs in both places (`looprail runs --json`), and picking one offers Details, Resume or Cancel, or Answer for a run that waits. `/looprail start [looprail]` picks a looprail and asks for its inputs, `/looprail answer [run]` answers a question, `/looprail resume <run>` and `/looprail cancel <run>` act on one run, and `/looprail details <run>` opens the step table with the end of the running step's `harness.log`. Tab completes the subcommands, the runs and the looprails

A pi command can't call an MCP tool, so `/looprail start`, `resume`, `cancel` and the answer dialog ask the model to make the call. The run stays with the MCP server pi started.

The MCP server is pi's child, so when pi exits, the server stops its runs. Each keeps its checkpoint, and `/looprail resume <run>` in a new pi session continues it.

The tools the server offers are in the [MCP reference](../looprail/MCP.md).

## Upgrading from nbot-wf

looprail was called nbot-wf, and looprails were called workflows. Until the next release, the old names still work, and each one says it is deprecated:

- A project's `.nbot-wf/` folder moves to `.looprail/` the first time looprail looks for runs there, and a link takes its place, with a warning on stderr, so the runs started before the upgrade are still listed, shown and resumed, and an nbot-wf that is still running writes where looprail reads. The moved folder gets a `.gitignore` of its own, since one that names `.nbot-wf` no longer covers it.
- Looprail files in `.agents/workflows/` are found when the folder has no `.agents/looprails/`, with a warning on stderr the first time.
- looprail reads `NBOT_WF_MODELS`, `NBOT_WF_MCP_SERVERS` and `NBOT_WF_KILL_AFTER` when the `NBOT_LR_` variable is unset, with a warning on stderr the first time, and sets `NBOT_WF_OUTPUTS` and `NBOT_WF_RUN_DIR` for a step next to the new ones.
- The MCP server answers the old tool names (`start_workflow`, `get_workflow_status` and the rest) and the resources `nbot://workflows/spec` and `nbot://workflows/guide`, each described as deprecated. A file's own tool is now `looprail_<name>`.

`looprail install` registers the server as `looprail`, and leaves an `nbot-wf` registration from an earlier install in place: remove that one by hand, or the harness starts both servers.

## Upgrading from `[[run]]` blocks

A `[[run]]` block is now a step of kind `looprail`. A file that still has `[[run]]` fails to load with `unknown field`. There is no fallback, so convert each block:

| `[[run]]` block | Looprail step |
|---|---|
| `[[run]]` | `[[step.<name>]]` with `kind = "looprail"` |
| `name = "<name>"` | the `<name>` in `[[step.<name>]]` |
| no `name` (`run`, `run-1`, `run-2`, …) | pick a name, and use it in every `needs` and `steps.` reference that used the old one |
| | `description`, required as on every step |
| `looprail`, `needs`, `for_each` | unchanged |
| `workflow = "…"` | `looprail = "…"` |
| `[[run.override]]` | `[[step.<name>.override]]`, after its step |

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
