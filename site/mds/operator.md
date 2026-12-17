# The operator

This page covers the [operator](glossary.md#operator) as a person works with it: what it does, how a failure goes from its question to `fix` to `retry`, how to ask it things, and how to tell whether it saved time. The fields that turn it on are in [the spec](../../docs/LRPS/operator.md), the folder it writes is in [The run folder](run-folder.md#the-operator-folder), and the commands, events and tools are in [Command line](../../docs/reference/cli/README.md), [the `--std` protocol](../../docs/reference/protocol/README.md) and [the MCP tools](../../docs/reference/mcp/README.md).

## What the operator is

The operator is one more agent in a run. It watches the run, writes a short [note](glossary.md#note) after each [step](glossary.md#step), posts a [status update](glossary.md#status-update) of the run now and then, investigates each failure, and answers questions. When the run ends it can reflect on the [looprail](glossary.md#looprail).

It proposes, and a person decides. It cannot answer a question, cancel a run or resume one, and it writes only to its own [folder](glossary.md#operator-folder), but for the title of a looprail step's item's run, which it writes in that run's `operator/title.txt`, as [Titles of item runs](item-run-titles.md) says. A run whose file has no `[operator]` table has no operator, and runs as it always did.

- It is not a step: it is outside the step order and has no `on_fail`, and the run never waits for it. A note lands when it is ready, and an investigation runs while the failure's question is open, so other steps keep going.
- One operator covers a run and every looprail step in it, and it is the top file's. An `[operator]` table in a looprail that a looprail step runs only counts when that file is run on its own, so turn the operator on in the file you start the run from, as [the spec](../../docs/LRPS/operator.md#how-the-operator-runs) says.
- It takes a person's questions, investigations and notes in lanes of their own, so a question or a failure never waits behind a queue of notes. Several failures at once are investigated two at a time, newest first. An investigation sees only the investigations that ended before it started, so two that run at once each give a response of their own, also when the cause is the same: see [Its sessions](#its-sessions).
- It works in short sessions seeded from its folder, so it never fills a context window however long the run: see [Its sessions](#its-sessions). When it fails, the run records `operator.failed`, the status shows why, and the failure's question stands as it did without it.

## Turning it on

A file opts in with a top-level `[operator]` table that names its `agent`, a named agent: `agent = { name = "<name>" }` is all an `[operator]` takes. The table's fields, the budget and the load rules are in [the spec](../../docs/LRPS/operator.md).

```toml
[agents.watcher]
lifetime = "run"

[[agents.watcher.llm]]
provider = "claude"
model = "sonnet"

[operator]
agent = { name = "watcher" }
```

- `enabled = false` turns it off again without removing the table.
- `brief` adds instructions to the default [brief](glossary.md#brief) that ships with looprail. It does not replace it.
- `--set '[operator]'` takes nothing, since the operator runs on a named agent: pin that agent with `--set @<agent>`, as [Changing a step for one run](run-control.md#changing-a-step-for-one-run) says.

## What it does on each event

| Event | What the operator does |
| ----- | ---------------------- |
| The run starts | Reads the file, the briefs and the run's inputs, sets the [run's title](#the-runs-title) unless a person's stands, and writes a "run started" note. |
| A step ends | Writes one short paragraph and the issues it saw, from the step's status, failure summaries and the end of its log, which its turn is given; it reads the log only when that is not enough. Steps that end together share one turn, up to ten. No note when a step starts. |
| A failure's question is posted | Investigates, then attaches its response to the question. |
| A step's agent asks a person | Proposes an answer in the question's kind, with a note and its evidence, and the question is sent again under its id carrying it. A person accepts or overrides it: the run goes on only once they answer, and an answer first stops the proposal. A value that does not fit is dropped. |
| A step's outcome is `limited` | Writes a note that says whether a usage limit or a 4xx or 5xx API error stopped it. For a limit, it gives the reset time and recommends a [resume](glossary.md#resume) once it has passed. For an API error, it recommends a resume once the provider recovers, or a fix to the request. |
| A running step has no event for `stuck_after` | Checks the slots and the end of the log, and writes a note if the step is stuck. It never cancels. |
| Every `status_every`, as the run's first step or item passes, and as one that ran 2 minutes or more passes | Posts a status update of the run, unless nothing changed since the last one, the run waits only for a person, or the run ended: see [Status updates and estimates](#status-updates-and-estimates). |
| A person asks a question | Answers from the status, its notes and the logs. |
| The run ends | Writes a final note and, with `features.gen` on, its last progress report. A reflection becomes available. |

The spec's [event table](../../docs/LRPS/operator.md#what-it-does-on-each-event) is the source of this one. The run's title and the progress reports are run behaviour beyond it, and change no file. With the [flag](configuration.md#feature-flags) `features.gen` on, off by default, the operator writes a progress report one minute into the run, then after 5 updates or 5 minutes, whichever comes first, and as a live agent step writes or goes quiet. See [Progress reports](progress-reports.md#when-the-operator-writes-one).

## The run's title

A run's title is a few words that say what this run is doing, such as "Fix flaky trail test" or "Issue #123: named agents". The operator gives it one on the run's start, and a person can give it one at any time, which wins. Each for_each item's run of a looprail step gets one too, as [Titles of item runs](item-run-titles.md) says.

- The operator sets the title, drawn from the run's inputs, with the tool `notes.title`, which writes `operator/title.txt` and records an `operator` event of kind `title`. Setting it again replaces it.
- A person sets it on either page of `run --web` or `runs status --web`: a click on the title, or on the pencil beside it, opens a one-line field, where Enter saves it, Escape cancels, and a refusal shows beside the field. A front end sets it with the `--std` reply [`title`](../../docs/reference/protocol/replies/title.md), which the runner takes while the run goes. A run whose file has no `[operator]` takes one too.
- A person's title is kept in the run folder's `title.txt`, beside `state.json`, and wins wherever a title is shown. While it stands, `notes.title` writes nothing and answers that a person set the title, with it, the "run started" turn sets none, and the digest says who set it.
- An empty title clears a person's: the operator's last title shows again, and `notes.title` sets one again. With no title, every front shows the run as it does without one.
- Every title is one line of at most 80 characters, with its control characters, such as a terminal's escape codes, dropped, and `{{ env.<NAME> }}` values hidden before it is cut.
- A [resumed](glossary.md#resume) run keeps a person's title. Without one, it shows the operator's title its folder holds until the operator sets a new one.
- A run that ended has no runner, so `runs status --web` writes a person's title to the run folder itself, as it opens the operator for an ask, and appends a `run` event with it to `events.jsonl`, so a front that attaches later shows it too. When the run's looprail no longer loads, its secrets cannot be hidden, so the title is refused with an error and nothing is saved.

## A failure, from question to fix to retry

When a step fails and nothing in the file handles it, the run asks a person, as [Answering a failure](run-control.md#answering-a-failure) says. The operator starts investigating at that moment, and the question stays open while it works.

1. It reads the logs and the repo, and may run a script in a [sandbox](glossary.md#sandbox) to count or group what it found.
2. It responds in fixed sections: what happened, the likely cause and how sure it is, the recommended answer with its feedback text, a fix step when one helps, the access it did not have, and what else would help.
3. The response is attached to the question, which is sent again under the same id. A person answers as before.

When the operator cannot find the cause, or runs out of its budget, it gives up and says what it looked at, what it ruled out and what would help. A give-up is recorded as "no answer" and never counts as resolved.

### Running a fix

A [fix step](glossary.md#fix-step) is a `shell` step with commands, one per line, or with one multi-line script, or an `agent` step with a brief. It adds the choice `fix` to the question, and the question shows the whole command, script or brief. A `shell` fix step may have verify commands, which run after its commands in the same step, so a fix that did not work fails. The question also shows how to revert the fix and what the operator checked before proposing it. Every front shows all of it, for a second fix step as for the first.

| Answer | What happens |
| ------ | ------------ |
| `fix` | The run adds a step `fix-<n>` to this run only and runs it in the same working folder and environment. |
| `fix` with text | The text replaces the commands, the script or the brief, and the run records the fix as edited by a person. Edited commands are one per line, an edited script stays one command, and the verify commands still run. |
| Anything else | As without an operator. The fix is left unrun. |

- The file does not change, so the [checkpoint](glossary.md#checkpoint) stays valid. If the fix passes, the failure's question is asked again with `retry` recommended, and a person answers it. Nothing retries on its own.
- If the fix fails, the person gets its log. The operator investigates the failure again, with the fix step's error and log, and may propose a second fix step, which adds `fix` again. It never investigates the fix step as a failure of its own.
- A failure runs at most two fix steps, and a person decides on each. After a second fix step fails, the question offers no `fix`. A fix is proposed for the file only in a reflection.
- When the operator names a cause, it proposes a `shell` fix step with exact commands, else an `agent` fix step, else says in its response why no step can fix it. Its first `respond` with a cause and no fix step is refused once, to ask. `propose.fix_step` checks a fix step before it saves it, and its error says what to change. A script must parse as `sh`, which runs a shell step's commands.
- A fix step's text runs as written, so `{{ env.<NAME> }}` in it is refused. A secret the operator wrote, hidden as `[env.<NAME>]`, and any `[env.<NAME>]`, a run's secret or not, is saved as `${<NAME>}`: in a shell step, as `'"${<NAME>}"'` in single quotes and `'"${<NAME>}"$'` in `$'…'`, which the shell still expands. A quote in a `#` comment or a heredoc opens nothing, and a quoted heredoc (`<<'EOF'`) keeps the text `${<NAME>}`, which only `sh <<'EOF'` and the like expand. `propose.fix_step` names in `empty_secrets` each secret it reads that is empty or unset.

## Asking you to run a command

The operator never runs a command. When one would help, it calls `operator.request_command` with the command, the folder to run it in and why, and the run asks you. The question is about no step, shows the whole command, and offers three answers.

| Answer | What happens |
| ------ | ------------ |
| `run` | The run runs the command as a fix step's shell runs one: through `sh -c`, with the run's environment, in the folder given. |
| `run_edited` with text | The text runs in place of the command. `looprail runs status` gives it as `--text`, and the MCP status as `text`. |
| `decline` | Nothing runs. |

- Nothing runs before you answer `run` or `run_edited`. Neither the operator's turn nor the run waits for the answer, and several questions may be open at once. The question closes when the run ends, and then nothing runs.
- A turn asks at most 3 commands. A note turn or a reflection asks none.
- A command runs for at most 10 minutes. It is killed when the operator stops, once the run ended, and dies with looprail. Its first 1 MiB of output is kept. The operator gets the exit code in its next turn's prompt, and reads the output with `operator.command_result`. The output has the run's secrets hidden as `[env.<NAME>]`, and text that looks like a secret as `[redacted]`.
- The record is `operator/commands/<n>.json`, and the output `operator/commands/<n>.log`. Each question, and what came of it, is an `operator` event of kind `command`.

## Notes and stuck checks

A note is a short paragraph and a list of the issues the operator saw. The status shows it on the step's line, cut to 300 characters, and the whole note is in `operator/notes.md`.

- A step that passed on its first loop, with no retry and no error, and a step skipped by its `when`, get a plain note looprail writes with no operator turn. A text the operator wrote is marked as the operator's in every front end.
- "Stuck" is judged from the live run alone: the time since the step's last event, whether it waits for a [slot](glossary.md#slot), whether its agent session is idle or still producing output, and the end of its log. No history is kept across runs: run folders are pruned as they are today, and the operator's files go with them.
- One threshold, `stuck_after`, sets how long a step may be quiet. It is 30 minutes when unset. A step whose question waits for a person, an agent's or a `human` step's, is not stuck: no stuck check is queued while it waits.

## Status updates and estimates

A status update tells a person, unasked, where the run is. The operator posts one every `status_every`, 10 minutes when unset, for as long as the run goes. `status_every = "off"` turns them off and nothing else, as [the spec](../../docs/LRPS/operator.md#status-updates) says.

- An update holds a headline of one line, a paragraph of detail, what worries the operator, one short line each, an estimate of the time left and a confidence, `high`, `medium` or `low`. The estimate's `source` is `operator` for its own and `computed` for looprail's, and every front labels it. `operator/status.jsonl` keeps each update. Once its estimate's latest end passed, every front treats it as none until a newer update: the Simple page's time line shows its own, and every other view says `unknown`. Once the run ended, all say `finished`. MCP's `eta` still holds the times the update gave.
- The operator gives its own estimate: `status.post` takes `eta_from` and `eta_to`, each a duration from now or an RFC 3339 time, and `eta_basis`, what they rest on. Its prompt has it judge the range from `run.timing`, `step.activity` and the steps left, even when `run.eta` says unknown, and leave it out only when there is nothing to go on. `status.post` refuses an `eta_from` before now and an `eta_to` more than 7 days from now with an error that says which, and the turn may post again.
- looprail also computes an estimate, with the code of [the Simple page's time line](simple-page.md#the-time-line), and `run.eta` gives it: the fastest to the slowest earlier pass of the running step, or item that passed, with waits for a person left out. It is unknown before 5 minutes of work, without two such samples, once the work ran as long as the slowest, and while steps are left they do not cover.
- That computed range is a check and a fallback: an update without the operator's range holds it, or unknown. When the middle of one range is more than 3 times the middle of the other, the update's `check` is a sentence that gives the computed range.
- A step of the run, or an item of a `for_each` step, wants a status turn as it passes: the first to pass in the operator's process, so a run of short steps gets an estimate early, and any that ran 2 minutes or more. Its waits for a person, and those of the units under it, do not count. A step of a child run wants none, since its looprail step's own end does, nor a failed one, whose retry's end revises the estimate.
- A wanted turn is queued at once, unless one is queued, which then names it, one is running, or the latest started less than 5 minutes ago: it then waits for the running one to end and 5 minutes from its start, and names the latest five ends. None is queued while the run waits only for a person; the next tick, or the question's close, queues it.
- A timer ticks every `status_every` from the operator's start, but queues no status turn while the run waits only for a person, or a status turn is queued or running. After the first update, a tick also queues none when no step changed its state, loops or retries, no question opened, and the estimate did not move. looprail's moves by a tenth of the time left the last update gave, or a minute when it gave none; the operator's own once its latest end passed.
- A status turn goes in the notes lane, after its stuck checks, and posts at most once. It has a cap of its own, 60 seconds and 50,000 tokens, apart from `[operator.budget]`. One that runs out posts nothing, and the next tick goes on as before.
- Once the run ended no update is posted: a queued status turn is dropped, and a running one is cancelled. An update a turn saved just before the end is in `operator/status.jsonl`, and the front ends hear it too. A status turn, as any turn, cannot answer a question, cancel a run or resume one.

## Asking it a question

A person can put a question to the operator of a running or an ended run, such as "is the review step stuck?" or "why is this slow?". It answers from the status, its notes and the logs.

- The answer is written to `operator/answers/<n>.md` and returned. On an ended run it is recorded without changing the checkpoint, so the run can still be continued.
- [`looprail runs ask`](../../docs/reference/cli/runs-ask.md) and the MCP tool `ask_operator` ask it. `runs ask` works through the run folder, so `run --std` needs no MCP server, and the answer's path goes to stderr.
- While a runner runs the run, the question goes to it in `replies.jsonl`, as an `operator` reply, and its operator answers in a session of its own, in its questions lane, while its notes and investigations go on. `runs ask` waits for the end of the turn it made: the `operator_turn` event that names the reply, or the turn's `turn.json` in `operator/turns/<n>/`.
- Once the run ended, `runs ask` opens the operator on the folder and starts a session of its own. `runs ask` and `runs reflect` load the looprail with the `--set @<agent>` sets `state.json` keeps, the ones the run last ran with, and leave out a set of an agent the looprail no longer defines. The turns of every process that asks or reflects take turns under `operator/.turn.lock`, one at a time. A turn that answers keeps the operator's `max_turn_seconds` and writes only to the operator's folder and to the titles of item runs.
- A live run with no `events.jsonl`, one an older looprail runs in its own process, takes no question from another process. `runs ask` says it has to be asked where it was started, and exits 1.

## Self-reflect

Once a run has ended, whatever its outcome, the operator can reflect on it. It takes one turn over its notes and the run folder, and writes `operator/reflection.md`.

- The reflection holds a table per step (time, loops, retries and tokens), what went well, what was slow or broke, proposed edits to the file and the briefs as a diff, and which of this run's fix steps to promote into the file.
- It needs no git and opens no pull request. A person applies a change. A change to the loop always means a new run, because a resume is refused when the file changed. The reflection says so.
- [`looprail runs reflect`](../../docs/reference/cli/runs-reflect.md) and the MCP tool `reflect` ask for it, for any ended run whose folder still exists. `runs reflect` is refused while the run goes.
- While a runner runs the run, `runs reflect` goes to it in `replies.jsonl`, as an `operator` reply, and its operator reflects once the run ended. Otherwise `runs reflect` opens the operator itself.
- `runs reflect` prints the reflection and records `operator.reflect` in the run's log, and the path of `operator/reflection.md` goes to stderr.
- The page of `run --web` and `runs status --web` offers it while looprail serves the page, which it does for as long as the page is open; [In a browser](running.md#in-a-browser) says how long, and how the page greys it out once looprail stopped.

## Where each run mode shows it

Every answer and reflection is a file in the run folder first, and each mode only shows it, so nothing needs git or GitHub.

| What | Terminal | Browser (`--web`) | `--std` and MCP |
| ---- | -------- | ------------------ | --------------- |
| The run's title, a person's over the operator's | In the title line, before the file. | On both pages, in the header's title row, in large text, with the looprail's name kept on the line under it, and in the browser tab in place of the looprail's name. A click on it, or on the pencil beside it, sets it. | Above the run's name in `looprail runs status`, and in `get_looprail_status`'s data, as the run's `title` field, a person's over the one its operator set. |
| A note on a step | A line under the step. | A line under the step's stop; a tap opens the whole note and its issues. | In `looprail runs status` under the step, and in `get_looprail_status`'s steps. |
| A status update | The Operator view's Status update section and a line under the run bar. A line under the run's state in `looprail runs status`. In `runs status --watch`, a line for each new one and one under the steps table, with its estimate in words and its confidence. | On the Expert page, the Ask Operator view: the latest update between the note and Now, with the earlier ones folded, as [In a browser](running.md#in-a-browser) says. On the Simple page, [the operator's control](simple-page.md#the-operator), which shows the same Ask Operator view in place of the run. | On `--std` the [`operator` event](../../docs/reference/protocol/events/operator.md) of kind `status`; in `get_looprail_status`'s `operator.status`, with its `estimate`. |
| Its work while it investigates a failure | In the failure's box: queued, investigating with its latest lines, or no answer found. `x` stops it. | A chip on the failure's row of the failure bar: what it does now and its time, or queued, or starting. In the failure modal, its column: what it does now, its steps so far, live, its time, Watch it work and Stop investigating. | Nothing until the response. |
| The response to a failure | Under the question, above the choices. | The modal's column: what happened first, the likely cause and how sure it is, the recommendation in a box, the fix, then What it checked and How the operator got there, folded. One that found no answer shows what would help first, open. The row's chip names the recommended choice. | Under "Waiting on you" in `looprail runs status`, in the question's `failure.operator`, and in the status call. |
| The operator's proposed answer on an agent's question | In the box, the proposal with its evidence, and Ctrl-O answers with it, as [In a terminal](running.md#in-a-terminal) says. | On the question, with its evidence and Use this answer, as [In a browser](running.md#in-a-browser) says. | On `--std`, the [`question` event's](../../docs/reference/protocol/events/question.md) `proposal` field. In `looprail runs status`, under the question, with the `looprail runs answer` commands that take or decline it; `runs status --watch` prints one. The list under this table says how MCP shows it. |
| The `fix` choice | Run fix-`<n>` in the failure's choices runs the fix as proposed. To run an edited one, answer `fix` with text through `looprail runs answer`, or on the page. | Run fix-`<n>` in the decision bar, with the command or brief in a field you can edit, and Undo my edit. | Answer `fix`, with text to edit it, through `looprail runs answer` or `provide_looprail_input`. |
| Asking it | Enter on Ask the operator about the run… in the Operator view, or that action in Ctrl-P, then the question. | The box in the Ask Operator view, with a status line and `✕ stop` until the answer, then the answer under Past questions. | `looprail runs ask`, MCP `ask_operator`. |
| Self-reflect | `r` in the Operator view once the run ended. | An action in the Ask Operator view once the run ended, with a status line and `✕ stop` until the reflection. Greyed out, with the ask box, once looprail stopped serving the page. | `looprail runs reflect`, MCP `reflect`. |
| What it does now | The Operator view: Now, each turn it takes with its live lines, Queued, Past questions and History. | The Ask Operator view: each turn it takes now with its live trail and its own `✕ stop`, its queue, and its past turns. A note turn on several steps names them. | Nothing: the live trail is not on `--std` or MCP. |
| The question of the turns queued at the end | In the box, titled "The run ended: finish the operator's queued turns?", with `finish` and `close` as a list. | A row under "The run asks", which opens the request modal (titled "The operator asks"), with Finish the turns and Close the run in its foot. | `question` with `about` `operator_queue` and no step on `--std`, answered `finish` or `close` by `looprail runs answer` or `provide_looprail_input`; `get_looprail_status` says it is the run's operator's. |
| A command it asks you to run | In the box, titled "The operator asks you to run a command", with the command in full. Run it, Run an edited command…, whose line starts with the command, and Decline. | A row under "The run asks", which opens the request modal, with the command in full, a box that holds it to edit, and Run it, Run edited and Decline. | `question` with `about` `operator_command`, no step and the command in `command` on `--std`, answered `run`, `run_edited` with text, or `decline` by `looprail runs answer` or `provide_looprail_input`. `looprail runs status` lists it under "Waiting on you", with an answer command for each choice. |
| Stopping a turn | `x` on the selected turn, or in a failure's box. | `✕ stop` on the turn, running, starting or queued, and Stop investigating in the failure modal. | Nothing. |
| A stopped investigation | "The operator was stopped before it answered." | "You stopped it" in the modal's column, and "operator stopped" on the row's chip. | A line saying it was stopped, in `looprail runs status`. In the status call, `failure.operator.verdict` is `stopped`, as on `--std`. |

- On an agent's question, `get_looprail_status`'s pending request holds the operator's proposal, with its value, text and evidence, marked as a person's decision. Its Next names the `provide_looprail_input` calls that give the proposal and that decline it.
- Every front end reads the operator's turns from the run folder and sends its asks and stops to the runner as replies, so a question asked in one shows in the others. On `--std` the operator's work is `operator` events, and [the `operator` event](../../docs/reference/protocol/events/operator.md) lists them.
- `runs status --web` shows the title, the notes, the operator's state, its responses and its turns, and offers setting the title, the ask, the Self-reflect and Stop as `run --web` does. On a run that ended, it stays up while its page is open, as [In a browser](running.md#in-a-browser) says.
- A stopped turn ends there and the operator goes on with its others. A stopped investigation leaves its failure question as it is with no operator, records an `operator.investigation` with the verdict `stopped`, and its `resolution` says so.
- A turn that left the queue and waits for the operator's slot is starting: it is shown with the running turns, with no start time, and `✕ stop` stops it as it would a running turn. Once the run ended, no event names the operator's turns, so the page never learns the id of an ask or a Self-reflect it posts, and its `✕ stop` aborts the page's own request, which ends the turn.

## Its budget and its slot

Each turn of the operator takes a slot of its own limit key, `operator`, which a run caps at five, the turns it takes at once. It takes none of the agent slots that steps share, and its tokens are not added to the run's totals or limits. [Limits across runs](run-control.md#limits-across-runs) covers the shared ones.

| Cap | Default | Set by |
| --- | ------- | ------ |
| One investigation, answer, proposal or reflection | 300 seconds | `operator.budget.max_turn_seconds` |
| Tokens of one investigation or proposal | 200000 | `operator.budget.max_tokens_per_investigation` |

- Beyond them it makes one investigation per failure, and one more once a fix step for it failed, one proposal per question a step's agent asks, one short turn for the notes of up to ten steps, and one fix step per investigation. It also makes at most one status turn in progress, one per `status_every` tick, one as the run's first step or item passes, and one more as a step or item that ran 2 minutes or more passes, at most one such each 5 minutes, times no setting changes. A step that fails again after a person's retry has a new failure.
- A turn that runs out of budget is ended with a give-up that holds what it has so far and the last 2000 bytes of its thoughts and messages. A status turn's cap is its own, 60 seconds and 50,000 tokens, and so is a [report turn](progress-reports.md#when-the-operator-writes-one)'s, 2 minutes and 100,000 tokens: neither the file nor `[operator.budget]` sets them. One that runs out posts nothing more, gives nothing up and raises no `operator.failed`, and the next one follows.
- A turn whose agent asks for more than 5 calls its session may not make, such as a write, is ended the same way, as a `ran_out` turn, with a give-up that holds what it has so far and lists the refused calls. A status or report turn gets the same exception: it posts nothing more and the next one follows. See [Its sessions](#its-sessions). One that makes the same failing call 10 times in a row, as [Agent steps](run-control.md#agent-steps-during-a-run) says, ends the same way, its give-up saying `the agent repeated a failing call to <tool> 10 times: <error>`.
- The token cap counts the context in use of the turn's own session, as its harness reports it, the brief, the digest and the prompt included. That session starts with the turn, so an investigation late in a long run has the whole cap. A status or report turn is the exception: it runs in the notes lane's session, and its cap counts only what the turn itself spends, past the context that session already held.
- When the harness reports its window, the cap is at most 3/4 of it, since a harness compacts near the end of its window. A harness that reports no context size, as grok, has only the time cap. A turn cut off at either cap, or stopped, records its tokens as unknown, because no harness reports what a cancelled turn spent: its events carry `"unknown": true`, and it shows `unknown (cut off)` where tokens show.
- Once the context reaches 3/4 of the token cap, or the turn has run for 3/4 of `max_turn_seconds`, it is warned. From then on, every tool but `respond`, `give_up`, `propose.answer`, `propose.value`, `propose.fix_step`, `request_access`, `notes.write`, `status.post` and `report.post` answers that the turn is nearly out of its time or token budget, and asks it to respond. Its transcript says which budget. A turn that already responded keeps its response, whatever cap it passes after, and gets no warning. A turn that responds after the warning ends by itself, and its harness reports its tokens.

## Its sessions

The operator keeps no long session. Each of its sessions is short and read-only, with its own tool server, and starts from what the run folder holds, so its context never grows with the run.

| Lane | Takes | Sessions at once | Order |
| ---- | ----- | ---------------- | ----- |
| Questions | A person's questions | 1 | Oldest first |
| Investigations | Failures' investigations, and proposals for agents' questions | 2 | Newest first |
| Notes | Stuck checks, status turns (at most one in progress), then notes | 2 | Stuck checks first, then oldest |

- The investigations lane's digest lists the investigations that ended before a session started, and asks for one response when the causes match. Two investigations that run at once cannot see each other, so the rule holds only for failures that do not arrive together: failures that arrive together each get a response of their own, also with the same cause.
- A lane starts its sessions with its first turn, so a run with no failure never starts an investigation's session.
- The first prompt of a session holds the brief, then a digest looprail writes with no model call, then the turn's own prompt; later prompts hold only the turn's. The digest holds the run's title, the steps and their status, the most recent notes, the result of each earlier investigation for an investigation or an answer, and the open questions, each cut, and says the older notes are in `operator/notes.md`. Every session's digest also holds the last status update: when it was posted, its headline, its estimate and confidence, and its worries.
- An investigation and a person's question each get a new session. A notes session takes up to 8 turns. It is replaced sooner once its context passes half of the model's window, for a harness that reports the window, and once a turn of it is cancelled mid-prompt.
- The "run started" turn, which sets the title unless a person's stands, goes first in the notes lane; other lanes may start before it ends.
- Its session may always use its harness's own read tools, anywhere the user running looprail can read: claude's Read, Grep, Glob and LS, the commands codex itself classes as a read, a search or a list of files, and grok's read_file, grep and list_dir. Thinking, loading a skill and the agent's to-do list are allowed too. None of them is ever refused or counted. Its claude session is not offered Bash, Write, Edit, MultiEdit or NotebookEdit at all. Codex and grok have no supported way to hide their shell, so a command there is refused.
- A refused command says which tool of its tool server to use instead, such as `git_log` for `git log`, `fs_grep` for `rg` or `fs_tree` for `ls`, and `operator_request_command` for a command it must have run. A command no tool covers gets the list of the tool families. The reason reaches claude's agent as the call's error. Codex and grok give their agent only that the call was refused, so the reason is in the turn's transcript and `harness.log` alone.
- A file its harness reads through looprail has the run's secrets and text that looks like a secret hidden. Claude reads with its own tools, and codex and grok with their commands, which looprail cannot change, so what they read reaches the agent as it is. Issue #722 lists this and the other gaps in hiding secrets.
- A call the operator's session may not make, a write, a command or a tool outside its tool server, costs the agent that call only. The agent sees it fail and goes on, and a turn that asks for up to 5 of them still finishes its note, answer or investigation, and is not recorded as failed. Each refused call is a line of the turn's transcript, and an investigation lists them in "the access it did not have". A turn that asks for a sixth ends at once, as a give-up that holds what it has so far and lists the refused calls, with no session close and no second try.
- A turn that ends on a harness error closes its session, and a new session takes it once more. A turn that fails twice is recorded as failed in its `turn.json`, and the operator goes on; an investigation's failure question then stands as it does with no operator.
- A session that fails to start is tried again after a short wait, which grows with each failed try in a row. Sessions that fail to start while a wait stands share it and count as one failed try. The operator fails for the run, with `operator.failed`, only when a new session fails to start three times in a row.
- A session whose harness compacts its conversation goes on through it. The compaction shows as a `looprail` line of the turn it happened in, or of the session's next turn when it happened between turns. [When a harness compacts](agent-setup.md#when-a-harness-compacts) has each harness's settings.
- Each session it replaces is an `operator` event of kind `replaced`, which says why: its turn count, its context size or the error.
- When the run ends, its stuck checks are dropped, and a queued status turn with them; a running one is cancelled and posts nothing more. With no other turn queued, the final note is written, then, with `features.gen` on, the end's [progress report](progress-reports.md), which has a wait of its own of one report turn after the note's, and the operator stops. With turns queued, a person is asked, as [When the run ends with turns queued](#when-the-run-ends-with-turns-queued) says.
- Two notes sessions may write notes out of step order. Each note names its step, and the status shows it on its step's line. No session forks, loads or resumes an ACP session, so every harness behaves the same.

### When the run ends with turns queued

A run that ends on its own while the operator still has turns queued asks a person once whether to finish them. The run's exit code, outputs, checkpoint and `state.json` are written first, so only the runner's exit waits for the answer.

| Answer | What happens |
| ------ | ------------ |
| `finish` | Every queued turn runs and is recorded, then the final note, which names no dropped step, and the operator stops. A turn can still be stopped, and a kill closes the run at once. |
| `close` | The final note goes first in the notes lane, beside one turn of the notes still waiting. The operator stops once they are written or one note turn later. Later notes, and an investigation or a question still queued then, are dropped. The final note's prompt names the dropped notes' steps. |

- The question says how many turns wait and of which kind, such as "15 turns queued: 14 notes and 1 investigation". While it is open, no queued turn starts, and the turns running finish. No answer in 30 seconds, an answer that is not `finish`, and no front end to ask, as `run --std` with its stdin closed, all close.
- A run with an empty queue, and a run killed or cancelled, asks nothing. A killed or cancelled run gets no final note.
- The question and its answer are `operator` events of kinds `queued` and `queue_answer`. The answer's text says `finish` or `close` and who gave it: a person, the timeout, no front end, or the run was killed, which is `close`.

## What it can read and write

It gets every tool below. [Progress reports](progress-reports.md#its-tools) details `run.outline` and `report.post`, the two for the Gen view, which `report.post` serves only in a report turn, and so only with `features.gen` on. A file cannot narrow the list. Every result is at most 64 KB of JSON; a list stops early and says how to get the rest. `read` tools read anything the user running looprail can read and change nothing, `own` tools write only inside `operator/`, and `propose` tools attach something to the run for a person to see.

| Tool | Kind | Returns |
| ---- | ---- | ------- |
| `run.status`, `run.events`, `run.question`, `run.capacity`, `run.inputs`, `run.outputs`, `run.file`, `run.brief`, `run.outline` | read | The run's state and steps, also as a tree, its events, the open question, slots in use, inputs as recorded, a step's outputs, the file as loaded, a step's brief. |
| `run.progress`, `run.timing`, `run.eta`, `step.activity`, `run.limits` | read | Step n of m, items, loops, send-backs. How long finished work took, waits for a person apart. Time left to the run and its step, as on the page, or why unknown. What a running step does now. Each limit's use and cap. Each step a provider refused, for a limit with its reset or a 4xx or 5xx API error. |
| `log.read`, `log.search`, `log.summary`, `log.fix` | read | Log lines by range (at most 500 a call), each with its `seq`, which a progress report's pin names; matching lines; the failure summary; a fix step's log. |
| `fs.glob` | read | Files that match a glob, with `**` for any folders, newest first. |
| `fs.grep` | read | Lines that match a regular expression, with lines around them. It passes over binary files, `.git` and, in a git repo, the files git ignores. |
| `fs.tree`, `fs.stat` | read | Files under a folder with their sizes; a file's size, mode, time, owner and symlink target. |
| `fs.read` | read | A file's lines by range or its last lines, or a hex dump of a binary file's start. |
| `os.processes` | read | The processes running, with their command lines, but never their environment. |
| `os.resources` | read | The disk free where the working, run and temp folders are, the memory and the load. |
| `os.which`, `os.env_names` | read | Where a program is on the `PATH`, with its version for a few well-known tools such as `git` and `go`; the names of the environment variables, never their values. |
| `git.status`, `git.log`, `git.diff`, `git.show`, `git.blame` | read | Changed files; commits, filtered by path, author, date or message; a diff, staged or not; a commit, or a file at a commit; who changed each line. |
| `git.grep`, `git.ls_files`, `git.branches`, `git.worktrees`, `git.state` | read | Matching lines of a commit; tracked, untracked or ignored files; branches with their upstream, ahead and behind; worktrees; a merge, rebase, cherry-pick, revert or bisect in progress, and the stash count. |
| `session.transcript` | read | What a step's agent said and did, from the harness's transcript. |
| `notes.read`, `notes.write`, `notes.title` | own | The notes so far; append a note for a step; set the [run's title](#the-runs-title), or with `step` the [title of a looprail step's item's run](item-run-titles.md) in its own `operator/title.txt`, the one write outside `operator/`, unless a person's stands. |
| `status.post`, `report.post` | own | In a status turn, once: a status update to `operator/status.jsonl`, with the operator's own estimate and its basis, or else the run's estimate as `run.eta` gives it then, or unknown. In a report turn, the Gen view's report; a try refused or failing its check counts. |
| `script.write`, `script.run`, `script.list` | own | Validate and save a script to `operator/scripts/<name>.star`; run it with a JSON input; list scripts and their past runs. |
| `propose.answer` | propose | Marks one of the question's choices as recommended, with feedback text and evidence. |
| `propose.value` | propose | In a proposal turn: the answer to an agent's question, a value in its kind, with a note and evidence. A value that does not fit the question is the tool's error. Ends the turn. |
| `propose.fix_step` | propose | Checks a fix step, with its commands or script, verify, revert and what was checked, writes `operator/proposals/<n>.toml` and adds the `fix` choice. |
| `propose.loop_change` | propose | In a reflection only: a diff and its reason. |
| `request_access` | propose | One line in the response's "access I did not have". The section always appears, "none" when empty. |
| `give_up` | propose | Ends an investigation, or a proposal turn, as "no answer": what it looked at, ruled out, and what would help. Not counted as resolved. |
| `respond` | propose | Ends an investigation or answer with the fixed sections. Refused once in an investigation that names a cause with no fix step. |
| `operator.request_command` | propose | Asks you to run a command, as [Asking you to run a command](#asking-you-to-run-a-command) says. It returns at once. |
| `operator.command_result` | read | What came of a command it asked for, and its output by range. |

- It has no shell, and nothing it can call changes the repo. A command it needs, it asks you to run. It writes only inside `operator/`, and the titles of item runs in their own `operator/`: its notes, the run's title, scripts, proposals, answers, status updates, progress reports and reflection.
- The `git` tools are there only when the working folder is a git repo, and the brief says so. Each runs only a git command that changes nothing. To compare files with the index, as `git.status`, `git.diff` of the working files, `git.ls_files` with `modified` and `git.blame` with no `rev` do, git runs the clean filters the repository's own config names, such as `git-lfs`.
- The `fs` tools take a relative path from the working folder and an absolute path as it is, so they reach every file the user running looprail can read. Each read is bounded: at most 16 MB of a file, and a search stops after 100,000 entries or 30 seconds and says so.
- The `fs` and `git` tools read a worktree of the working folder's git repository when given `worktree`, by its path as `git worktree list` gives it or by one relative to the working folder, so a step that ran in one is read there. `worktree` may also name any other git work tree. There the `git` tools refuse the calls that compare files with the index, so no filter that repository names runs, and say what to call instead.
- `os.which` runs only the version command of a tool on its fixed list. Other than that, the tools run only `git`, with the clean filters of the working folder's repository as above, `ps` for `os.processes` on a machine with no `/proc`, and `sh -n` for `propose.fix_step`, which reads a fix step's script to check it parses and runs none of it.
- Every result has the run's secrets hidden as `[env.<NAME>]`. The `fs`, `git` and `os` tools also hide text that looks like a key, a token or a password as `[redacted]`. The `run`, `log`, `notes` and `session` tools do not, so a limit such as `token_budget` or an error reads as the run wrote it.
- `{{ env.<NAME> }}` values are hidden from everything a run writes, so from everything the operator reads, and from its responses, notes, title, proposals, answers, reflection, scripts and their runs, the questions it proposes answers to, and the harness's `harness.log`, which is hidden line by line.

### Its sandbox

For analysis of what it collected, the operator writes Starlark scripts and runs them in a [sandbox](glossary.md#sandbox). No modules are registered: a script sees only the language's built-ins, and the data arrives as the one argument of `main(input)`, so it can reach no file, network or clock.

- `script.write` validates a script first and returns its problems with line and column. It saves the script with the run's secrets hidden as `[env.<NAME>]`. `script.run` puts each secret's real value back in place of its `[env.<NAME>]`, escaped as the body of a Starlark string, so a script runs with the secret when it writes `"[env.<NAME>]"` in a string literal, but not in a raw `r"…"` one. Its record and its answer hide the whole secret only: a part of it or a value computed from it, such as a slice, a prefix or its characters, is kept as the script returned or printed it.
- `script.run` runs it in looprail's process within 2 seconds, 10 million steps, 1 MiB of output and 64 KiB of prints, and records the input and result next to the script. Its answer holds at most 32 KB of the value and 16 KB of the prints, and says how many printed lines it left out. A secret that is empty or unset is put in as an empty string, and the answer names it once in `empty_secrets`, with a warning that the script ran without it.

### What it records

Everything the operator does is an `operator` record in the run's log. It started, replaced a session (with why), wrote a note, ended an investigation (with tokens, time and verdict), ran a script, proposed a fix or an answer to an agent's question, asked you to run a command, posted a status update or a progress report, gave up, reflected or failed. [The `operator` event](../../docs/reference/protocol/events/operator.md) lists them. Its transcripts are under `operator/turns/<n>/`, and every front marks text the operator wrote.

## Measuring time to resolution

The goal the operator is measured on is the time from a failure question being posted to the run moving again. The run writes one `resolution` record for each failure a person answered, in the run's own log under `logs/<session>/looprail/`.

| Key of `data` | Holds |
| ------------- | ----- |
| `to_answer_seconds` | From the question being posted to the answer. |
| `to_moving_seconds` | From the failure to the run moving again, a fix step included. |
| `answer`, `recommended` | The choice a person gave, and the one the operator recommended, empty when it recommended none. |
| `matched` | Whether the two are the same. |
| `verdict` | How the investigation ended: `answer`, `give_up`, or `stopped` when a person stopped it. Empty with no operator. |
| `fixed` | Whether a fix step ran for the failure. |

- [The logs](run-folder.md#the-logs) lay out the records and their other keys.
- To compare, run the same looprail with the operator off, with `enabled = false`, and on, then compare each run's `to_moving_seconds`. A `give_up` or `stopped` verdict is not a resolved failure, and `matched` says how often a person took the operator's advice.

```sh
cat <run folder>/logs/*/looprail/*.jsonl \
  | jq -s '[.[] | select(.kind == "resolution") | {step, answer: .data.answer, seconds: .data.to_moving_seconds, matched: .data.matched}]'
```
