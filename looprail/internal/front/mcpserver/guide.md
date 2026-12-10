# Running and writing looprails

A looprail is a TOML (or JSON) file that runs steps in order: shell commands, gates, agents, decisions, questions for a person, and other looprail files. This guide says how an agent finds, runs, follows, answers, stops and resumes a run through this MCP server, and how it writes and changes a looprail. It names each tool's arguments, and leaves their values, defaults and limits to the tool's own argument table.

The file format, every field with examples, is the spec, in pages. `get_looprail_file_spec` with no page returns its index, which says what a looprail is and names every page, and with `page` one page, such as `kinds/api` or `rules/steps`. It is the resource `looprail://spec`, and each page `looprail://spec/<page>`.

Before you run a `looprail` command you have not used, call `get_looprail_cli` with it, such as `{"command": "runs resume"}`. It gives the command's arguments, flags, exit codes and the shape of its `--json` output, as `looprail help --json` does. The resource `looprail://cli` holds every command.

## Find a looprail

`list_looprails` lists the looprails in `.agents/looprails` of the project and of your home directory, with their inputs. A name that more than one file has is a clash; name the file you mean.

```json
{"scope": "all"}
```

`validate_looprail` loads a file and every looprail it runs, and lists what is wrong with each, naming the field. Nothing runs.

```json
{"file": ".agents/looprails/release.toml"}
```

## Start a run

`start_looprail` starts a run and answers with its `run_id` and its status. It never waits for the run to finish: `wait_seconds` says how long it watches for the run's first change, so its answer already says how the run began.

```json
{"file": ".agents/looprails/release.toml", "inputs": {"version": "1.4.0"}}
```

Each run gets its own run folder under the runs folder (`LOOPRAIL_RUN_DIR`, by default `.tmp/agents/looprail/runs`), named by its `run_id`. Two runs of the same looprail with the same inputs never share one. The run works in the server's project folder, the folder it was started in unless it was given `--dir`.

Leave `inputs` out, or give only some of them, and the run waits for its inputs. Its pending request of kind `inputs` carries the form's schema: one field per static input with its `name`, `description`, `default` if it has one and its `schema`, a JSON Schema. A field with no default is required.

Each looprail also has its own tool, `looprail_<name>` (`looprail_release` for the one above), whose arguments are the looprail's inputs. Calling it is `start_looprail` with that file. Calling it with only `run_id` is `resume_looprail` for that run, which must be a run of the same looprail.

```json
{"version": "1.4.0"}
```

`mode` can pick up the latest stopped run of the same file that left a checkpoint, with the same inputs when you give them, instead of starting a new one. When there is none, the run starts from the first step and its status says so.

`unattended` is for a run nobody will answer, such as one a scheduled job starts. Such a run stops rather than wait for a person: a failed step that would ask one, a `human` step and a step's agent's `ask_human` question each stop it, and inputs left out or wrong fail it. A step with `failover = "agent"` is still handed to its agent.

The step that stopped an unattended run fails with an error that says it needs a person. `unattended` holds for that one start or resume, and `resume_looprail` without it continues the run with a person to ask.

## Follow a run

`get_looprail_status` reports a run's state, its steps, what it waits for, its last output and the time of its last event. Once the run ended, it also reports the run's outputs by name, each value whole. They are those its `[outputs]` declare and its steps set, and for a failed run those of its passed steps.

```json
{"run_id": "release-3f9a01c2", "detail": "brief", "wait_for": "step"}
```

While the run is running and asks for nothing, the call waits for a change before it answers, as `wait_seconds` and `wait_for` say. Another run's changes never end the wait, and a run that waits for an answer, or has ended, is reported at once. Call it often with a short `wait_seconds`, as its argument table says, and `wait_for` `step` or `any`, so each change reaches the user soon: the call `next` gives does that.

`detail` says how much of the status the answer gives. `start_looprail`, `resume_looprail`, `cancel_looprail` and `provide_looprail_input` take it too.

A run another process started, such as `looprail run --detach` or another session's server, is followed from its run folder's events, as the server follows its own. `run_id` is then its id or the path of its run folder, and the answer marks it as run by that process. The wait returns when its events change.

The server only reports such a run. `cancel_looprail`, `resume_looprail` and `provide_looprail_input` refuse it while its process lives, naming the process. `ask_operator` and `reflect` work as for any run.

### The cursor

Every status answer ends with a text block of its own holding two lines. The first, `looprail-run: <run_id> <state> <done>/<total>`, stays the same from one version to the next for a program to read; `<done>` counts the steps that passed or were skipped. The second, `cursor: <n>`, is the run's version: it counts the changes of what the run's events said, as the terminal UI and the pages redraw them.

Give that number back as `since`, and the answer is only what changed since then. That is the state, the counts, the `changes`: the steps that started or finished and the requests that opened or were answered, each with a short `text`, and `closed`, the ids of the requests answered or closed. It also gives the steps that run or failed, what the run waits for and `next`, whose call carries the new cursor. Once the run ended, it gives every step.

The answer comes at once when a step or a request already changed since the cursor, and otherwise waits as `wait_seconds` and `wait_for` say, on the same changes the cursor counts, so a change between two calls is never missed. A cursor the run no longer knows gives the full status instead, with that cursor as `expired`. That is a cursor from before the last few hundred changes, or from another server.

```json
{"run_id": "release-3f9a01c2", "since": 41, "wait_for": "step"}
```

### Every run, and its events

Leave `run_id` out for each run in short: its state, counts, the steps that run or failed and what it waits for. The list holds every run the server owns, and every run that is live or stopped with a checkpoint in the project's runs folder, whoever started it. `state` and `limit` narrow it, `more` counts the older runs `limit` left out, and a full `detail` gives each run's full status.

```json
{"state": "live", "limit": 5}
```

`get_looprail_events` gives a run's events as JSON, oldest first, with its own static inputs as `inputs`; `get_looprail_status` gives those of the runs of its looprail steps too. It gives the last few by default, or with `after`, the `cursor` an earlier answer gave, the events after it. Events are numbered from 1 as the server saw them, across resumes, and `dropped` counts those after the cursor that the server no longer keeps.

### The parts of a status

A status answer is data, a JSON object that comes once: as its structured content for a client that takes it, or else as its first text block. It holds `runs`, one run, or every run a listing shows, `cursor`, and `next`, the one thing to do now with a call ready to copy. Then comes the block with the machine line and the cursor. `start_looprail` puts a hint between them.

Each run in `runs` has:

- `run_id`, `looprail`, `title` and `title_by`, who set it; `state` and `note`, what the server says about it, such as where it found it. `done` and `total` count the steps that passed or were skipped, and all the steps.
- `session` counts the first session and each resume from 1, and `sessions` say how each one before ended. `pause` is pausing or paused while a person paused the run. `controls` is set while it takes a pause, resume or kill, and ask while `ask_operator` can ask its operator. `inputs` holds each run's input values, the run's own under the empty key. Once it stopped, `end` says how it ended, `resume` is the command that continues it, and `signals` are the steps on `until.signal` that keep a signal sent now.
- `steps`, in the looprail's order. A part a step does not have is left out. Each step has:
  - its `name`, `status`, `started`, `finished` and `elapsed`, still counting at the answer for a running step.
  - its `model`, the harness and model of an agent step, and `tokens`, what its agents spent over all its loops. That is `in`, cached tokens included, and `out` of the turns that ended, and `context` for a turn still running, the only figure a harness gives before the turn ends.
  - its `brief`, the path of its brief file, and `input` and `output`, one-line summaries of what it is given and what it produced.
  - its `changes`, `loops`, `retries` with their feedback, `accepted`, `waiting`, `outcome`, `decision`, what the run last decided about it, the first line of its `error`, its `failover` and the operator's note.
  - its `outputs` once it ended, `tools`, the tool calls its agents started, and `log`, `output_log` and `start_state`, its latest run's files, relative to the run folder. A step of a looprail step's run gives its `loop_path`. A for_each step gives its `items`, each with its `index`, its `label`, the item's value as JSON, its `status`, times, `error`, `outputs` and `tries`.
- `tokens`, the run's total so far, and `changes`: the lines the run's agents added and removed, and the files they edited and read. Once the run ended, `outputs`, the run's outputs by name with each value whole.
- `pending`, what the run waits for a person to answer: each request with its `id`, `kind`, what it asks, the `command` a question about the operator's command asks to run, the inputs, agents and limits of the `confirm` request under `confirm`, and `answer`, the `provide_looprail_input` arguments that answer it.
- `waiting`, the wait steps waiting on their condition: each with its `id`, `step`, `item`, `description`, `until`, the condition, `since`, when it began to wait, and `waited`. No answer ends a wait, so show it as waiting for: <description>, never as a question. A wait whose `until` is `signal` ends with a signal: `signal_looprail` sends one, which the step takes, a stopped run keeps, or the run refuses, saying when it came early. A run whose steps at work all wait is `waiting`.
- `operator`: its `state`, its `error`, its latest `note` on the run, and its latest `status` update, posted every few minutes. The update has a `headline`, a `detail` paragraph, its `worries`, an `estimate` in words, such as "about 12 to 20 min more" or "unknown", with its `eta` times, and a `confidence`.
  - The `eta` has `from` and `to`, its `basis`, what the times rest on, and its `source`: `operator` for the operator's own estimate, judged from what the run did so far, or `computed` when the operator gave none and looprail computed it from the run's timings.
  - For the operator's own estimate, `check` is a sentence that gives looprail's computed range, when the middles of the two ranges are more than about 3 times apart.
  - When you give the user the estimate, tell them who made it, its confidence, and the check when there is one.
- `limited`, `errors`, `resumable`, `foreign`, `dir`, and `migrated`, what an update of its older spec major files wrote. Once the run ended, `wait_ms` is how long its waits took. A full status adds `last_event`, `exit`, `last_output`, `follow`, the commands to follow the run in a terminal or browser, and `logs` and `checkpoint`, relative to `dir`. It adds `earlier`, the steps of the loops before a looprail step's latest, `states`, the `[state]` values of the run and its looprail steps' runs, and `offered`, the offer to update older files. A failed run gives its `last_output` in every view.

Once a session, when a newer looprail release is out, `update` says so, with the release and how to install it. A later answer's `update` can say that the looprail install is outdated and how to update it, or that it was updated. Show it to the user as it is: you cannot update looprail yourself.

`detail` says how much of that an answer gives. `brief` and a `since` answer give, while the run goes, only the steps that run or failed, with no tokens, changes or operator; once it ended they give every step. `normal` gives every step, and `full` adds what is listed above.

A client that sends a `progressToken` with `get_looprail_status` or `start_looprail` gets `notifications/progress` while the call waits. They come on each change and every few seconds, with the steps finished out of all the steps. Their message names the running steps with their model and elapsed time, such as `review running (claude-agent-acp sonnet) 2m10s`, and they stop when the call answers.

A client that does not declare the Tasks extension gets a log message, `notifications/message` with the logger `looprail.run`, each time a run needs a person or fails. Its level is `warning` when the run needs a person, and `error` when it failed or was interrupted. Its data is `run <run_id>: ` and what the run waits for or why it stopped, with the tool to call next: `provide_looprail_input` or `resume_looprail`.

- Until the client sends `logging/setLevel`, the server sends `warning` and above. After that, it sends what the level the client set lets through.
- A client that declares the Tasks extension gets `notifications/tasks/status` instead, never both.

Not every client shows these messages:

| Client | Shows the log message | Sends `logging/setLevel` |
| --- | --- | --- |
| Claude Code 2.1.332 | No, at any level, on screen, in its transcript or in its stream-json output. It shows `notifications/progress` under a running tool call. | No |
| Codex | Not tested | Not tested |

So the server does not always tell you, and Claude Code never does: follow the run with `get_looprail_status`. The run's notify command and desktop notifications reach the user outside the client.

A failed run's last output says why it failed, and a cancelled or interrupted run keeps its checkpoint.

A step whose harness hit a usage or rate limit, or a 4xx or 5xx API error from its provider, fails with the outcome `limited`, and the status lists it in `limited`. That is not a crash: resume the run once the limit resets or the provider recovers.

## Report progress to the user

`start_looprail` returns before the run finishes, so keep the user informed while it goes. Each answer gives you the data and `next`, the call to make next. Show the user the data in the way that suits them, their client and their question, and do what `next` says.

- Say the run started, with the looprail, its `run_id` and its inputs.
- Follow it often with the call `next` gives: `since` the last cursor, `wait_for` `step` and a short `wait_seconds`. Each answer is then short, and comes as soon as a step starts or finishes, so the user hears of each change soon.
- After each wait, say in a line or two what changed: steps finished, the step running now and its model, and output that matters. Do not show every step again on every poll.
- Show the user the steps when they ask, and once more when the run ends. A table with a row per step works well in a client that draws Markdown, with the run's tokens and changes under it:

  | Step | Status | Elapsed | Model | Tokens | Input | Output |
  | --- | --- | --- | --- | --- | --- | --- |
  | `code` | passed | 3m07s | claude-agent-acp opus | 120.4k in / 6.1k out | brief code.md [needs plan] | branch=fix-1 |
  | `review` | running | 41s | claude-agent-acp sonnet | 38.2k context | brief review.md [needs code] | - |
  | `test` | pending | - | - | - | go test ./... | - |

  It is a suggestion, not a rule: a short list, a line per step, or only the step the user asks about may suit them better.
- In Claude Code, `looprail install` adds a status line, `looprail statusline`, that shows the active runs under the prompt. It also adds a PostToolUse hook, `looprail hook post-tool-use`, that shows the user the run's state and a line per step after each looprail tool call that reports a run, a looprail's own tool included. The user sees that status without you, so say only what changed.
- When the run needs input, say what it asks. Answer it yourself only if the user already gave you the answer; otherwise ask them.
- When it ends, show the steps once more with the final state, and on a failure name the failed step and its last output. For `limited`, say when to resume.
- Report only what the data says; never guess a step's result, and leave out a summary a step does not have.

## Answer a run

A run that waits for its inputs or for an answer does not move on until `provide_looprail_input` answers it. Each pending request has an `id` and a `kind`, and its `answer` holds the arguments of the call that answers it. Give one kind of answer per call, and leave `id` out only when one request of that kind is open. The mismatch, the request `proceed`, is the exception: it is answered only by its id.

The inputs, for a request of kind `inputs`. A value still wrong comes back in the request's `errors`, naming the field, and the run waits again:

```json
{"run_id": "release-3f9a01c2", "inputs": {"version": "1.4.0"}}
```

A question, of kind `question`, is answered by its id. When a step runs for each item of a list, several questions can be open at once; answer each by its id, in any order:

```json
{"run_id": "release-3f9a01c2", "id": "q2", "text": "continue"}
```

What the text does is the step's business. For a human step with no `input` it is the step's `answer` output; with `input`, `answer` is a value of the input's kind, and a form also sets one output per field: see the typed question below. `stop` ends the run at that step.

A question may carry `choices`: answer it with one of them as `action`. The `action` argument says what each choice does, and the `text` argument what text it takes and what it costs. An action the question does not offer is refused, and the question still waits. Plain `text` still answers any question.

When a step fails, its question carries `failure`, which `get_looprail_status` gives in the request under `pending`. It holds the step's error, the end of the failed command's output and the path of the step run's log folder, which holds all of that output. When there is one, it also holds the `summary` that explains the failure.

A failed step's choices depend on the step. When a gate's agent, or the agent of its `on_fail` target, still has a live session, the question also offers choices that send `text` to that session, which the `action` and `text` arguments describe:

```json
{"run_id": "release-3f9a01c2", "id": "q3", "action": "feedback", "text": "The test needs the fixture from testdata; use it."}
```

A step offers its retries as many times per loop as its `max_retries` says, and then only lets you go on past it or stop. A step's `retries` holds each retry's feedback. A human step that declares `choices` offers those, and the chosen one becomes its `answer`. A human step with `input` asks a typed question instead, described below.

A question a step's agent asks has `source` `agent` and a `question_kind`. `get_looprail_status` gives its `options` or its form's `schema`, its `default` and the `attachments` it shows by path, size and type. It also gives the operator's `proposal`, with `proposed`, the call that gives it, and the calls that answer the question and that leave it to the agent.

Answer an agent's question with `values` in its kind's shape. `text` beside `values` is a note, and `files` lists paths of files to give the agent, which are copied into the run folder:

```json
{"run_id": "release-3f9a01c2", "id": "q4", "values": ["api", "docs"], "files": ["notes/scope.md"]}
```

An answer the run refuses, such as `values` of the wrong shape, is an error that says why, and the question still waits. `text` or `action` alone still answers an agent's question that takes a single value: its text, yes or no, or an option id. The operator's proposal is the user's to give: give it only when the user takes it, with the request's `proposed` call.

A human step with `input` asks a typed question too: it has a `question_kind` but no `source`, with its `options`, each maybe under a `group` and `selected`, its form's `schema` and its `default`. Answer it with `values` alone: it takes no `text` beside them, no `files` and no decline. `text` `stop` alone ends the run at that step.

A checkpoint, of kind `checkpoint`, is answered with `continue` and its own `id`:

```json
{"run_id": "release-3f9a01c2", "id": "checkpoint", "continue": true}
```

To the checkpoint question, true continues from the checkpoint and false starts from the first step. The mismatch is the request `proceed`, answered only by its id, so a late or repeated answer to the checkpoint question never approves it: true continues from a checkpoint that no longer matches, and false ends the run.

## Ask the operator

A looprail with an `[operator]` table has an operator beside its run. When the user asks what is going on, `ask_operator` puts their question to it, on a running run or an ended one, and answers with what it says. The answer is also written to `operator/answers/<n>.md` in the run folder:

```json
{"run_id": "release-3f9a01c2", "question": "Why is review slow?"}
```

Once the run ended, `reflect` has the operator look back at it, when the user asks for that. It answers with a table per step, what went well, what was slow or broke, and the changes it proposes to the looprail as a diff, and writes that to `operator/reflection.md`. It is refused while the run goes.

A change the reflection proposes takes a new run, since a resume is refused once the file changed:

```json
{"run_id": "release-3f9a01c2"}
```

The operator only answers. Its recommended answer to a question is the user's to give.

## Stop and resume a run

`cancel_looprail` interrupts the run's process and everything it started, and keeps its checkpoint.

```json
{"run_id": "release-3f9a01c2"}
```

`resume_looprail` continues a cancelled, failed or interrupted run from its checkpoint, in the same run folder, with the inputs the checkpoint recorded. What the checkpoint marks finished does not run again; a step in flight runs again. A resume is refused when the looprail file, a file it runs, a brief or the inputs changed since the checkpoint was saved: start a new run then.

When the server starts, it looks in the runs folder and reports every run that left a checkpoint. A run that stopped before it finished is reported as interrupted, and one that ended as failed, for example when the harness that started an earlier server exited and the server stopped its runs. They are never started again on their own, and `resume_looprail` continues them.

When the client closes the server, every run it owns is cancelled the same way, and keeps its checkpoint.

## Capacity

Runs are not capped by count, so a start or resume is never refused for how many runs are active. Instead every step takes a slot of its kind, shared by every run in your home, whichever server or terminal started it. At most 30 agent steps (`agent` and `agent-gate`), 10 shell steps per CPU (`shell` and `shell-gate`), 50 `mcp` steps and 50 API calls (`api` and `decision-model`) run at once.

A step whose kind is full waits for a free slot, and the run says so in its output. The server passes its `--kind-limit kind=N` flags on to its runs.

A looprail's `[limits.<key>] max_parallel` caps how many of its own units hold that key at once, such as `shell` or `agent.claude-agent-acp`. It caps each run on its own, not the server. `get_looprail_capacity` shows both: per kind the steps running in your home against its limit, and per limit key the slots in use and waiting summed over the runs, each run's share and its own `max`.

## Write a looprail

Put a project's looprails in `.agents/looprails/<name>.toml`, and your own in `~/.agents/looprails/`. A small one:

```toml
[metadata]
spec_version = "1.0.0"
name = "release"
description = "Tag a release after the tests pass and a person agrees."

[inputs.static]
version = {
  description = "The version to tag, without the leading v.",
  schema = { type = "string", minLength = 1 }
}

[[step.test]]
kind = "shell"
description = "Runs the test suite."
run = ["go test ./..."]

[[step.approve]]
kind = "human"
description = "Asks a person whether to tag the release."
needs = ["test"]
ask = "Tag {{ inputs.version }}?"

[[step.tag]]
kind = "shell"
description = "Tags the commit with the version."
needs = ["approve"]
run = ["git tag v{{ inputs.version }}"]
```

- `[metadata]` declares the spec the file is written for in `spec_version`, with its `name` and `description`.
- When `validate_looprail` reports a file of another spec major (`spec-major`), call `get_looprail_migration` with `file`. It says which steps are automatic for that file, each place left by hand with its line and guide step, and the guides that move it to the spec this looprail reads.
- For a file of an older major, `migrate_looprail` with `file` answers with the diff of the automatic steps and changes nothing. Once the user agrees, call it with `write` to write the file and every looprail it runs. Change what is left by hand as the guides say, and validate the file again.
- `start_looprail` refuses a file that is, or runs, a file of an older major, and names the `migrate_looprail` call.
- Each step is `[[step.<name>]]` with a `kind`: `shell`, `shell-gate`, `agent`, `agent-gate`, `decision-model`, `human`, `api`, `mcp`, `looprail`, which runs another looprail file, or `wait`. A `wait` step waits until something outside the run holds, such as a file appearing (`until = { file = "<path>" }`) or a signal sent to the run (`until = { signal = true }`). It can also poll an API until it answers (`until = { api = { url = "<url>", wait_status = [], fail_status = [] } }`).
- `needs` orders the steps; steps with nothing between them run at the same time.
- Every static input, step and declared output has a `description`, one sentence on what it is for; a file that leaves one out does not load.
- `{{ }}` references pass inputs and outputs between steps. A shell step writes outputs to `$LOOPRAIL_OUTPUTS` and declares them under `[step.<name>.outputs]`.
- A top-level `[state]` table keeps typed values across the whole run. Any step reads one as `{{ state.<name> }}`; a shell step changes it with `KEY=value` or `KEY+=value` lines in `$LOOPRAIL_STATE_UPDATES`, and an agent step with its `state_set` and `state_append` tools. A step of any kind, a gate or a looprail step too, puts its own outputs there when it ends with `state_update = { set = { <state> = "{{ outputs.<output> }}" } }`, or `append` to add to a list. The spec's `state` page has the detail.
- `for_each` runs a step once per item of a list, and `on_fail` sends a failed step back to an earlier one.
- An agent step names its harness and model in `agent` and reads its instructions from a `brief` file next to the looprail.
- `agent = { name = "<name>" }` names a named agent instead, an `[agents.<name>]` with a required `lifetime` (`step`, `item` or `run`) and `llm` list; the spec's `agents` page has its fields, and `rules/agents` its rules.
- An `api` step sends one HTTP request, and an `mcp` step calls one tool on an MCP server. A token comes from looprail's environment as `{{ env.<NAME> }}`, which only their `url`, `headers`, `body`, `command` and `arguments` may hold, and its value is hidden from everything the run writes.

Two habits make a looprail easier to run and to change:

- Share data between steps through `[state]`, not through files a step writes and a later one reads. An agent reads a value with `state_get` when it needs it; its prompt names each value with its type and description but does not hold it, so long text can live there. A child looprail gets what it needs as inputs and hands back what it found through `[outputs]` taken from its state.
- Declare each agent once as a named `[agents.<name>]` and name it from every step that uses it, rather than writing a harness and model on each step. Its `llm` rows fall back in order, its `lifetime` lets a session span steps, and changing its models is one edit.

The spec has every field, with examples: read the page of each kind you use. After you write or change a file, call `validate_looprail` and fix what it names before you start a run.

## Update a looprail

Change the file, then validate it. A run loads its looprail when it starts, so a change reaches the runs started after it. A stopped run whose file changed cannot be resumed from its checkpoint, because the checkpoint records the hash of every file it ran: start a new run.
