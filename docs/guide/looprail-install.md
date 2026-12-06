# Installing looprail

<img src="../../assets/looprails.svg" alt="Looprail" width="160" align="right">

This page covers getting the `looprail` binary and wiring it into a [harness](glossary.md#harness) so an agent can run looprails. Its commands are in [Command line](../reference/cli/README.md).

The binary stands alone: a machine that only runs looprails needs no systemd-nspawn, btrfs or Slack.

## Get the binary

CI builds x86_64-linux. The other two platforms are the release assets.

### Latest release

Install Looprail in `~/.local/bin` on Linux or Apple silicon macOS. The installer verifies the download. Add that directory to your `PATH` to run `looprail` by name.

```sh
curl -fsSL https://looprails.skyg.ca/install.sh | sh
```

Or download Looprail for your platform from the latest GitHub release. Every release is on the [releases page](https://github.com/SkyG-Org/LoopRail/releases).

| System       | Binary                                                                                              |
| ------------ | --------------------------------------------------------------------------------------------------- |
| Linux x86_64 | [looprail](https://github.com/SkyG-Org/LoopRail/releases/latest/download/looprail-linux-amd64)         |
| Linux arm64  | [looprail](https://github.com/SkyG-Org/LoopRail/releases/latest/download/looprail-linux-arm64)         |
| macOS arm64  | [looprail-darwin](https://github.com/SkyG-Org/LoopRail/releases/latest/download/looprail-darwin-arm64) |
| Checksums    | [SHA256SUMS](https://github.com/SkyG-Org/LoopRail/releases/latest/download/SHA256SUMS)                 |

Check the download with `sha256sum -c --ignore-missing SHA256SUMS`, then `chmod +x` it.

Put it on `PATH`, with whatever your shell steps run and [the harnesses your looprails name](agent-setup.md).

### Stable releases

A stable build is one a release published. Its version, such as `2026.12.2+e67c989`, is the commit's date and short commit. Every other build, such as one from `nix build` or `nix develop`, has `-dev` after the date, as `2026.12.2-dev+e67c989`. Both are semver, and a `-dev` build sorts below the release of its date.

- There is at most one stable release a day. Its GitHub release, `Looprails <YYYY.M.D>`, is marked latest, and its binaries and `SHA256SUMS` are the ones above.
- To update, install again once a newer release is out. `looprail version` names the build you run, and [the update check](#knowing-a-newer-release-is-out) says when one is out.

### Knowing a newer release is out

A stable build asks GitHub for the latest release and says when it is older. `looprail version --check` asks at once and exits 0 for a current build or one that is not a release, 1 for an older build, and 2 when it could not ask.

The other commands only read what an earlier check found, so the first run after a release may say nothing. Each notice names both versions, the release's page and `curl -fsSL https://looprails.skyg.ca/install.sh | sh`, "or however you installed it". There is no command that updates looprail itself.

| Where | What it shows |
| ----- | ------------- |
| `run` in the terminal UI, `doctor` and `install` | One line on stderr, at most once a day, only when stderr is a terminal. Never with `--std`, `--json` or under `mcp`. |
| [`doctor`](../reference/cli/doctor.md) | A line in its report for an older build, and none for a current one. `--json` adds `latest` and `outdated`, left out when no check has answered. |
| The terminal UI and the [live page](running.md#in-a-browser) | "update available" beside the version. A page `render` writes never has it. |
| `looprail mcp` | One line in the `update` field of the first `start_looprail` or `get_looprail_status` answer after the session's install check finishes. |

How the check asks:

- `run` at a terminal or with `--web`, `doctor`, `install` and `mcp` start it, and every `start_looprail` and `get_looprail_status` answer again once the answer is stale. `hook`, `statusline`, `run --std`, the tool servers and the runner never do.
- It sends one GET to `https://github.com/SkyG-Org/LoopRail/releases/latest` and reads the tag the redirect names. It sends a generic User-Agent and nothing else: no install ID, version or path.
- It waits 2 seconds at most and in the background. It never slows a command, changes its exit code or prints its failures.
- The answer is kept in `~/.looprail/update/latest.json` for a day, or an hour after a failure or a timeout. A file it cannot read counts as no answer, and with a home it cannot write to it asks nothing.
- A quick command such as `install` can end before the answer comes. That is no failure: the next command a minute or more later asks again, so the answer still comes to someone who runs only quick commands.
- `LOOPRAIL_UPDATE_CHECK=off` (or `0` or `false`), `DO_NOT_TRACK=1` (or `true`) or `update.check = false` in your [config file](configuration.md) turns the background check off, and so do a build that is not a release and no home folder. `LOOPRAIL_UPDATE_CHECK=on` outranks the file, and `DO_NOT_TRACK` outranks both. `version --check` still asks.
- `LOOPRAIL_UPDATE_URL` replaces the address it asks.

## Check it

```
looprail version   # YYYY.M.D+<short commit> (spec <spec version>), or YYYY.M.D-dev+<short commit> for a build that is not a release
looprail version --check   # also asks GitHub whether a newer release is out
looprail doctor    # which of claude, codex, grok, goose and pi are installed, and the models they offer
looprail spec      # the index of the looprail file format; looprail spec <page> for one page
```

## Let an agent run looprails

```
looprail install            # this project
looprail install --global   # your home directory
```

`install`:

- registers the [MCP](glossary.md#mcp) server.
- writes the `looprail` skill for each harness below.
- for Claude Code, also adds a progress hook and a status line ([below](#claude-code)).
- records an anonymous `install` event, and prints the [telemetry notice](../reference/telemetry.md#the-first-run-notice) on stderr every time, unless `--json` is set.

Restart the harness session afterwards. `--dir path` installs into another project, and `--json` prints what was written.

| Harness     | Project config       | Global config                 | Skills folder                                |
| ----------- | -------------------- | ----------------------------- | -------------------------------------------- |
| Claude Code | `.mcp.json`          | `~/.claude.json`              | `.claude/skills/`                            |
| Codex       | `.codex/config.toml` | `$CODEX_HOME/config.toml`     | `.agents/skills/`                            |
| Grok        | `.grok/config.toml`  | `$GROK_HOME/config.toml`      | `.grok/skills/`, global `$GROK_HOME/skills/` |
| goose       | none                 | `~/.config/goose/config.yaml` | `.agents/skills/`                            |
| pi          | `.pi/mcp.json`       | `<agent-dir>/mcp.json`        | `.agents/skills/`                            |

- **Defaults.** `$CODEX_HOME` is `~/.codex` and `$GROK_HOME` is `~/.grok` when unset. pi's `<agent-dir>` is `$PI_CODING_AGENT_DIR`, or `~/.pi/agent`.
- **Grok's entry** is a `[mcp_servers.looprail]` table, as Codex's is. In Grok, a project `.grok/config.toml` wins over `~/.grok/config.toml`.
- **Grok's skill** goes in Grok's own skills folder, so it does not rely on Grok reading `.claude/skills/` through its Claude compatibility switch. Grok's user guide (`07-mcp-servers.md` and `08-skills.md`) is where these paths were checked.
- **Finding Grok.** `install` writes for Grok only when it finds `grok` on `PATH` or its folder (`$GROK_HOME` or `~/.grok/`). Otherwise it says `Grok not found, skipped` (the `skipped` list in `--json`). pi is found the same way ([below](#pi)).
- **Project scope** runs `looprail` from `PATH`, so start the harness from the project root.
- **From your home directory,** a project config can also be the global one: Codex's `~/.codex/config.toml`, Grok's `~/.grok/config.toml`. `install` leaves it to `install --global`, and says so.
- **Global scope** runs the binary you installed with. Run `install --global` again after you move or upgrade it.
- **Existing files** are merged. Other servers, keys and comments stay.
- goose's `enabled` and `timeout` stay on an existing `looprail` entry. A new entry gets `true` and `300`.
- The CRLF line ends of a Codex, Grok or goose file stay.
- **A file that changes during `install`**, as `~/.claude.json` does under a running Claude Code session, is merged again, up to three times. Then `install` reports it failed.

### Keeping the install current

A newer looprail can write a different skill, extension, hook or registration. Each looprail build, release, `-dev` or `dev`, checks the install against what it writes.

- **Markers.** Every file `install` writes carries a `looprail-install: sha256:...` comment with the checksum of what it wrote. JSON holds no comments, so `~/.looprail/install/manifest.json` lists each JSON file's path with the checksum of looprail's entry. It does the same for a Codex or Grok entry written as an inline table or dotted keys, which `install` keeps in that form.
- **Outdated.** An install is outdated when a file differs from what this build writes, is missing, or has no marker. `install --check` says why: another build wrote it, it was changed by hand, or it has no marker.
- **Installed.** Only an install counts: a harness config that registers looprail, or files the manifest lists. A stray marked file alone is not an install. A project that is your home directory is checked as the global install.
- **Removed files.** A skill or extension file that this build no longer writes is deleted by `install` when it carries the marker, or when it is a JSON file the manifest lists. That covers files in the skill's or the extension's `looprail` folder, and files an older build wrote in a folder this build no longer uses. A file without the marker is never touched, nor are the files of a harness `install` does not find. A config file this build no longer writes is never deleted, as your settings share it: `install` names it so you can remove its `looprail` entry, and drops it from the manifest.
- **The manifest.** When `install` cannot write `~/.looprail/install/manifest.json`, it reports that file failed, as the JSON files then still count as outdated.
- **Your edits.** The checksum covers only looprail's part of a config: the command and its arguments, goose's fixed keys, and the hook and status line in `settings.json`. Your other keys, and goose's `enabled` and `timeout`, are yours.

Every looprail command checks the project it runs in and your home, at most once a day for each, whether the install is current or not. An outdated install gets one line on stderr:

```
looprail: the looprail install in /work/app is outdated: 3 files differ from what this looprail writes. Run looprail install to update it, or looprail install --auto-update on to have looprail keep it updated.
```

- The line shows only at a terminal, never with `--json` or `--std`, and never changes an exit code. `statusline`, `hook`, `install` and the tool servers never print it.
- `doctor` shows an `install` line, which never fails it. Under `mcp` the check starts with the session and names an outdated install every session, while a current install is checked at most once a day. Its line goes in the `update` field of the first `start_looprail` or `get_looprail_status` answer after it finishes, and no answer waits for it.
- `looprail install --check [--global] [--json]` lists the outdated files and the files to remove, names a config an older build wrote that this one no longer writes, and exits 1 when the install is outdated.
- `looprail install --auto-update on` updates every outdated install at once. From then on a command that would print the line updates the install instead, and says `Updated the looprail install in ...`. A file it cannot write is reported once a day, under `mcp` too, and the update is tried again a day later.
- `--auto-update off`, the default, writes nothing outside `install`. The setting is in `~/.looprail/install/config.json`.
- `LOOPRAIL_UPDATE_CHECK=off` or `DO_NOT_TRACK=1` turns the check off. It reads and hashes files only, and asks no network.

With auto-update on, a command rewrites the committed install files of the project it runs in. Two binaries, or a `-dev` build in a worktree, each register their own path, so they flip a global install between them. A harness installed after `install`, or a lost `~/.looprail`, makes the install count as outdated until the next update.

### Claude Code

`install` also writes `.claude/settings.json` in the project, or `~/.claude/settings.json` with `--global`, so you see a run's progress without the model reporting it:

**A PostToolUse hook** runs `looprail hook post-tool-use`.

- Its matcher is `mcp__looprail__(start_looprail|resume_looprail|cancel_looprail|get_looprail_status|provide_looprail_input|looprail_.+)`: the status tools and each looprail's own tool.
- After each of those calls it shows the run's state and one line per step: status, name, elapsed time, model. It finds the run in the call's `run_id`, or in the answer's `looprail-run:` line.
- When the call named no run, it shows a line per active run.
- It is merged into `hooks.PostToolUse` beside your own hooks. Every other key stays.

**A status line**, `{"type": "command", "command": "looprail statusline"}`, shows the active runs under the prompt.

- One run: `⚙ change 3/9 · review (claude-agent-acp sonnet) 2m10s · 160.0k tok · +1231 -123, 42 files read`.
- Several: `⚙ 2 runs: change 3/9, publish 1/3`.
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
- runs once when both a project and a global install are loaded: the other copy steps aside
- shows active runs and their steps above the editor, in at most 16 lines, and counts them in the footer, as in `lr: 1 running · 1 needs input`
- follows the runs the looprail tools report, and unfinished runs in the runs folder (`LOOPRAIL_RUN_DIR`, by default `.tmp/agents/looprail/runs`) that changed in the last 15 minutes, or that wait for an answer, however old the question, while the looprail process named in their `run.lock` lives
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
- The server's tools are in the [MCP reference](../reference/mcp/README.md).
