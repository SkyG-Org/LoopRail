# LoopRail

<img src="assets/looprails.jpg" alt="LoopRail" width="160" align="right">

A looprail is a file that lists the steps of a job. `looprail` is the program that runs it. [Install it](docs/looprail-install.md) first.

| Reference                           | Holds                                                             |
| ----------------------------------- | ----------------------------------------------------------------- |
| [docs/spec/](docs/spec/README.md)   | The looprail file format, a page per subject, kind and rule group |
| [MCP.md](looprail/MCP.md)           | The MCP server: tools, arguments, states and resources            |
| [PROTOCOL.md](looprail/PROTOCOL.md) | The `--std` line protocol: events, replies and fields             |

MCP (Model Context Protocol) is how an agent calls outside tools. All three references are generated from the code. With this guide they form one page you can send, `docs/looprail.html`.

## Summary

A skill is a file of instructions that an agent reads and tries to follow. On a long task, the model picks the order and which checks count, and it can quietly skip one. looprail moves that structure into a file that a program runs.

- **The file decides the order:** what runs first, which command must pass, what a gate (a step that passes or rejects the work) accepts, how many times a fix may loop, and when to ask a person.
- **Agents do the judgment:** writing the code, reviewing it, and deciding what a finding means.
- **One file, four ways to run it:** in a terminal, in a browser, from a program over JSON lines, or from an agent through MCP tools.
- **A run can stop and go on.** It records what finished, so an interrupted run continues where it stopped.

| To                               | Use                                                                                                               |
| -------------------------------- | ----------------------------------------------------------------------------------------------------------------- |
| Run a looprail and watch it      | `looprail run tidy.toml`                                                                                          |
| Watch and answer it in a browser | `looprail run --web tidy.toml`                                                                                    |
| Check a file without running it  | `looprail validate tidy.toml`                                                                                     |
| Let an agent run looprails       | `looprail install`, then the [MCP tools](looprail/MCP.md#tools)                                                   |
| Run and watch looprails in pi    | `looprail install` writes the [pi extension](looprail/internal/install/pi/): `/looprail` and live progress        |
| Watch runs in Claude Code        | `looprail install` adds a status line and a progress hook ([install guide](docs/looprail-install.md#claude-code)) |
| Drive a run from a program       | `looprail run --std`, the [stdio protocol](looprail/PROTOCOL.md)                                                  |
| Write a looprail                 | The [file format](docs/spec/README.md), or `looprail spec`                                                        |

## How a looprail runs

The file decides what happens next. Nothing else does.

- **Inputs.** The file lists its inputs, each with a type. A run asks for any that are missing and checks them all before anything runs.
- **Steps.** Each step has a kind, listed below. `needs` names the steps it waits for, and that sets the order, not the position in the file.
- **Outputs.** A step can declare outputs, such as a string or a list of findings. Later steps read them in templates, in `when`, and in `for_each`, which runs a step once per list item.
- **Gates.** A gate passes or rejects. A rejected agent gate can send the run back to an earlier step with `on_fail`, up to `max_loops` times.
- **Checkpoints.** A checkpoint is the run's record of what finished. An interrupted run continues from it.

An agent step runs a harness: the agent program looprail starts, such as Claude Code or Codex. looprail talks to it over ACP (Agent Client Protocol).

| Kind             | What it does                                                                                       |
| ---------------- | -------------------------------------------------------------------------------------------------- |
| `agent`          | Sends its brief to an agent over ACP. Its outputs are the JSON the agent's last message ends with. |
| `shell`          | Runs commands through `sh -c`, and fails at the first that exits non-zero.                         |
| `agent-gate`     | An agent that judges and changes nothing. It passes when its verdict equals `accept`.              |
| `shell-gate`     | Runs commands, and passes when every exit code is one the file accepts.                            |
| `human`          | Asks a person a question, offering its `choices` if it has any, and waits for the answer.          |
| `decision-model` | Not built yet: it always fails.                                                                    |
| `api`            | Sends one HTTP request. Its outputs come from the response, its token from `{{ env.<NAME> }}`.     |
| `mcp`            | Calls one tool on an MCP server, over HTTP or stdio, with its token from `{{ env.<NAME> }}`.       |

A complete looprail is one TOML file. This one formats a folder, then has an agent check the result. The agent's prompt is its brief, `briefs/check.md`, which asks for a verdict of `clean` or `dirty`.

```toml
[metadata]
spec_version = "0.1.0"
name = "tidy"
description = "Formats a folder, then has an agent check the result."

[inputs.static]
target = { type = "string", description = "The folder to tidy.", min_length = 1 }

[[step.format]]
kind = "shell"
description = "Runs the formatter over the folder."
run = ["gofmt -w {{ inputs.target }}"]

[[step.check]]
kind = "agent-gate"
description = "An agent reads the change and accepts it when it is clean."
needs = ["format"]
agent = { command = ["claude-agent-acp"], model = "sonnet" }
brief = "briefs/check.md"
accept = "clean"
```

An agent can also pick its harness by name ([the agents page of the spec](docs/spec/agents.md)):

| In the file                                 | Meaning                                                                                       |
| ------------------------------------------- | --------------------------------------------------------------------------------------------- |
| `agent = { provider = "grok", ... }`        | A built-in harness: `claude`, `codex`, `grok`, `goose` or `pi`. Use it instead of `command`.  |
| `[harnesses.<name>]` with `command = [...]` | Adds a harness a `provider` may name, or replaces the built-in one of that name in this file. |

The `[config]` table holds settings for the whole file, all off by default. Its one key is `enable_nix`, which runs the looprail inside [the Nix dev shell](#the-nix-dev-shell).

**When a step fails**, the run asks a person, unless `on_fail` or `failover = "agent"` (a new agent session with the failure in its brief) handles it. The question holds the error, the end of a failed command's output, its log path and your choices. It appears as `question` on `--std`, as the page's request, and in `get_looprail_status`. [Failure](docs/spec/failure.md) has the full rules.

| Answer     | Send                                                                             | What happens                                                  |
| ---------- | -------------------------------------------------------------------------------- | ------------------------------------------------------------- |
| `retry`    | `{"action": "retry", "text": "<feedback>"}`, or Retry Step on the page           | Runs the step again. The page and terminal send no text.      |
| `skip`     | `{"action": "skip"}`                                                             | Goes on past the step.                                        |
| `stop`     | `{"action": "stop"}`, or the plain text `stop`                                   | Stops the run.                                                |
| `feedback` | `{"action": "feedback", "text": "<what to tell it>"}`, or `feedback: <text>` in the terminal | Tells the gate's agent, then runs the gate again.             |
| `ask`      | `{"action": "ask", "text": "<question>"}`, or `ask: <text>` in the terminal | Asks that agent, then asks you again with its `reply`.        |

- **Only an explicit `skip` goes on.** An answer that names no offered action is refused, and the question is asked again.
- **Retries.** A step allows 3 per loop, or its `max_retries`. Then it offers only `skip` and `stop`, plus `ask` if it was offered. `feedback` spends a retry, `ask` does not, and `loops` counts neither.
- **Feedback on a retry.** An agent step gets it in its prompt. Any other step first has the live session of the nearest agent step it `needs` fix the problem, and the prompt and reply go in `fix-<n>/`. With no feedback or no live session, the step just runs again.
- **`feedback` and `ask`** appear only when a failed gate's agent still has a live session: the named agent of its `on_fail` target, or its own. Neither starts a new session.
- **Time limit.** A fix, an ask and feedback each have 30 minutes. If one fails or times out, `session_error` says so and you are asked again. The step does not run again.
- **Summary.** The question's `summary` field explains the failure in at most four sentences, written by a live agent session within 10 seconds. A usage limit gets a fixed sentence instead. If the prompt fails or runs out of time, the field reads `could not generate summary`. With no live session there is no summary. It is saved as `failure-summary.md`, and an upstream agent's prompt and reply go in `summary-<n>/`.

## Ways to run one

Every mode runs the same file through the same code. The difference is who answers its questions.

| Mode     | Command                                                 | Who answers                       | Use it for                                                        |
| -------- | ------------------------------------------------------- | --------------------------------- | ----------------------------------------------------------------- |
| Terminal | `looprail run tidy.toml`                                | You, under a live list of steps.  | Running a looprail by hand and watching it.                       |
| Browser  | `looprail run --web tidy.toml`                          | You, on the page it opens.        | Running by hand with the graph in view, or with no terminal.      |
| Program  | `looprail run --std tidy.toml`                          | The program, in JSON lines.       | A program that drives runs.                                       |
| Agent    | `looprail mcp`                                          | The agent, through the MCP tools. | An agent that starts, watches, answers, cancels and resumes runs. |
| Check    | `looprail validate`, `looprail doctor`, `looprail list` | Nobody. No step runs.             | Finding errors before a run.                                      |

With `--std`, events are JSON lines on stdout and replies are JSON lines on stdin. `doctor` also starts each harness and model the file names.

With `looprail mcp`, `start_looprail` answers with a run id without waiting for the run to finish. Each looprail is also a tool of its own, `looprail_<name>` ([MCP.md](looprail/MCP.md#looprail-tools)).

`looprail mcp` has two [optional layers](looprail/MCP.md#optional-layers), only for a client that declares them in its capabilities. Any other client sees the same tools and text resources.

- **Tasks** (`capabilities.tasks` or the extension `io.modelcontextprotocol/tasks`): each run is a task whose `taskId` is its `run_id`.
- **Apps** (the extension `io.modelcontextprotocol/ui`): two HTML apps, `ui://looprail/runs` (the looprails and runs) and `ui://looprail/run` (one live run).

## Commands

```
looprail run [--std | --web [--addr address]] [--continue [--force] [--redo step]... | --fresh] [--limit key=N]... [--kind-limit kind=N]... [--set step|*|@agent key=V,...]... [--dir path] [looprail] [inputs-json]
looprail doctor [--json] [--set step|*|@agent key=V,...]... [looprail]
looprail validate [--json] [--set step|@agent key=V,...]... looprail
looprail render [--raw | --out file] [looprail|folder]
looprail list [--json] [--dir path] [--global]
looprail status [--json | --watch | --web [--addr address]] [--project path] [--dir] <run folder | run id>
looprail runs [--json] [--dir path]
looprail runs resume [--std] [--force] [--redo step]... [--dir path] [run]
looprail mcp [--dir path] [--global] [--kind-limit kind=N]...
looprail install [--json] [--dir path] [--global]
looprail statusline
looprail hook post-tool-use
looprail spec [<page> | --all | --json]
looprail version
```

`looprail help <command>` (or `--help`) lists a command's flags. Flags and the two `run` arguments can come in any order.

- An argument that starts with `{` is the inputs, and the looprail is read from stdin. `-` also means stdin. A looprail read from stdin uses up stdin, so in `--std` mode nothing can answer a question.
- A name such as `looprail run checks` (no folder, no `.toml` or `.json` ending, and no such file in the working directory) runs the looprail with that file name or `name` from the project's `.agents/looprails` or the home's. If both have one, `run` asks which, and `--std` fails at once.
- `runs` at a terminal opens the runs, newest first, titled with how many there are, such as `Runs (7 of 42) · state: failed · sort: started ↓`. Each input takes one line of the table, its value cut to 100 characters; a run's page shows it in full. `/` and `?` search forward and back as you type (Enter keeps the match, Esc goes back), and `n` and `N` repeat the search, wrapping around the list. A search looks in each run's id, looprail, file, state and full input values, and ignores case unless it has an uppercase letter. `f` cycles the state filter (all, unfinished, passed, failed, resumable), `s` the sort (started, looprail, state, run), `S` flips its direction, and `u` rereads the runs, keeping all of that. `runs resume`'s run picker searches the same way.

| Exit | `run`                                                             | `validate`                                 | `doctor`                              | Other                                                                |
| ---- | ----------------------------------------------------------------- | ------------------------------------------ | ------------------------------------- | -------------------------------------------------------------------- |
| 0    | Every step passed or was skipped.                                 | The file and every file it runs are valid. | Every harness and model checked out.  | Done.                                                                |
| 1    | A step failed and the file sent it nowhere else.                  |                                            | A harness or model failed.            |                                                                      |
| 2    | The invocation or the file was wrong, or the run could not start. | The file or a file it runs is not valid.   | The invocation or the file was wrong. | The invocation was wrong, or a folder that exists could not be read. |

`mcp` exits 0 when stdin ends, 1 when the session fails, and 2 when the invocation is wrong. A run it started stops on its own soon after the server dies ([MCP.md](looprail/MCP.md)).

`install` exits 0 when every file was written or already right, 1 when a file could not be merged, and 2 when the invocation is wrong. It writes for Grok and pi only when it finds them ([the install guide](docs/looprail-install.md#let-an-agent-run-looprails)).

`spec` prints the looprail file format:

| Call | Prints |
| ---- | ------ |
| `spec` | The index, which says what a looprail is and names every page. |
| `spec <page>` | That page, such as `kinds/api`. |
| `spec --all` | Every page as one document. |
| `spec --json` | The format as a JSON Schema. |

It exits 0 on success, 2 for a page that does not exist (the error names the pages) or a wrong invocation, and 1 when it cannot print. The MCP tool `get_looprail_file_spec` serves the same pages.

**Limits.** All runs in your home share a limit per step kind, whichever terminal, server or program started them. At most 30 agent steps (`agent`, `agent-gate`), 10 shell steps per CPU (`shell`, `shell-gate`), 50 `mcp` steps and 50 API calls (`api`, `decision-model`) run at once. A step whose kind is full waits for a free slot and says so on stderr. No run is refused for how many runs there are.

`--kind-limit kind=N` (repeatable) sets a kind's limit, for `run` and for `mcp`. A looprail's own `[limits]` (or `--limit`) also cap its run. The slots are lock files under `~/.looprail/slots/<kind>/`, so a run that dies gives its slots back.

**`render`** draws a looprail, and every looprail it runs, as one HTML page that needs no network. Use it to read a looprail without running it. The page has an Overview and a Graph, and picking a step shows what it reads and writes, its `needs`, `when`, `for_each` and `on_fail`, and its whole brief with `{{ }}` references as written. The address names the step, so you can link to it. Without JavaScript the page shows every step's card.

| Flags          | What it does                                                                                                                                                                                                                   |
| -------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| none           | Writes `looprail-<name>-*.html` to the temp dir, prints its path and opens it with `$BROWSER`, else `xdg-open` (Linux, with a display) or `open` (macOS). If none opens, serves it on `http://127.0.0.1:<port>/` until Ctrl-C. |
| `--raw`        | Prints the page to stdout. Writes and opens nothing.                                                                                                                                                                           |
| `--out <file>` | Writes the page to the file. Opens nothing.                                                                                                                                                                                    |

- `--raw` and `--out` together are exit 2. A file that does not load prints validate's errors on stderr and exits 2, before anything is written.
- Given a folder, `render` draws its `.toml` and `.json` files on one page, with an index and a picker, but not those of its subfolders. The page is named after the folder.
- A file in the folder that does not load is listed with its errors, which also go to stderr. The exit is 0 when at least one looprail rendered, and 2 when none did or the folder holds no looprail file.
- With no argument, `render` draws the `.agents/looprails` folder of the current directory, and exits 2 when there is none.

`looprail version` prints `YYYY.MM.DD-HHMMSS-<short commit>` and the spec version the binary reads, as `2026.11.18-211747-f971f89 (spec 0.1.0)`. A plain `go build` prints `dev` in place of the first.

## A run

`run` without `--std` or `--web` is the terminal UI. It needs a terminal on stdin and stdout, and a looprail file, and exits 2 otherwise.

It first asks for each static input that is missing or wrong. If the run folder holds a checkpoint and you passed neither `--continue` nor `--fresh`, it asks whether to continue.

While the run goes, you see the step list, a pane following the running step, and any question at the bottom. The title line shows tokens and what the agents changed and read, as in `changes: +12 -3, 4 files read`. Those counts come from their tool calls, not git.

Ctrl-C stops the run and, when a checkpoint was kept, prints the command that continues it.

`runs` lists the run folders in the runs folder (`LOOPRAIL_RUN_DIR`, below), newest first. `runs resume` continues one that has a checkpoint. Name the run or a prefix of it. With no name, at a terminal, it asks you to pick.

### In a browser

`run --web` runs the looprail from a page in your browser. It takes the same flags and arguments as `run` and needs no terminal. `--web` with `--std` is exit 2.

- **Address.** It serves on a free port of `127.0.0.1`. `--addr` picks another port or address, for this machine only (`127.0.0.1`, `localhost` or `::1`): `8080`, `:8080`, `localhost:8080` or `[::1]:8080`. Any address other machines could reach, such as `0.0.0.0:8080` or a LAN address, is exit 2.
- **Opening.** It prints the address on stderr and opens it as `render` does, with `$BROWSER`, else `xdg-open` or `open`. If none opens it, it says so and keeps serving.
- **Who can answer.** The address holds a random token. The server listens for this machine only and refuses a post from another site. So only a page on this machine that knows the address can answer.
- **Output.** Commands' output goes to stderr, as with `--std`.

The page offers:

- **Questions at the top**, in every view: missing inputs, questions from steps, and whether to continue from a checkpoint. More than one can be open at once.
- **Graph**, the opening view, with Follow live on: the steps, a searchable list, and each step's live output, files, tokens and attempts.
- **Overview:** open questions first, then the work grouped by top looprail step and by state.
- **A failure modal** with the error, the `summary`, and a button per choice, each posting `{"id", "action"}`. Click a failed box, or Answer the failure, to open it.
- **Keys** on desktop: the arrow keys or `j` and `k` move between steps, `Esc` goes back to the graph, and `/` filters.

A step keeps its first attempt and its latest four. Its Files lists stop at 200 entries and say how many they left out. Links such as `#step-w.ci` open a step.

A page you reload gets the whole state, then live changes. When the run ends, looprail waits up to five seconds for open pages to get the last event, then exits with the run's exit code. Ctrl-C stops the run and keeps its checkpoint.

`status --web <run folder | run id>` serves the same page for a run started elsewhere, such as through `looprail mcp`, with `--addr` as above. It reads the run folders about once a second, so it shows every step change but not live lines. It never answers: answer where the run was started. It exits as `status --watch` does, and Ctrl-C stops following, never the run. `--web` with `--json` or `--watch` is exit 2.

## Checkpoints

`checkpoint.json` records the looprail's hash and `spec_version`, the hashes and spec versions of the files it runs, the hashes of the briefs it reads, the static inputs, and what finished in each step. When a file moved to another spec version, `--continue` names both, as in `the looprail changed from spec 0.1.0 to 0.2.0 since the checkpoint`.

- `--continue` skips what the checkpoint marks finished. A step that was still running runs again from where it stopped. An agent step starts a new session.
- `--force`, with `--continue`, continues even when the looprail, a brief or the inputs differ, and prints what differed. Without `--force`, a difference is exit 2, before any step.
- `--fresh` starts from the first step and moves the old record into `previous/`.
- `--redo <step>`, with `--continue`, runs that step and every step that needs it again.
- A run that passes removes its checkpoint. An interrupted run keeps the work it finished.

`--continue` and `--fresh` cannot be passed together.

## Changing a step for one run

`--set` changes a step for one run without editing the file. Repeat the flag as needed.

| Form                                                                                                    | Changes                                                                    |
| ------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------- |
| `--set <step> model=<model>,command=<command>,idle_limit=<limit>`                                       | An agent step's harness, model or [`idle_limit`](docs/spec/kinds/agent.md) |
| `--set <step> env.NAME=value`                                                                           | One variable of the step's `env`                                           |
| `--set @<agent> model=<model>,provider=<provider>,command=<command>,llm=<index>,config.<option>=<value>` | Pins a named agent for the whole run                                       |

Examples: `--set code idle_limit=10m`, `--set '*' idle_limit=unlimited`, `--set @coder llm=1`.

- `*` is every agent step. A step named on its own wins over `*`.
- A command with a space in an argument is a JSON array: `command=["my agent","--flag"]`.
- `env.NAME` comes last in its `--set`, because the value may contain a comma. Each variable takes its own flag.
- `PATH`, `PWD` and names starting with `LOOPRAIL_` are refused.
- A step that names a named agent takes no `model` or `command` of its own.
- `looprail validate --set ...` checks the sets without running anything.

The checkpoint does not record the `--set`s, so a continue may pass different ones. looprail writes no `env.*` value into the run folder.

## Shell and agent steps

**Shell steps.** Each `run` entry runs through `sh -c`, with stdin closed. Its output goes to the run folder and, with `--std` or `--web`, to stderr, never to stdout. `$LOOPRAIL_OUTPUTS` names the step's outputs file and `$LOOPRAIL_CURRENT_RUN_DIR` the run folder ([Outputs](docs/spec/outputs.md)).

**Agent steps.** A step writes its harness inline, `agent = { command = [...], model = "..." }`, or names an agent, `agent = { name = "coder" }`. A named agent is an `[agents.<name>]` table with a `lifetime` (`step`, `item` or `run`: how long its session lives) and an `llm` list of models to try. [The agents page](docs/spec/agents.md#named-agents) has every field, [its rules page](docs/spec/rules/agents.md) every load rule, and [`testdata/code-loop`](looprail/internal/cli/testdata/code-loop/code-loop.toml) an example.

`agent.provider` resolves to the file's `[harnesses.<name>]` first, then a built-in harness. A `command` set as well wins. The step's agent limit is `agent.<command[0]>`, so `provider = "grok"` counts against `agent.grok`.

If the harness does not offer `agent.model`, the step asks a person which model to use. looprail allows every tool call the harness asks about.

**Usage limits.** A usage or rate limit fails the step with the outcome `limited`. `on_fail` does not loop on it, and the step goes to its failover. A turn is `limited` when:

- the harness's error has the `errorKind` `rate_limit`, `overloaded`, `billing_error` or `account_on_hold`
- its message starts with `API Error: 429` or `API Error: 529` (claude-agent-acp sends a 529 with the kind `server_error`)
- an error with no `errorKind`, or a turn with any stop reason except `refusal` (`end_turn` included), has a last line that starts like a limit notice, such as `You've hit your limit`

An error that only mentions a 429, a quota or a rate limit further in is still a crash.

**Background tasks.** looprail declares the AIR `asyncTasks` capability (`_meta.jetbrains.air` in the client capabilities). A harness that advertises it back, as claude-agent-acp does, reports what it runs in the background. The step keeps going until those tasks end, and takes the JSON from the agent's last message. While it waits, the step event's `waiting` says why. A wait that passes the step's `idle_limit` (1h by default, or `unlimited`) with no update fails the step, which goes to its failover. looprail does not declare `backgroundSubagents`, so a background subagent still holds `session/prompt` open until it settles.

**Environment and files.** The harness gets looprail's environment, with the step's `env` merged over it, then `LOOPRAIL_CURRENT_RUN_DIR`. Each run of an agent step writes `prompt.md`, `reply.md`, `usage.json` and `harness.log` into its folder under `steps/<step>/<loop>/`, plus `tasks.jsonl` if its harness reported background tasks.

Two variables in looprail's own environment limit agent steps. A step's `env` can't set them. A program that starts runs can set both.

- `LOOPRAIL_MODELS` is a comma-separated list of the only models agent steps may use. A step on another model fails before its harness starts, and a step that names no model gets the first. A model a person picks must be on the list too. Unset, every model is allowed.
- `LOOPRAIL_MCP_SERVERS` is a JSON array of stdio MCP servers every agent session gets, each `{"name", "command", "args", "env"}`. `env` names variables of looprail's environment to pass on, so their values stay out of the array.

A looprail step's looprail gets its own run folder. On stdout its steps are named `<looprail step>[<item>]/<step>`. Answer such a question by that name or by its id.

### The Nix dev shell

```toml
[config]
enable_nix = true
```

With `enable_nix` on, the whole run happens inside the Nix dev shell of the directory it started in, so every step has that shell's tools. Nix sets the shell up once, before the first step. [The file page of the spec](docs/spec/file.md#the-nix-dev-shell) has the details.

- `run`, `runs resume` and runs the MCP server starts all enter it. Only the file given to `run` counts, not the file of a `looprail` step.
- `run` looks for `flake.nix`, then `shell.nix`, only in the directory it was invoked from. Neither the looprail file's folder nor `--dir` changes that.
- A `flake.nix` uses `nix develop <dir> -c`, and needs `nix` even if a `shell.nix` sits beside it. A `shell.nix` uses `nix-shell <dir>/shell.nix --run`.
- When `IN_NIX_SHELL` is set, to any value, the run stays where it is.

If the shell cannot be entered, `run` prints one of these on stderr and exits 2 before any step. `<dir>` is the directory's absolute path.

- `Missing Nix installation but enable_nix is on`: the tool the shell file needs is not on `PATH`, `nix` for a `flake.nix` or `nix-shell` for a `shell.nix`.
- `enable_nix is on but <dir> has neither a flake.nix nor a shell.nix`: the directory has no shell file.
- `enable_nix is on but <dir> could not be checked for a Nix shell: <reason>`: looking for a shell file failed, as on a symlink loop.
- `looprail: enable_nix is on and the looprail cannot be read again inside the Nix shell; pass a regular file, or start the run inside the shell`: the looprail came from stdin or a pipe.
- `looprail: entering the Nix shell: <reason>`: the shell's command could not be started.

[`looprail doctor`](#doctor) shows whether `nix` and `nix-shell` are on `PATH`.

## validate and list

`validate <looprail>` loads the file and every file its looprail steps run, and lists every error by field. Nothing runs. It exits 0 when the file is valid, 2 otherwise.

- `--set` (steps and `@agent`) is checked against the file, and its errors are listed too.
- `--json` prints each error with `field`, `message` and the `rule` it breaks ([the load rules](docs/spec/rules/README.md)).
- A valid file that sets a deprecated field gets a warning line for it, such as `warning: step.x.foo is deprecated since 0.3.0 (LRP-0007); use bar`, and still exits 0. A warning for a file a looprail step runs starts with that file's path. With `--json` the warnings go to stderr.

`list` shows the looprails in `<dir>/.agents/looprails` and in `~/.agents/looprails`. `--global` shows only the global ones. A file that does not load is listed with its errors, and the command still exits 0. A name that more than one file has is marked as a clash. `--json` gives each input in the shape of a `--std` inputs field.

## doctor

`doctor <looprail>` validates the file, applies any `--set`, then starts each harness and model the file names and checks the model is offered. It runs no step, and exits 1 when a line fails.

With no looprail it checks the five built-in providers: `claude-agent-acp`, `codex-acp`, `grok agent stdio`, `goose acp` and `pi-acp`. A harness that is not installed is not a failure. One that is installed and does not start is.

It also says whether `nix` and `nix-shell`, the tools of [`enable_nix`](#the-nix-dev-shell), are on `PATH`. A missing tool never fails `doctor`.

It warns of each deprecated field the looprail and the files it runs set, or with no looprail, the project's looprails in `.agents/looprails`, as `validate` does. A warning never fails `doctor`, and with `--json` the warnings go to stderr.

`--json` prints the same checks as one object, including the models a step could switch to. Its `harnesses` list the built-in providers, then each harness the file names. Its `nix` list has one entry per tool, with `tool`, `found` and, when found, `path`. Fields may be added later, but none is renamed or removed, and an empty array is `[]`, never `null`.

## Run folder

`LOOPRAIL_RUN_DIR` names the runs folder. Unset or empty, it is `.tmp/agents/looprail/runs`. A relative value is relative to the working directory. Each run gets `<LOOPRAIL_RUN_DIR>/<looprail file name>-<hash>`, and the hash also covers the working directory.

`run`, `runs`, `runs resume`, `status` by run id, `statusline`, `hook post-tool-use`, `mcp` and the pi extension all look for runs there.

Set it to an absolute path and every project shares the folder. `runs` and `statusline` then show all their runs, and `runs resume` and `status --web` find a run's project from its `state.json`. An `mcp` server lists only its own project's interrupted runs, and a global one (`--global`) lists them all.

| Path                   | Holds                                                                                                               |
| ---------------------- | ------------------------------------------------------------------------------------------------------------------- |
| `state.json`           | The looprail, the folder it started in, its hash, the inputs, and every step's status. Replaced after every change. |
| `events.jsonl`         | Every step event, question and answer, with its time.                                                               |
| `steps/<step>/<loop>/` | That run of the step: logs and outputs.                                                                             |
| `checkpoint.json`      | What finished, for `--continue`.                                                                                    |
| `previous/<started>/`  | The record of an earlier run in the same folder.                                                                    |

`status --dir <folder>` prints the step list from `state.json`, with no running process needed. You can also name the run by its id, as `looprail runs` lists it. `--json` prints the record and the checkpoint.

`status --watch` follows a run from any terminal, for a harness such as Zed that shows no progress. It updates about once a second, and away from a terminal it prints one line per change. You answer questions in the harness. It exits 0 when the run passed, 1 when it failed, and 2 for a wrong invocation or a folder it cannot read. Ctrl-C stops watching (exit 130), never the run.

`statusline` and `hook post-tool-use` show runs in Claude Code without involving the model ([what they print](docs/looprail-install.md#claude-code)). Both read Claude Code's JSON on stdin and only the run folders, never the MCP server. On any error they print nothing and exit 0, so they never break the prompt. `hook post-tool-use` prints `{"systemMessage": ...}`.

`looprail run` holds `run.lock` while it writes the record, and `looprail mcp` holds `mcp.lock` while a run's child process lives. A record with no exit code and neither lock held belongs to a process that died. `status --watch` then says so, prints the command that continues the run, and exits 1. `looprail mcp` lists the run as `interrupted`.

## In this repo

[AGENTS.md](AGENTS.md) says how work on this repo runs. Inside `nix develop`, `looprail-dev check <name>` or `looprail-dev check all` run the read-only checks. [Repository checks](docs/checks.md) lists them and the opt-in pre-commit setup.

The repo's looprails live in `.agents/looprails/`. Run them from the main checkout, inside `nix develop`. Their shell steps call only `looprail-dev`, the build from when the shell was entered. After a change to `nix/dev/looprail-dev/`, re-enter `nix develop` (or `direnv reload`), or a loop runs the old command.

Nothing commits or pushes unless the table says so, and only `ci-fix.toml` waits on GitHub CI. The coder agent keeps one session per ticket (`lifetime = "item"`). The other agents get one per step (`lifetime = "step"`).

| File                 | What it does                                                                                                     |
| -------------------- | ---------------------------------------------------------------------------------------------------------------- |
| `checks.toml`        | Runs every `looprail-dev check` at once. A failed check leaves `.tmp/checks/<name>.failure`.                     |
| `implement.toml`     | An Opus coder does `task` in `worktree`. Check failures go back to it at most 20 times, then a person is asked.  |
| `review.toml`        | A Sonnet review against main. An audit sorts findings into `must_fix`, `optional_fix` and `ignore`.              |
| `code.toml`          | `implement.toml`, then `review.toml`. Must_fix findings go back once, then a person is asked.                    |
| `worktree.toml`      | Makes `<worktrees_root>/<branch as one folder name>` on a new branch from an up-to-date origin/main, tracking nothing. |
| `merge-main.toml`    | Merges origin/main into a clean checkout's branch and commits. Conflicts and broken checks go to `code.toml`. Never pushes. |
| `docs-sync.toml`     | Agents update the docs a change made stale, then `looprail-dev gen` runs.                                        |
| `single-ticket.toml` | Takes one issue to a merged pull request: it commits, pushes and merges, then removes its worktree and branch.   |
| `wave-tickets.toml`  | Runs `single-ticket.toml` on each wave's open tickets at once, one wave after another.                           |
| `plan-waves.toml`    | A Fable planner splits `task` or `issue` into tasks and waves. With `create_issue`, it files them.               |
| `release.toml`       | On a clean main with gh logged in, builds and publishes the GitHub release `looprail-<version>`.                 |
| `ci-fix.toml`        | When main's latest `main-checks` run is red, fixes it on a branch and merges the fix once CI passes on it.       |

- `implement.toml` takes `feedback`. With that, or with must_fix findings a review left, the coder only fixes those.
- `review.toml` writes `.tmp/review/findings.md` and `.tmp/review/optional-findings.md`, and posts nothing to GitHub.
- `docs-sync.toml`'s `against` is `HEAD` (the default) for the uncommitted change, empty for everything since the merge-base with origin/main, or a commit or tag.
- `single-ticket.toml` runs `code.toml`, opens a draft pull request, and runs `docs-sync.toml` and `merge-main.toml`. It merges with a merge commit, which closes the issue, and deletes the branch on origin. A refused merge goes back to merge-main at most twice. What the reviews left goes into one follow-up issue.
- `wave-tickets.toml` starts a wave once every earlier ticket is closed, and reports in `.tmp/waves/report.md`.
- `plan-waves.toml` prints its plan to `.tmp/scope/plan.md`. A plan that breaks a rule goes back at most 3 times. Tasks in a wave touch no file in common. It gives back the `waves` string `wave-tickets.toml` takes.
- `ci-fix.toml` does nothing when main's CI is green. Otherwise it runs `code.toml` on `fix/ci/<short sha>` with the failing jobs and logs as the task, opens a draft pull request, and dispatches `main-checks` on the branch. A red run goes back to the coder at most 20 times; a run it cannot judge, such as gh failing or a timeout, stops the loop instead. It merges with a merge commit only once every job passed on the branch's pushed commit, then removes the worktree and branch.
- `release.toml` fast-forwards main. When looprail changed since the last release, it runs `docs-sync.toml` and commits and pushes the docs to main.

```
looprail run .agents/looprails/worktree.toml '{"branch": "feature/123/named-agents"}'
looprail run .agents/looprails/code.toml '{"task": "Add a --json flag to looprail validate", "worktree": ".worktrees/feature-123-named-agents"}'
looprail run .agents/looprails/single-ticket.toml '{"issue": 123}'
looprail run .agents/looprails/plan-waves.toml '{"issue": 123, "create_issue": true}'
looprail run .agents/looprails/wave-tickets.toml '{"waves": "16,17;19,20,21"}'
looprail run .agents/looprails/merge-main.toml '{"worktree": ".worktrees/feature-123-named-agents"}'
looprail run .agents/looprails/docs-sync.toml '{"against": ""}'
looprail run .agents/looprails/release.toml
```

Static and live HTML pages show the looprail version at the top right. Release versions use the UTC commit timestamp, `YYYY.MM.DD-HHMMSS-<sha>`. Dirty Nix builds keep their suffix, and plain Go builds report `dev`.
