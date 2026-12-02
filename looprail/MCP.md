# MCP

<img src="../assets/looprails.svg" alt="Looprail" width="160" align="right">

`looprail mcp` is an MCP (Model Context Protocol) server over stdio. It lets an agent validate, list, start, watch, answer, stop and resume looprail runs through tools. Stdout carries MCP messages only. The server's own lines go to stderr.

```
looprail mcp [--dir path] [--global] [--kind-limit kind=N]...
```

- `--dir` is the project folder, by default the folder the server started in. Relative looprail paths are relative to it, and every run works in it.
- `--global` uses the home directory. Run folders go under `~/.looprail/runs`, and `list_looprails` lists only `~/.agents/looprails` unless asked for both.
- `--kind-limit kind=N` (repeatable) caps how many steps of one kind run at once across every run in your home, whichever server or terminal started them, as [Limits across runs](../docs/guide/run-control.md#limits-across-runs) says. The server passes it on to each run it starts. The old `--max-concurrent-runs` is still accepted, and ignored with a warning.

The server runs until stdin ends, then cancels every run it owns and exits 0. A wrong invocation exits 2. `looprail install` registers it with Claude Code, Codex, Grok, goose and pi. Restart the session of the harness (the agent program) afterwards. Each run is a child process, `looprail run --std`, in its own run folder, `<LOOPRAIL_RUN_DIR>/<file name>-<8 hex digits>` (`.tmp/agents/looprail/runs` when that is unset).

- `cancel_looprail` sends SIGINT to the run's process group, so its checkpoint (its record of what finished) is kept, and SIGKILL after 10 seconds if it has not stopped.
- A run found at startup is listed as its record says it ended: `interrupted` when it stopped before it finished, `cancelled` when a signal or the client stopped it, or else `failed`, with its exit code and an error naming it. Its note says where it was found. It is never started again on its own.
- A run another process runs, such as `looprail run --detach`, a terminal or another session's server, is a foreign run. The server finds it in the runs folder on each `get_looprail_status`, however late it started, and reads it from its run folder as `looprail status` does: its state, steps table, tokens, changes, operator notes and open questions, and its outputs once it ended. `run_id` is its id or the path of its run folder, which must be a folder of the project's runs folder. The answer marks it with `foreign` and the process id in its note, and `wait_seconds` returns when the record changes. While its record does not yet say it ended, it is `running` or `needs_input`, never `interrupted` or `failed`; once its record says how it ended, it shows that end, even while its process still holds `run.lock`. The server only reports it: `cancel_looprail`, `resume_looprail` and `provide_looprail_input` refuse it, naming the process, and a person cancels or answers it with `looprail answer` or in the terminal that runs it. `ask_operator` and `reflect` work as for any run. Once the process ends, it is a stopped run as any other, and `resume_looprail` continues it if it left a checkpoint. With no `run_id`, the listing holds the foreign runs that are live, left a checkpoint, or were reported once.
- If the server dies, its runs stop within about 10 seconds, on macOS too. On Linux the kernel also sends them SIGTERM. The server marks its runs with `LOOPRAIL_KILL_AFTER` and `LOOPRAIL_VIA=mcp`, which the run unsets so its steps never inherit them.

A run waits on a pending request of one of three kinds:

| Kind | Carries | Answer with |
| --- | --- | --- |
| `inputs` | the form's schema | `inputs` |
| `question` | the question id, its choices and, for a failure, what failed; a step's agent's question with its kind, its options or its form's schema, its default, its attachments and the operator's proposal | `action`, `text` or both; an agent's question also takes `values` in its kind's shape, `files`, or the action `decline`, and `action` or `text` alone answers only a `text`, `confirm` or `choice` one |
| `checkpoint` | | `continue`, true or false |

A question leaves the pending requests when its step, or its item of a `for_each` step, stops running without an answer, as when the step times out. An answer that cannot be written to the run leaves its request pending. A run with an operator sends a failure's question again, under the same id, once the operator responded: the request takes its response and its choices, `fix` among them when it proposed a fix step, and no second request opens. A status names the run by its title, a person's over the one the operator set, and shows the operator's note on each step's line, its state, and its response under the request, above the choices, with the full command or brief of a proposed fix and the call that gives the recommended answer. The operator recommends and the user decides: nothing answers on its own. When the operator failed, the status says so and the question stands as it would with no operator.

## Tools

Each tool answers in plain text. Tools that report a run, a listing, capacity, a file's validation or a migration plan add the same as JSON in a second text block. A status answer, from `get_looprail_status`, `start_looprail`, `resume_looprail`, `cancel_looprail`, `provide_looprail_input` or a looprail's own tool, ends with one more text block: the line `looprail-run: <run_id> <state> <done>/<total>`, one per run for a listing, whose shape stays the same for a program to read, and for one run `cursor: <n>`, which `get_looprail_status` takes as `since`. A tool that cannot do what it was asked answers with an error result.

`get_looprail_status` and the tools that answer with a status take `detail`: `brief`, `normal` or `full`, the default, which is the status as it always was. With no `run_id`, `get_looprail_status` lists one line per run, filtered by `state` and `limit`. `wait_for` says which change of the run ends a wait, and a wait on one run never ends for another run's change. The guide, `looprail://guide`, gives each in full.

The five status tools declare an `outputSchema` and answer with `structuredContent` too: the runs with their steps, pending requests and machine line, the cursor, the changes since a cursor and the call to make next. The text stays its rendering. Both follow `detail`: only `full` copies the whole status into the JSON block, as it always did. A `brief`, `normal` or `since` answer and a one-line listing give in the JSON block and in `structuredContent` only what their text shows, and while the steps fit on one line, only the steps that run or failed.

Claude Code (client name `claude-code`) gets no JSON block, no `structuredContent` and no `outputSchema` unless it declares the App UI extension, because it shows every block as it is, and only `structuredContent` when an answer has it. Its status line and hook read the run id from the `looprail-run:` line. A client that asks for a protocol version older than `2025-06-18`, which has no structured content, gets no `structuredContent` and no `outputSchema` either.

The last output in a status leaves out colour codes and the harness's debug lines (claude-agent-acp's `[session/...]` timings, the info logs of ACP, the protocol looprail uses to talk to the harness). A shell step with a `description` shows it as its input.

<!-- BEGIN generated tools -->
| Tool | Arguments | Does |
| --- | --- | --- |
| `validate_looprail` | `file` | Load a looprail file and every looprail it runs, and list what is wrong with each, naming the field. |
| `list_looprails` | `dir`, `scope` | List the looprails in .agents/looprails of the project and of the home directory, with their inputs. |
| `start_looprail` | `file`, `inputs`, `mode`, `wait_seconds`, `unattended`, `detail` | Start a run of a looprail file, wait up to wait_seconds (5 by default) for its first change, and answer with its run_id and status (full unless detail says brief or normal): the steps to show the user, what it waits for, and the call to make next. When inputs are missing or wrong the run is awaiting_inputs, and its pending request carries the input form's schema. A progressToken gets progress notifications while it waits. |
| `resume_looprail` | `run_id`, `unattended`, `detail` | Continue a cancelled, failed or interrupted run from its checkpoint, in its own run folder. |
| `cancel_looprail` | `run_id`, `detail` | Stop a run: interrupt its process and everything it started, and keep its checkpoint so resume_looprail can continue it. |
| `get_looprail_status` | `run_id`, `step`, `wait_seconds`, `wait_for`, `detail`, `since`, `state`, `limit` | Report a run by run_id, or list the runs, one line each. |
| `get_looprail_events` | `run_id`, `after`, `limit` | Report a run's events as JSON, oldest first, with its static inputs and status: with after, the cursor an earlier answer gave, the events after it, else the last ones. |
| `provide_looprail_input` | `run_id`, `id`, `inputs`, `text`, `action`, `values`, `files`, `continue`, `detail` | Answer a run's pending request: inputs for its input form, action (one of the question's choices, such as retry, skip, stop, feedback or ask for a failed step, or fix once the run's operator proposed a fix step, or finish or close for the operator's question of the turns it has queued once the run ended), text or both for a question (id names the question), or continue for a checkpoint. A step's agent's question also takes values in its kind's shape (a string for text, true or false for confirm, an option id for choice, a list of option ids for multi_choice, an object of the schema's fields for form), files, which are copied into the run folder, or the action decline, which leaves the answer to the agent; an answer the run refuses, as values of the wrong shape, is an error that says why, and the question still waits. A client that sends only text or action still answers a text, confirm or choice question. A question the operator responded to carries its recommended answer, and an agent's question its proposal, and the status gives the call that answers with it; only a person decides to make it. With fix, text replaces the proposed command or brief. |
| `ask_operator` | `run_id`, `question` | Ask the operator of a running or ended run a question, such as what is going on, and answer with what it says. |
| `reflect` | `run_id` | Have the operator of a run that ended look back at it, and answer with its reflection: a table per step (time, loops, retries, tokens), what went well, what was slow or broke, the changes it proposes to the looprail and its briefs as a diff, and the fix steps worth keeping in the file. It is refused while the run goes, and needs the run's looprail to enable an operator. The reflection is also written to operator/reflection.md, and operator.reflect is recorded in the run's log. It needs no git and opens no pull request; a change it proposes takes a new run, since a resume is refused once the file changed. |
| `get_looprail_capacity` | none | Show the active runs, the steps of each kind (agent, shell, mcp, api) running in your home against their kind limits, and per limit key the slots in use and waiting, summed and per run, with each run's own max_parallel. |
| `get_looprail_file_spec` | `page` | Return the looprail file format, one page at a time. |
| `get_looprail_guide` | none | Return the guide to running, writing, updating, stopping and resuming looprails, the same text as the resource looprail://guide. |
| `get_looprail_migration` | `file`, `from`, `to` | Return the migration guides that move a looprail file to the spec this looprail reads. |
| `migrate_looprail` | `file`, `write` | Move a looprail file of an older spec major, and every looprail it runs, to the spec this looprail reads, by the automatic steps of the migration guides. |
| `get_looprail_cli` | `command` | Return the looprail command line as JSON, the same as looprail help --json: each command's arguments, flags, exit codes and the JSON Schema of its --json output. |

### `validate_looprail`

Load a looprail file and every looprail it runs, and list what is wrong with each, naming the field. The same as looprail validate.

| Argument | Required | Type | What |
| --- | --- | --- | --- |
| `file` | yes | string | the looprail file, absolute or relative to the project folder |

```json
{"file":".agents/looprails/release.toml"}
```

### `list_looprails`

List the looprails in .agents/looprails of the project and of the home directory, with their inputs. The same as looprail list.

| Argument | Required | Type | What |
| --- | --- | --- | --- |
| `dir` | no | string | the project folder whose .agents/looprails is the project scope; the server's folder by default |
| `scope` | no | string | all lists the project and the global looprails, global only the global ones; all by default, or global when the server was started with --global |

```json
{"scope":"all"}
```

### `start_looprail`

| Argument | Required | Type | What |
| --- | --- | --- | --- |
| `file` | yes | string | the looprail file, absolute or relative to the project folder |
| `inputs` | no | object | the looprail's static inputs; leave out to have the run ask for them |
| `mode` | no | string | fresh starts from the first step (the default); continue resumes the latest stopped run of this file with a checkpoint, and with these inputs when they are given |
| `wait_seconds` | no | integer | once the run has started and while it is running and asks for nothing, wait up to this many seconds for a change before answering: default 5, 0 answers at once, at most 300 |
| `unattended` | no | boolean | true when nobody will answer the run, as in CI or cron: a failure that would ask a person, a human step and an agent's ask_human question stop the run instead, and missing inputs fail it; for this start only |
| `detail` | no | string | how much of the status the answer gives: brief (the head line, the steps on one line, what the run waits for and Next), normal (without the commands that follow the run, Details and the last output) or full (every part, the default) |

```json
{"file":".agents/looprails/release.toml","inputs":{"version":"1.4.0"},"wait_seconds":5}
```

### `resume_looprail`

| Argument | Required | Type | What |
| --- | --- | --- | --- |
| `run_id` | yes | string | the run's id, as start_looprail or get_looprail_status gave it |
| `unattended` | no | boolean | true when nobody will answer the run, as start_looprail's unattended says; for this resume only, as a run does not keep it |
| `detail` | no | string | how much of the status the answer gives: brief (the head line, the steps on one line, what the run waits for and Next), normal (without the commands that follow the run, Details and the last output) or full (every part, the default) |

```json
{"run_id":"release-3f9a01c2"}
```

### `cancel_looprail`

| Argument | Required | Type | What |
| --- | --- | --- | --- |
| `run_id` | yes | string | the run's id, as start_looprail or get_looprail_status gave it |
| `detail` | no | string | how much of the status the answer gives: brief (the head line, the steps on one line, what the run waits for and Next), normal (without the commands that follow the run, Details and the last output) or full (every part, the default) |

```json
{"run_id":"release-3f9a01c2"}
```

### `get_looprail_status`

Report a run by run_id, or list the runs, one line each. detail is brief, normal or full (the default); since, the cursor an earlier answer ended with, gives only what changed. wait_seconds waits for a change (60 to 120 while a run goes), wait_for for which. The guide has the rest.

| Argument | Required | Type | What |
| --- | --- | --- | --- |
| `run_id` | no | string | the run to report, by its id or the path of its run folder in the project's runs folder, including a run another process started, such as looprail run --detach; when left out, one line per run the server owns and per live or interrupted one it found there |
| `step` | no | string | with run_id, a step of the run, such as code or single[0]/review, whose files read and edited and commands run the status lists; no step lists them when left out |
| `wait_seconds` | no | integer | when the run is running and asks for nothing, wait up to this many seconds for a change before answering: default 5, 0 answers at once, at most 300 |
| `wait_for` | no | string | what ends the wait before wait_seconds is up: any change of the run (any, the default), a step starting or finishing or the state changing (step), the state changing (state), or a request opening or the run ending (input) |
| `detail` | no | string | how much of the status the answer gives: brief (the head line, the steps on one line, what the run waits for and Next), normal (without the commands that follow the run, Details and the last output) or full (every part, the default); with no run_id, full gives every listed run's full status in place of one line each |
| `since` | no | integer | with run_id, the cursor an earlier status of the run ended with: the answer gives the head line, the steps on one line, the steps started or finished and the requests opened or answered since then, what the run waits for and Next, at once when something already changed; a cursor the run no longer knows gives the full status |
| `state` | no | string | with no run_id, list only the runs in this state, such as running or needs_input, or live for every run that is awaiting_inputs, running or needs_input |
| `limit` | no | integer | with no run_id, list at most this many runs, the latest; 20 by default |

```json
{"run_id":"release-3f9a01c2","detail":"brief","wait_for":"step","wait_seconds":120}
```

### `get_looprail_events`

Report a run's events as JSON, oldest first, with its static inputs and status: with after, the cursor an earlier answer gave, the events after it, else the last ones. Its cursor is the number of the last event it gives, and dropped counts the events after the cursor the server no longer keeps.

| Argument | Required | Type | What |
| --- | --- | --- | --- |
| `run_id` | yes | string | the run's id |
| `after` | no | integer | the cursor an earlier answer gave: the events after it, oldest first; the last events when left out |
| `limit` | no | integer | how many events, 50 by default |

```json
{"run_id":"release-3f9a01c2","after":120,"limit":50}
```

### `provide_looprail_input`

| Argument | Required | Type | What |
| --- | --- | --- | --- |
| `run_id` | yes | string | the run that waits |
| `id` | no | string | the pending request's id, such as q2; may be left out when only one request of that kind is open |
| `inputs` | no | object | answers an inputs request: values for the input form's fields |
| `text` | no | string | answers a question with text; with action, a note beside the choice, the feedback a retry runs the step again with or the agent is told, or the question an ask puts to the agent; with fix, the command or brief that replaces the one the operator proposed; with values, a note beside them |
| `action` | no | string | answers a question with one of its choices, such as retry, skip, stop, feedback or ask for a failed step, or fix once the run's operator proposed a fix step, or finish or close for the operator's question of the turns it has queued once the run ended; an agent's question also takes decline, which leaves the answer to the agent |
| `values` | no | any | answers an agent's question with a value of its kind: a string for text, true or false for confirm, an option id for choice, a list of option ids for multi_choice, an object of the schema's fields for form |
| `files` | no | array | the paths of files the answer gives an agent's question, absolute or relative to the project folder; each is copied into the run folder for the agent |
| `continue` | no | boolean | answers a checkpoint request: true continues from the checkpoint, false starts from the first step |
| `detail` | no | string | how much of the status the answer gives: brief (the head line, the steps on one line, what the run waits for and Next), normal (without the commands that follow the run, Details and the last output) or full (every part, the default) |

```json
{"run_id":"release-3f9a01c2","id":"q2","action":"skip"}
```

### `ask_operator`

Ask the operator of a running or ended run a question, such as what is going on, and answer with what it says. The run's looprail must enable an operator. While the run goes, its own operator answers in its live session, after the turn it is taking; once it ended, the operator is opened on the run folder for the answer. The answer is also written to operator/answers/<n>.md in the run folder. The operator only answers: it never answers the run's questions, cancels or resumes on its own.

| Argument | Required | Type | What |
| --- | --- | --- | --- |
| `run_id` | yes | string | the run whose operator to ask, running or ended, as start_looprail or get_looprail_status gave it |
| `question` | yes | string | the question to put to the run's operator, such as what is going on or why a step failed |

```json
{"run_id":"release-3f9a01c2","question":"What is going on?"}
```

### `reflect`

| Argument | Required | Type | What |
| --- | --- | --- | --- |
| `run_id` | yes | string | the run's id, as start_looprail or get_looprail_status gave it |

```json
{"run_id":"release-3f9a01c2"}
```

### `get_looprail_capacity`

### `get_looprail_file_spec`

Return the looprail file format, one page at a time. With no page, the index: what a looprail is, a first looprail, and every page with the value of page that returns it and its resource. With page, that page, such as kinds/api or rules/steps, the same text as the resource looprail://spec/<page>; the index is the resource looprail://spec. A page that does not exist is an error that lists the pages.

| Argument | Required | Type | What |
| --- | --- | --- | --- |
| `page` | no | string | the page to return, such as file, kinds/api or rules/steps; the index, which names every page, when left out |

```json
{"page":"kinds/api"}
```

### `get_looprail_guide`

### `get_looprail_migration`

Return the migration guides that move a looprail file to the spec this looprail reads. With file, every guide from the spec_version the file declares, in order, after what the plan of that file says: each file it reaches with its counts, the automatic steps migrate_looprail makes, and each place left by hand with its line and guide step. It does not load the file, so it works on one that does not load. With from, and to (the spec this looprail reads by default), the guides between those versions. With nothing, the index of guides. Each guide is the resource looprail://spec/migrations/<version>. The answer ends with the call to make next.

| Argument | Required | Type | What |
| --- | --- | --- | --- |
| `file` | no | string | a looprail file, absolute or relative to the project folder: returns every guide from the spec_version it declares to the spec this looprail reads |
| `from` | no | string | without file, the spec version to move from, such as 0.1.0 |
| `to` | no | string | with from, the spec version to move to; the one this looprail reads when left out |

```json
{"file":".agents/looprails/release.toml"}
```

### `migrate_looprail`

Move a looprail file of an older spec major, and every looprail it runs, to the spec this looprail reads, by the automatic steps of the migration guides. A file is only rewritten when write is true, so ask the user first: without write it answers with each file's diff and the places left by hand, and changes nothing. With write true it writes each file whole or not at all, and answers with what changed, the copy kept of a file git does not track (<file>.<version>.bak), what is left by hand with its line and guide step, and the call to make next, validate_looprail.

| Argument | Required | Type | What |
| --- | --- | --- | --- |
| `file` | yes | string | the looprail file, absolute or relative to the project folder; every looprail it runs is migrated with it |
| `write` | no | boolean | true writes the files, each whole or not at all; left out, the answer is the diff and nothing changes. Ask the user before you set it |

```json
{"file":".agents/looprails/release.toml","write":false}
```

### `get_looprail_cli`

Return the looprail command line as JSON, the same as looprail help --json: each command's arguments, flags, exit codes and the JSON Schema of its --json output. With command, such as run or runs resume, only that command; a command that does not exist is an error that lists the commands. Every command is the resource looprail://cli.

| Argument | Required | Type | What |
| --- | --- | --- | --- |
| `command` | no | string | the command to describe, such as run or runs resume; every command when left out |

```json
{"command":"runs resume"}
```

<!-- END generated tools -->

## Looprail tools

Every looprail the server can run also has a tool of its own, so an agent can call it without looking it up first. These are the looprails `list_looprails` lists: those in `.agents/looprails` of the project and of the home directory (only the home's with `--global`).

- **Name.** `looprail_` plus the looprail's `name`, with every run of characters outside `A-Z a-z 0-9 _ . -` turned into `_`. `release` is `looprail_release`, and `tidy up` is `looprail_tidy_up`.
- **Odd names.** A name with none of those characters (`!!!`), or one that would make a tool name longer than 128 characters, ends in `_` and 12 hex digits of a hash of the name.
- **Clashes.** The project's file wins over the home's, and within a folder the first file in name order wins. A file that does not load still holds its name, so a broken project file leaves the home file of that name without a tool. The server says so on stderr.
- **Description.** The looprail's own `description`, then a line naming its file and saying the tool is an alias for `start_looprail` and `resume_looprail`.
- **Arguments.** One per static input, with the input's own JSON Schema as its schema and its description and default beside it, then an optional `run_id`. A looprail with an input called `run_id` gets no tool.
- **Schema.** It takes either `run_id` alone, or the inputs without `run_id`. With the inputs, every input that has no default is required. It uses `if`, `then` and `else`, because some clients, the Anthropic API among them, refuse `oneOf`, `anyOf` and `allOf` at the top of a tool's schema.
- **Without `run_id`** the call is `start_looprail` with that file and the arguments as `inputs`. Missing or wrong inputs leave the run `awaiting_inputs`.
- **With `run_id`** alone, the call is `resume_looprail` for that run. A run of another looprail is refused, naming that looprail and its tool.

The server checks the looprail folders every two seconds, and before each `tools/list` and each call to a `looprail_` tool. When a file changes, the tools change and the client gets `notifications/tools/list_changed`. A file that does not load gets no tool, and the server says why on stderr.

## States

<!-- BEGIN generated states -->
| State | Meaning |
| --- | --- |
| `awaiting_inputs` | The run waits for its inputs. Nothing has run. |
| `running` | Steps are running, and nothing waits for an answer. |
| `needs_input` | A step asks a person a question, or the run asks whether to continue from a checkpoint. |
| `passed` | Every step passed or was skipped. |
| `failed` | A step failed, the file was not valid, or the run could not start. The last output says why. |
| `cancelled` | cancel_looprail, the client closing, or a stop signal from outside stopped it. Its checkpoint is kept. |
| `interrupted` | Its process stopped before it finished and left a checkpoint. It is never started again on its own. |

<!-- END generated states -->

## Resources

| URI | Holds |
| --- | --- |
| `looprail://spec` | The index of the looprail file format, the same text as `looprail spec`: what a looprail is, a first looprail, and every page with its resource. |
| `looprail://spec/<page>` | One page of the format, such as `looprail://spec/kinds/api`, the same text as `looprail spec <page>`. The server lists one resource per page. |
| `looprail://spec/migrations/<version>` | The guide that moves a file to a breaking spec version, such as `looprail://spec/migrations/1.0.0` once there is one. `get_looprail_migration` returns the guides a file needs. |
| `looprail://spec/proposals/<NNNN>` | One spec proposal, an LRP, such as `looprail://spec/proposals/0001`. |
| `looprail://guide` | How to find, run, watch, answer, stop, resume and write a looprail. |
| `looprail://cli` | Every command of the `looprail` command line as JSON, the same text as `looprail help --json`: its arguments, flags, exit codes and the JSON Schema of its `--json` output. `get_looprail_cli` with `command` returns one command. |

Each resource has a tool that returns the same text, because a client may only use tools.

A kind limit is shared by every run in your home. A looprail's `limits.<key>.max_parallel` belongs to one run, so the summed `in_use` of a key can pass any one run's max. `get_looprail_capacity` gives `kind_limits`, with the steps `running` in your home against `max` for each kind, beside `active_runs`, this server's runs.

## Optional layers

A client gets these layers only if it declares them in its capabilities, in `initialize` or in a request's `_meta`. The server then declares them back. A client that declares neither gets the same tools and text resources, with the same bytes.

### Tasks

A client that declares `capabilities.tasks`, or the extension `io.modelcontextprotocol/tasks`, gets each run as an MCP task. The server declares `tasks` with `list` and `cancel`.

A task's `taskId` is its run's `run_id`, the one `start_looprail` returns. No other run ever gets that id, and it stays the same when the run is resumed. Its status comes from the run's state:

| Run state | Task status |
| --- | --- |
| `awaiting_inputs`, `needs_input` | `input_required` |
| `running` | `working` |
| `passed` | `completed` |
| `failed` | `failed` |
| `cancelled` | `cancelled` |
| `interrupted` | `failed`, with `_meta."looprail/retryable"` true |

Every task's `_meta` carries `looprail/state`, the run's own state, and `looprail/retryable`, whether `resume_looprail` can continue it. `statusMessage` names the pending requests, the last error or how to resume, or else the state and changes, as in `running: +1231 -123, 42 files read`. `ttl` is null, and `pollInterval` is 2000.

- **`tasks/list`** lists every run the server owns or found, those another process runs included.
- **`tasks/get`** gives the task, with the run in `_meta."looprail/run"`: its status, its static `inputs` and its last 50 `events`, oldest first.
- **`tasks/cancel`** works like `cancel_looprail` and keeps the checkpoint. A run that has ended is refused.
- **`tasks/result`** waits until the run ends, then answers what `get_looprail_status` says, with `_meta."io.modelcontextprotocol/related-task"`. A `notifications/cancelled` naming the request ends the wait, and the request gets no answer.
- **`notifications/tasks/status`** comes once for each state a run enters.

A run still starts with `start_looprail` or a looprail's tool and is answered with `provide_looprail_input`. The server does not take task-augmented `tools/call`.

### Apps

A client that declares the extension `io.modelcontextprotocol/ui` (MCP Apps) gets two more resources beside the text ones. They are HTML apps of MIME type `text/html;profile=mcp-app`:

| URI | Shows |
| --- | --- |
| `ui://looprail/runs` | The looprails, each with a form for its inputs and Start, and the runs the status listing gives, those another process runs included, each opening its run view. |
| `ui://looprail/run` | One live run: state, tokens, changes (lines added and removed, files read), steps, pending requests with forms to answer them, checkpoint, errors, last events and last output, with Cancel and Resume. On a run another process runs, answering and Cancel are refused while its process lives; the run's note in the view says so. |

The tools that report runs carry `_meta.ui.resourceUri`: `list_looprails` points to the runs app, and `start_looprail`, `resume_looprail`, `cancel_looprail`, `get_looprail_status`, `provide_looprail_input` and each looprail's tool point to the run app.

The apps call the same tools, `get_looprail_events` among them for a run's last events. The run view asks for the run every two seconds while it is live, and keeps the focus and caret of a field being typed in. An open app never keeps a run going after the server ends.
