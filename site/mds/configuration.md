# Configuration

This page covers your own looprail settings: the one file that keeps them, `~/.looprail/config.toml`, which source wins for each setting, the feature flags, who may read and write the file, the `looprail config` command that reads and changes it, and the move of the older settings files into it. It also covers shell completion, how every command behaves, and the old names of renamed commands. A looprail file's own `[limits]` are no part of it; they are in [Run control](run-control.md).

## The file

The file is `~/.looprail/config.toml`, under the same home every other looprail file uses. `XDG_CONFIG_HOME` is not read, and there is no file per project. Every key is optional, and a file with none behaves as no file.

```toml
# ~/.looprail/config.toml, mode 0600
[notify]
events = "needs-input,error,done,-done.passed"

[web]
first_page = "expert"           # default: "simple"
theme_mode = "dark"             # default: "auto"

[global_limits]
agent = 2

[features]
# <name> = true                # a feature flag; every one is off by default
```

- [Every setting](#every-setting) lists the keys with their defaults. [Watch and answer a run](../docs/#watch) sets `notify.command`, and [Control how much runs at once](../docs/#parallel) the kind limits.
- An unknown table or key, or a value of the wrong type, is an error that names the file, the line and the column, with the nearest key when one is close, such as `did you mean notify.events?`.
- `notify.events` is one comma-separated string, read as `run --notify` reads it, as [Notifications](notifications.md#turning-them-off-or-picking-the-events) says.
- `[global_limits]` takes the keys `agent`, `shell`, `mcp`, `api` and `script`, each a whole number of at least 1. Each caps the steps of its kind running at once across every run of your home, as [Limits across runs](run-control.md#limits-across-runs) says.
- `run.dir` may start with `~` for your home. A relative folder is read against the working directory, as `LOOPRAIL_RUN_DIR` is.
- `web.first_page` is the page `run --web` and `runs status --web` open first: exactly `simple`, the [Simple page](glossary.md#simple-page), or `expert`, the [Expert page](glossary.md#expert-page). Each page links to the other, as [The Simple and Expert pages](running.md#the-simple-and-expert-pages) says. Any other value, `Expert` too, is refused, in the file, in `config set` and in `LOOPRAIL_WEB_FIRST_PAGE`, with an error that names the two.
- If you ran `--web` before, you now land on the Simple page. `looprail config set web.first_page expert` keeps the Expert page first.
- `web.theme_mode`, `web.theme_style` and `web.color_vision` are the look of the run pages, which their [Theme dialog](looprail-page.md#the-views) sets as you pick. `theme_mode` takes `auto`, which follows the device, `light` or `dark`. `theme_style` takes `autumn`, `hearth`, `oat`, `ink-and-cream`, `clay`, `moss`, `plum`, `harbour`, `tidewater`, `kingfisher` or `letterpress`. `color_vision` takes `none`, `protanopia`, `deuteranopia` or `tritanopia`. Any other value is refused, with an error that names the ones it takes. The dialog unsets a key you set back to its default.
- `gen.*` are the settings of the [Gen view](progress-reports.md#when-the-operator-writes-one), used while `features.gen` is on, as [The Gen view](#the-gen-view) says.

## Every setting

| Key | Flag | Environment variable | Default |
| --- | ---- | -------------------- | ------- |
| `telemetry.enabled` | none | `LOOPRAIL_TELEMETRY=off`, `DO_NOT_TRACK=1` | `true` |
| `notify.enabled` | `--no-notify`, `--notify` | `LOOPRAIL_NOTIFY` | `true` |
| `notify.events` | `--notify` | `LOOPRAIL_NOTIFY` | `default` |
| `notify.detail` | none | none | `false` |
| `notify.command` | `--notify-command` | `LOOPRAIL_NOTIFY_COMMAND` | none |
| `update.check` | none | `LOOPRAIL_UPDATE_CHECK`, `DO_NOT_TRACK=1` | `true` |
| `run.dir` | none | `LOOPRAIL_RUN_DIR` | each project's own runs folder |
| `web.first_page` | none | `LOOPRAIL_WEB_FIRST_PAGE` | `simple` |
| `web.theme_mode` | none | none | `auto` |
| `web.theme_style` | none | none | `autumn` |
| `web.color_vision` | none | none | `none` |
| `gen.report_after_updates` | none | none | `5` |
| `gen.report_every_minutes` | none | none | `5` |
| `gen.max_reports` | none | none | `60` |
| `gen.redraw_every_minutes` | none | none | `3` |
| `gen.batch_seconds` | none | none | `2` |
| `gen.agent_report_minutes` | none | none | `2` |
| `gen.quiet_ok_minutes` | none | none | `5` |
| `global_limits.agent`, `.shell`, `.mcp`, `.api`, `.script` | `--kind-limit kind=N` on `run` and `mcp` | none | 30, 10 per CPU, 50, 50, 4 per CPU |
| `features.<name>`, one per [feature flag](#feature-flags) | none | `LOOPRAIL_FEATURE_<NAME>` | `false` |

The file never holds what a run talks to or where its data goes: the models, the MCP servers and the URLs. A [feature flag](#feature-flags) may turn on a feature of looprail itself, and nothing more. `LOOPRAIL_MODELS`, `LOOPRAIL_MCP_SERVERS`, `LOOPRAIL_TELEMETRY_URL`, `LOOPRAIL_UPDATE_URL` and every flag of one run stay in the environment and on the command line. Telemetry's ID, queue and notice, the update check's cache in `~/.looprail/update/` and the slots in `~/.looprail/slots/` are state, not settings, and stay where they are.

## The Gen view

The `gen.*` settings shape the [Gen view](simple-page.md#the-gen-view) and the operator's [report turns](progress-reports.md#when-the-operator-writes-one) while `features.gen` is on. A run reads them once, as it starts; the process that serves the page reads `batch_seconds`, `quiet_ok_minutes` and `redraw_every_minutes`.

| Key | What it does |
| --- | ------------ |
| `report_after_updates` | A report is due after this many updates since the last report turn started. |
| `report_every_minutes` | A report is due this many minutes after the last report turn started. |
| `agent_report_minutes` | A report is due when a live agent step wrote a thought or a message since the last report turn started, at most once this many minutes. |
| `quiet_ok_minutes` | A live agent step may stay quiet this long, 1 to 15 minutes, inside one tool call with no result or before its first record, before the page puts it in What asks you and a report is due. A report's `agent.quiet_ok` overrides it for that step. |
| `max_reports` | The most report turns a run takes, beside the one as it ends. A turn that ends with `unchanged` counts. |
| `redraw_every_minutes` | How long after a report changed the picture the next change is held. |
| `batch_seconds` | How many seconds, 1 to 10, the page collects the live steps' lines and counts before it sends them together. |

`0` turns a trigger, or the redraw limit, off; `quiet_ok_minutes` takes no `0`.

What the agent triggers can cost, by their rules and not measured: during a long agent step that writes every few seconds, `agent_report_minutes` makes a report due at most every 2 minutes, where the timer alone makes one every 5. Over a 40-minute agent step that is at most 20 report turns with it on and 8 with it off, each capped at 100,000 tokens. A turn ended with `unchanged` posts nothing. The quiet trigger adds a turn only as a call passes `quiet_ok` with no result and as it ends. `agent_report_minutes = 0` keeps the reports on the timer alone.

## Which source wins

For every setting, a flag wins over an environment variable, which wins over the file, which wins over the built-in default. An empty environment variable counts as unset. These exceptions hold:

- Telemetry is off when any source says off: a build that is not a release, `LOOPRAIL_TELEMETRY=off`, `DO_NOT_TRACK`, the file, or the collector turning off this version. Nothing turns it on over an off.
- `DO_NOT_TRACK=1` turns the update check off too, even over `LOOPRAIL_UPDATE_CHECK=on`.
- A test binary keeps telemetry and notifications off.
- `--kind-limit` merges over `[global_limits]` kind by kind: `--kind-limit agent=5` over `agent = 2` and `shell = 20` gives agent 5 and shell 20.

`looprail mcp` loads the same file when it starts, so the runs an agent starts get the same settings: the global caps from the server's start, and the notify settings read again for each run.

## Feature flags

A feature flag lets a new feature of looprail ship switched off, so you can turn it on before it is on for everyone. Every flag is off by default, and none has a default of its own: a feature that is on for everyone is no longer a flag.

```toml
[features]
<name> = true
```

- Each flag is a key `features.<name>` of the `[features]` table, `true` or `false`. `looprail config set features.<name> true` turns it on, and `config unset` turns it back off. `config list`, `get`, `edit` and completion show the flags with the other settings.
- `LOOPRAIL_FEATURE_<NAME>`, the name in upper case, outranks the file both ways: `LOOPRAIL_FEATURE_<NAME>=on` turns the flag on over a file that says `false`, and `off` turns it off over `true`. It takes the same words as every boolean setting, `on`, `off`, `true`, `false`, `1`, `0`, `yes` or `no`. An empty variable counts as unset, and any other value stops the commands that load settings with exit 2 and an error that names the variable.
- A name that is no flag is an error at its line and column, as any unknown key is, with the nearest flag when one is close.
- A flag is retired when its feature is now always on or was taken out. A file that still sets it loads: the key is ignored, and one warning on stderr says why and how to remove it, such as `features.<name> is no longer a flag (...); remove it with: looprail config unset features.<name>`. `config unset` removes it, `config set` refuses it with the same line, and `config list` no longer shows it.

The table lists every flag looprail knows, live or retired, and a test keeps it and looprail the same. Each flag's feature page names it too.

| Flag | Stage | What it turns on |
| ---- | ----- | ---------------- |
| `features.gen` | preview | The [Gen view](progress-reports.md): a run with an operator has a Gen view, a quiet page the operator's progress report composes, centred on the agent at work, as [The Gen view](simple-page.md#the-gen-view) says. Off, the operator takes no report turn, and the pages offer no Gen. |

A live flag's row gives its key, such as `features.<name>` in backticks, the stage `preview`, and what it turns on, with a link to its feature's page. When the flag is retired, its row stays, with the stage `retired` and what became of the feature in its last cell.

## Who may read and write it

The file is checked each time it is loaded or written. `~/.looprail/config.toml` and `~/.looprail` may be symbolic links, and the check applies to the file a link leads to. That file must be a regular file and one of:

- **yours alone**: owned by you, with no group or other permission bit (mode `0600` or `0400`);
- **managed and read-only**: owned by root and writable by nobody else, as a file in the nix store is (`0444`). looprail reads it and never writes it, and only such a file may be readable by other users.

The folder that holds the file must not be writable by group or other, unless root owns it. Anything else is an error, exit 2, never a warning and never a fall back to the defaults. It names the path, what is wrong and the fix:

```
looprail: ~/.looprail/config.toml has mode 0644, so other users can read it; fix it with: chmod 600 ~/.looprail/config.toml
```

- A file that does not parse is the same kind of error, with its line and column. Telemetry and notifications are then off, never on by default.
- The commands that load settings stop on it: `run`, `runs resume`, `mcp`, which fails at its start, `config`, `notify` and `telemetry`. `validate`, `spec`, `list` and `render` load no settings and are not affected. `looprail doctor` shows it on its `config` line.
- A write takes a lock on `~/.looprail/config.lock`, writes a temp file at mode `0600` in the folder of the file a link leads to, syncs it and renames it over that file, so the link stays. Two writes at once both land. A write never replaces a file that fails the check, and never makes the file in a folder that fails it.
- A managed file refuses every write, from `config set`, `unset` and `edit`, `telemetry on` or `off`, and `notify on` or `off`, with exit 2 and a line that says to change it where it is managed.

## looprail config

| Command | Does |
| ------- | ---- |
| `looprail config`, `config list [--json]` | Prints every setting by section, with its value and its source: `file`, `default`, `env NAME`, `flag`, `legacy <path>`, or `forced <switch>`, plus the file's own value when something outranks it, as `(source; the file has <value>)`. A pipe gets the same layout, colored only at a terminal. |
| `looprail config get <key> [--verbose] [--json]` | Prints the value alone, for scripts. `--verbose` adds its source, the file's value, its default, the order of its sources and what the setting does. |
| `looprail config set <key> <value>` | Checks the value as its flag does, and refuses an empty `notify.events` or `notify.command`: unset it for the default events or to take the command away. Changes only that key's line so comments and order stay, and prints the old and new value. Says when an environment variable outranks the file. |
| `looprail config unset <key>` | Removes the key, and prints the default now in force. |
| `looprail config path [--resolved]` | Prints the file, with the file a link leads to, and whether it is managed and read-only. |
| `looprail config edit [key]` | At a terminal, opens the settings at `key`: ↑/↓ move, Enter changes a value in place with its description and default shown, `u` unsets it, `/` filters, `e` opens the file in `$EDITOR`, `q` quits. On a managed file it only reads. |

- `--json` on `list` and `get` prints the file, whether it exists and is managed, and each setting with its `value`, `source`, the file's own value under `file`, and its `default`.
- An unknown key, a wrong value, or a setting only the environment sets, such as `LOOPRAIL_MODELS`, exits 2 and names what to use.
- `looprail telemetry on` or `off` and `looprail notify on` or `off` write the same file as `config set` does, and their `status` names it.
- [The command's page](../../docs/reference/cli/config.md) lists its flags and exit codes.

## Shell completion

`looprail completion <shell>` prints a completion script for one of four shells: `bash`, `zsh`, `fish` or `nushell`, also named `nu`. The nix package installs all four, nushell's into `share/nushell/vendor/autoload`, which nushell sources at startup, so a shell that reads the profile's completions needs nothing more. Without the nix package, load one:

| Shell | Load it |
| ----- | ------- |
| bash | `source <(looprail completion bash)` in `~/.bashrc`, or save it as `share/bash-completion/completions/looprail`. |
| zsh | `source <(looprail completion zsh)` in `~/.zshrc` after `compinit`, or save it as `_looprail` in a folder of `$fpath`. |
| fish | `looprail completion fish \| source` in `config.fish`, or save it as `~/.config/fish/completions/looprail.fish`. |
| nushell | Save it, as `looprail completion nushell \| save -f ~/.config/nushell/looprail.nu`, and `source` that file from your `config.nu`. Outside the nix package it has no install path. |

- It completes the subcommands, the flags, and their values: looprails by name, run ids newest first, the setting keys, such as `looprail config get no<Tab>` to the four `notify.` keys, and the values after `config set`: `true` and `false` for a boolean, the events for `notify.events`. Spec pages and notify events complete too, and a flag that takes a folder completes folders.
- An [old name](#old-names) is never offered, though it still runs.
- The script asks looprail at each Tab, through a hidden command, so a new command, flag or setting needs no new script.
- Inside `config edit`, Tab completes the key in the filter, and `true`, `false` or an event name in the value.

## How the commands behave

These hold for every command, `config` and `notify` among them:

- `looprail <command> --help`, `-h` or `looprail help <command>` prints its help on stdout and exits 0, so it pipes to a pager.
- A pipe gets the same layout as a terminal from `config list` and `doctor`, with no color. A script reads `--json` instead, whose fields stay put.
- Under `--json`, an invocation error, such as an unknown flag or a missing argument, is still a line of text on stderr, exit 2, and stdout stays empty.
- `config set notify.detail` takes the same boolean spellings as every boolean setting: `true`, `on`, `yes` or `1`, and `false`, `off`, `no` or `0`, in any case. The file holds `true` or `false`.
- No command has a short flag but `-h`.

### Old names

Some commands and flags were renamed. The old names still work for a time, and print a hint with the new name. A renamed command's hint shows at a terminal only, at most once a day, with the date its old name works until.

| Old | New | Until |
| --- | --- | ----- |
| `looprail status [--dir <run>]` | `looprail runs status <run>` | 2027-06-04 |
| `looprail answer` | `looprail runs answer` | 2027-06-04 |
| `looprail ask` | `looprail runs ask` | 2027-03-06 |
| `looprail reflect` | `looprail runs reflect` | 2027-03-06 |
| `notify detail on\|off` | `config set notify.detail true\|false` | 2027-03-06 |
| `notify command set\|clear\|show` | `config set\|unset\|get notify.command` | 2027-03-06 |
| `--dir <path>` on `runs`, `runs resume`, `list`, `install` and `mcp` | `--project <path>` | no date |

- `install` and `mcp` warn of `--dir` each time they get it, and the others take it silently.
- `run --dir` is the run folder, and keeps its name.

## Moving the older files

looprail kept these settings in `~/.looprail/telemetry/config.json` and `~/.looprail/notify/config.json` before. The first command that loads settings moves them into `~/.looprail/config.toml`, under the lock, before any setting is read. It needs no command and no flag, and says once on stderr which files it read, the keys it wrote and what it kept.

- Telemetry: `off: true` becomes `telemetry.enabled = false`, and the file is marked `"migrated": true`. It stays as telemetry's state, so the notice never shows again, and keeps `off` up to date for an older looprail.
- Notify: `off`, `events`, `detail` and `command` become the `notify` keys, and the file is renamed `config.json.migrated`, kept and never read. An `events` value that is not valid is not copied: as before, it keeps notifications off unless `config.toml` sets its own `notify.events`, so the move writes `notify.enabled = false` and says so. One that is a link, another user's or open to others is not moved, and is ignored with a warning.
- A key already in `config.toml` wins, but an older telemetry `off` beats `enabled = true`. Each such choice prints one line.
- Until a file is moved, its values count as the config file's, so nothing changes when the move cannot be written: a read-only home, a managed config file or one that does not parse. It is safe to stop at any point, and to run twice.
