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

`detail` says how much of the status the answer gives. `start_looprail`, `resume_looprail`, `cancel_looprail`, `provide_looprail_input`, `control_looprail_run`, `set_looprail_title` and `stop_operator_turn` take it too. Left out, it is `full`, but `resume_looprail`, `provide_looprail_input`, `control_looprail_run`, `set_looprail_title` and `stop_operator_turn` answer with the `brief` status while the run is live.

A run another process started, such as `looprail run --detach` or another session's server, is followed from its run folder's events, as the server follows its own. `run_id` is then its id or the path of its run folder, and the answer marks it as run by that process. The wait returns when its events change.

Such a run takes replies from any front end, so `provide_looprail_input`, `control_looprail_run`, `set_looprail_title`, `stop_operator_turn`, `signal_looprail`, `ask_operator` and `reflect` work as for any run. Only `cancel_looprail` and `resume_looprail` refuse it while its process lives, naming the process, since only that process can stop or start it.

### The cursor

Every status answer ends with a text block of its own holding two lines. The first, `looprail-run: <run_id> <state> <done>/<total>`, stays the same from one version to the next for a program to read; `<done>` counts the steps that passed or were skipped. The second, `cursor: <n>`, is the run's version: it counts the changes of what the run's events said, as the terminal UI and the pages redraw them. It counts from an epoch the server draws at random as it starts, so the number is large and another server's cursor is all but never one of its versions.

Give that number back as `since`, and the answer is only what changed since then. That is the state, the counts, the `changes`: the steps that started or finished and the requests that opened or were answered, each with a short `text`, and `closed`, the ids of the requests answered or closed. It also gives the steps that run or failed, what the run waits for and `next`, whose call carries the new cursor. Once the run ended, it gives every step.

It gives the newest 25 `changes`, and `changes_left_out` counts the older ones: `get_looprail_steps` with the same `since` pages through every step that changed, and `next` names that call. Follow its `next_page` until none comes.

The answer comes at once when a step or a request already changed since the cursor, and otherwise waits as `wait_seconds` and `wait_for` say, on the same changes the cursor counts, so a change between two calls is never missed. A cursor the run no longer knows gives the brief status instead, with that cursor as `expired`. That is a cursor from before the last few hundred changes, or from another server, such as this one before it restarted: the epoch tells them apart, so a cursor kept across a restart gets the brief status, never only some of the changes.

```json
{"run_id": "release-3f9a01c2", "since": 41, "wait_for": "step"}
```

### Every run, and its events

Leave `run_id` out for each run in short: its state, counts, the steps that run or failed and what it waits for. The list holds every run the server owns, and every run that is live or stopped with a checkpoint in the project's runs folder, whoever started it. `state` and `limit` narrow it, `more` counts the older runs `limit` left out, and a full `detail` gives each run's full status.

```json
{"state": "live", "limit": 5}
```

`get_looprail_events` gives a page of a run's events as JSON, oldest first, with its own static inputs as `inputs`; `get_looprail_inputs` gives those of the runs of its looprail steps too. It names the looprail as `loop` beside `looprail`. The run comes as a brief status gives it: while it is live only the steps that run or failed, and once it ended every step, with its outputs, tokens and changes. `next` names the `get_looprail_status` call that gives the rest.
It gives the last events by default, or with `after`, the `cursor` an earlier answer gave, the events after it. Events are numbered from 1 as the server saw them, across resumes, and `dropped` counts those after the cursor that the server no longer keeps. `more` holds the `get_looprail_events` call that gives the events before these, and is left out when the server keeps none.

A page holds at most `limit` events, 50 by default and at most 500, and stops before the event that would take the answer past 16 KiB, the most a client such as Claude Code reads whole. It always holds one event at least, so paging always moves on. While the server keeps events after the page, `after` is set: call again with it as `after` for the next page. An event too large for a page on its own comes with its largest fields left out, and its `left_out` names them: the `inputs` of a run event, for one, which `get_looprail_inputs` gives.

When the run is itself too large to leave room for an event, the answer comes without its largest parts, such as its `inputs`, `pending` or `steps`, and the answer's own `left_out` names them: `next` names the calls that give them.

### The run resources

Each part of a run is also a resource, JSON a client can list, read and subscribe to instead of calling a tool again. A resource and the tool that shows the same part give the same JSON.

| URI | Holds |
| --- | --- |
| `looprail://runs` | Every run the server reports, each in short, as `get_looprail_status` lists them with no `run_id`. |
| `looprail://run/<id>` | The run, the JSON of `get_looprail_status` with its `run_id`. |
| `looprail://run/<id>/design` | The design, as its event gave it. |
| `looprail://run/<id>/steps` | The first page of the steps, and of the steps of each looprail step's earlier loops, as `get_looprail_steps` with its `run_id` gives it. |
| `looprail://run/<id>/steps/<path>` | One step, such as `single[0]/review` or `w@1[0]/probe`, with its attempts, files and first page of items, or one item of a `for_each` step, such as `rollout[1]`. |
| `looprail://run/<id>/requests` | Every open request, each with the call that answers it. |
| `looprail://run/<id>/requests/<request>` | One open request, by its id. |
| `looprail://run/<id>/state` | The run's `[state]`, with what changed each entry. |
| `looprail://run/<id>/state/<key>` | The state of a looprail step's run, by its loop path, such as `w@3[0]`. |
| `looprail://run/<id>/operator` | The operator, with its turns queued, running and ended. |
| `looprail://run/<id>/operator/turns/<n>` | One turn, by the number of its folder `operator/turns/<n>` or by its id, with its transcript. |
| `looprail://run/<id>/trail` | The trail's newest records. |
| `looprail://run/<id>/logs/<step>` | The newest records of a step's log folder, or an item's. |
| `looprail://run/<id>/output/<step>` | The end of a shell or script step's output log, or an item's, as plain text. |
| `looprail://run/<id>/events` | The run as a brief status gives it, with its last events, the JSON of `get_looprail_events` with its `run_id`. |
| `looprail://run/<id>/limits` | The limit slots the run holds and waits for. |
| `looprail://run/<id>/inputs` | Each run with inputs, the run's own and each looprail step's run's, by its prefix, with its inputs' names and the size of each value. |
| `looprail://run/<id>/inputs/<prefix>` | The input values of a looprail step's run, such as `checks[1]/`, each whole. |

`resources/list` gives `looprail://runs`, the documentation and each run, newest first, a page at a time; the parts of a run are templates, in `resources/templates/list`. A URI of a run, a step, a request, a state, or a turn the server does not know is a resource-not-found error that names it.

The trail, a log, an output log and the events give their newest part. `more` holds the call that gives the rest: `get_looprail_events` for the events, `get_looprail_trail` for the trail and a log. The steps, and a step's outputs, items and attempts, give their first page, and `next_page` the `page` of `get_looprail_steps` that gives the next. An output log that is cut says so on its first line, and `get_looprail_output` gives any part of it.

A client that subscribes to a resource gets `notifications/resources/updated` with its URI when the run's events change it, from any front end, or, for `looprail://run/<id>` and `looprail://runs`, when the run's process ends or is interrupted, and reads it again. It gets at most one a second for each URI, and always one after the last change. A client that subscribed to nothing gets none.

- `looprail://run/<id>` changes with the run, its design, steps, requests and waits; `looprail://runs` with the run itself, a new session and its errors.
- `/steps` changes when a step changes state or a wait step starts or stops waiting, and `/steps/<path>` when that step, or its `for_each` step, changes. An operator's status update changes neither.
- `/requests` and `/requests/<request>` change when a request opens or closes, `/operator` with the operator and `/operator/turns/<n>` with that turn, `/state` and `/state/<key>` with that state, `/limits` with the limit slots, and `/events` with every event.
- The trail, a step's log and its output log grow between the events. Their update comes when a step changes, for the trail, or when their step does: tail them in between with `get_looprail_trail` or `get_looprail_logs` with `after` the last record they gave, or `get_looprail_output` with `from` the `next` of its last answer.
- `notifications/resources/list_changed` comes when a run joins or leaves the runs the server reports.

### One part of a run

Each part of a run also has a tool, for a client that only uses tools. Each takes `run_id`, answers with the part as JSON, and gives the same JSON as the part's resource when it is asked for what the resource holds.

| Tool | Gives |
| --- | --- |
| `get_looprail_design` | The design: the steps with their kind, description, `needs`, `on_fail`, `for_each`, `max_loops`, brief, agents and the looprails they run, and the agents with their lifetime, files and models. |
| `get_looprail_steps` | A page of the steps, with every field of their step events, their `attempts` and each `for_each` item as a row. `step` gives one step or item, `under` a path's steps, as `single-ticket[2]`, and `since` the steps that changed since a cursor, with the new `cursor`. |
| `get_looprail_requests` | Every open request of any kind, each with the call that answers it; `id` gives one. |
| `get_looprail_state` | The run's `[state]`, or with `key` a looprail step's run's, with each entry's value, the steps that wrote it, and in `units` its history. |
| `get_looprail_operator` | The operator's state and note, its status updates, and its turns queued, running and ended; `turn` gives one turn with its transcript. |
| `get_looprail_trail` | A page of the trail's records, oldest first, of one `step` or `item` or of all. With no `after`, the newest; with `after`, a record's id, the records just after it, and `after` in the answer names the next page. |
| `get_looprail_logs` | The newest `n` records of a step's latest log folder, or an item's, or of the whole run, with the log folder. |
| `get_looprail_output` | A shell or script step's output log: its end, or with `from`, a byte offset, only what follows it. `next` is the `from` that gives what is written after this answer. |
| `get_looprail_limits` | The limit slots the run holds and waits for. |
| `get_looprail_inputs` | The index of the inputs of the run and of each looprail step's run: each `prefix` with the size of each input. `prefix` gives one run's values whole. |

`get_looprail_steps` pages the steps in run order, then the steps of earlier loops. `under` keeps a path's steps first, then `since` keeps those that changed, then a page holds at most `limit` steps, 50 by default and at most 500, and stops before the step that would take the answer past 16 KiB, with one step at least. While more follow, `next_page` is set: give it as `page`, with the same other arguments, for the next page. `under` takes no `step`, which names one step.

A `next_page` goes only with the arguments of the answer that gave it: one of a `since` answer needs a `since`, one of an answer without `since` needs none, and one of a `step` answer needs that `step`. Any other is an error that names the answer it is of. A `since` cursor that expired between two pages gives every step from the first, with `expired`, whatever `page` says, so no step is missed: read the pages again from that answer.

A step too large for a page on its own comes without its items, and `items_left_out` counts them. One still too large comes without its `outputs`, then its `attempts`, then its largest other fields, such as `retries`, until it fits, and `left_out` names them. It always keeps its `name` and `status`. `get_looprail_steps` with that `step` pages them with the same `limit`, `page` and `next_page`: the step's outputs by name, then its items, then its attempts, or an item's outputs, then its attempts.

A step, or an item, whose own fields are too large to come with it on a page comes without its largest ones, and the answer's `left_out` names them, such as `step.retries` or `item.label`. The pages give them first, before its outputs.

One of them too large for a page on its own comes in pieces: `piece` gives its name in `of`, such as `step.retries`, `outputs.plan`, `items[3]` or `attempts[0]`, its JSON text from the byte `from` and its `size`. Join the `text` of each piece in order, following `next_page`, and read it as JSON.

### The parts of a status

A status answer is data, a JSON object that comes once: as its structured content for a client that takes it, or else as its first text block. It holds `runs`, one run, or every run a listing shows, `cursor`, and `next`, the one thing to do now with a call ready to copy. Then comes the block with the machine line and the cursor. `start_looprail` puts a hint between them.

Each run in `runs` has:

- `run_id`, `looprail`, `title` and `title_by`, who set it; `state` and `note`, what the server says about it, such as where it found it. `done` and `total` count the steps that passed or were skipped, and all the steps.
- `session` counts the first session and each resume from 1, and `sessions` say how each one before ended. `pause` is pausing or paused while a person paused the run. `controls` is set while it takes a pause, resume or kill, and ask while `ask_operator` can ask its operator. Once it stopped, `end` says how it ended, `resume` is the command that continues it, and `signals` are the steps on `until.signal` that keep a signal sent now.
- `inputs` holds the run's own input values, under the empty key, and `input_runs` counts the runs of its looprail steps with inputs, which `get_looprail_inputs` gives by prefix.
- `steps`, in the looprail's order. A part a step does not have is left out. Each step has:
  - its `name`, `status`, `started`, `finished` and `elapsed`, still counting at the answer for a running step. On a step of a looprail step's item's run, `shown` is its name with each such item named by the title the operator gave its run, as `run-waves[wave 3]/single-ticket[#1563]/code`, where `name` keeps the index, as `run-waves[0]/single-ticket[2]/code`. Show the user `shown` when it is there, and call the tools with `name`.
  - its `model`, the harness and model of an agent step, and `tokens`, what its agents spent over all its loops. That is `in`, cached tokens included, and `out` of the turns that ended, and `context` for a turn still running, the only figure a harness gives before the turn ends.
  - its `brief`, the path of its brief file, and `input` and `output`, one-line summaries of what it is given and what it produced.
  - its `changes`, `loops`, `retries` with their feedback, `accepted`, `waiting`, `outcome`, `decision`, what the run last decided about it, the first line of its `error`, its `failover` and the operator's note.
  - its `outputs` once it ended, `tools`, the tool calls its agents started, and `log`, `output_log` and `start_state`, its latest run's files, relative to the run folder. A step of a looprail step's run gives its `loop_path`. A for_each step gives its `items`, each with its `index`, its `label`, the item's value as JSON, its `title`, the title the operator gave a looprail step item's run, as `#1563`, which names the item in place of its index, its `status`, times, `error`, `outputs` and `tries`.
  - in a run in short, a brief or `since` answer or a listing's, only the items of a for_each step that run or failed, without their `outputs`, with `items_total` and `item_counts`, how many there are in each status: `get_looprail_steps` with `step` pages through every item.
- `tokens`, the run's total so far, and `changes`: the lines the run's agents added and removed, and the files they edited and read. Once the run ended, `outputs`, the run's outputs by name with each value whole.
- `pending`, what the run waits for a person to answer: each request with its `id`, `kind`, what it asks, the `command` a question about the operator's command asks to run, the inputs, agents and limits of the `confirm` request under `confirm`, and `answer`, the `provide_looprail_input` arguments that answer it.
- `waiting`, the wait steps waiting on their condition: each with its `id`, `step`, `item`, `description`, `until`, the condition, `since`, when it began to wait, and `waited`. No answer ends a wait, so show it as waiting for: <description>, never as a question. A wait whose `until` is `signal` ends with a signal: `signal_looprail` sends one, which the step takes, a stopped run keeps, or the run refuses, saying when it came early. A run whose steps at work all wait is `waiting`.
- `operator`: its `state`, its `error`, its latest `note` on the run, and its latest `status` update, posted every few minutes. The update has a `headline`, a `detail` paragraph, its `worries`, an `estimate` in words, such as "about 12 to 20 min more" or "unknown", with its `eta` times, and a `confidence`.
  - The `eta` has `from` and `to`, its `basis`, what the times rest on, and its `source`: `operator` for the operator's own estimate, judged from what the run did so far, or `computed` when the operator gave none and looprail computed it from the run's timings.
  - For the operator's own estimate, `check` is a sentence that gives looprail's computed range, when the middles of the two ranges are more than about 3 times apart.
  - When you give the user the estimate, tell them who made it, its confidence, and the check when there is one.
- `limited`, `errors`, `resumable`, `foreign`, `dir`, and `migrated`, what an update of its older spec major files wrote. Once the run ended, `wait_ms` is how long its waits took. A full status adds `last_event`, `exit`, `last_output`, `follow`, the commands to follow the run in a terminal or browser, and `logs` and `checkpoint`, relative to `dir`. It adds `earlier`, the steps of the loops before a looprail step's latest, `states`, the `[state]` values of the run and its looprail steps' runs, and `offered`, the offer to update older files. A failed run gives its `last_output` in every view.

Once a session, when a newer looprail release is out, `update` says so, with the release and how to install it. A later answer's `update` can say that the looprail install is outdated and how to update it, or that it was updated. Show it to the user as it is: you cannot update looprail yourself.

`detail` says how much of that an answer gives. `brief` and a `since` answer give, while the run goes, only the steps that run or failed, with no tokens, changes or operator; once it ended they give every step. `normal` gives every step, and `full` adds what is listed above. For a live run of more than 60 steps, `normal` and `full` too give only the steps that run or failed, and no `earlier`: `steps_left_out` counts the others, and `next` names `get_looprail_steps`, which pages through every one.

A client that sends a `progressToken` with `get_looprail_status` or `start_looprail` gets `notifications/progress` while the call waits. They come on each change and every few seconds, with the steps finished out of all the steps. Their message is what the status bar of `run --web` says at that moment, such as `review step 3 of 4 · Can't tell yet · 1 more step`. It names the step the run is at and where, the wait steps waiting on their condition and the estimate, and each run's id when there are more. They stop when the call answers.

A client that does not declare the Tasks extension gets a log message, `notifications/message` with the logger `looprail.run`, each time a run needs a person or fails. Its level is `warning` when the run needs a person, and `error` when it failed or was interrupted. Its data is `run <run_id>: ` and what the run waits for or why it stopped, with the tool to call next: `provide_looprail_input` or `resume_looprail`.

- Until the client sends `logging/setLevel`, the server sends `warning` and above. After that, it sends what the level the client set lets through.
- A client that declares the Tasks extension gets `notifications/tasks/status` instead, never both.

For a client that declares the Tasks extension, each run is a task whose `taskId` is its `run_id`, and stays so when the run is resumed.

- The task is `input_required` while the run has an open request of any kind, the offer to update its files and the confirmation included, and `working` while it runs with none, its wait steps included.
- Its `statusMessage` names each open request, the step it is about and the `provide_looprail_input` call that answers it.
- `tasks/get` carries the run in `_meta."looprail/run"`, the same JSON as `looprail://run/<id>`, and `_meta."looprail/retryable"` says whether `resume_looprail` continues it.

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
