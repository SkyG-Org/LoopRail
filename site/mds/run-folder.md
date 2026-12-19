# The run folder

This page covers what a run leaves on disk and the commands that read it: the runs folder, the two files a runner and its front ends share, the runner, the operator folder, [checkpoints](glossary.md#checkpoint), `runs`, `runs resume` and `runs status`. Starting and answering a run is in [Running a looprail](running.md).

## The runs folder

`LOOPRAIL_RUN_DIR` names the folder that holds every run's folder.

- Unset or empty, `run.dir` in your [config file](configuration.md) names it, and with neither it is `.tmp/agents/looprail/runs`. A relative value is relative to the working directory.
- Each run gets `<LOOPRAIL_RUN_DIR>/<looprail file name>-<hash>`. The hash also covers the working directory, with its symlinks resolved, so a project opened through a symlink and through its real path finds the same run folder.
- The `auth` folder beside it holds the [grants](glossary.md#grant) of [MCP servers with `auth`](mcp-sign-in.md#where-grants-are-kept): one file per grant, keyed by the server's address and client, readable by its owner only. It follows `LOOPRAIL_RUN_DIR` and `run.dir` too, and clearing the runs leaves it. Its `harnesses/` folder holds the [harness records](harness-sign-in.md#what-looprail-keeps), one per harness command, which hold no token.
- A `looprail` [step](glossary.md#step)'s [looprail](glossary.md#looprail) gets its own run folder.
- `run`, `runs`, `runs resume`, `runs status` by run id, `statusline`, `hook post-tool-use` and `mcp` all look for runs there.

Set it to an absolute path and every project shares the folder, and `runs` and `statusline` then show all their runs.

- `runs resume` finds a run's project from its `state.json`. `runs status --web` needs none: it draws the run from its events.
- An `mcp` server lists only its own project's runs that left a checkpoint or that a process still runs, [as they ended or run](../../docs/reference/mcp/README.md), and reports a run another process runs without controlling it. A global one, with `--global`, lists them all.

## What a run folder holds

| Path                   | Holds                                                                                                               |
| ---------------------- | ------------------------------------------------------------------------------------------------------------------- |
| `state.json`           | The run's record, which the runner replaces after every change. The list under this table says what it holds, and [Watching a run](#watching-a-run) which commands still read it. |
| `logs/`                | Every log of the run, as JSONL records. [The logs](#the-logs) say how it is laid out.                               |
| `steps/<step>/<loop>/` | That run of the step: its outputs, its `start-state.json` for a looprail with `[state]`, the run folder of a looprail step, and a script step's script, as `script/<file name>` or `script/script`. |
| `checkpoint.json`      | What finished, for `--continue`.                                                                                    |
| `sessions.json`        | The ACP session id of each `run` and `item` agent, which a resumed run loads again, as [A step that was running](run-control.md#a-step-that-was-running) says. |
| `events.jsonl`         | The run's [`--std` events](../../docs/reference/protocol/README.md), one per line, every session's in order. The [runner](#the-runner) appends them and every front end reads them. At 100,000 lines or 10 MiB a file closes and the events go on in `events-0002.jsonl`, and on. |
| `replies.jsonl`        | The replies to the run, one JSON object per line, each with `from`: the `pid` and `mode` of the process that appended it. Any front end, `runs answer`, `runs signal`, `runs ask` and `runs reflect` append to it, and the runner reads it. It is never rotated. |
| `run.lock`             | Held, with its PID in it, by the runner, from its start to its last event. A reader that finds it free has every line of `events.jsonl`, and a reply appended while it is free has no process to take it. [The runner](#the-runner) says more. |
| `keep`                 | Keeps the run going once the process that started its runner is gone. [Leaving a run](running.md#leaving-a-run) says who writes it. |
| `title.txt`            | The run's [title](operator.md#the-runs-title) a person set, one line, which wins over the operator's `operator/title.txt`. Gone once they clear it. A resume keeps it, and a new run in the folder moves it into `previous/`. |
| `operator/`            | What the run's [operator](glossary.md#operator) writes, and nothing else does. [The operator folder](#the-operator-folder) lays it out. |
| `questions/<id>/`      | The files a person gave with the answer to the [agent question](glossary.md#agent-question) of that id, copied there for the agent, each under the name they sent it, made safe and numbered when the name is taken. [Attachments](agent-questions.md#attachments) says which. |
| `signals/`             | For each `wait` step on `until.signal`, as `<step>` or `<step>[<index>]`: `.waiting` while it waits, left on a stop, and `.json`, the last signal sent while stopped, for the resume. A new run clears it. In a looprail step's run, such a step takes no signal and waits until its `timeout` or a stop. |
| `previous/<started>/`  | The record of an earlier run in the same folder, its `operator/` included.                                          |

`state.json` holds:

- the looprail, the folder it started in, its hash, the inputs, and `sets`: the run's [`--set @<agent>`](run-control.md) sets as given, which `runs ask` and `runs reflect` apply again once the run ended. A continue records only the sets it ran with, its own, and none of the previous record's; a continue given no `--set` records none, so the record names no model the run did not use. No step's `env.*` set is kept, but a secret put in a `command=` or `config.*` value is;
- every step's status, with a script step's `runtime` by name, such as `"runtime": "jq"`, the lists [`for_each`](glossary.md#for_each) steps run over, and `wait_ms`: how long the session's [`wait` steps](../../docs/LRPS/kinds/wait.md) waited on their condition, in milliseconds, summed over the steps, as of the last wait that ended;
- the [limits](glossary.md#limits) in use;
- `pause`, `pausing` or `paused` while a person has the run [paused](glossary.md#pause);
- [`operator`](#the-operator-folder), for a run with an operator;
- the run's [`title`](operator.md#the-runs-title) in force, with `title_by`: `person` or `operator`;
- the run's [`state`](glossary.md#run-state), for a file with a `[state]` table;
- once it ends, its `exit` code and its `end`: `passed`, `failed`, `cancelled` or `interrupted`;
- once it ends, the `outputs` its `[outputs]` declare and its steps set, by name. A run that failed keeps those of its passed steps, and the key is left out when there are none;
- `needs_person`, for a run started with [`--unattended`](run-control.md#running-unattended) that stopped where it would ask a person. Its `question` is the first one the run stopped at, whole, with an empty `id` and the `step` that asked. A looprail step's run's step is named under the looprail step, as `checks/review`. Its `resume` is the command that continues the run with a person to ask.

Each run of an agent step writes these into its `steps/<step>/<loop>/`:

| File | Holds |
| ---- | ----- |
| `prompt.md`, `reply.md` | What the agent was sent and what it answered. After a switch to the next llm row, they are that row's. |
| `prompt-limited-<n>.md`, `reply-limited-<n>.md` | The prompt and reply of a turn that hit a usage limit or a 4xx or 5xx API error, kept when the agent switched to its next llm row. `<n>` counts the switches of the step's run. |
| `usage.json` | The tokens it spent. `"unknown": true` says a turn was cut off, such as by a stop of the run, and its harness did not report what it spent, so the counts leave that turn out. |
| `failure-summary.md` | The summary of a failure, when one was written. |

Each run of a shell or shell-gate step writes `outputs`, the file `$LOOPRAIL_OUTPUTS` names, and `state.json`, the run's state as `$LOOPRAIL_STATE` gives it. A shell step also writes `state-updates`, the file `$LOOPRAIL_STATE_UPDATES` names, which looprail empties after each command. [State](../../docs/LRPS/state.md) says what they hold.

Each run of a step of a looprail with a `[state]` table, and each item's run of a `for_each` step, also writes `start-state.json`. It holds the [run state](glossary.md#run-state) as that run saw it at its start, as a JSON object. A looprail with no `[state]` writes none.

- looprail writes it before the step starts, and not again while it runs. The `state.json` beside it follows the step's own changes, so the two can differ. A step that `--continue` runs again from where it stopped writes it again, with the state as it starts then, its own earlier changes included.
- The step's event names it in `start_state`, and a front end reads a step's start state by that pointer, as [The runner](#the-runner) says of every pointer.
- The [`state` event](../../docs/reference/protocol/events/state.md) carries the run's whole state at its start and after each change. It is how a front end learns each run's state, so [the page's State view](state-view.md) is drawn from events and these files.

Each run of a shell or shell-gate step also writes `output.log`, the whole output of its commands, stdout and stderr. A script step writes one too, with each attempt's `$ <command>` line, such as `$ starlark script` on a builtin runtime. It holds an external runtime's stderr, and the first 64 KiB of what it printed, under `looprail: the command printed:`, when its result is rejected, or what a builtin runtime's script prints. The log is appended as they write, so a front end can follow it while the step runs. The step's event names it, and a front end reads it by that name.

- A line `$ <command>` comes before each command's output. A step with `retries` has a line `looprail: attempt <n> of <m>` before each [attempt](glossary.md#attempt), so the file holds every attempt's output in order.
- The run's secrets are hidden in it as in the logs.
- A command that failed also has its whole output in the [`output` records](#the-logs) of `logs/`.

## The logs

Everything a run says while it works is a record in `logs/`: a line of JSON in a numbered file. No other file holds a log.

```text
logs/
  0001/                        a session: a start of the run
    looprail/000001.jsonl      the run itself: step events, questions, answers
    code~1/000001.jsonl        a step run: <step>~<loop>
    review~1~3/000001.jsonl    a for_each item: <step>~<loop>~<item>
    operator/000001.jsonl      the operator's records once the run ended
  0002/                        the next session, from --continue
```

- A step's retries and its [failover](glossary.md#failover) write to the log of the same step run. A summary or fix session's records go to the log of the agent step whose session answers.
- A looprail step's run has its own `logs/`, in its own run folder. The readers show its records with the parent's, with the step names prefixed, as in `checks[1]/probe`. They also give each `loop_path`, the name with the loop of each looprail step in it, as `checks@2[1]/probe`, so the records of two loops of a looprail step stay apart. The files hold no `loop_path`.
- A file closes at 100,000 lines or 10 MiB, and the producer goes on in the next number.
- `seq` orders the records of a run folder, across sessions, producers and files.

Every record has these twelve keys. An empty value is `""`, `0` or `null`; no key is left out.

| Key | Holds |
| --- | ----- |
| `v` | The format version, `1`. |
| `seq` | The record's place in the run folder, rising. |
| `at` | When it was written, in UTC. |
| `session` | Which start of the run wrote it: 1, 2, … |
| `source` | Who it comes from: `looprail`, `agent`, `harness`, `shell`, `api`, `mcp`, `human` or `operator`. |
| `kind` | What it is, from the next table. |
| `step` | The step's name, `""` for the run itself. |
| `loop` | Which loop of the step. |
| `item` | The `for_each` item, or `null`. |
| `block` | Ties together the records of one thought, message, call or failed output. |
| `text` | The readable line: what a front end shows and search matches. |
| `data` | The kind's extra fields, or `null`. |

| Kind | Is |
| ---- | -- |
| `step` | A step event from looprail: its status, tokens and changes. |
| `question`, `answer`, `closed` | What looprail asked, what a human answered, and a question looprail stopped waiting for with no answer. A `question` with `revised` replaces the open one of the same `id`, such as when the operator's response or the choice `fix` reaches it. |
| `wait` | A [`wait` step](../../docs/LRPS/kinds/wait.md) began to wait on its condition. Its `text` is the step's description, with the `step` and `item`. Its `data` holds `id`, `until`, `since` and what the wait met, as the list under this table says. A `closed` record with its `id` ends it. |
| `operator` | One thing the operator did, which `data.event` names, as the list under this table says. |
| `state` | A change a step made to the run's [state](../../docs/LRPS/state.md), in the log of the step run that made it: `data.op` is `set` or `append`, `data.name` the entry and `data.value` the value set or the entries appended. |
| `resolution` | How a failure question a person answered with `retry`, `skip`, `feedback` or `stop` was resolved: the answer, the one the operator recommended, whether they match, and the seconds from the question to the answer and from the failure to the run moving again. |
| `thought`, `message` | A piece of an agent's thinking or message. |
| `call`, `result` | A call starting, and ending: an agent's tool, a shell command, an api request or an mcp tool. A wait on `until.api` writes one of each per request, and the `result` of an answer it keeps waiting on has `not_yet` true in its `data`. |
| `output` | A piece of the output of a failed call. |
| `file` | A path an agent read or edited. |
| `task` | An agent's background task update. |
| `stderr` | A line of the harness's own output or, from `looprail`, of the [runner](#the-runner)'s stderr. |

- An `operator` record's `data.event` is `started`, `replaced`, `note`, `title`, `investigation`, `script`, `proposal`, `gave_up`, `reflect`, `failed`, `command` or `status`. It is `replaced` for a session the operator closed to start a new one, with why in its text. It is `fix` for a fix step a person ran, with `edited` when they changed it. It is `command` for a command it asked a person to run and then for what came of it. It is `status` for a [status update](glossary.md#status-update), whose record's text is its headline.
- It is `queued` for the question of the turns still queued once the run ended, and `queue_answer` for its answer, whose text says `finish` or `close` and who gave it. [When the run ends with turns queued](operator.md#when-the-run-ends-with-turns-queued) says more.

- A shell step writes a `call` record before each command and a `result` record after it, a script step one of each for its runtime's command, and an api or mcp step one of each for its call. A call's `block` is its own `seq`, and its `result` has the same `block`. The output of a call is kept in `logs/` only when the call failed, as `output` records sharing one block. A call that passed leaves its `call` and `result` records there, and its output stays in the step's `output.log`.
- On a shell, shell-gate, script or api step with `retries`, every [attempt](glossary.md#attempt) writes its own records, in order, and their `data.attempt` is the attempt's number, from 1. A step with no retries writes no `attempt`. An attempt that ran past its `timeout` has the result `timed out after <timeout>`, which also says when SIGKILL was needed.
- A secret is hidden in every record, as in every other output: the value of a variable a step or session is given shows as `[env.<NAME>]`. An agent's failed tool call has the `result` text `failed: <title>`, and a `data.error` with the text the tool gave, if any, its secrets hidden as in the rest of the step's log and then cut to 2000 characters ending in `…`.
- A `question` record's `text` is the question as it was asked. For a failed step it is `Step <step> failed: <error>. Continue, or stop?`, where the error of a failed command ends with the end of its output. Its `data` holds the question's `id` and `choices`, `revised`, and for a failure the `failure` (the error without the output), `output` (the end of the output), `log`, `summary`, `reply`, `session_error` and `operator`. A question about no step, the operator's, has an empty `step` and `about` set to `operator_queue` or `operator_command`.
- A failed looprail step's question adds a sentence before `Continue, or stop?`, as [Answering a failure](run-control.md#answering-a-failure) says.
- A [typed question](glossary.md#typed-question), an agent's or a `human` step's, also has in its `data` its `prompt`, the agent's question or the step's `ask` without the answer instructions and options the record's `text` adds. It has its `kind` (`text`, `confirm`, `choice`, `multi_choice` or `form`), its `options`, a form's `schema`, its `default`, and its `attachments`, each with its `path`, `label`, `size` and `type`. An agent's has its `source`, `agent`, and the operator's `proposal`, with its `value`, `text` and `evidence`, comes in a `revised` record of the same `id`.
- An `answer` record's `text` is what the person said, or the choice they took when they said nothing, and is empty for a typed question answered with `values` alone, or an agent's with `files` alone. Its `data` holds the question's `id` and the `choice`, the `values` and `files` given, and `declined` when the person left the answer to an agent. Only a typed question takes `values`, and only an agent's `files` and a decline: the front ends refuse them for any other. Secrets are hidden in its text, `values` and `files`, not in its `choice`, one of the question's choices or `decline`.
- A `wait` record's `data` holds `until`, the condition, `file`, `command`, `signal` or `api`, and what the wait met so far, as the `--std` [`question` event](../../docs/reference/protocol/events/question.md) of a wait says it: `attempt`, `attempts`, `timeout`, `timeout_at`, `retry_at`, `takes_signal`, `runs` and `api`. A later `wait` record with the same `id` shows it anew: at once when its attempt, retry_delay, signal, command, status or unanswered count changes, and otherwise at most every 10 seconds.
- A `closed` record, from `looprail`, closes the question its `data.id` names when nobody answered it. Its `text` says why: `timed out`, `cancelled`, `nobody to ask` when the run is unattended, or the error, such as the front end closing. A question answered or closed is no longer open. A `closed` record with the `id` of a `wait` record also ends that wait step's wait.
- `runs status` lists the open waits of `wait` steps under "Waiting for:", apart from "Waiting on you", with no answer command: no answer ends a wait.
- A failed step's error, in its `step` record, in `state.json`, in the checkpoint and in the question, names no log folder. The failure gives it as a field of its own: a question record's `data.log` holds the step run's log folder relative to the run folder, such as `logs/0001/code~1`, so a moved or copied run folder still finds it.

## The runner

Every run is run by a second looprail process, the [runner](glossary.md#runner). `run --tui`, `run --std`, `run --web` and `run --detach` start one and attach to it, as `runs status` attaches to a run that exists, and `looprail mcp` starts one for each of its runs and attaches the same way. The runner speaks only `--std`, through `events.jsonl` and `replies.jsonl`. No front end runs a step, and no `looprail` process runs a looprail in its own process any more.

- The runner holds `run.lock` with its PID from its start to its last event, past the end of the record, so a reader of `events.jsonl` that sees the lock free has every line.
- Until the inputs name the run folder, it writes its events in a starting folder, `.start-<n>` under the runs folder, which holds no `state.json`, so no listing shows it.
- Once the run's record is open, it appends those events to the run folder's `events.jsonl`, writes `moved.json` into the starting folder, naming the run folder and how many of its lines a reader already read, and goes on there. A reader goes on there too.
- `--continue` appends to the run folder's `events.jsonl` and `replies.jsonl`, so the events of every session are in one stream, and the runner takes only the replies appended after it started. `--fresh`, or `start over` at the checkpoint question, moves the earlier sessions' events, rotated files included, and replies into `previous/`, and starts both anew.
- `run --std` prints every line the session appends to `events.jsonl`, byte for byte, the `run`, `operator_work` and `operator_turn` events by which a front end follows the run's state, its controls and its operator included, and appends each line of its stdin to `replies.jsonl`. It hands the runner a line that is no JSON object, so the runner refuses it as before. `events.jsonl` is the one source of the stream: a front end shows what the events say, and reads what they point to.
- The runner takes the replies appended by any process: a front end, [`looprail runs answer`](../../docs/reference/cli/runs-answer.md), [`looprail runs signal`](../../docs/reference/cli/runs-signal.md), `runs ask`, `runs reflect` or the controls of a page or of the terminal UI, `run --std` and `looprail mcp`. An answer closes its question on every front end that is attached. A reply appended while no runner holds `run.lock` is refused, since none would take it.
- `looprail mcp` reads the events of each run it started from `events.jsonl`, as every front end does, and appends the inputs, answers and continue its tools are given to `replies.jsonl`, each with an id. `cancel_looprail` appends a `kill` control. A run that takes no control yet, as while it waits for its inputs, refuses it, and gets SIGINT instead. Either way, SIGKILL follows 10 seconds later if the run has not stopped.
- A runner `looprail mcp` starts is the server's child, in a process group of its own. It stops its run when the server goes away, killed too, and the next server lists the run as `interrupted`. The server never starts it again on its own. For a looprail that sets `enable_nix`, the server starts the runner inside the Nix shell, as `run` enters it. The runner then takes the end of its stdin as the server gone.
- An event points to what it does not hold, such as a step's log folder, a shell step's `output.log` or an operator turn's folder, by a path relative to the run folder. A front end that attaches reads them there and writes nothing. It refuses a path that leaves the run folder, and reads a step's brief and the files it read or edited only by the names its step event gives. A path whose file is gone, after `--fresh` or a cleanup, reads as no longer kept.
- A run folder written before 2026-11-24 has no `events.jsonl`. A front end that attaches to one fails at once with `an older looprail wrote this run folder; it has no events.jsonl`, so `--watch`, the terminal UI, the pages and `looprail mcp` no longer show it. While a runner holds the folder, it first waits a moment for the runner to move its events in.
- What it writes to stderr reaches the caller's stderr, as before. While the run's log is open it is also a `stderr` record of the [logs](#the-logs), so it is kept when no caller reads it. A caller's stderr that is gone fails the write and never ends the runner.
- The runner runs in a session of its own, so a terminal that closes, or a Ctrl-C there, does not signal it. A signal to `run --std` is passed on to the runner, and the end of its stdin is the end of the runner's, so they stop the run as they did.
- When the process that started it is gone, killed or hung up on, the runner stops the run, as the end of an MCP server does, unless its starting folder or the run folder holds `keep`. `run --detach`, and a `y` to [the question of leaving](running.md#leaving-a-run), write `keep` into the starting folder, which goes once the run ends.

## The operator folder

A run with an operator gives it `operator/`, the only place it writes but the `operator/title.txt` of a looprail step's item's run, as [The operator](operator.md#what-it-records) records it. [The operator](operator.md) says what each file is for.

```text
operator/
  notes.md               a short note after each step, with the issues it saw
  title.txt              the run's title it set, one line, replaced each time it is set; in a looprail step's item's run, which has no operator, the title the operator of the run above set for it
  status.jsonl           its status updates, one JSON line each, oldest first, and reports.jsonl its progress reports
  reflection.md          the reflection on the run, once asked for
  answers/<n>.md         its answer to a person's question
  proposals/<n>.toml     a fix step it proposed
  commands/<n>.json      a command it asked a person to run, and what came of it
  commands/<n>.log       that command's output, once it ran
  scripts/               its analysis scripts, each run's input and result beside it
  turns/<n>/turn.json    what each of its turns was for and how it ended
  turns/<n>/question.json  the agent's question a proposal turn proposes an answer to
  turns/<n>/lines.jsonl  each turn's lines as they come, to follow it while it runs
  turns/<n>/tools.jsonl  the size of each tool result the turn was sent
  turns/<n>/             the transcript of each of its turns
  turns/current-<id>.json  the turn in progress of its session <id>, while it runs
  harness.log            what its sessions' harnesses wrote, their compactions, and a line when a turn's transcript.md is no longer written
```

- The run's secrets are hidden in every file of `operator/`, as `[env.<NAME>]`: the scripts and their runs too, and `harness.log` line by line. In a proposal's commands and brief a hidden secret is `${<NAME>}` instead, so the fix step reads it from its environment.
- Every thing it does is also an `operator` record in the run's own log. Once the run ended, an answer or a reflection goes to the `operator` producer of the latest session, so the checkpoint, `runs resume` and the open questions stay as they were.
- `state.json`'s `operator` holds its `state` (`running`, `stopped` once the run ended, `failed`, or `reflected`) and the `error` it failed with. It also holds the run's `title` it set last, which `state.json`'s own `title` holds unless a person's stands, and its latest `note` on the run and `notes` on each step, cut to 300 characters.
- It also holds the operator's latest `status` update: when it was `posted`, its `headline`, `detail`, `worries`, `eta` and `confidence`. `status.jsonl` holds every update, each with its `time` in place of `posted`. An `eta` holds the `from` and `to` of its range, its `basis`, its `source`, `operator` for the operator's own and `computed` for looprail's, and, on the operator's own, a `check`, a sentence that gives looprail's range, when the middles of the two ranges are more than 3 times apart. An update with no `eta` says the estimate is unknown.
- A run with no operator has no `operator/`, no `operator` in `state.json` and no `operator` records.
- `turn.json` holds the turn's `kind` (`note`, `stuck_check`, `investigation`, `proposal`, `answer`, `reflection` or `status`), the `step` and `item` it is about, and the `steps` of a note turn that took several. It holds the `session` that took it, the `ask` of a person's question, and when it was `queued`, `started` and `ended`. It holds its `outcome` (`done`, `stopped`, `cancelled`, `ran_out` or `failed`), an investigation's `verdict`, the `result` it gave, such as the answer, and its `error`.
- A turn with no `ended` in its `turn.json` is running, or its process died. Several turns run at once, each in a session of its own.
- `current-<id>.json` marks the turn in progress of the operator's session `<id>`, as `{"n": <n>, "kind": <kind>}`, with `"wrap_up": true` once the turn passed 3/4 of its time or token budget, which closes every tool but those [Its budget and its slot](operator.md#its-budget-and-its-slot) leaves open.
- The `<id>` is the process id of looprail and a count. The session's tool server, given `<id>` in `LOOPRAIL_OPERATOR_SESSION`, reads it to find the turn's journal, so sessions that run at once each journal to their own turn. It is removed when the session closes. One that a process that died left behind is never read again, since each session has an id of its own.
- `lines.jsonl` holds one JSON object per line, with the line's number `n`, its `kind` (`thought`, `message`, `tool` or `looprail`, which holds a session's compactions) and its `text`, the end of the line so far with the secrets hidden. A line written again with the same `n` replaces the one before, as a thought grows; `transcript.md` holds each block whole once it ended.
- `tools.jsonl` holds one JSON object per tool call of the turn, as the tool server answered it: when, `at`, the `tool`'s name, the `bytes` it sent, the `full_bytes` of its result before a result past 64 KB was cut, and `error`, true when the call failed.

## Checkpoints

A checkpoint is the run's record of what finished. An interrupted run continues from it, and a run that passes removes it. `checkpoint.json` records:

- the looprail's hash and `spec_version`,
- the hashes and spec versions of the files it runs,
- the hashes of the [briefs](glossary.md#brief) it reads,
- the [static inputs](glossary.md#static-input),
- what finished in each step,
- the run's [state](glossary.md#run-state), as its last change left it. A shell command's changes are saved in the same write as the record that it exited 0, so `--continue` never runs it again on the state it changed.

A brief is hashed by its absolute path with its symlinks resolved, so a project opened through a symlink continues from either path. A checkpoint an older looprail saved through the symlink still loads. A changed hash refuses `--continue`, naming each: `the brief <path> changed since the checkpoint`. A checkpoint from before briefs were hashed is refused: `the checkpoint was saved by an older looprail that did not record briefs, so use --fresh`.

| Flag of `run` | What it does |
| ------------- | ------------ |
| `--continue` | Skips what the checkpoint marks finished, and picks up the state. A step that was still running runs again, as [A step that was running](run-control.md#a-step-that-was-running) says. The logs start a new session folder. With no checkpoint, it is exit 2 before any step, in every mode. |
| `--force`, with `--continue` | Continues even when the looprail, a brief or the inputs differ, and prints what differed. |
| `--redo <step>`, with `--continue` | Runs that step, and every step that needs it, again. The state is kept: a step that runs again does not undo what it changed. |
| `--fresh` | Starts from the first step and the state's defaults, and moves the old record, `logs/` and the earlier sessions' events and replies included, into `previous/`, leaving `sessions.json`: it is read only beside a checkpoint, and the new run's first save replaces it. |

- Without `--force`, a difference is exit 2, before any step, unless a person says to continue anyway: the TUI and the web page ask, and `--std` sends the `proceed` event and waits for a `continue` reply whose `question` is `proceed` or absent. An [unattended](run-control.md#running-unattended) run and `--detach` ask nobody, and are exit 2 here too.
- When a file moved to another spec version, `--continue` names both: `the looprail changed from spec 0.1.0 to 0.2.0 since the checkpoint`.
- A looprail step that failed runs again in the loop it failed in, in the folder of its latest retry. The looprail it runs continues from its own checkpoint, so what that looprail finished does not run again. With `--redo` on the step, that looprail starts afresh.
- A run that continues from a checkpoint whose looprail, or a looprail it runs, declares an older spec major stops before any step with exit 2, and `--force` does not lift it: a run does not continue across a major, so start it over with `looprail run --fresh`.
- `--continue` and `--fresh` cannot be passed together.

## Listing and resuming runs

`runs` lists the run folders in the runs folder, newest first. `runs resume` continues one that has a checkpoint.

- Name the run or a prefix of it. With no name, at a terminal, `runs resume` asks you to pick. With `--std` it never asks: the run is needed.
- A step that was running when the run stopped runs again from its start. A `run` or `item` agent loads its earlier session when its harness can, as [A step that was running](run-control.md#a-step-that-was-running) says.
- `runs resume` takes `--web`, `--tui`, `--std` or `--detach`, at most one. `--addr` goes with `--web`, as for `run`. With none, at a terminal, it asks how to follow the run, as [Ways to run one](running.md#ways-to-run-one) says.
- At a terminal, `runs` opens a list titled with how many runs it shows, such as `Runs (7 of 42) · state: failed · sort: started ↓`. Each input takes one line of it, its value cut to 100 characters, and a run's page shows it in full.
- A search looks in each run's id, looprail, file, state and full input values, as `runs resume`'s run picker does. It ignores case unless it has an uppercase letter.

| Key | Does |
| --- | ---- |
| `/`, `?` | Search forward or back as you type. Enter keeps the match, Esc goes back. |
| `n`, `N` | Repeat the search, wrapping around the list. |
| `f` | Cycles the state filter: all, unfinished, passed, failed, resumable. |
| `s`, `S` | Cycles the sort (started, looprail, state, run), or flips its direction. |
| `u` | Rereads the runs, keeping the search, filter and sort. |

## Watching a run

`runs status` attaches a front end to a run that exists, whether a runner still runs it or it ended: it reads `events.jsonl` and what the events point to, and answers and controls the run through `replies.jsonl`. It needs no process of its own to run. Name the run by its folder or by its id, as `looprail runs` lists it.

| Call | Does |
| ---- | ---- |
| `runs status` | At a terminal, attaches the terminal UI. Away from one, prints the step list from `state.json` once, then its operator's latest status update when it posted one, then the question an unattended run stopped at with the command that continues it, then the run's outputs. A set title heads it. |
| `runs status --json` | Prints the record, `state.json`, and the checkpoint. Its `pause` holds only while the run goes; [`runs resume`](#listing-and-resuming-runs) continues a run that died paused. `waiting` lists the open questions and waits, `signals` the [signals kept](run-control.md#signalling-a-wait-step). |
| `runs status --watch` | Attaches a stream to the run from any terminal, for a harness such as Zed that shows no progress. At a terminal it shows the last log records too. |
| `runs status --web` | Serves [the Simple and Expert pages](running.md#the-simple-and-expert-pages) in the browser, for a run started by any front end, such as `looprail mcp`. |

Any number of these attach to one run, and a question one answers closes on the others. Leaving one never ends the run, except the prompt of [`run`](running.md#leaving-a-run). The commands that still read `state.json` are those that find or list runs, and `runs status` and `runs answer` for what the record alone holds: `runs`, `runs resume`, `runs status --json` and its plain print, `runs answer`, `statusline`, `hook post-tool-use` and `looprail mcp`'s list.

- `runs status` with no flag opens the terminal UI when stdin and stdout are both a terminal. It reads the run's `events.jsonl` from the start and follows it while a runner holds `run.lock`. A folder with no `events.jsonl` is refused with exit 2, as [the runner](#the-runner) says.
- Its top lines are the run's title, run folder, checkpoint and version, then a run bar like that of [the browser page](running.md#in-a-browser). The bar holds the state, step counts, tokens, changes, limits, clock and the answers the run waits for, and once it is over how it ended and the command that continues it. Under the bar it draws one more line: the headline and estimate of the operator's latest status update, when it posted one.
- Under them are the steps as a tree, each with a mark of its state: `ok` passed, `!!` failed, `..` running, `--` skipped, `??` waiting on an answer and `~~` a `wait` step waiting on its condition. A running step or item on screen shows the newest record of its log.
- A `for_each` step has a row for each item under it, with its label, state and time. A list of more than 8 items shows first what asks, failed, was stopped or runs, and folds the rest by group, as `+ 17 passed`. A step that settled with nothing amiss folds all its items.
- A step with an `on_fail` says where it goes and each run that sent the run back there. A looprail step that ran more than once shows the steps of its latest loop, and says which, as `loop 3`.
- The terminal UI shows one view at a time, as [In a terminal](running.md#in-a-terminal) says, with its keys. In the Steps view, ↑ and ↓, or `j` and `k`, move between the rows, and Enter or `o` opens a step or a fold; while a request waits dim, Enter brings its box back, so `o` opens. `/` filters the steps and items by text, and Esc clears the filter. `q` or Ctrl-C leaves it and exits 0. While you type the filter, `q` is typed.
- In the Steps view, an item's row shows its short label, as the Expert page's does. Its detail names it as the [Simple page](simple-page.md#the-steps-panel) does: `item N of M` and its short label.
- The selected step's detail shows beside the steps, as the page's detail does: its state, model and what it waits for, its outputs, tokens and changes, and the files it read and edited and the commands it ran. It also shows its inputs, its records or a shell or script step's `output.log` as they are written, and its brief. A log whose file is gone says its content is no longer kept.
- A step waiting on its condition shows `waits on file`, `command`, `signal` or `api` as its state words. Its row says what it waits for, how long it has waited, the time left of its `timeout` or `retry_delay`, and its attempt.
- A selected wait step's detail has a Wait section: the condition, the time waited, the facts, such as an `api` wait's last status and unanswered requests, how it ended once settled, and its settings as the file writes them. With nothing asked, the box lists the waits, apart from questions.
- On a selected or opened wait on `until.signal` that takes a signal now, `R` releases it and `F` fails it, each after a confirm; `F` offers an optional one-line message. The detail then says what became of the signal, as [Signalling a wait step](run-control.md#signalling-a-wait-step) says. A stopped run's bar, and the printed `run over` line, add which steps keep a signal.
- Enter opens the detail. Then `[` and `]` move between its attempts, its earlier loops and retries, `<` and `>` between its executions and items, `j` and `k` scroll it, PgUp and PgDn scroll its output, and Esc closes it.
- Leaving a run that is still going says it goes on and how to follow it again. It never stops the run.
- While a failed step waits for an answer, the box shows the failure, as the browser page does. Its tabs, which `←` and `→` switch, hold the error and the end of the output, the whole `output.log`, the step's log records, and the agent's summary and last reply. Under them is the operator's work on the failure: queued, investigating with its latest lines, its response in its fixed sections, or that it found no answer. `x` stops its investigation.
- The failure's choices are a list, the operator's recommendation first: retry, skip, stop, run the operator's fix, feedback and ask, each only when the question offers it. Feedback… and Ask the agent… open a line, and Enter sends it. Esc answers later and the run keeps waiting; `a` brings it back. A failure answered elsewhere closes and says so.
- The Trail view is the run's log records as the page's trail shows them. In episodes, each step run's records sit under a header with its state and count. `v` switches to flat, one record a line with its time, step, source and kind. Opening a step scopes the trail to that step's records, and `w` widens it to the whole run again.
- In the trail, `j` and `k` move, and PgUp and PgDn move a page. `g` and `G` go to the first and the newest record, and `G` follows the run again. The trail sticks to the newest record until you move off it. It holds the latest 400 records, and moving past either end reads the next ones from `logs/`. `z` folds or opens an episode, and Enter or `o` opens a record whole, until Esc. `/` searches every record in the scope, `n` and `N` move to older and newer hits, and Esc clears the search.
- The Operator view shows what the page's Ask Operator view shows: the operator's state and its note on the run, a Status update section, Now with the live lines of each turn it takes, Queued, Ask, Past questions and History. The Status update section holds the operator's latest update, marked as the operator's, with its detail, worries and estimate, then the earlier updates, newest first, one line each. Under them is the operator's note on each step, on one line. A run with no operator has no Operator view.
- In the Operator view, `j` and `k` move between the rows. Enter opens a finished turn to what it gave and its transcript, and a note to the whole note and the issues it saw. `x` stops the selected turn.
- Enter on Ask the operator about the run…, or that action in Ctrl-P, opens a line to ask a question: Enter sends it and Esc closes it. The answer shows once the turn that answers it ends. Once the run ended, Enter on its row or `r` has the operator self-reflect.
- The Setup view shows the looprail's agents, with the harness and model of each llm row, and its limits, with each cap and the units that use and wait for it. It never shows a key's value or a command's arguments. While the run takes controls, `p` pauses it, or resumes it once it is paused, and `K` kills it after a confirm that says the run keeps its checkpoint, with Cancel selected first. A refusal, such as a pause of a paused run, shows on the controls line. An ended run and one no runner holds offer no controls, and the keys do nothing.
- `looprail run --tui` shows the same terminal UI on the run it starts, which closes once the run is over, as [In a terminal](running.md#in-a-terminal) says. With no mode flag, `run` prompts for one, as [Ways to run one](running.md#ways-to-run-one) says.
- `--watch` attaches to the run as `run --std` does: it follows the run's `events.jsonl`, never `state.json`, and shows each change as its event comes. A run folder with no `events.jsonl` is refused, as [the runner](#the-runner) says. `--watch` exits 0 when the run passed, 1 when it failed, and 2 for a wrong invocation or a folder it cannot read. `--web` exits the same way. Ctrl-C stops watching, with exit 130, and never stops the run.
- At a terminal `--watch` redraws the steps on each change, with the operator's latest status update on a line under them. Under that it shows the run's last 10 log records, as they are written, one line each: time, step, source and kind, and the first line of the text. Away from a terminal it prints one line per change, a new status update's headline, estimate and confidence included, and no log records.
- A small screen keeps the questions waiting and their answer commands whole: it drops the log records first, then the last steps. With less room, each question keeps only its ask and its answer command, without its options, its form and the operator's response. With less still, it shows only the answer commands, and a line for each question answered in the harness. When even those do not fit, it shows the commands that fit and a note of how many lines it leaves out, and a screen too small for the first command shows that command's start.
- `--watch`, `runs status` and `runs` show a paused run as `pausing` or `paused` only while the run goes and a process owns its folder: a run that ended shows no pause even while its process still owns it. A run whose process died paused shows as any other unfinished run nobody owns: `runs status` says it is not finished, and `--watch` says it was interrupted.
- `--web` attaches to the run as `run --web` does, through the same code: it reads `events.jsonl` from the start and follows it while the runner holds `run.lock`, and reads the records, a shell or script step's `output.log` and the operator's turns from the run folder. So it shows what `run --web` shows, for a run that goes on or one that finished, and any number of pages may follow one run.
- While a [runner](#the-runner) runs the run, each `--web` page answers its questions and offers [the controls](running.md#in-a-browser) of `run --web`, for a run of `run --std`, `run --web` or `looprail mcp` alike, each as a reply. A question one page answers closes on every other. Ctrl-C stops following, and the run goes on.
- A run that ended is shown read-only, with the Self-reflect of a run with an operator. A run folder an older looprail wrote, with no `events.jsonl`, is refused with exit 2. `--web` takes `--addr` as `run --web` does. Combining it with `--json` or `--watch` is exit 2.
- [`looprail runs answer`](../../docs/reference/cli/runs-answer.md) answers a question too, while a [runner](#the-runner) holds `run.lock`. [`looprail runs signal`](../../docs/reference/cli/runs-signal.md) sends a signal to a wait step on `until.signal` through the run folder. A run with no runner keeps the signal in `signals/` instead (see [run-control.md](run-control.md#signalling-a-wait-step)).
- A control, an answer or a question from another process is a reply appended to `replies.jsonl`, the only way to ask anything of a run. Each reply is appended under a lock, so the lines of two processes never mix. The runner takes it, does it, and says so in `events.jsonl`. A kill the run has not taken 10 seconds later becomes a SIGKILL of the runner, and its step processes die with it, except a descendant that left the process group, as [the process group's limit](running.md#in-a-browser) says.
- A runner ignores SIGUSR1, which an older looprail sent to ask a run for a control. That signal does not end the run.

## Runs whose process died

- The runner holds `run.lock`, with its PID in it, until its last event. A reply from another process is appended only while it is held, and refused while it is free, so a PID left behind never gets one. `looprail mcp` holds `mcp.lock` while the runner of a run it started lives.
- A record with no exit code and no lock held belongs to a process that died. `runs status --watch` then says so, prints the command that continues the run, and exits 1. `looprail mcp` lists the run as `interrupted`, and never while a process still holds `run.lock` or `mcp.lock`: such a run belonging to another process is reported as running.

## Where the temp folders go

A looprail that sets [`config.tmpdirs`](../../docs/LRPS/tmpdirs.md) asks for temp folders of its own. They are not in the run folder, whose path is too long to make a Unix socket in.

- Each run that makes folders gets one folder, `r<digits>`, under `$XDG_CACHE_HOME/looprails`, or `~/.cache/looprails` when `XDG_CACHE_HOME` is unset or not an absolute path. Each name has a numbered folder in it: `~/.cache/looprails/r4262127655/0`. The files stay on disk, not on a tmpfs.
- Steps see the folders through a short symlink to the run's folder, `lr-<random>`, so each variable is a path such as `/run/user/1000/lr-ab12cd/0`. The link goes in `$XDG_RUNTIME_DIR` when it is an absolute path to an existing folder the user owns, and in `/tmp` otherwise. The kernel resolves the link when a Unix socket is bound, so only the path a step passes has to be short.
- That path must leave room, after a `/`, for 68 more bytes of a Unix socket made in it under Linux's limit of 107 bytes. Chromium needs 67 when the browser tests start it. A path that does not fails the run before its first step, naming the path. Set `XDG_RUNTIME_DIR` to a shorter folder.
- The inherited `TMPDIR` is not used, and with `enable_nix`, the folders win over the ones the Nix shell names.
- The run ends by removing them and their link: a passed, failed or cancelled run, and a child run for the folders it made. Removal never follows a symlink out of a folder, and makes a read-only folder, such as a Go module cache, writable first. A resumed run makes new folders.
- Each run holds a lock on `.lock` in its folder. A run starting to make folders removes the folders of runs that hold none and are more than a minute old, which are those of a run whose process died, and never one a live run holds. It then removes the user's `lr-*` links that point at a run's folder in the looprails folder that is gone, which are those of the runs it removed and of runs that crashed. It removes a link without following it, and leaves any other file. A child run shares its parent's folders, which the parent's lock covers.
- Evicting works when a step that sees the folder ends. It removes the files whose modification time is oldest, and the folders it emptied, and never touches anything outside the folder, even through a symlink a step made. looprail does not remove files while a step runs. A folder's size is the disk space its files take, but a file the filesystem gives no blocks counts its whole length. Steps that share a folder measure it at once, and only evicting waits for the others.
