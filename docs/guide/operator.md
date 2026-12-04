# The operator

This page covers the [operator](glossary.md#operator) as a person works with it: what it does, how a failure goes from its question to `fix` to `retry`, how to ask it things, and how to tell whether it saved time. The fields that turn it on are in [the spec](../LRPS/operator.md), the folder it writes is in [The run folder](run-folder.md#the-operator-folder), and the commands, events and tools are in [Command line](../reference/cli/README.md), [the `--std` protocol](../reference/protocol/README.md) and [the MCP tools](../reference/mcp/README.md).

## What the operator is

The operator is one more agent in a run. It watches the run, writes a short [note](glossary.md#note) after each [step](glossary.md#step), investigates each failure, and answers questions. When the run ends it can reflect on the [looprail](glossary.md#looprail).

It proposes, and a person decides. It cannot answer a question, cancel a run or resume one, and it writes only to its own [folder](glossary.md#operator-folder). A run whose file has no `[operator]` table has no operator, and runs as it always did.

- It is not a step: it is outside the step order and has no `on_fail`.
- The run never waits for it. A note lands when it is ready, and an investigation runs while the failure's question is open, so other steps keep going.
- One operator covers a run and every looprail step in it, and it is the top file's. An `[operator]` table in a looprail that a looprail step runs only counts when that file is run on its own, so turn the operator on in the file you start the run from, as [the spec](../LRPS/operator.md#how-the-operator-runs) says.
- It takes a person's questions, investigations and notes in lanes of their own, so a question or a failure never waits behind a queue of notes. Several failures at once are investigated two at a time, newest first. An investigation sees only the investigations that ended before it started, so two that run at once each give a response of their own, also when the cause is the same: see [Its sessions](#its-sessions).
- It works in short sessions seeded from its folder, so it never fills a context window however long the run: see [Its sessions](#its-sessions).
- When it fails, the run records `operator.failed`, the status shows why, and the failure's question stands as it did without it.

## Turning it on

A file opts in with a top-level `[operator]` table that names its `agent`. The table's fields, the budget and the load rules are in [the spec](../LRPS/operator.md).

```toml
[agents.watcher]
lifetime = "run"

[[agents.watcher.llm]]
provider = "claude"
model = "sonnet"

[operator]
agent = { name = "watcher" }
```

The agent is a named agent: `agent = { name = "<name>" }` is all an `[operator]` takes.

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
| A step's outcome is `limited` | Writes a note with the reset time, and recommends a [resume](glossary.md#resume) once it has passed. |
| A running step has no event for `stuck_after` | Checks the slots and the end of the log, and writes a note if the step is stuck. It never cancels. |
| A person asks a question | Answers from the status, its notes and the logs. |
| The run ends | Writes a final note. A reflection becomes available. |

The spec's [event table](../LRPS/operator.md#what-it-does-on-each-event) is the source of this one. The run's title is run behaviour beyond it, and changes no file.

## The run's title

A run's title is a few words that say what this run is doing, such as "Fix flaky trail test" or "Issue #123: named agents". The operator gives it one on the run's start, and a person can give it one at any time, which wins.

- The operator sets the title, drawn from the run's inputs, with the tool `notes.title`, which writes `operator/title.txt` and records an `operator` event of kind `title`. Setting it again replaces it.
- A person sets it on the page of `run --web` or `status --web`: a click on the title, or on the pencil beside the looprail's name while the run has none, opens a one-line field, where Enter saves it, Escape cancels, and a refusal shows beside the field. A front end sets it with the `--std` reply [`title`](../reference/protocol/replies/title.md), which the runner takes while the run goes. A run whose file has no `[operator]` takes one too.
- A person's title is kept in the run folder's `title.txt`, beside `state.json`, and wins wherever a title is shown. While it stands, `notes.title` writes nothing and answers that a person set the title, with it, the "run started" turn sets none, and the digest says who set it.
- An empty title clears a person's: the operator's last title shows again, and `notes.title` sets one again.
- Every title is one line of at most 80 characters, with its control characters, such as a terminal's escape codes, dropped, and `{{ env.<NAME> }}` values hidden before it is cut.
- A [resumed](glossary.md#resume) run keeps a person's title. Without one, it shows the operator's title its folder holds until the operator sets a new one.
- A run that ended has no runner, so `status --web` writes a person's title to the run folder itself, as it opens the operator for an ask, and appends a `run` event with it to `events.jsonl`, so a front that attaches later shows it too.
- With no title, every front shows the run as it does without one.

## A failure, from question to fix to retry

When a step fails and nothing in the file handles it, the run asks a person, as [Answering a failure](run-control.md#answering-a-failure) says. The operator starts investigating at that moment, and the question stays open while it works.

1. It reads the logs and the repo, and may run a script in a [sandbox](glossary.md#sandbox) to count or group what it found.
2. It responds in fixed sections: what happened, the likely cause and how sure it is, the recommended answer with its feedback text, a fix step when one helps, the access it did not have, and what else would help.
3. The response is attached to the question, which is sent again under the same id. A person answers as before.

When the operator cannot find the cause, or runs out of its budget, it gives up and says what it looked at, what it ruled out and what would help. A give-up is recorded as "no answer" and never counts as resolved.

### Running a fix

A [fix step](glossary.md#fix-step) is a `shell` step with commands, or an `agent` step with a brief. It adds the choice `fix` to the question, and the question shows the whole command or brief.

| Answer | What happens |
| ------ | ------------ |
| `fix` | The run adds a step `fix-<n>` to this run only and runs it in the same working folder and environment. |
| `fix` with text | The text replaces the command or brief, and the run records the fix as edited by a person. |
| Anything else | As without an operator. The fix is left unrun. |

- The file does not change, so the [checkpoint](glossary.md#checkpoint) stays valid.
- If the fix passes, the failure's question is asked again with `retry` recommended, and a person answers it. Nothing retries on its own.
- If the fix fails, the person gets its log, and the operator does not investigate it.
- The operator proposes one fix step per failure. A fix is proposed for the file only in a reflection.
- A fix step's text runs as written, so `{{ env.<NAME> }}` in it is not filled in. It reads a secret from its environment as `${<NAME>}`. A secret the operator wrote in a command or a brief, hidden as `[env.<NAME>]`, is saved as `${<NAME>}`, so the fix still runs; a shell does not expand it inside single quotes.

## Notes and stuck checks

A note is a short paragraph and a list of the issues the operator saw. The status shows it on the step's line, cut to 300 characters, and the whole note is in `operator/notes.md`.

- A step that passed on its first loop, with no retry and no error, and a step skipped by its `when`, get a plain note looprail writes with no operator turn.
- A text the operator wrote is marked as the operator's in every front end.
- "Stuck" is judged from the live run alone: the time since the step's last event, whether it waits for a [slot](glossary.md#slot), whether its agent session is idle or still producing output, and the end of its log.
- One threshold, `stuck_after`, sets how long a step may be quiet. It is 30 minutes when unset.
- A step whose question waits for a person, an agent's or a `human` step's, is not stuck: no stuck check is queued while it waits.
- No history is kept across runs. Run folders are pruned as they are today, and the operator's files go with them.

## Asking it a question

A person can put a question to the operator of a running or an ended run, such as "is the review step stuck?" or "why is this slow?". It answers from the status, its notes and the logs.

- The answer is written to `operator/answers/<n>.md` and returned.
- On an ended run the answer is recorded without changing the checkpoint, so the run can still be continued.
- [`looprail ask`](../reference/cli/ask.md) and the MCP tool `ask_operator` ask it. `ask` works through the run folder, so `run --std` needs no MCP server, and the answer's path goes to stderr.
- While a runner runs the run, the question goes to it in `replies.jsonl`, as an `operator` reply, and its operator answers in a session of its own, in its questions lane, while its notes and investigations go on. `ask` waits for the end of the turn it made: the `operator_turn` event that names the reply, or the turn's `turn.json` in `operator/turns/<n>/`.
- Once the run ended, `ask` opens the operator on the folder and starts a session of its own. The turns of every process that asks or reflects take turns under `operator/.turn.lock`, one at a time.
- A live run with no `events.jsonl`, one an older looprail runs in its own process, takes no question from another process. `ask` says it has to be asked where it was started, and exits 1.
- Either way the turn keeps the operator's `max_turn_seconds` and writes only to the operator's folder.

## Self-reflect

Once a run has ended, whatever its outcome, the operator can reflect on it. It takes one turn over its notes and the run folder, and writes `operator/reflection.md`.

- The reflection holds a table per step (time, loops, retries and tokens), what went well, what was slow or broke, proposed edits to the file and the briefs as a diff, and which of this run's fix steps to promote into the file.
- It needs no git and opens no pull request. A person applies a change.
- A change to the loop always means a new run, because a resume is refused when the file changed. The reflection says so.
- [`looprail reflect`](../reference/cli/reflect.md) and the MCP tool `reflect` ask for it, for any ended run whose folder still exists. `reflect` is refused while the run goes.
- While a runner runs the run, `reflect` goes to it in `replies.jsonl`, as an `operator` reply, and its operator reflects once the run ended. Otherwise `reflect` opens the operator itself.
- `reflect` prints the reflection and records `operator.reflect` in the run's log, and the path of `operator/reflection.md` goes to stderr.
- The page of `run --web` and `status --web` offers it while looprail serves the page, which it does for as long as the page is open; [In a browser](running.md#in-a-browser) says how long, and how the page greys it out once looprail stopped.

## Where each run mode shows it

Every answer and reflection is a file in the run folder first. Each mode only shows it, so nothing needs git or GitHub.

| What | Terminal | Browser (`--web`) | `--std` and MCP |
| ---- | -------- | ------------------ | --------------- |
| The run's title, a person's over the operator's | In the title line, before the file. | Above the looprail's name, in large text, with the name kept under it, and in the browser tab in place of the looprail's name. A click on it, or on the pencil beside the name, sets it. | Above the run's name in `looprail status`, and in `get_looprail_status`'s data, as the run's `title` field, a person's over the one its operator set. |
| A note on a step | A line under the step. | A line under the step's stop; a tap opens the whole note and its issues. | In `looprail status` under the step, and in `get_looprail_status`'s steps. |
| Its work while it investigates a failure | In the failure's box: queued, investigating with its latest lines, or no answer found. `x` stops it. | A chip on the failure's row of the failure bar: what it does now and its time, or queued, or starting. In the failure modal, its column: what it does now, its steps so far, live, its time, Watch it work and Stop investigating. | Nothing until the response. |
| The response to a failure | Under the question, above the choices. | The modal's column: what happened first, the likely cause and how sure it is, the recommendation in a box, the fix, then What it checked and How the operator got there, folded. One that found no answer shows what would help first, open. The row's chip names the recommended choice. | Under "Waiting on you" in `looprail status`, in the question's `failure.operator`, and in the status call. |
| The operator's proposed answer on an agent's question | In the box, the proposal with its evidence, and Ctrl-O answers with it, as [In a terminal](running.md#in-a-terminal) says. | On the question, with its evidence and Use this answer, as [In a browser](running.md#in-a-browser) says. | On `--std`, the [`question` event's](../reference/protocol/events/question.md) `proposal` field. In `looprail status`, under the question, with the `looprail answer` commands that take it and decline it; `status --watch` prints a line for it. The list under this table says how MCP shows it. |
| The `fix` choice | Run fix-`<n>` in the failure's choices runs the fix as proposed. To run an edited one, answer `fix` with text through `looprail answer`, or on the page. | Run fix-`<n>` in the decision bar, with the command or brief in a field you can edit, and Undo my edit. | Answer `fix`, with text to edit it, through `looprail answer` or `provide_looprail_input`. |
| Asking it | Enter on Ask the operator about the run… in the Operator view, or that action in Ctrl-P, then the question. | The box in the Ask Operator view, with a status line and `✕ stop` until the answer, then the answer under Past questions. | `looprail ask`, MCP `ask_operator`. |
| Self-reflect | `r` in the Operator view once the run ended. | An action in the Ask Operator view once the run ended, with a status line and `✕ stop` until the reflection. Greyed out, with the ask box, once looprail stopped serving the page. | `looprail reflect`, MCP `reflect`. |
| What it does now | The Operator view: Now, each turn it takes with its live lines, Queued, Past questions and History. | The Ask Operator view: each turn it takes now with its live trail and its own `✕ stop`, its queue, and its past turns. A note turn on several steps names them. | Nothing: the live trail is not on `--std` or MCP. |
| The question of the turns queued at the end | In the box, titled "The run ended: finish the operator's queued turns?", with `finish` and `close` as a list. | A row under "The run asks", which opens the request modal (titled "The operator asks"), with Finish the turns and Close the run in its foot. | `question` with `about` `operator_queue` and no step on `--std`, answered `finish` or `close` by `looprail answer` or `provide_looprail_input`; `get_looprail_status` says it is the run's operator's. |
| Stopping a turn | `x` on the selected turn, or in a failure's box. | `✕ stop` on the turn, running, starting or queued, and Stop investigating in the failure modal. | Nothing. |
| A stopped investigation | "The operator was stopped before it answered." | "You stopped it" in the modal's column, and "operator stopped" on the row's chip. | A line saying it was stopped, in `looprail status`. In the status call, `failure.operator.verdict` is `stopped`, as on `--std`. |

- On an agent's question, `get_looprail_status`'s pending request holds the operator's proposal, with its value, text and evidence, marked as a person's decision. Its Next names the `provide_looprail_input` calls that give the proposal and that decline it.
- Every front end reads the operator's turns from the run folder and sends its asks and stops to the runner as replies, so a question asked in one shows in the others.
- `status --web` shows the title, the notes, the operator's state, its responses and its turns, and offers setting the title, the ask, the Self-reflect and Stop as `run --web` does. On a run that ended, it stays up while its page is open, as [In a browser](running.md#in-a-browser) says. For a run folder an older looprail wrote, with no `events.jsonl`, it offers none of them.
- A stopped turn ends there and the operator goes on with its others. A stopped investigation leaves its failure question as it is with no operator, records an `operator.investigation` with the verdict `stopped`, and its `resolution` says so.
- A turn that left the queue and waits for the operator's slot is starting: it is shown with the running turns, with no start time, and `✕ stop` stops it as it would a running turn.
- Once the run ended, no event names the operator's turns, so the page never learns the id of an ask or a Self-reflect it posts, and its `✕ stop` aborts the page's own request, which ends the turn.
- On `--std` the operator's work is `operator` events, and [the `operator` event](../reference/protocol/events/operator.md) lists them.

## Its budget and its slot

Each turn of the operator takes a slot of its own limit key, `operator`, which a run caps at five, the turns it takes at once. It takes none of the agent slots that steps share, and its tokens are not added to the run's totals or limits. [Limits across runs](run-control.md#limits-across-runs) covers the shared ones.

| Cap | Default | Set by |
| --- | ------- | ------ |
| One investigation, answer, proposal or reflection | 300 seconds | `operator.budget.max_turn_seconds` |
| Tokens of one investigation or proposal | 200000 | `operator.budget.max_tokens_per_investigation` |

- Beyond them it makes one investigation per failure, one proposal per question a step's agent asks, one short turn for the notes of up to ten steps, and one fix step per failure. A step that fails again after a person's retry has a new failure.
- A turn that runs out of budget is ended with a give-up that holds what it has so far and the last 2000 bytes of its thoughts and messages.
- A turn whose agent asks for more than 5 calls its session may not make, such as a write, is ended the same way, as a `ran_out` turn, with a give-up that holds what it has so far and lists the refused calls. See [Its sessions](#its-sessions).
- The token cap counts the context in use of the turn's own session, as its harness reports it, the brief, the digest and the prompt included. That session starts with the turn, so an investigation late in a long run has the whole cap.
- When the harness reports its window, the cap is at most 3/4 of it, since a harness compacts near the end of its window. A harness that reports no context size, as grok, has only the time cap.
- Once the context reaches 3/4 of the cap, every tool but `respond`, `give_up`, `propose.answer`, `propose.value`, `propose.fix_step`, `request_access` and `notes.write` answers that the budget is nearly spent and asks for a response, for the rest of the turn.
- A turn that already responded keeps its response, whatever cap it passes after.

## Its sessions

The operator keeps no long session. Each of its sessions is short and read-only, with its own tool server, and starts from what the run folder holds, so its context never grows with the run.

| Lane | Takes | Sessions at once | Order |
| ---- | ----- | ---------------- | ----- |
| Questions | A person's questions | 1 | Oldest first |
| Investigations | Failures' investigations, and proposals for agents' questions | 2 | Newest first |
| Notes | Stuck checks, then notes | 2 | Stuck checks first, then oldest |

- The investigations lane's digest lists the investigations that ended before a session started, and asks for one response when the causes match. Two investigations that run at once cannot see each other, so the rule holds only for failures that do not arrive together: failures that arrive together each get a response of their own, also with the same cause.
- A lane starts its sessions with its first turn, so a run with no failure never starts an investigation's session.
- The first prompt of a session holds the brief, then a digest looprail writes with no model call, then the turn's own prompt; later prompts hold only the turn's. The digest holds the run's title, the steps and their status, the most recent notes, the result of each earlier investigation for an investigation or an answer, and the open questions, each cut, and says the older notes are in `operator/notes.md`.
- An investigation and a person's question each get a new session. A notes session takes up to 8 turns, and is replaced sooner once its context passes half of the model's window, for a harness that reports the window.
- The "run started" turn, which sets the title unless a person's stands, goes first in the notes lane; other lanes may start before it ends.
- A call the operator's session may not make, a write, a command or a tool outside its tool server, costs the agent that call only. The agent sees it fail and goes on, and a turn that asks for up to 5 of them still finishes its note, answer or investigation, and is not recorded as failed. Each refused call is a line of the turn's transcript, and an investigation lists them in "the access it did not have". A turn that asks for a sixth ends at once, as a give-up that holds what it has so far and lists the refused calls, with no session close and no second try.
- A turn that ends on a harness error closes its session, and a new session takes it once more. A turn that fails twice is recorded as failed in its `turn.json`, and the operator goes on; an investigation's failure question then stands as it does with no operator.
- A session that fails to start is tried again after a short wait, which grows with each failed try in a row.
- The operator fails for the run, with `operator.failed`, only when a new session fails to start three times in a row.
- A session whose harness compacts its conversation goes on through it. The compaction shows as a `looprail` line of the turn it happened in, or of the session's next turn when it happened between turns. [When a harness compacts](agent-setup.md#when-a-harness-compacts) has each harness's settings.
- Each session it replaces is an `operator` event of kind `replaced`, which says why: its turn count, its context size or the error.
- When the run ends, its stuck checks are dropped. With no other turn queued, the final note is written and the operator stops. With turns queued, a person is asked, as [When the run ends with turns queued](#when-the-run-ends-with-turns-queued) says.
- Two notes sessions may write notes out of step order. Each note names its step, and the status shows it on its step's line.
- No session forks, loads or resumes an ACP session, so every harness behaves the same.

### When the run ends with turns queued

A run that ends on its own while the operator still has turns queued asks a person once whether to finish them. The run's exit code, outputs, checkpoint and `state.json` are written first, so only the runner's exit waits for the answer.

| Answer | What happens |
| ------ | ------------ |
| `finish` | Every queued turn runs and is recorded, then the final note, which names no dropped step, and the operator stops. A turn can still be stopped, and a kill closes the run at once. |
| `close` | The final note goes first in the notes lane, beside one turn of the notes still waiting. The operator stops once they are written or one note turn later. Later notes, and an investigation or a question still queued then, are dropped. The final note's prompt names the dropped notes' steps. |

- The question says how many turns wait and of which kind, such as "15 turns queued: 14 notes and 1 investigation". While it is open, no queued turn starts, and the turns running finish.
- No answer in 30 seconds, an answer that is not `finish`, and no front end to ask, as `run --std` with its stdin closed, all close.
- A run with an empty queue, and a run killed or cancelled, asks nothing. A killed or cancelled run gets no final note.
- The question and its answer are `operator` events of kinds `queued` and `queue_answer`. The answer's text says `finish` or `close` and who gave it: a person, the timeout, or no front end.

## What it can read and write

It gets every tool below, and a file cannot narrow the list. Every result is at most 64 KB of JSON; a list stops early and says how to get the rest. `read` tools read the run or the working folder, `own` tools write only inside `operator/`, and `propose` tools attach something to the run for a person to see.

| Tool | Kind | Returns |
| ---- | ---- | ------- |
| `run.status`, `run.events`, `run.question`, `run.capacity`, `run.inputs`, `run.outputs`, `run.file`, `run.brief` | read | The run's state and steps, its events, the open question, slots in use, inputs as recorded, a step's outputs, the file as loaded, a step's brief. |
| `log.read`, `log.search`, `log.summary`, `log.fix` | read | Log lines by range (at most 500 a call), matching lines, the failure summary, a fix step's log. |
| `repo.list`, `repo.read` | read | Files under a path; a file's lines by range. Of the working folder, or of a worktree given as `worktree`. |
| `repo.git_status`, `repo.git_log`, `repo.git_diff` | read | Only when the working folder is a git repo; absent otherwise, and the brief says so. Of the working folder, or of a worktree given as `worktree`. Nothing that changes the repo. |
| `session.transcript` | read | What a step's agent said and did, from the harness's transcript. |
| `notes.read`, `notes.write`, `notes.title` | own | The notes so far; append a note for a step; set the [run's title](#the-runs-title), unless a person's stands. |
| `script.write`, `script.run`, `script.list` | own | Validate and save a script to `operator/scripts/<name>.star`; run it with a JSON input; list scripts and their past runs. |
| `propose.answer` | propose | Marks one of the question's choices as recommended, with feedback text and evidence. |
| `propose.value` | propose | In a proposal turn: the answer to an agent's question, a value in its kind, with a note and evidence. A value that does not fit the question is the tool's error. Ends the turn. |
| `propose.fix_step` | propose | Writes `operator/proposals/<n>.toml` and adds the `fix` choice. |
| `propose.loop_change` | propose | In a reflection only: a diff and its reason. |
| `request_access` | propose | One line in the response's "access I did not have". The section always appears, "none" when empty. |
| `give_up` | propose | Ends an investigation, or a proposal turn, as "no answer": what it looked at, ruled out, and what would help. Not counted as resolved. |
| `respond` | propose | Ends an investigation or answer with the fixed sections. |

- It has no shell, and nothing it can call changes the repo.
- The repo and git tools read a worktree of the working folder's git repository when given `worktree`, by its path as `git worktree list` gives it or by one relative to the working folder. Only a worktree git lists is read, so a step that ran in one is read there. A path that leaves it is refused, as in the working folder.
- It writes only inside `operator/`: its notes, the run's title, scripts, proposals, answers and reflection.
- `{{ env.<NAME> }}` values are hidden from everything a run writes, so from everything the operator reads, and from its responses, notes, title, proposals, answers, reflection, scripts and their runs, and the harness's `harness.log`, which is hidden line by line.

### Its sandbox

For analysis of what it collected, the operator writes Starlark scripts and runs them in a [sandbox](glossary.md#sandbox). No modules are registered: a script sees only the language's built-ins, and the data arrives as the one argument of `main(input)`, so it can reach no file, network or clock.

- `script.write` validates a script first and returns its problems with line and column.
- `script.run` runs it in looprail's process within 2 seconds, 10 million steps, 1 MiB of output and 64 KiB of prints, and records the input and result next to the script. Its answer holds at most 32 KB of the value and 16 KB of the prints, and says how many printed lines it left out.

### What it records

Everything the operator does is an `operator` record in the run's log: it started, replaced a session (with why), wrote a note, ended an investigation (with tokens, time and verdict), ran a script, proposed a fix or an answer to an agent's question, gave up, reflected or failed. [The `operator` event](../reference/protocol/events/operator.md) lists them. Its transcripts are under `operator/turns/<n>/`, and every front marks text the operator wrote.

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
- To compare, run the same looprail with the operator off, with `enabled = false`, and on, then compare each run's `to_moving_seconds`.
- A `give_up` or `stopped` verdict is not a resolved failure, and `matched` says how often a person took the operator's advice.

```sh
cat <run folder>/logs/*/looprail/*.jsonl \
  | jq -s '[.[] | select(.kind == "resolution") | {step, answer: .data.answer, seconds: .data.to_moving_seconds, matched: .data.matched}]'
```
