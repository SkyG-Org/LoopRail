# Running and writing looprails

A looprail is a TOML (or JSON) file that runs steps in order: shell commands, gates, agents, decisions, questions for a person, and other looprail files. This guide covers running one through this MCP server, and writing and changing one. The file format itself, every field with examples, is the spec, in pages: `get_looprail_file_spec` with no page returns its index, which says what a looprail is and names every page, and with `page` one page, such as `kinds/api` or `rules/steps`. It is the resource `looprail://spec`, and each page `looprail://spec/<page>`.

Before you run a `looprail` command you have not used, call `get_looprail_cli` with it, such as `{"command": "runs resume"}`: it gives the command's arguments, flags, exit codes and the shape of its `--json` output, as `looprail help --json` does. The resource `looprail://cli` holds every command.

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

`start_looprail` starts a run and answers at once with its `run_id` and its state. It never waits for the run to finish.

```json
{"file": ".agents/looprails/release.toml", "inputs": {"version": "1.4.0"}}
```

Each run gets its own run folder under the runs folder (`LOOPRAIL_RUN_DIR`, by default `.tmp/agents/looprail/runs`), as `<run_id>`, so two runs of the same looprail with the same inputs never share one. The run works in the server's project folder, the folder it was started in unless it was given `--dir`.

Leave `inputs` out, or give some of them, and the run is `awaiting_inputs`: its pending request of kind `inputs` carries the form's schema, one field per static input with its `name`, `description`, `default` if it has one and its `schema`, a JSON Schema. A field with no default is required.

Each looprail also has its own tool, `looprail_<name>` (`looprail_release` for the one above), whose arguments are the looprail's inputs. Calling it is `start_looprail` with that file, and calling it with only `run_id` is `resume_looprail` for that run, which must be a run of the same looprail.

```json
{"version": "1.4.0"}
```

`"mode": "continue"` resumes the latest stopped run of the same file that left a checkpoint (with the same inputs, when you give them) instead of starting a new one. With none, the run starts from the first step and its status says so. `"unattended": true` is for a run nobody will answer, such as one a scheduled job starts. A failed step that would ask a person, a `human` step and a step's agent's `ask_human` question each stop the run rather than wait, and inputs left out or wrong fail it. A step with `failover = "agent"` is still handed to its agent. The step that stopped the run fails with an error that says it needs a person, and `resume_looprail` without `unattended` continues the run with a person to ask. It holds for that one start or resume, which `resume_looprail` also takes it for.

## Watch a run

`get_looprail_status` reports a run's state, its steps, what it waits for, its last output and the time of its last event. Once the run ended, it also reports the run's outputs: those its `[outputs]` declare and its steps set, by name with each value whole, a failed run's those of its passed steps. A run another process started, such as `looprail run --detach` or another session's server, is read from its run folder: `run_id` is its id or the path of its run folder, the answer marks it as run by that process, and `wait_seconds` returns when its record changes. The server only reports such a run; `cancel_looprail`, `resume_looprail` and `provide_looprail_input` refuse it while its process lives, naming the process, and `ask_operator` and `reflect` work as for any run.

```json
{"run_id": "release-3f9a01c2", "detail": "brief", "wait_for": "step", "wait_seconds": 120}
```

`wait_seconds` is how long a run that is running and asks for nothing is watched before the answer: 5 seconds when left out, `0` for an answer at once, at most 300. A run that waits for an answer, or has ended, is reported at once. While a run goes, pass 60 to 120 rather than calling quickly in a loop. `start_looprail` takes the same `wait_seconds`, so its answer already says how the run began: running, failed at once, or waiting for its inputs.

`wait_for` says which change of the run ends the wait. Another run's changes never end it.

| `wait_for` | The wait ends when |
|---|---|
| `any` (the default) | anything about the run changes, such as a running step's tokens |
| `step` | a step starts or finishes, or the run's state changes |
| `state` | the run's state changes |
| `input` | a request opens, or the run ends |

`detail` says how much of the status the answer gives. `start_looprail`, `resume_looprail`, `cancel_looprail` and `provide_looprail_input` take it too.

| `detail` | The answer gives |
|---|---|
| `brief` | the state line, the steps on one line (`5/9 done, running: code 3m`), what the run waits for and Next; once the run ended, also the final steps table, the changes and the outputs |
| `normal` | `full` without the commands that follow the run, the Details part and the last output |
| `full` (the default with `run_id`; with no `run_id`, a one-line listing) | every part below |

Every status answer ends with a block of its own holding two lines: `looprail-run: <run_id> <state> <done>/<total>`, a line that stays the same from one version to the next for a program to read, with the steps that passed or were skipped out of all of them, and `cursor: <n>`, the run's version. Give that number back as `since`, and the answer is the state line, what changed since then (the steps that started or finished, the requests that opened or were answered, the state), the steps on one line, what the run waits for and Next, whose call carries the new cursor. It comes at once when a step or a request already changed since the cursor, and otherwise waits as `wait_seconds` and `wait_for` say. A cursor the run no longer knows, from before the last few hundred changes or from another server, gives the full status instead, and says so.

```json
{"run_id": "release-3f9a01c2", "since": 41, "wait_for": "step", "wait_seconds": 120}
```

Leave `run_id` out for one line per run: every run the server owns, and every run that is live or stopped with a checkpoint in the project's runs folder, whoever started it. `state` keeps the runs in one state, or `live` for those `awaiting_inputs`, `running` or `needs_input`, and `limit` keeps the latest that many, 20 when left out. With `detail` `full` each run gets its full status instead of a line.

```json
{"state": "live", "limit": 5}
```

`get_looprail_events` gives a run's events as JSON, oldest first, with its static inputs: the last 50 by default, or with `after`, the `cursor` an earlier answer gave, the events after it. Events are numbered from 1 as the server saw them, across resumes, and `dropped` counts those after the cursor that the server no longer keeps.

The full status has these parts, in this order:

- `## Show the user`: the state line, the steps table and the `Tokens spent:` line, and, once the run ended, the run's outputs after the steps table, by name with each value whole (in the JSON block they are `outputs`). This is what the user sees from you after each call.
- `## Waiting on you`, only when the run asks for something: each pending request and the call that answers it.
- `## Details`: the run folder, the last event, the exit code, errors and the last output.
- `## Next`: the one thing to do now, with a call ready to copy, such as `get_looprail_status {"run_id":"release-3f9a01c2","wait_seconds":120}` while the run goes. After a `brief`, `normal` or `since` answer, the call keeps that view and waits for a step.

A client that sends a `progressToken` with `get_looprail_status` or `start_looprail` gets `notifications/progress` while the call waits: on each change and every 5 seconds, with the steps finished out of all the steps, and a message naming the running steps with their model and elapsed time, such as `review running (claude-agent-acp sonnet) 2m10s`. They stop when the call answers.

| State | Meaning |
|---|---|
| `awaiting_inputs` | The run waits for its inputs. Nothing has run. |
| `running` | Steps are running. |
| `needs_input` | A step asks a person a question, or the run asks whether to continue from a checkpoint. |
| `passed` | Every step passed or was skipped (exit 0). |
| `failed` | A step failed, the file was not valid, or the run could not start (any other exit). The last output says why. |
| `cancelled` | `cancel_looprail` stopped it. Its checkpoint is kept. |
| `interrupted` | Its process stopped before it finished, for example when an earlier server was killed. Its checkpoint is kept. |

A step whose harness hit a usage or rate limit fails with the outcome `limited`, and the status lists it. That is not a crash: wait for the limit to reset, then resume the run.

## Report progress to the user

`start_looprail` returns before the run finishes, so keep the user informed while it goes. Each answer tells you how: show the user its `## Show the user` part, and do what its `## Next` line says.

- Say the run started, with the looprail, its `run_id` and its inputs.
- Watch it with the call `## Next` gives, `get_looprail_status` with `wait_seconds` 60 to 120. Pass `detail` `brief` and `wait_for` `step`, or `since` with the last answer's cursor, so each answer is short and comes when a step starts or finishes. After each wait, say in a line or two what changed: steps finished, the step running now, and output that matters. Do not copy the steps table again on every poll.
- Show the user the steps as a table when they ask, and once more when the run ends, copied from the status's `Steps:` table, one row per step in the looprail's order, with these columns:

  | Step | Status | Elapsed | Model | Tokens | Brief | Input | Output |
  | --- | --- | --- | --- | --- | --- | --- | --- |
  | `code` | passed | 3m07s | claude-agent-acp opus | 120.4k in / 6.1k out | [code.md](file:///repo/briefs/code.md) | brief code.md [needs plan] | branch=fix-1 |
  | `review` | running | 41s | claude-agent-acp sonnet | 38.2k context | [review.md](file:///repo/briefs/review.md) | brief review.md [needs code] | - |
  | `test` | pending | - | - | - | - | go test ./... | - |

  Tokens spent: 120.4k in / 6.1k out, 38.2k context

  - **Status** is the step's status, with its loop, accepted, items or error notes.
  - **Elapsed** is how long the step has run, still counting for a running step, and `-` before it starts.
  - **Model** is the harness and model of an agent step, so say which model is running a step now. It is `-` for a step with no model.
  - **Tokens** is what the step's agents spent: input (cached tokens included) and output of the turns that ended, over all the step's loops, and the context of a turn still running, the only figure a harness gives before the turn ends. It is `-` for a step that spent none. Copy the `Tokens spent:` line under the table too, the run's total so far.
  - **Brief** links the step's brief file, and is `-` for a step without one.
  - **Input** and **Output** are the status's one-line summaries of what the step is given and what it produced. Do not invent them for a step that has none; leave `-`.
- In Claude Code, `looprail install` adds a status line (`looprail statusline`) that shows the active runs under the prompt, and a PostToolUse hook (`looprail hook post-tool-use`) that shows the user the run's state and a line per step after each `start_looprail`, `resume_looprail`, `cancel_looprail`, `get_looprail_status` and `provide_looprail_input` call, and each call of a looprail's own tool. The user sees that status without you, so say only what changed.
- When the run needs input, say what it asks. Answer it yourself only if the user already gave you the answer; otherwise ask them.
- When it ends, show the table once more with the final state, and on a failure name the failed step and its last output. For `limited`, say when to resume.
- Report only what the status says; never guess a step's result.

## Answer a run

A run in `awaiting_inputs` or `needs_input` does not move on until `provide_looprail_input` answers it. Each pending request has an `id` and a `kind`.

The inputs, for a request of kind `inputs`. A value still wrong comes back in the request's `errors`, naming the field, and the run waits again:

```json
{"run_id": "release-3f9a01c2", "inputs": {"version": "1.4.0"}}
```

A question, of kind `question`, answered by its id. When a step runs for each item of a list, several questions can be open at once; answer each by its id, in any order:

```json
{"run_id": "release-3f9a01c2", "id": "q2", "text": "continue"}
```

What the text does is the step's business. For a human step it is the step's `answer` output, and `stop` ends the run at that step.

A question may carry `choices`. When a step fails, its question also carries `failure`: the step's error, the end of the failed command's output, the path of the step run's log folder, which holds all of that output, and, when there is one, the `summary` that explains the failure, which `get_looprail_status` shows under "Waiting on you". Answer it with one of its choices as `action`: `retry` to run the step again, with `text` as feedback if you like, `skip` to go on past the failure or `stop` to end the run. When a gate fails and the agent of its `on_fail` target, or its own, still has a live session, the question also offers `feedback` and `ask`, which take `text` and send it to that session: `feedback` tells the agent and runs the gate again, and `ask` asks the agent and asks the same question again with its `reply`:

```json
{"run_id": "release-3f9a01c2", "id": "q3", "action": "feedback", "text": "The test needs the fixture from testdata; use it."}
```

A step offers `retry` and `feedback` 3 times per loop between them, or as many as its `max_retries` says, and then only `skip` and `stop`, with `ask` when it was offered. `ask` never counts. The step list shows each retry with its feedback.

A human step that declares `choices` offers those, and the chosen one becomes its `answer`. An action the question does not offer is refused, and the question still waits. Plain `text` still answers any question.

A question a step's agent asks has `source` `agent` and a `question_kind`: `text`, `confirm`, `choice`, `multi_choice` or `form`. `get_looprail_status` shows its options or its form's fields, its default, the files it attaches by path, size and type, and the operator's proposal, with the call that answers it. Answer it with `values` in its kind's shape: a string for `text`, `true` or `false` for `confirm`, an option id for `choice`, a list of option ids for `multi_choice`, and an object of the schema's fields for `form`. `text` beside `values` is a note, and `files` lists paths of files to give the agent, which are copied into the run folder:

```json
{"run_id": "release-3f9a01c2", "id": "q4", "values": ["api", "docs"], "files": ["notes/scope.md"]}
```

An answer the run refuses, such as `values` of the wrong shape, is an error that says why, and the question still waits. The action `decline` leaves the answer to the agent. `text` or `action` alone still answers a `text`, `confirm` or `choice` question: `yes` or `no`, or an option id.

The operator's proposal is the user's to give: give it only when the user takes it, with the call `get_looprail_status` shows.

A checkpoint, of kind `checkpoint`: `true` continues from it, `false` starts from the first step:

```json
{"run_id": "release-3f9a01c2", "continue": true}
```

Give one kind of answer: `inputs`, `text`, `action`, `values` or `files` for a question, or `continue`. `id` may be left out when only one request of that kind is open.

## Ask the operator

A looprail with an `[operator]` table has an operator beside its run. When the user asks what is going on, `ask_operator` puts their question to it, on a running run or an ended one, and answers with what it says. The answer is also written to `operator/answers/<n>.md` in the run folder:

```json
{"run_id": "release-3f9a01c2", "question": "Why is review slow?"}
```

Once the run ended, `reflect` has the operator look back at it, when the user asks for that. It answers with the reflection, a table per step, what went well, what was slow or broke, and the changes it proposes to the looprail as a diff, and writes it to `operator/reflection.md`. It is refused while the run goes. A change it proposes takes a new run, since a resume is refused once the file changed:

```json
{"run_id": "release-3f9a01c2"}
```

The operator only answers. Its recommended answer to a question is the user's to give.

## Stop and resume a run

`cancel_looprail` interrupts the run's process and everything it started, and keeps its checkpoint. The run is then `cancelled`.

```json
{"run_id": "release-3f9a01c2"}
```

`resume_looprail` continues a cancelled, failed or interrupted run from its checkpoint, in the same run folder, with the inputs the checkpoint recorded. What the checkpoint marks finished does not run again; a step in flight runs again. A resume is refused when the looprail file, a file it runs, a brief or the inputs changed since the checkpoint was saved: start a new run then.

When the server starts, it looks in the runs folder and reports every run that left a checkpoint: as `interrupted` when it stopped before it finished, and as `failed` when it ended, for example when the harness that started an earlier server exited and the server stopped its runs. They are never started again on their own, and `resume_looprail` continues them.

When the client closes the server, every run it owns is cancelled the same way, and keeps its checkpoint.

## Capacity

Runs are not capped by count, so a start or resume is never refused for how many runs are active. Instead every step takes a slot of its kind, shared by every run in your home, whichever server or terminal started it: at most 30 agent steps (`agent` and `agent-gate`), 10 shell steps per CPU (`shell` and `shell-gate`), 50 `mcp` steps and 50 API calls (`api` and `decision-model`) run at once. A step whose kind is full waits for a free slot, and the run says so in its output. The server passes its `--kind-limit kind=N` flags on to its runs.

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

- `[metadata]` declares the spec the file is written for in `spec_version`, with its `name` and `description`. When `validate_looprail` reports a file of another spec major (`spec-major`), call `get_looprail_migration` with `file`: it says which steps are automatic for that file, each place left by hand with its line and guide step, and the guides that move it to the spec this looprail reads. For a file of an older major, `migrate_looprail` with `file` answers with the diff of the automatic steps and changes nothing; once the user agrees, call it with `write: true` to write the file and every looprail it runs. Change what is left by hand as the guides say, and validate the file again. `start_looprail` refuses a file that is, or runs, a file of an older major, and names the `migrate_looprail` call.
- Each step is `[[step.<name>]]` with a `kind`: `shell`, `shell-gate`, `agent`, `agent-gate`, `decision-model`, `human`, `api`, `mcp` or `looprail`, which runs another looprail file.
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
- Declare each agent once as a named `[agents.<name>]` and name it from every step that uses it, rather than writing a harness and model on each step: its `llm` rows fall back in order, its `lifetime` lets a session span steps, and changing its models is one edit.

The spec has every field, with examples: read the page of each kind you use. After you write or change a file, call `validate_looprail` and fix what it names before you start a run.

## Update a looprail

Change the file, then validate it. A run loads its looprail when it starts, so a change reaches the runs started after it. A stopped run whose file changed cannot be resumed from its checkpoint, because the checkpoint records the hash of every file it ran: start a new run.
