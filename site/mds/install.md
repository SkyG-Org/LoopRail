Get the `looprail` binary, check it, then let your agents run looprails. The binary stands alone: a machine that only runs looprails needs it, what its shell steps run and the harnesses its looprails name.

### Get the binary

On Linux or Apple silicon macOS, the installer puts `looprail` in `~/.local/bin` and verifies the download. Add that folder to your `PATH`.

```sh
curl -fsSL https://looprails.skyg.ca/install.sh | sh
```

Or download it from the latest GitHub release. Every release is on the [releases page](https://github.com/SkyG-Org/LoopRail/releases).

| System | Binary |
| ------ | ------ |
| Linux x86_64 | [looprail-linux-amd64](https://github.com/SkyG-Org/LoopRail/releases/latest/download/looprail-linux-amd64) |
| Linux arm64 | [looprail-linux-arm64](https://github.com/SkyG-Org/LoopRail/releases/latest/download/looprail-linux-arm64) |
| macOS arm64 | [looprail-darwin-arm64](https://github.com/SkyG-Org/LoopRail/releases/latest/download/looprail-darwin-arm64) |
| Checksums | [SHA256SUMS](https://github.com/SkyG-Org/LoopRail/releases/latest/download/SHA256SUMS) |

Check the download with `sha256sum -c --ignore-missing SHA256SUMS`, then `chmod +x` it and put it on `PATH` as `looprail`.

### Check the install

```sh
looprail version           # the build you run, such as 2026.12.2+e67c989
looprail version --check   # also asks GitHub whether a newer release is out
looprail doctor            # the harnesses installed, and the models they offer
looprail spec              # the looprail file format; looprail spec <page> for one page
```

### Let an agent run looprails

```sh
looprail install            # this project
looprail install --global   # your home folder
```

`install` registers looprail's [MCP](../guide/#glossary-mcp) server and writes the `looprail` skill for each harness below. In a project it also offers to [set up your editor](#set-up-your-editor). Restart the harness session afterwards.

- `--project <path>` installs into another project, and `--json` prints what was written.
- A project install runs `looprail` from `PATH`, so start the harness from the project's root. A global install runs the binary you installed with, so run it again after you move or upgrade that binary.
- Existing files are merged: other servers, keys and comments stay.
- `install` records an anonymous `install` event, and prints the telemetry notice on stderr.

[`looprail install`](../guide/#command-install-details) in the spec says how `install` marks each file it writes, and when it removes one.

#### Claude Code

- The server goes in `.mcp.json`, or `~/.claude.json` with `--global`, and the skill in `.claude/skills/`.
- `.claude/settings.json`, or `~/.claude/settings.json`, gets a hook that shows a run's steps after each looprail tool call.
- It also gets a status line, `looprail statusline`, that shows the active runs under the prompt, unless you already set one.
- [Claude](../guide/#agent-setup-claude) in the spec says what the `claude` provider starts, and [Pick a harness](#harness) how to install it.

#### Codex

- The server goes in `.codex/config.toml`, or `$CODEX_HOME/config.toml` with `--global`, and the skill in `.agents/skills/`. `$CODEX_HOME` is `~/.codex` when unset.
- [Codex](../guide/#agent-setup-codex) in the spec sets up the harness.

#### Grok

- `install` writes for Grok only when it finds `grok` on `PATH`, or `$GROK_HOME` or `~/.grok/`. Otherwise it says `Grok not found, skipped`.
- The server goes in `.grok/config.toml`, or `$GROK_HOME/config.toml` with `--global`, and the skill in `.grok/skills/`. `$GROK_HOME` is `~/.grok` when unset.
- [Grok](../guide/#agent-setup-grok) in the spec sets up the harness.

#### goose

- goose reads no project config, so only `install --global` registers the server, in `~/.config/goose/config.yaml`. The skill goes in `.agents/skills/`.
- A new entry gets `enabled: true` and `timeout: 300`. An existing entry keeps its own.
- [goose](../guide/#agent-setup-goose) in the spec sets up the harness.

### Set up your editor

In a project at a terminal, `looprail install` asks whether to set up `tombi.toml`. Yes adds a `[[schemas]]` entry that gives the project's looprail files the JSON Schema. Most IDEs then give tab completion, field descriptions on hover and checks as you type.

- `--tombi=yes` or `--tombi=no` answers without asking, for scripts and CI. With neither, with no terminal or with `--json`, `install` asks nothing.
- An existing `tombi.toml` keeps its other keys and comments. Once you say yes, each later `install` keeps the entry current, and `--check` reports it.
- A global install neither asks nor writes it.
- [The JSON Schema](../guide/#format-the-json-schema) in the spec says how to add the entry by hand, and that tombi is the preferred formatter and linter for looprail files.

### Keep it current

- A stable release comes at most once a day, and its GitHub release is marked latest. Its version, such as `2026.12.2+e67c989`, is the commit's date and short commit.
- A stable build asks GitHub for the latest release at most once a day, in the background, and says when it is older. `LOOPRAIL_UPDATE_CHECK=off` or `DO_NOT_TRACK=1` turns that off.
- To update, run the installer again. There is no command that updates looprail itself.
- A newer looprail can write a different skill or registration. `looprail install --check` says whether the install is current, and `looprail install --auto-update on` keeps it so.

[`looprail version`](../guide/#command-version-details) in the spec covers when the update check asks GitHub, and [`looprail install`](../guide/#command-install-details) how `install` keeps its files current.
