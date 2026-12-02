# Command line

This page covers every `looprail` command: its arguments, what it prints and its exit code. What a run looks like is in [Running a looprail](guide/running.md).

## Commands

```
looprail run [--web [--addr address] | --tui | --std [--offer-migrate] | --detach] [--yes] [--unattended] [--migrate] [--notify events | --no-notify] [--continue [--force] [--redo step]... | --fresh] [--limit key=N]... [--kind-limit kind=N]... [--set step|*|@agent key=V,...]... [--set-file path]... [--dir path] [looprail] [inputs-json]
looprail doctor [--json] [--set step|*|@agent key=V,...]... [--set-file path]... [looprail]
looprail validate [--json] [--set step|@agent key=V,...]... [--set-file path]... looprail
looprail migrate [--write] [--to version] [--json] <looprail | folder>
looprail render [--raw | --out file] [looprail|folder]
looprail list [--json] [--dir path] [--global]
looprail status [--json | --watch | --web [--addr address]] [--project path] [--dir] <run folder | run id>
looprail answer [--project path] [--id question] <run folder | run id> <action> [text] | --text text | --value json [--text note] [--file path]...
looprail ask [--project path] <run folder | run id> <question>
looprail reflect [--project path] <run folder | run id>
looprail runs [--json] [--dir path]
looprail runs resume [--web | --tui | --std | --detach] [--force] [--unattended] [--redo step]... [--dir path] [run]
looprail mcp [--dir path] [--global] [--kind-limit kind=N]...
looprail install [--json] [--dir path] [--global]
looprail statusline
looprail hook post-tool-use
looprail spec [<page> | --all | --json]
looprail telemetry <off | on | status | show>
looprail notify <on [events] | off | detail on|off | status [--json] | test>
looprail help [--json] [command]
looprail version
```

`run` starts a [runner](guide/glossary.md#runner) and attaches a front end to it. `status` attaches one to a run that exists: the terminal UI, or with `--watch` or `--web` a stream or a page. `answer`, `ask`, `reflect` and the controls of a front end write replies to the run, as [the runner](guide/run-folder.md#the-runner) takes them. `looprail help <command>`, or `--help`, prints a command's details, one fact per paragraph, and an example beside its flags. [`help --json`](#help---json) gives every command as JSON.

| Command | Described in |
| ------- | ------------ |
| `run`, `mcp` | [Running a looprail](guide/running.md) |
| `runs`, `runs resume`, `status` | [The run folder](guide/run-folder.md) |
| `install`, `statusline`, `hook post-tool-use` | [Installing looprail](guide/looprail-install.md) |
| `telemetry` | [Telemetry](reference/telemetry.md) |
| `notify` | [Notifications](guide/notifications.md) |
| `answer`, `ask`, `reflect`, and the rest | this page |

## Arguments of run

Flags and the two arguments can come in any order.

- An argument that starts with `{` is the inputs, and the [looprail](guide/glossary.md#looprail) is read from stdin. `-` also means stdin. A looprail read from stdin uses up stdin, so in `--std` mode nothing can answer a question.
- `looprail run checks` runs a looprail by name. It looks for that file name or `name` in the project's `.agents/looprails` and in the home's.
- `--detach` starts the runner, prints the run id once the run has its folder, and returns, with nothing attached. [Leaving a run](guide/running.md#leaving-a-run) says what it keeps. It attaches nothing, and is exit 2 for a run that needs inputs it was not given.
- A name is an argument with no folder, no `.toml` or `.json` ending, and no such file in the working directory. If both folders have the name, `run` asks which, and `--std` fails at once.
- `--web`, `--tui`, `--std` and `--detach` pick the mode, and two are exit 2. With none of them, at a terminal, `run` asks for a mode after the name and before any step or [Nix shell](#the-nix-dev-shell). It asks once, and the shell's run gets the mode as a flag. [Ways to run one](guide/running.md#ways-to-run-one) lists the choices. `--web` and `--tui` first show a new run's [confirmation](guide/running.md#confirming-a-new-run) and wait for a person, so a script that passes either passes `--yes` too; `--std`, `--detach`, `--continue` and an MCP server never ask.
- `--notify <events>` picks the desktop notifications this run sends, and `--no-notify` sends none, over `LOOPRAIL_NOTIFY` and `looprail notify`. [Notifications](guide/notifications.md) lists the events and what each shows; on Linux they are on by default. An unknown event is exit 2, and on a machine with no session bus `--notify` warns once on stderr and the run goes on.
- `--unattended` is for a run nobody watches, such as one in CI or cron, in any mode. The run asks nobody, and stops wherever it would wait for a person: a failed step with no `on_fail` to go to, which would ask a person, stops the run with its failure, a `human` step stops it, and an agent's `ask_human` question stops it at that step. A step with `failover = "agent"` is still handed to its agent, and the agent's tool, its description and the note in its prompt are the same as in any run. Each stopped step's error says it needs a person, and the run ends failed, exit 1. Its record keeps the step that asked, the question whole and the command that continues it: `looprail status` shows them, as [What a run folder holds](guide/run-folder.md#what-a-run-folder-holds) says. Inputs it was not given, and a checkpoint with neither `--continue` nor `--fresh`, are exit 2 rather than a question, and no confirmation is shown. The flag holds for one invocation and is not stored: a continued run asks a person unless it is given again, to `run --continue` or to `runs resume`, and the command a run prints to continue it never carries it. The MCP tools `start_looprail` and `resume_looprail` take it as `unattended`.
- A looprail of an older spec major, or one it runs, gets [the offer to update it](#the-offer-to-update) before the confirmation and before any step, as `validate` does. `--web` shows it on the page and `--tui` on its own screen, when stdin is a terminal. With no mode flag, at a terminal, `run` prints it after the name and before the mode prompt, where `u` reads `update the files and start the run`. `c`, or Ctrl-C, changes nothing and is exit 130. With a step left by hand, no step runs: the offer names each place, `u` writes the automatic steps, and the run ends, exit 2. `--std` without `--offer-migrate`, `--detach`, `--yes`, `--unattended`, a run with stdin not a terminal, a run in CI and a run an MCP server starts never ask and never rewrite a file. The run fails, exit 2, and its error names each file, its counts and `looprail migrate --write`. `--yes` confirms the inputs, models and limits only, and never answers the offer. `--migrate` updates the files without asking, in any mode, and starts the run. With a step left by hand it writes nothing and fails, exit 2, naming each place. It does not go with `--continue`: a run does not continue across a major, so `run --continue` and `runs resume` of such a run fail, change nothing, and name `looprail run --fresh`. `--offer-migrate` is for a program that runs a looprail with `--std` for a person who is watching. The run sends the offer as a [`migrate` event](../reference/protocol/events/migrate.md) before any step and before any `inputs` event, and waits for the `migrate` reply. `{"migrate": {"update": true}}` writes the files, and the same run goes on with them. With a step left by hand, it writes the automatic steps and ends the run, exit 2, naming each place. `{"migrate": {"update": false}}` changes nothing and is exit 130. On a file of the current spec the flag changes nothing. It goes with `--std` only, and not with `--migrate`, `--yes`, `--unattended` or `--continue`, with which the run never asks: each is exit 2. A run an MCP server starts never asks, even with it.

## Exit codes

| Exit | `run`                                                             | `validate`                                 | `doctor`                              |
| ---- | ----------------------------------------------------------------- | ------------------------------------------ | ------------------------------------- |
| 0    | Every [step](guide/glossary.md#step) passed or was skipped. | The file and every file it runs are valid. | Every [harness](guide/glossary.md#harness) and model checked out. |
| 1    | A step failed and the file sent it nowhere else.                  |                                            | A harness or model failed.            |
| 2    | The invocation or the file was wrong, no mode was picked at the prompt, or the run could not start. | The file or a file it runs is not valid, or the invocation was wrong. | The invocation or the file was wrong. |
| 130  | A person cancelled the run before any step: at the [offer to update](#the-offer-to-update) a looprail of an older spec major, at the [confirmation](guide/running.md#confirming-a-new-run) of `--web` or `--tui`, or at its [inputs](../reference/protocol/README.md#replies), on the page, in the terminal UI or with a `--std` inputs reply that has `"cancel": true`. |  |  |

| Exit | `mcp`                     | `install`                                | `spec`                                         | `migrate` |
| ---- | ------------------------- | ---------------------------------------- | ---------------------------------------------- | --------- |
| 0    | Stdin ended.              | Every file was written or already right. | Printed.                                       | Nothing is left by hand: every file is at the target, or can be updated to it, and loads. |
| 1    | The session failed.       | A file could not be merged.              | It could not print.                            | A step is left by hand, or a file does not load once updated. |
| 2    | The invocation was wrong. | The invocation was wrong.                | No such page, or the invocation was wrong.     | The invocation was wrong, a file could not be read, planned or written, a file is of a spec above the target, or the folder holds no looprail file. |

| Exit | `runs resume` | `status` | `render` | `telemetry` | `notify` |
| ---- | ------------- | -------- | -------- | ----------- | -------- |
| 0    | Every step passed or was skipped. | Printed the run, or with `--watch` or `--web`, the run passed. | The page was written, printed or served. For a folder, at least one looprail rendered. | Done. | Done. |
| 1    | A step failed and the file sent it nowhere else. | With `--watch` or `--web`, the run failed or its process died. | The page could not be written, printed or served. | It could not write its switch. | It could not write its switch, or test sent nothing. |
| 2    | The invocation was wrong, no resumable run matched, no mode was picked at the prompt, or the run could not continue, as when its looprail changed without `--force`, or the looprail, or one it runs, declares an older spec major, which `run --fresh` starts over. | The invocation was wrong, or the run folder could not be read. | The invocation was wrong, the looprail did not load, or no looprail of the folder rendered. | The action or a flag was missing or wrong. | The action, an event or a flag was missing or wrong. |
| 130  | A person declined the run's [inputs](../reference/protocol/README.md#replies), before any step. | Ctrl-C stopped watching. The run goes on. |  |  |  |

`runs` and `list` exit 0 when done, and 2 when the invocation was wrong or a folder that exists could not be read. `statusline` and `hook post-tool-use` exit 0 even on an error, which prints nothing, and 2 when the invocation was wrong. `version` exits 0, and `answer`, `ask` and `reflect` have tables in their sections below.

## The Nix dev shell

This is how looprail enters the shell that [`enable_nix`](spec/file.md#the-nix-dev-shell) asks for.

- **When it enters.** `looprail run` enters before any step, when no Nix shell is active. So do the runs that `runs resume` and the MCP server start, since both go through `run`. `runs resume` works from the run's project directory. Only the file given to `run` counts: `enable_nix` in a `looprail` step's file has no effect.
- **Which shell.** `run` looks for `flake.nix`, then `shell.nix`, only in the directory it was invoked from, not in parent directories, the looprail file's folder or `--dir`. `flake.nix`: `nix develop <dir> -c`. `shell.nix`: `nix-shell <dir>/shell.nix --run`. A directory with a `flake.nix` needs `nix`, even with `nix-shell` installed and a `shell.nix` beside it.
- **No nesting.** With `IN_NIX_SHELL` set to any value, the run stays where it is, and looks for neither shell files nor tools. The entered shell sets it, so the run enters only once.
- **Cost.** `run` replaces itself with the same command inside the shell. Its process, streams and exit code stay the run's. Nix evaluates the shell once before the first step, building it if needed.

When the shell cannot be entered, `run` prints one of these on stderr and exits 2 before any step. `<dir>` is the directory's absolute path.

| Message | Cause |
|---|---|
| `Missing Nix installation but enable_nix is on` | The needed tool is not on `PATH`: `nix` for a `flake.nix`, `nix-shell` for a `shell.nix`. |
| `enable_nix is on but <dir> has neither a flake.nix nor a shell.nix` | No shell file. |
| `enable_nix is on but <dir> could not be checked for a Nix shell: <reason>` | Looking for a shell file failed, as on a symlink loop. |
| `looprail: enable_nix is on and the looprail cannot be read again inside the Nix shell; pass a regular file, or start the run inside the shell` | The looprail came from stdin or a pipe, and entering the shell runs the command again. |
| `looprail: enable_nix is on and --set-file <file> cannot be read again inside the Nix shell; pass a regular file, or start the run inside the shell` | The same, for a `--set-file` that is a pipe, such as `/dev/fd/3`. |
| `looprail: entering the Nix shell: <reason>` | The shell's command could not start. |

`looprail doctor` shows whether `nix` and `nix-shell` are on `PATH`, and never fails over it.

## answer

`looprail answer <run> <action> [text]` answers a question the run waits on, from another terminal, with no [MCP](guide/glossary.md#mcp) server. It works for any run a [runner](guide/glossary.md#runner) runs, whatever front end started it, `run --std` included, or whether one is attached, and needs nothing on that front end's stdin. The run is a run folder or a run id, found as `status` finds it, under `--project`.

- `looprail status <run>` lists the open questions under "Waiting on you", each with its id, its step, choices, the failure, the [operator](guide/glossary.md#operator)'s response and the `answer` command that answers it. A question a step's agent asks also shows its kind, its options or its form's fields, its default, its attachments by path, size and type, the operator's proposal, and the commands that decline it and that give the proposal, which only a person decides to send. `status --watch` shows its kind, options, proposal and `answer` command too. `status --json` lists them in `waiting`. `status` and the MCP `get_looprail_status` also list the run's outputs once it ended, by name with each value whole, those of its passed steps for a run that failed, and `status --json` has them in `state.outputs`. `status --web` and `status --watch` get them in the `done` event, and a run started with `--detach` keeps them in its record after the runner is gone.
- The open questions include those of steps inside the run's looprail steps, at any depth. Such a question's step and id carry the path of the looprail steps it runs under, as the terminal UI shows them: step `code[0]/implement/unblocked`, id `code[0]/implement/1-1`.
- The action is one of the question's choices. Text goes with it: a retry's or feedback's text, or with `fix` the edited command or brief of the fix the operator proposed. `--text` alone gives a text answer, as a human step with no choices takes.
- A step's agent's question takes the action `decline`, which leaves the answer to the agent, and an answer of its kind: `--text` for `text`, `yes` or `no` for `confirm`, an option id for `choice`, and `--value` with a JSON list of option ids for `multi_choice` or a JSON object of its fields for `form`. `--value` takes any kind's JSON value, and `--text` beside it is a note. Each `--file` is copied into `questions/<id>/` in the run folder, and the agent gets its path. A value the run refuses, such as one of the wrong shape, exits 1 with the reason, and the question still waits. Another question takes no `--value` or `--file`.
- `--id` names the question. With one open question it may be left out. With more, `answer` lists them and exits 1.
- The runner takes the answer in `replies.jsonl`, as an `answer` reply with an id of its own. `answer` then follows `events.jsonl` for the `closed` event or the `error` that names that id, and waits up to 30 seconds until the run records it. The question closes on every front end that is attached.
- A live run with no `events.jsonl`, one an older looprail runs in its own process, takes no answer from another process. `answer` says it has to be answered where it was started, and exits 1.
- With no process holding `run.lock`, there is nothing to take it, and the answer is refused.
- Once the run's exit code is recorded, only the operator's [question of its queued turns](guide/operator.md#when-the-run-ends-with-turns-queued) is answered, while its runner still runs. When nothing was answered, the message says why.

| Exit | `answer` |
| ---- | -------- |
| 0    | The run took the answer and recorded it. |
| 1    | Nothing was answered: no process runs the run, nothing waits, the id is not open, more than one question waits and `--id` was left out, the question does not offer the action, `--value` is not JSON, or the run refused the answer, such as a value that does not fit the question's kind, which still waits. |
| 2    | The invocation was wrong, or the run folder could not be found or read. |

## ask

`looprail ask <run> "<question>"` puts a question to the run's [operator](guide/glossary.md#operator), and prints the answer. It works on a running or an ended run, through the run folder, so `run --std` needs no MCP server.

- The run is a run folder or a run id, found as `status` finds it, under `--project`. Words after the run are joined into the question.
- While a runner runs the run, the question goes to it, and its operator answers in a session of its own, in its questions lane, while its notes and investigations go on. Once the run ended, `ask` opens the operator on the folder and starts a session of its own.
- The runner takes the question in `replies.jsonl`, as an `operator` reply. `ask` waits for the end of the turn it made: the `operator_turn` event that names the reply, or the turn's `turn.json` in `operator/turns/<n>/`.
- A live run with no `events.jsonl`, one an older looprail runs in its own process, takes no question from another process. `ask` says it has to be asked where it was started, and exits 1.
- Either way the turn keeps the operator's `max_turn_seconds` and writes only to the operator's folder. On an ended run, the turns of every process that asks or reflects take turns under `operator/.turn.lock`, one at a time.
- The answer is also written to `operator/answers/<n>.md`, whose path goes to stderr.

## reflect

`looprail reflect <run>` has the operator of a run that ended look back at it. It works on any ended run whose folder still exists, and is refused while the run goes.

- While a runner runs the run, `reflect` goes to it in `replies.jsonl`, as an `operator` reply, and its operator reflects once the run ended. Otherwise `reflect` opens the operator itself.
- It takes one turn of the operator, prints the reflection, writes it to `operator/reflection.md` and records `operator.reflect` in the run's log. The path goes to stderr.
- It needs no git and opens no pull request. A change it proposes to the looprail takes a new run, since a resume is refused once the file changed.

| Exit | `ask` | `reflect` |
| ---- | ----- | --------- |
| 0    | The operator answered, and the answer was printed. | The operator reflected, and the reflection was printed. |
| 1    | No answer: the run's looprail has no enabled operator, or the operator failed or gave no answer. | No reflection: the run is still going, its looprail has no enabled operator, or the operator failed or wrote none. |
| 2    | The invocation was wrong, or the run folder could not be found or read. | The invocation was wrong, or the run folder could not be found or read. |

## validate

`validate <looprail>` loads the file and every file its looprail steps run, and lists every error by field. Nothing runs. At a terminal, without `--json`, a file of an older spec major, or one it runs, first gets [the offer to update it](#the-offer-to-update), and once updated is validated as it now is.

- `--set` and `--set-file`, for steps, `@agent` and `[operator]`, are checked against the file, and their errors are listed too. `--set '[operator]'` takes nothing, since the operator runs on a named agent: pin that agent with `--set @<agent>`, as [the operator](guide/operator.md) says.
- `--json` prints each error with `field`, `message` and the `rule` it breaks. The rules are in [the spec](spec/rules/README.md).
- A valid file that sets a deprecated field gets a warning line and still exits 0. No field is deprecated in spec 1.0.0. `run` prints any warnings to stderr as it starts, and goes on.
- A warning for a file a looprail step runs starts with that file's path. With `--json` the warnings go to stderr.

## migrate

`migrate <looprail | folder>` updates a looprail of an older spec, and the looprails it runs, to the spec this looprail reads. A migrator makes each automatic step of the [migration guide](spec/migrations/1.0.0.md), and leaves each step by hand to you. Its exit codes are in [the exit tables](#exit-codes).

| Flags            | What it does                                                         |
| ---------------- | -------------------------------------------------------------------- |
| none             | Prints the diff of the automatic steps of each file, and each step left by hand with its file, line, field and the text of the guide's step. Changes nothing. |
| `--write`        | Rewrites the files in place, each whole or not at all. A file that changed since it was planned, or cannot be written, is left as it was, and the others are still written. |
| `--to <version>` | Updates to that spec version. The one this looprail reads by default. |
| `--json`         | Prints the plan, and what `--write` did, as JSON.                    |

- A file brings the files its looprail steps run, at any depth, each once. A folder brings every `.toml` and `.json` file under it that declares a `spec_version`, and leaves out the folders whose names start with a dot, except `.agents`.
- A file git tracks is left to git to undo. Any other file first gets a copy beside it, `<file>.<version>.bak`, and `--write` names it. A file already at the target prints `nothing to do`, so a second `--write` prints only that, and exits 0.
- `--json` prints `to` and `files`. Each file has `path`, `from`, `status` (`rewrite`, `current`, `newer` or `failed`), `hops`, `run_by` (the `file` and `step` that run it), `changes` and `by_hand` (each with `fix`, `key`, `line` and `note`), `load_errors`, `before`, `after`, `diff` and `error`. After `--write` it also has `written`, `backup`, `tracked`, `uncommitted` and `write_error`. Fields may be added later. An empty array is left out, never `null`.

### The offer to update

`validate`, `doctor` and `render` load a file without running it. When the file, or one it runs, is of an older spec major, stdin and stdout are terminals, and no flag that prints for a program is set, they offer to update it: each file with its count of automatic steps and steps by hand, then `[u] update the files   [d] show the diff   [c] cancel`.

- `u` writes the files as `migrate --write` does, and the command goes on with them as with a file that loads. `d` prints the diff and asks again. `c`, the end of stdin or Ctrl-C changes nothing, and the command ends as it did before, exit 2.
- With a step left by hand, the offer lists each place, and `u` is `update what is automatic and stop`: it writes the automatic steps, and the command ends, exit 2.
- The offer says when a file git tracks has changes not yet committed, and names a file that cannot be written.
- With no terminal, the command asks nothing and writes nothing, and in text adds a line that names `looprail migrate <file>`. A file is never rewritten without a `u`, `--write` or `run --migrate`. `run` makes the same offer before a run starts, as [Arguments of run](#arguments-of-run) says.

## list

`list` shows the looprails in `<dir>/.agents/looprails` and in `~/.agents/looprails`.

- `--global` shows only the global ones. A file that does not load is listed with its errors. The command still exits 0. A name more than one file has is marked as a clash. `--json` gives each input in the shape of a `--std` inputs field.

## doctor

`doctor` checks that the harnesses and models a looprail names can start. It runs no step, and exits 1 when a line fails.

- With a looprail, it validates the file and applies any `--set`. Then it starts each harness and model the file names, and checks the model is offered. At a terminal, without `--json`, a looprail of an older spec major, or one it runs, first gets [the offer to update it](#the-offer-to-update), and once updated `doctor` goes on with it.
- It checks every `llm` row of each named agent the file, its overrides and the looprails it runs name, after `--set @<name>` pins. A row pinned out by `llm=<index>` is not checked.
- Each harness, model, config and env is started once, however many rows and steps share it.
- A step's line names the row it starts on, as a run picks it: the first in order that starts. A Claude row also shows its pinned version with its alias.
- One line per named agent then gives each row's result.
- With none, it checks the five built-in providers: `claude-agent-acp`, `codex-acp`, `grok agent stdio`, `goose acp` and `pi-acp`.
- A harness that is not installed is not a failure. One that is installed and does not start is.
- It says whether `nix` and `nix-shell` are on `PATH`. A missing tool never fails `doctor`. They are the tools of [`enable_nix`](spec/file.md#the-nix-dev-shell).
- It warns of deprecated fields as `validate` does. With no looprail, it reads the project's `.agents/looprails`. A warning never fails `doctor`.

`--json` prints the same checks as one object, including the models a step could switch to.

- `harnesses` lists the built-in providers, then each harness the file names.
- A step that names an agent has `agent`, and once a row starts, `llm`, its index, and `pinned`, the Claude version it runs on.
- `named_agents` lists each named agent by name, with `lifetime`, `steps` (as `--set` names them, `run/fix` for a child's step), `ok`, `error`, and `row`, the row its first step starts on.
- Its `llm` lists every row, `--set` applied: `index`, `provider`, `model`, `pinned`, `command` (the harness it resolves to), `config`, `checked`, `ok`, `error` and `note`.
- A row has `ok` only when `checked` is true. A row `--set @<name> llm=<index>` leaves out has no `ok` and no `error`, and its `note` names the pin.
- `nix` has one entry per tool, with `tool`, `found` and, when found, `path`.
- Fields may be added later. None is renamed or removed. An empty array is `[]`, never `null`. The warnings go to stderr.
- Without `--json`, it can print the [telemetry notice](reference/telemetry.md#the-first-run-notice) on stderr.

## render

`render` draws a looprail, and every looprail it runs, as one HTML page that needs no network. Use it to read a looprail without running it.

| Flags          | What it does                                                         |
| -------------- | -------------------------------------------------------------------- |
| none           | Writes `looprail-<name>-*.html` to the temp dir, prints its path and opens it. |
| `--raw`        | Prints the page to stdout. Writes and opens nothing.                 |
| `--out <file>` | Writes the page to the file. Opens nothing.                          |

- The page opens with `$BROWSER`, else `xdg-open` (Linux, with a display) or `open` (macOS). If none opens it, `render` serves it on `http://127.0.0.1:<port>/` until Ctrl-C.
- Picking a step shows what it reads and writes, its [`needs`](guide/glossary.md#needs), [`when`](guide/glossary.md#when), [`for_each`](guide/glossary.md#for_each) and [`on_fail`](guide/glossary.md#on_fail), and its [brief](guide/glossary.md#brief) with `{{ }}` references as written. The address names the step, so you can link to it.
- `--raw` and `--out` together are exit 2. A file that does not load prints `validate`'s errors on stderr and exits 2, before anything is written. At a terminal, without `--raw` or `--out`, a file of an older spec major, or one it runs, first gets [the offer to update it](#the-offer-to-update), and once updated is drawn. On a folder, the files that do not load get one offer together.

Given a folder, `render` draws its `.toml` and `.json` files on one page, with an index and a chooser.

- Subfolders are left out. The page is named after the folder. A file that does not load is listed with its errors, which also go to stderr.
- With no argument, it draws the current directory's `.agents/looprails`, and exits 2 when there is none.

The Line view shows how the steps run. The Setup view shows their configuration.

- **Shapes.** Each kind of step has a look of its own on the Line: an agent has a cap and an eye, a [`shell-gate`](guide/glossary.md#gate) is a shield, and the inputs are a door.
- **Line.** A looprail opens on its Line view (`#<looprail>~line`), drawn top to bottom as a rail. An address of the old Graph view, `#<looprail>~graph` or `#<looprail>~steps`, opens the Line.
  - Steps that each need only one step, or that start a looprail and need no step, run at once, the next step joining them again if there is one. A step with an `on_fail` path stays on the main line, so its path has the gutter.
  - Steps that run at once stack top to bottom as lanes beside the rail, each a card the full width of the line on a spur off the rail. A caption above them says how many run, as `5 at once`, and `all 5 join` under them says the next step joins them. A lane of several steps holds them in order in its card.
  - A stop in a lane is one line: its shape, name, kind or state, tags and actions, which wraps when the line is too narrow. Its details open under it, inside its card.
  - `on_fail` paths run in a gutter on the left, one lane each, the shortest innermost, so nested paths never cross.
  - A looprail step opens in place, or is gone into, with crumbs back up. An agent's brief opens in a sheet.
  - A `for_each` step is tagged "repeats per item". When every step of a split repeats, its caption says `each repeats per item` instead.
- **Setup.** The header's Line and Setup switch opens `#<looprail>~setup`: what the looprail, and each looprail it runs, runs with. Each entry names the file that defines it and links to the steps that use it. Without JavaScript it is part of the plain page.
  - Named agents: the [`lifetime`](guide/glossary.md#lifetime), each `llm` row in order with its provider, model, command, `config` and the harness it starts, the [limit](guide/glossary.md#limits) key the agent counts against, and what `--set @<name>` pins.
  - Decision models: the `llm` rows, `jev-latest` for a row that names no model, and the limit key `decision-model.<provider>`.
  - Limits: each key the run uses, its `max_parallel`, and where it comes from: `--limit`, the file, or the looprail step whose looprail sets the largest. A key a step counts against that nothing sets shows as no cap.
- **State.** A looprail that declares [run state](guide/glossary.md#run-state), or runs one that does, shows it as the live pages do, from the same part of the [`design`](../reference/protocol/events/design.md) event: state chips on the Line's stops, Its state on a looprail stop, and a State link beside Setup, `#<looprail>~state`. [The State view](guide/state-view.md) says what each shows. A file with no `[state]` draws none of it.
- **Live pages.** `run --web` and `status --web` draw the Line, the step list, the step details and Setup from the run's [`design`](../reference/protocol/events/design.md) event, not the file, so a file changed or deleted since the run started changes nothing. The design holds each step's kind, needs, `on_fail`, `for_each`, brief and named agents, the [run state](guide/glossary.md#run-state) entries a step references and the outputs it takes, each looprail's `[state]` and the outputs it hands back from it, the named agents and the limits. So the live pages show which state entries a step reads and writes, and nothing else of it: the inputs and outputs a step reads and writes, its scripts, decision models and a looprail's inputs show on `render`'s page only.
- **Setup, live.** Each named agent is one card. Its header holds the name, the `lifetime` and `unused` or `N steps`, a button that shows the links to those steps. Under it, the folder of the files that define the agent shows once, cut in the middle when it does not fit, with the full path on hover. Each file then shows as a chip with `.toml` dropped: the first 5, and a `+N more` chip that shows the rest. The `llm` rows show on one line in the order a session tries them, as `claude / opus → grok / grok-4.5`. The Limits table holds the limits the design resolved, a key the run's `--limit` set once the run reports its slots, each key's [slots](guide/glossary.md#slot) in use and waiting as the run goes, and, on `run --web`, the home's kind limits.
- **Line, live.** On `run --web` and `status --web` the Line also shows the run.
- **State, live.** The run's values and changes fill in the state chips, the State view and Its state, and the small nodes of a looprail step's item rows get pips. [The State view](guide/state-view.md) says what each shows.
- **Controls, live.** On `run --web`, and on `status --web` while a runner holds `run.lock`, the run bar offers [Pause](guide/glossary.md#pause)/Resume and Kill. See [in a browser](guide/running.md#in-a-browser).
  - A `for_each` stop opens downward into a row per item, once the run reported the step's list. Before that it shows no count and no rows, and a count has a total only once the list is known.
  - A plain step's row is the item's label, state, time and last line.
  - A looprail step's row is the item's label and a small track of its run's steps, each the small shape of its kind in its state, with the step that runs named. A nested `for_each` shows its count of items passed. The label opens the item's own line in place, to any depth.
  - A list of more than 8 items folds what passed and what waits, and puts what asks, failed or runs first. More than 12 get a filter. A stop that is done with nothing amiss folds its rows.
  - A `for_each` stop in a lane sums its items up on its own line: a strip of one cell per item in its state, once the list is known and while it has at most 40 items, a count such as `7/9`, and Rows, which opens its rows under the line, inside the lane's card. Its rows start folded, and open once an item asks or failed. What a person chose holds over a repaint.
  - In and out is the one way to a node's details: the button on every stop, row and nested stop, and a stop on a track, opens them in a modal with Close at its foot and the page behind it inert, and only while no other modal of the shell is open. Pressing a stop or a row opens nothing under it, a looprail step is gone into and never opens in place, and a stop has no Show brief button and no link to a page of its own.
  - The modal shows what the node does in the run: its state, stream, outputs, files, items and attempts, with the values the run gave the inputs of its run. An item's shows its stream, its `each` value and outputs, and a looprail item's its run inputs and what it gave back.
  - Under them it shows what the design says of the step: its flow, the looprail it runs, its brief, and its named agents with every file that defines them and their `llm` rows on one line.
  - A click in the trail shows its node on the Line. `o` or Enter there, and a click on a margin note's line, open the node's modal at that record.
  - A gate that sent the run back says once why and where to, and how often. Its `on_fail` path is drawn solid and marked taken, and a path never used is faint.
  - A stop that ran again has a switch of its runs, each by the engine's number for it. An earlier run shows its items, rows and log as they ended. The server keeps a stop's first run and its latest five, and the switch says how many it dropped. A run a send-back cut short while it ran is not kept, and the stop says so. A run that never started, as one that waited for a slot or was skipped, is not shown.
  - A loop back inside an item's run shows on its track as an arc with a count, and on the row and the stop above it, naming the item.
  - Margin notes show each stop, row and nested stop's newest one to three log records beside it, one or two for a stop in a lane: a call and its result on one line, a thought as its growing last line, a failure's output as its first line in red. A parent rolls up the newest line from inside it, with a short path such as `…/zone b/probe`, and a fold rolls up the rows it hides. A settled node shows one summary line, such as `14 items · 25 calls · ✗1 on try 1, then ✓ · 19s`. Clicking a note line opens that node's stream, failed output or files.
  - The notes sit in the margin right of the Line column, which narrows to 600-720 px for them, while the Line pane is at least 900 px wide. On a narrower pane, as when the trail is dragged wide or on a phone, they drop under their nodes. While they show, an item row's own last line is hidden.
  - The Notes button in the Line's header turns the notes off and on, and the browser remembers the choice in `localStorage`, as `looprail-notes`. Whether they show or not, a node's shape pulses once for each new record in it.
  - The notes and the trail point at each other. Clicking a note line also selects its record in the trail, fetching it and opening its episode when they are not on the page, and the line stays marked. On a phone the tap opens the node's details and sets the sheet's peek bar to that episode, and leaves the sheet as it was. With a mouse, hovering an episode or a row rings its node on the Line, or the nearest node drawn above it, and lights its note, and hovering a node, a note or a note line lights its episode and row. Each note, even a node's with no records yet, has a `⟩` that scopes the trail to that node.
- **Title, live.** On `run --web` and `status --web`, while the run goes or once it ended, a click on the header's title, or on the pencil beside the looprail's name, sets the [run's title](guide/operator.md#the-runs-title).
- **Step details.** A stop's link to every detail opens the step's card (`#<step>`) beside a searchable list of the steps. `j` and `k` move between steps, and `Esc` or Back returns to the Line.
- **Chooser.** On a folder's page, the looprail's name in the header opens a list of every looprail, with a search box. Names that match come first, then descriptions, then what the steps and their briefs say.
- **Theme.** The sun or moon button switches between light and dark. The page starts from the device's theme and remembers the choice in the browser's `localStorage`, as `looprail-theme`.

## spec

`spec` prints the looprail file format. The [MCP](guide/glossary.md#mcp) tool `get_looprail_file_spec` serves the same pages.

| Call          | Prints                                                         |
| ------------- | -------------------------------------------------------------- |
| `spec`        | The index, which says what a looprail is and names every page. |
| `spec <page>` | That page, such as `kinds/api`.                                |
| `spec --all`  | Every page as one document.                                    |
| `spec --json` | The format as a JSON Schema.                                   |

The error for a page that does not exist names the pages.

## help --json

`looprail help --json` prints every command as one JSON object, for agents and programs. `looprail help --json <command>`, such as `run` or `runs resume`, prints only that command.

The MCP server gives the same JSON as the resource `looprail://cli`, and as the tool `get_looprail_cli`, whose `command` names one command. See [MCP](../reference/mcp/README.md#resources).

- The top level has `schema_version`, `version`, `spec_version` and `commands`. Each command has `name`, `group`, `summary`, `description`, `details`, `example`, `usage`, `arguments`, `flags`, `exit_codes` and `json_output`. `details` lists what `looprail help <command>` prints, a fact each, `description` joins them into one paragraph, and `example` is a call of the command.
- An argument has `name`, `required`, `variadic`, `choices` and `description`.
- A flag has `name`, such as `--web`, `value` (`bool`, `string` or `int`), `value_name`, `repeatable`, `default`, `description`, `deprecated`, `conflicts_with` and `requires`. `requires` lists the flags it needs one of. `value_count` is how many arguments follow the flag, and `value_names` names each: 0 for a `bool`, 2 for `--set`'s step and settings, as in `--set code idle_limit=10m`, and 1 for the rest. The flags come from the command's own flag set, as `--help`'s do.
- `exit_codes` lists each `code` the command exits with and its `meaning`. `json_output` is a JSON Schema of what the command prints with `--json`, and `null` for a command without it.
- Fields may be added later. None is renamed or removed without a new `schema_version`. An empty array is `[]`, never `null`. A name that is no command exits 2, and prints `error` and the `commands` there are.

## version

`looprail version` prints the version and the spec version the binary reads, as `2026.12.2+e67c989 (spec 1.0.0)`.

- A release's version is `YYYY.M.D+<short commit>`, from the commit's UTC date, with no leading zeros, and every other Nix build's is `YYYY.M.D-dev+<short commit>`, as [Stable releases](guide/looprail-install.md#stable-releases) says. An uncommitted tree's ends in `-dirty`, and a plain `go build` prints `dev`.
- Static and live HTML pages show the version at the top right.
