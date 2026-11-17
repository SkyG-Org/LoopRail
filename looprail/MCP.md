# MCP

<img src="assets/looprails.jpg" alt="nBot Looprails" width="160" align="right">

`looprail mcp` is an MCP server over stdio. An agent's client starts it and, through its tools, validates, lists, starts, watches, answers, stops and resumes looprail runs. Stdout carries MCP messages only. The server's own lines go to stderr.

```
looprail mcp [--dir path] [--global] [--kind-limit kind=N]...
```

- `--dir` is the project folder, the folder the server was started in by default. Relative looprail paths are relative to it, and every run works in it.
- `--global` uses the home directory: run folders go under `~/.looprail/runs`, and `list_looprails` lists only `~/.agents/looprails` unless asked for both.
- `--kind-limit kind=N` (repeatable) caps the steps of one kind running at once across every run in your home, whichever server or terminal started it: `agent` (agent and agent-gate steps, 30 by default), `shell` (shell and shell-gate steps, 10 per CPU), `mcp` (50) and `api` (api and decision-model steps, 50). The server passes it on to each run it starts. Runs are not capped by count, so a start or resume is never refused for how many are active: a step whose kind is full waits for a free slot, and says so in the run's output. A running step holds a lock on one of the files `~/.looprail/slots/<kind>/slot-<n>.lock`, with `n` below its own run's limit, until it ends, so runs started with different limits share the lower slots. The old `--max-concurrent-runs` is still accepted, and ignored with a warning.

The server answers the handshake before it loads a looprail or starts a process. It serves until stdin ends, then cancels every run it owns and exits 0. A wrong invocation exits 2. `looprail install` registers this server with Claude Code, Codex, Grok, goose and pi. Restart the harness session afterwards.

Each run is a child process, `looprail run --std` in its own run folder, `<LOOPRAIL_RUN_DIR>/<file name>-<8 hex digits>` (`.tmp/agents/looprail/runs` when that is unset), in a process group of its own. `cancel_looprail` sends SIGINT to the group, so the checkpoint is kept, and SIGKILL after 10 seconds if it has not stopped. A run found at startup that stopped before it finished is `interrupted` and is never started again on its own.

A run does not outlive its server for long. On Linux the kernel sends the run SIGTERM when the server dies. Everywhere, a run the server started (it sets `NBOT_LR_KILL_AFTER`, which the run unsets so its steps never inherit it) takes the end of its stdin, which comes when the server dies, as an interrupt, and kills its own process group 10 seconds after an interrupt if it has not stopped by then. So a server that is killed rather than stopped, on macOS too, leaves no run behind beyond those seconds. The server kills what is left of a run's group once the run exits. On Linux it does so before the run's process is reaped, so the group's id cannot belong to another process yet. Off Linux it cannot wait without reaping, so it reaps the run's process first and then kills the group.

A run waits on a pending request of one of three kinds. `inputs` carries the form's schema and is answered with `inputs`. `question` carries the question id and is answered with `text`. `checkpoint` is answered with `continue`, true or false. A question goes from the pending requests when its step, or its item of a `for_each` step, stops running without an answer, as when the step times out. An answer that cannot be written to the run leaves its request pending.

## Tools

Each tool answers in plain text, and those that report a run, a listing or capacity add the same as JSON in a second text block. Claude Code (client name `claude-code`) gets no JSON block unless it declares the App UI extension, because it shows the model and the user every block as it is, and shows only `structuredContent` when an answer has it. Its status line and hook find the run id on the text's `Run <id> (<looprail>) is <state>.` line instead. The last output in a status leaves out colour codes and the harness's own debug lines (claude-agent-acp's `[session/...]` timings, the ACP connection's info logs). A shell step with a `description` shows it as its input. A tool that cannot do what it was asked answers with an error result.

<!-- BEGIN generated tools -->
| Tool | Arguments | Does |
| --- | --- | --- |
| `validate_looprail` | `file` | Load a looprail file and every looprail it runs, and list what is wrong with each, naming the field. |
| `list_looprails` | `dir`, `scope` | List the looprails in .agents/looprails of the project and of the home directory, with their inputs. |
| `start_looprail` | `file`, `inputs`, `mode`, `wait_seconds` | Start a run of a looprail file, wait up to wait_seconds (5 by default) for its first change, and answer with its run_id and full status: the steps table to show the user, what it waits for, and the call to make next. When inputs are missing or wrong the run is awaiting_inputs, and its pending request carries the input form's schema. A progressToken gets progress notifications while it waits. |
| `resume_looprail` | `run_id` | Continue a cancelled, failed or interrupted run from its checkpoint, in its own run folder. |
| `cancel_looprail` | `run_id` | Stop a run: interrupt its process and everything it started, and keep its checkpoint so resume_looprail can continue it. |
| `get_looprail_status` | `run_id`, `step`, `wait_seconds` | Report a run, or every run the server owns: under Show the user its state, steps table, tokens spent and changes (lines added and removed, files read), with step and run_id the files that step read and edited and the commands it ran (each list capped at 200, with how many it left out), then its pending requests (a failed step's with its full error, its explanation, the end of its output, its log, the agent's reply to an ask and the choices it offers), details such as the last output and last event time, and under Next the call to make next. wait_seconds (5 by default, 0 answers at once, at most 300) waits for a change when nothing needs an answer; use 60 to 120 while a run goes. A progressToken gets progress notifications while it waits. |
| `provide_looprail_input` | `run_id`, `id`, `inputs`, `text`, `action`, `continue` | Answer a run's pending request: inputs for its input form, action (one of the question's choices, such as retry, skip, stop, feedback or ask for a failed step), text or both for a question (id names the question), or continue for a checkpoint. |
| `get_looprail_capacity` | none | Show the active runs, the steps of each kind (agent, shell, mcp, api) running in your home against their kind limits, and per limit key the slots in use and waiting, summed and per run, with each run's own max_parallel. |
| `get_looprail_file_spec` | `page` | Return the looprail file format, one page at a time. |
| `get_looprail_guide` | none | Return the guide to running, writing, updating, stopping and resuming looprails, the same text as the resource nbot://looprails/guide. |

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

Start a run of a looprail file, wait up to wait_seconds (5 by default) for its first change, and answer with its run_id and full status: the steps table to show the user, what it waits for, and the call to make next. When inputs are missing or wrong the run is awaiting_inputs, and its pending request carries the input form's schema. A progressToken gets progress notifications while it waits.

| Argument | Required | Type | What |
| --- | --- | --- | --- |
| `file` | yes | string | the looprail file, absolute or relative to the project folder |
| `inputs` | no | object | the looprail's static inputs; leave out to have the run ask for them |
| `mode` | no | string | fresh starts from the first step (the default); continue resumes the latest stopped run of this file with a checkpoint, and with these inputs when they are given |
| `wait_seconds` | no | integer | once the run has started and while it is running and asks for nothing, wait up to this many seconds for a change before answering: default 5, 0 answers at once, at most 300 |

```json
{"file":".agents/looprails/release.toml","inputs":{"version":"1.4.0"},"wait_seconds":5}
```

### `resume_looprail`

Continue a cancelled, failed or interrupted run from its checkpoint, in its own run folder.

| Argument | Required | Type | What |
| --- | --- | --- | --- |
| `run_id` | yes | string | the run's id, as start_looprail or get_looprail_status gave it |

```json
{"run_id":"release-3f9a01c2"}
```

### `cancel_looprail`

Stop a run: interrupt its process and everything it started, and keep its checkpoint so resume_looprail can continue it.

| Argument | Required | Type | What |
| --- | --- | --- | --- |
| `run_id` | yes | string | the run's id, as start_looprail or get_looprail_status gave it |

```json
{"run_id":"release-3f9a01c2"}
```

### `get_looprail_status`

Report a run, or every run the server owns: under Show the user its state, steps table, tokens spent and changes (lines added and removed, files read), with step and run_id the files that step read and edited and the commands it ran (each list capped at 200, with how many it left out), then its pending requests (a failed step's with its full error, its explanation, the end of its output, its log, the agent's reply to an ask and the choices it offers), details such as the last output and last event time, and under Next the call to make next. wait_seconds (5 by default, 0 answers at once, at most 300) waits for a change when nothing needs an answer; use 60 to 120 while a run goes. A progressToken gets progress notifications while it waits.

| Argument | Required | Type | What |
| --- | --- | --- | --- |
| `run_id` | no | string | the run to report; every run the server owns when left out |
| `step` | no | string | with run_id, a step of the run, such as code or single[0]/review, whose files read and edited and commands run the status lists; no step lists them when left out |
| `wait_seconds` | no | integer | when the run is running and asks for nothing, wait up to this many seconds for a change before answering: default 5, 0 answers at once, at most 300 |

```json
{"run_id":"release-3f9a01c2","wait_seconds":120}
```

### `provide_looprail_input`

Answer a run's pending request: inputs for its input form, action (one of the question's choices, such as retry, skip, stop, feedback or ask for a failed step), text or both for a question (id names the question), or continue for a checkpoint.

| Argument | Required | Type | What |
| --- | --- | --- | --- |
| `run_id` | yes | string | the run that waits |
| `id` | no | string | the pending request's id, such as q2; may be left out when only one request of that kind is open |
| `inputs` | no | object | answers an inputs request: values for the input form's fields |
| `text` | no | string | answers a question with text; with action, a note beside the choice, the feedback a retry runs the step again with or the agent is told, or the question an ask puts to the agent |
| `action` | no | string | answers a question with one of its choices, such as retry, skip, stop, feedback or ask for a failed step |
| `continue` | no | boolean | answers a checkpoint request: true continues from the checkpoint, false starts from the first step |

```json
{"run_id":"release-3f9a01c2","id":"q2","action":"skip"}
```

### `get_looprail_capacity`

Show the active runs, the steps of each kind (agent, shell, mcp, api) running in your home against their kind limits, and per limit key the slots in use and waiting, summed and per run, with each run's own max_parallel.

### `get_looprail_file_spec`

Return the looprail file format, one page at a time. With no page, the index: what a looprail is, a first looprail, and every page with the value of page that returns it and its resource. With page, that page, such as kinds/api or rules/steps, the same text as the resource nbot://looprails/spec/<page>; the index is the resource nbot://looprails/spec. A page that does not exist is an error that lists the pages.

| Argument | Required | Type | What |
| --- | --- | --- | --- |
| `page` | no | string | the page to return, such as file, kinds/api or rules/steps; the index, which names every page, when left out |

```json
{"page":"kinds/api"}
```

### `get_looprail_guide`

Return the guide to running, writing, updating, stopping and resuming looprails, the same text as the resource nbot://looprails/guide.

<!-- END generated tools -->

Until the next release the server also answers each tool under its name from before looprails were renamed, with `workflow` in place of `looprail` (`start_workflow`, `get_workflow_status`, `list_workflows` and the rest), and those tools' descriptions say they are deprecated. The resources answer under `nbot://workflows/spec`, `nbot://workflows/spec/<page>` and `nbot://workflows/guide` too.

## Looprail tools

Beside the tools above, every looprail the server can run has a tool of its own: those in `.agents/looprails` of the project and of the home directory, the same set `list_looprails` lists (only the home's with `--global`). A client lists them, shows their descriptions and checks their arguments, so an agent can call a looprail without looking it up first.

- **Name.** `looprail_` and the looprail's `name`, with every run of characters outside `A-Z a-z 0-9 _ . -` turned into `_`: `release` is `looprail_release`, `tidy up` is `looprail_tidy_up`. A name with none of those characters, or one that would make a tool name longer than 128 characters, ends in `_` and 12 hex digits of a hash of the whole name instead: `!!!` gets `looprail_` and the hash alone, and two long names that start alike get two tools. No built-in tool starts with `looprail_`, so an alias never replaces one. When two files have the same name, the project's wins over the home's, and within one folder the first file in name order wins. A file that does not load still holds its name, its `name` field when that can be read and else its file name, so a broken project file leaves the home file of that name without a tool rather than handing it the name. The server says on stderr which file got no tool.
- **Description.** The looprail's own `description`, then a line naming its file and saying the tool is an alias for `start_looprail` and `resume_looprail`.
- **Arguments.** One per static input, with its type (`string`, `enum` as a string with its values, `bool`, `int`, `float`), description, default and bounds. Then an optional `run_id`. The schema takes either `run_id` alone or the inputs without it, and then every input with no default is required. It says so with `if`, `then` and `else` rather than `oneOf`, because some clients, the Anthropic API among them, refuse `oneOf`, `anyOf` and `allOf` at the top of a tool's schema. A looprail with an input called `run_id` gets no tool.
- **Without `run_id`** the call is `start_looprail` with that file and the other arguments as `inputs`, and answers the same. Missing or wrong inputs leave the run `awaiting_inputs`, as there.
- **With `run_id`** and no other argument, the call is `resume_looprail` for that run. A run of another looprail is refused, naming that looprail and its tool.

The server looks at the looprail folders every two seconds, and again before each `tools/list` and each call to a `looprail_` tool. When a file is added, edited or deleted the tools change, and the client gets `notifications/tools/list_changed`. A file that does not load gets no tool, and the server says why on stderr. It never stops the server.

## States

<!-- BEGIN generated states -->
| State | Meaning |
| --- | --- |
| `awaiting_inputs` | The run waits for its inputs. Nothing has run. |
| `running` | Steps are running, and nothing waits for an answer. |
| `needs_input` | A step asks a person a question, or the run asks whether to continue from a checkpoint. |
| `passed` | Every step passed or was skipped. |
| `failed` | A step failed, the file was not valid, or the run could not start. The last output says why. |
| `cancelled` | cancel_looprail, or the client closing, stopped it. Its checkpoint is kept. |
| `interrupted` | Its process stopped before it finished and left a checkpoint. It is never started again on its own. |

<!-- END generated states -->

## Resources

| URI | Holds |
| --- | --- |
| `nbot://looprails/spec` | The index of the looprail file format, the same text as `looprail spec`: what a looprail is, a first looprail, and every page with its resource. |
| `nbot://looprails/spec/<page>` | One page of the format, such as `nbot://looprails/spec/kinds/api`, the same text as `looprail spec <page>`. The server lists one resource per page. |
| `nbot://looprails/guide` | How to find, run, watch, answer, stop, resume and write a looprail. |

Each resource has a tool that returns the same text, because a client may only use tools.

Two caps are different things. A kind limit is shared by every run in your home, and a looprail's `limits.<key>.max_parallel` is the run's own. Runs do not share a key, so the summed `in_use` of a key can pass any one run's max. `get_looprail_capacity` gives `kind_limits`, per kind the steps `running` in your home against its `max`, beside `active_runs`, this server's runs.

## Optional layers

Two layers are there only for a client that declares them in its capabilities, in `initialize` or, on the stateless protocol, in a request's `_meta`. The server then declares them back. A client that declares neither sees the server above and nothing else: the same tools, the text resources, and the spec's resources, `nbot://looprails/guide` and their tools returning the same bytes.

### Tasks

A client that declares `capabilities.tasks`, or the extension `io.modelcontextprotocol/tasks`, gets each run as an MCP task. The server declares `tasks` with `list` and `cancel`.

A task's `taskId` is its run's `run_id`, the one `start_looprail` returns. No other run ever gets that id, and it stays the same when the run is resumed, as the run folder does. Its status comes from the run's state:

| Run state | Task status |
| --- | --- |
| `awaiting_inputs`, `needs_input` | `input_required` |
| `running` | `working` |
| `passed` | `completed` |
| `failed` | `failed` |
| `cancelled` | `cancelled` |
| `interrupted` | `failed`, with `_meta."looprail/retryable"` true |

Every task's `_meta` carries `looprail/state`, the run's own state, and `looprail/retryable`, whether `resume_looprail` can continue it. `statusMessage` names the pending requests, the last error, or how to resume, and otherwise the state with the run's changes once its agents changed or read anything, as in `running: +1231 -123, 42 files read`. `ttl` is null, since the server keeps a run until it exits, and `pollInterval` is 2000.

- **`tasks/list`** lists every run the server owns or found, as `get_looprail_status` does.
- **`tasks/get`** gives the task, with the run in `_meta."looprail/run"`: its status as `get_looprail_status` reports it, its static `inputs` and its last 50 `events`, oldest first.
- **`tasks/cancel`** is `cancel_looprail`: the same SIGINT, the same wait, the same kept checkpoint. A run that has ended is refused.
- **`tasks/result`** waits until the run ends, then answers what `get_looprail_status` says about it, with `_meta."io.modelcontextprotocol/related-task"`.
- **`notifications/tasks/status`** comes once for each state a run enters, from the client's handshake on, with the task as it was then.

Requests stay on the tools: a run still starts with `start_looprail` or a looprail's tool and is answered with `provide_looprail_input`, and `cancel_looprail` keeps working for any client. The server does not take task-augmented `tools/call`.

### Apps

A client that declares the extension `io.modelcontextprotocol/ui` (MCP Apps) gets two more resources, HTML apps of MIME type `text/html;profile=mcp-app`, beside the text ones:

| URI | Shows |
| --- | --- |
| `ui://looprail/runs` | The looprails, each with a form for its inputs and Start, and the runs of the server, each opening its run view. |
| `ui://looprail/run` | One run, live: its state, tokens and changes (lines added and removed, files read), steps (elapsed time, model, tokens, changes, output), pending requests with forms to answer them, checkpoint, errors, last events and last output, with Cancel and Resume. |

The tools that report runs carry `_meta.ui.resourceUri`: `list_looprails` the runs app, and `start_looprail`, `resume_looprail`, `cancel_looprail`, `get_looprail_status`, `provide_looprail_input` and each looprail's tool the run app, which shows the run in the tool's result. The apps call the same tools, through the client, and one more that only they see: `get_looprail_events` (`run_id`, `limit`), with `_meta.ui.visibility` `["app"]`, which gives a run with its inputs and last events as `tasks/get` does. The run view asks for the run every two seconds while it is live. The apps hold nothing of their own, so a run never outlives the server because an app is open.
