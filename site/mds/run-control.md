# Run control

This page covers what you do with a run while it goes: answering a failure, answering from another terminal, running with nobody to ask, changing a step for one run, the limits shared across runs and what looprail does around an agent step.

## Answering a failure

When a step fails and neither [`on_fail`](glossary.md#on_fail) nor `failover = "agent"` handles it, the run asks a person, the default [failover](glossary.md#failover). The rules are in [Failure](../../docs/LRPS/failure.md). This section is how each front end shows the question and takes the answer.

- The question appears as `question` on `--std`, as a row of the page's failure bar and its failure modal, in the terminal UI's box, and in `get_looprail_status`.
- Every answer, from any front end, is a reply the runner takes. A failure one front end answers closes on every other that is attached.
- It holds the error, the end of a failed command's output, the path of the failed step run's log folder (see [the logs](run-folder.md#the-logs)), a `summary` and your choices.
- A failed looprail step's question also says that a stop keeps the checkpoint of the looprail it runs, and that `--continue` or `runs resume` resumes that looprail where it stopped.

| Answer     | Send                                                    | In the terminal or on the page |
| ---------- | ------------------------------------------------------- | ------------------------------ |
| `retry`    | `{"action": "retry", "text": "<feedback>"}`             | Retry `<step>`, or R on the page. It sends no text. |
| `skip`     | `{"action": "skip"}`                                    | Skip, or S on the page.        |
| `stop`     | `{"action": "stop"}`, or the plain text `stop`          | Stop the run. The controls, the Stop… of either page, which asks first in the same modal, and the terminal UI's `K`, and Ctrl-C stop it too. |
| `feedback` | `{"action": "feedback", "text": "<what to tell it>"}`   | Feedback…, then the text, or B on the page. |
| `ask`      | `{"action": "ask", "text": "<question>"}`               | Ask the agent…, then the text, or A on the page. |
| `fix`      | `{"action": "fix"}`, with `"text"` to run an edited command or brief | Only when the [operator](glossary.md#operator) proposed a fix step. [The operator](operator.md#running-a-fix) says how each front end offers it. |

- On the page (`--web`), each open failure is a row of the failure bar at the top: its step, its error on one line, the operator's state and Open. A failure the page has not seen opens the failure modal on its own when no other modal is open, and otherwise waits in the bar for a person to open it. Answer later closes it, and the failure stays in the bar.
- The modal shows the whole error and tabs for the output, with numbered lines and the failing ones marked, the session error, the agent's last reply and the explanation, with the log's path under them. With an operator, its column sits beside them on a desktop and above them on a phone.
- Its decision bar stays in view at the bottom. The operator's recommended choice comes first, marked ★. Feedback… and Ask the agent… open a text box above the bar, which refuses to send nothing, and Ctrl+Enter sends it.
- The keys R, S, F, B and A press Retry, Skip, Run fix, Feedback and Ask when no text box has focus. Esc closes the text box, else the modal.
- With several failures open, the modal has a tab for each. Answering one failure moves on, through the page's one queue, to the next open request in arrival order, whatever its kind, and closes the modal when none waits. Another failure shows in the failure modal, and a question, a checkpoint and the rest in the request modal.
- The terminal UI's box shows the same tabs, which ← and → switch and PgUp and PgDn scroll, the operator's work, which `x` stops, and the same choices as a list, the recommended one first, marked ★. Feedback… and Ask the agent… open a line that Enter sends. Esc answers later, and the run keeps waiting.
- The page's buttons each post `{"reply": "answer", "id", "action"}` to `reply`, which goes to the run as its answer. The Simple page, `runs status --web` included, offers the same modal and decision bar, from its "needs you" row and the Steps panel, and a failure one page answers closes on every other.
- With an operator, the question is sent again once it investigated, with its response attached. [The operator](operator.md#a-failure-from-question-to-fix-to-retry) covers what the response holds and what `fix` does.
- The agent's answer to an `ask` comes back in the next question's `reply`.
- If a fix, an ask or a feedback fails or times out, `session_error` says so and you are asked again. The step does not run again.
- A fix's prompt and reply go in `fix-<n>/`, and an upstream agent's summary prompt and reply in `summary-<n>/`, in the failed step's folder. An ask's or a feedback's go in `ask-<n>/` or `feedback-<n>/`, in the folder of the agent step whose session answers, or of its item, `items/<i>/`, when the session is the item's.

## Answering from another terminal

[`looprail runs answer`](../../docs/reference/cli/runs-answer.md) answers a question the run waits on, from another terminal, with no [MCP](glossary.md#mcp) server. It works for any run a [runner](glossary.md#runner) runs, whatever front end started it, `run --std` included, or whether one is attached, and needs nothing on that front end's stdin. [Watch and answer a run](../docs/#watch) shows how to find the open questions with [`runs status`](../../docs/reference/cli/runs-status.md) and answer them.

- A step's agent's question in `runs status` also shows its kind, options, default, attachments by path, size and type, and the command that gives the operator's proposal, which only a person decides to send. A human step's [typed question](glossary.md#typed-question) (one with `input`) shows its kind, its options with their group and selected marks, its default and the answer command.
- `runs status --watch` shows both the same way at a terminal. Away from a terminal it prints a line for each typed question with its kind and the `runs answer` command, then a line of its options for those with no group and one for each group, in the order each first appears, with each selected option marked `[selected]`.
- The open questions include those of steps inside the run's looprail steps, at any depth. Such a question's step and id carry the path of the looprail steps it runs under, as the terminal UI shows them: step `code[0]/implement/unblocked`, id `code[0]/implement/1-1`.
- Each `--file` is copied into `questions/<id>/` in the run folder, and the agent gets its path. Only a step's agent's or a human step's typed question takes `--value` (a boolean, an option id, a JSON list of ids or a JSON object), and only an agent's takes `--file`. A human step's typed question refuses `--file`, `--text` beside a value, and decline; `--text stop` alone still ends the run.
- With more than one open question and no `--id`, `runs answer` lists them and exits 1.
- The runner takes the answer in `replies.jsonl`, as an `answer` reply with an id of its own. `runs answer` then follows `events.jsonl` for the `closed` event or the `error` that names that id, and waits up to 30 seconds until the run records it. The question closes on every front end that is attached.
- A live run with no `events.jsonl`, one an older looprail runs in its own process, takes no answer from another process. `runs answer` says it has to be answered where it was started, and exits 1.
- With no process holding `run.lock`, there is nothing to take it, and the answer is refused.
- Once the run's exit code is recorded, only the operator's [question of its queued turns](operator.md#when-the-run-ends-with-turns-queued) is answered, while its runner still runs. When nothing was answered, the message says why.

## Signalling a wait step

No answer ends a [`wait` step](../../docs/LRPS/kinds/wait.md) on `until.signal`: a signal from outside the run does. A signal names the step, or `<step>[<index>]` for an item of a `for_each` step. It is a release, which passes the step, or a failure, which fails it with the signal's one line of text as its reason. Five front ends send one, and each says what became of it:

- [`looprail runs signal`](../../docs/reference/cli/runs-signal.md), for a script or another terminal: `looprail runs signal <run> <step> [release | fail] [message]`. `--json` prints the outcome as one object. Exit 0 means the signal was taken or kept, 1 that it was refused, and 3 that it came before the step waits.
- The `signal` reply of `--std`, answered by a `signal` event when it is taken or kept, a `not waiting` error when it came early, and a `refused` error otherwise.
- The MCP tool `signal_looprail`, whose answer is an error when the signal is refused.
- Release… and Fail… on both pages of `run --web` and `runs status --web`, in the details of a step that takes a signal now, and on no other wait. Each asks first, Fail with an optional one-line message, and the page then says what became of the signal.
- `R` to release and `F` to fail in the terminal UI, on the step or item selected in Steps when it takes a signal now, and on no other wait. Each asks first, the failure with an optional one-line message, and the step's detail then says what became of the signal.

What becomes of a signal:

- **Taken.** The waiting step takes the first signal, which settles it. A second one is refused, as the step has settled.
- **Early.** A signal sent before the step waits for it, during its `retry_delay`, or before the run starts its steps is not kept. A sender that may be early sends it again until it is taken. The help of `runs signal` shows how: `until looprail runs signal "$run" ci; rc=$?; [ $rc -ne 3 ]; do sleep 10; done; exit $rc`. The loop ends with the status of the last try: 0 once the signal is taken, and 1 when it is refused for good.
- **Kept.** With no process holding `run.lock`, `runs signal` writes the signal to `signals/` in the run folder, for a step that was waiting when the run stopped. It says the signal is kept and not yet applied, or that it replaced one kept before. The run applies the last one kept when it resumes. `runs status --json` lists those steps in `signals`, each with the signal it keeps, and so does the last `run` event of `--std`: the run writes it as it stops, and a signal kept later appends that event to `events.jsonl` again with the signal under `kept`.
- **Kept, unseen.** When that append fails, the signal is still kept, and `runs signal` and `signal_looprail` say that `--std` does not show it, and why, in `reason`.
- **Refused.** Anything else is refused with why, and changes nothing: a step that does not wait on a signal, a for_each step named without an item, or a run that ended.

The runner takes the signal in `replies.jsonl`, as a `signal` reply with an id of its own, and `runs signal` waits up to 30 seconds for the event that names that id. A live run with no `events.jsonl`, one an older looprail runs in its own process, takes no signal from another process, and `runs signal` exits 1.

## Running unattended

`--unattended`, to `run` or `runs resume`, is for a run nobody watches, such as one in CI or cron, in any mode. The run asks nobody, and stops wherever it would wait for a person. [Pick how to run it](../docs/#modes) sets it apart from `--std`.

- A failed step with no `on_fail` to go to, which would ask a person, stops the run with its failure. A `human` step stops it, and an agent's `ask_human` question stops it at that step.
- A step with `failover = "agent"` is still handed to its agent, and the agent's tool, its description and the note in its prompt are the same as in any run.
- Each stopped step's error says it needs a person, and the run ends failed, exit 1. Its record keeps the step that asked, the question whole and the command that continues it: `looprail runs status` shows them, as [What a run folder holds](run-folder.md#what-a-run-folder-holds) says.
- Inputs it was not given, and a checkpoint with neither `--continue` nor `--fresh`, are exit 2 rather than a question, and no confirmation is shown.
- An MCP server to sign in to is exit 2 too, before any step, naming each server. Sign in from `looprail list` first, as [Signing in to MCP servers](mcp-sign-in.md#when-a-run-asks) says.
- A harness that refuses a session for want of a sign-in is exit 2 the same way, before any step, when a named agent has no row on a harness that may run. Otherwise the refused row moves the agent to its next row. Sign in with [`looprail login`](harness-sign-in.md#looprail-login) first, as [Signing in to agent harnesses](harness-sign-in.md#when-a-run-asks) says.
- The flag holds for one invocation and is not stored. A continued run asks a person unless it is given again, to `run --continue` or to `runs resume`, and the command a run prints to continue it never carries it. The MCP tools `start_looprail` and `resume_looprail` take it as `unattended`.

## Changing a step for one run

`--set` changes a step for one run without editing the file. Repeat the flag as needed.

| Form                                                                                                     | Changes                                                               |
| -------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------- |
| `--set <step> idle_limit=<limit>`                                                                        | An agent step's [`idle_limit`](../../docs/LRPS/kinds/agent.md)                  |
| `--set <step> env.NAME=value`                                                                            | One variable of the step's `env`                                      |
| `--set @<agent> model=<model>,provider=<provider>,command=<command>,llm=<index>,config.<option>=<value>` | Pins a named agent for the whole run                                  |
| `--set @<decision-model> llm=<index>`                                                                    | Pins a decision model to one of its `llm` rows for the whole run       |

Examples: `--set code idle_limit=10m`, `--set '*' idle_limit=unlimited`, `--set @coder llm=1`.

- `*` is every agent step. A step named on its own wins over `*`.
- `env.NAME` comes last in its `--set`, because the value may contain a comma. Each variable takes its own flag.
- `PATH`, `PWD` and names starting with `LOOPRAIL_` are refused.
- `model=` and `command=` on a step, on `*` or on `[operator]` fail: the named agent holds them, so set them with `--set @<agent>`.
- `llm=<index>` starts only that row of a named agent, which never switches: a usage limit or a 4xx or 5xx API error on it goes to failover.
- `--set @<name> llm=<index>` also takes a decision model's name, and then nothing else: each call goes only to that `llm` row, with no failover to the others. A decision model and a named agent never share a name.
- The operator runs on a named agent, so `--set '[operator]'` takes nothing: pin its agent with `--set @<agent>`.
- `--set @<agent> model=` takes a versioned Claude id, `claude-opus-5-5` or `opus-5-5`, on a claude-agent-acp row. See [named agents](../../docs/LRPS/agents.md).
- `looprail validate --set ...` checks the sets without running anything.
- The checkpoint does not record the `--set`s, so a continue may pass different ones, and looprail writes no `env.*` value into the run folder.
- The run folder's `state.json` keeps the run's `--set @<agent>` sets as given, so `runs ask` and `runs reflect` on the ended run use the same agents. A continue records its own, the ones it ran with, and none of the previous record's, which it did not apply: one given no `--set` records none. A secret put in a `command=` or `config.*` value is kept there too.

### Keeping a secret out of the arguments

Any user of the machine can read a process's arguments, so a token in `--set <step> env.TOKEN=...` is not private. `--set-file <path>` reads the same sets from a JSON file instead: each key is a step, `*`, `@<agent>` or `[operator]`, and each value a list of settings, each as one `--set` takes them.

```json
{ "*": ["env.RELAY_TOKEN=..."], "code": ["env.RELAY_URL=https://relay/u/a,b"] }
```

- `run`, `doctor` and `validate` all take it, and it may be repeated.
- The file's sets apply where the flag stands among the `--set`s, a later one winning.
- Write the file readable only by you, or pass a pipe such as `--set-file /dev/fd/3`. Stdin is not taken, as it may carry the looprail or the answers.
- A regular file its group or other users can read gets a warning on stderr that names it and says to run `chmod 600`, and is read all the same. A pipe or `/dev/fd/<n>` is not checked, since its mode says nothing about who reads it.
- An error names the file and the step, never the text after `env.`.

## Limits across runs

All runs in your home share a limit per step kind, whoever started them, counted in [slots](glossary.md#slot). A looprail's own [`limits` table](glossary.md#limits), or `--limit`, also cap its run. [Control how much runs at once](../docs/#parallel) sets both.

| Kinds                   | At once    |
| ----------------------- | ---------- |
| `agent`, [`agent-gate`](glossary.md#agent-gate) | 30 |
| `shell`, `shell-gate`   | 10 per CPU |
| `mcp`                   | 50         |
| `api`, `decision-model` | 50         |
| `script`                | 4 per CPU  |

- A step whose kind is full waits for a slot and says so on stderr. No run is refused for the number of runs.
- `[global_limits]` in your [config file](configuration.md) sets a kind's limit for every run. `--kind-limit kind=N`, repeatable, on `run` and `mcp`, goes over it kind by kind.
- Slots are lock files under `~/.looprail/slots/<kind>/`, so a run that dies gives its slots back.

## Agent steps during a run

How an agent step is written is in [Agents](../../docs/LRPS/agents.md). This section is what looprail does around the harness while it runs.

- A row whose model the harness does not offer fails to start, and the agent walks its remaining llm rows. When none starts, the step fails with `no llm row started`, naming the model and what the harness offers. No other model is asked for or offered in its place, as [confirming a new run](running.md#confirming-a-new-run) says.
- looprail allows every tool call the harness asks about.
- An agent that makes the same tool call, with the same arguments, and gets the same error 10 times in a row has its turn ended, and the step fails with `the agent repeated a failing call to <tool> 10 times: <error>`, as any failed agent step does. `<tool>` is the tool's own name, such as `state_set`, without its MCP server's prefix. Any other call or result starts the count again. A call whose harness sends no arguments, or empty ones, as codex does for an MCP tool, never counts as the same call.
- A call of `state_set`, `state_append` or `state_get` is counted as the state tools answer it, and not as the harness shows it, so a repeated failing one ends the turn whatever status the harness gives it.
- `state_set` reads a string as the `true`, `false` or number it holds when the entry's schema takes only those: `"true"` sets `true` and `"42"` sets `42`. A string that holds none of them, or whose value breaks the schema, is refused with the same error as before, which names the type.
- The harness gets looprail's environment, with the run's [temp folder](run-folder.md#where-the-temp-folders-go) variables merged over it, then the step's `env`, then `LOOPRAIL_CURRENT_RUN_DIR`.
- Shell steps' output goes to the run's [`output.log`](run-folder.md#what-a-run-folder-holds) and, with `--std` or `--web`, to stderr. It never goes to stdout.
- A looprail step's steps are named `<looprail step>[<item>]/<step>` on stdout. Answer such a question by that name or by its id.

### Usage limits and API errors

A usage or rate limit, or a 4xx or 5xx API error from the provider, is a `limited` turn. For a named agent with remaining llm rows, the live session closes and the next row is started, as [Agents](../../docs/LRPS/agents.md#sessions) says.

- `on_fail` does not loop, and failover waits until no row remains. A pinned row (`--set @<name> llm=<index>`) and a step with no remaining row go to failover.
- A switch, or a held session moved off a row an earlier step exhausted, sets the step event's `session` and writes a `looprail:` line to the output and the step's log. The step's `model` shows the row the session runs on.

A turn is `limited` when:

- the harness's error carries an API status from 400 to 599, whatever its message and `errorKind` say: the `status` in its data, as `{"status":500}`, or the status at the start of its message, as `API Error: 500`,
- the error has no such status and has the `errorKind` `rate_limit`, `overloaded`, `billing_error` or `account_on_hold`, or
- its last line starts like a limit notice, such as `You've hit your limit`.

The last case applies to an error with no status and no `errorKind`, and to a turn with any stop reason except `refusal`, `end_turn` included. claude-agent-acp sends a 529 or a 500 with the kind `server_error`, so the status in its message is what counts. An error with no API status, such as a harness crash, a broken pipe or one that only mentions a 429, a quota or a rate limit further in its message, is still a crash.

### Background tasks

What a step does while a background task runs is in [`agent` steps](../../docs/LRPS/kinds/agent.md#background-tasks). On the wire:

- looprail declares the AIR `asyncTasks` capability, as `_meta.jetbrains.air` in the client capabilities. A harness that advertises it back, as claude-agent-acp does, reports what it runs in the background.
- While the step waits, the step event's `waiting` says why.
- The step's `idle_limit` is 1h by default, and may be `unlimited`.
- looprail does not declare `backgroundSubagents`. So a background subagent still holds `session/prompt` open until it settles.

### A step that was running

A run whose process died, or that a person cancelled, continues with `runs resume` or `run --continue`. A step that was running then runs again from its start, in the same loop and retry.

- A shell step skips the commands that exited 0, and runs the rest again from the one that was running.
- A `step` [lifetime](glossary.md#lifetime) agent starts a new session, with the step's prompt as it was.
- The run folder's `sessions.json` keeps the ACP session id of each `run` and `item` agent's session as it opens. On resume, the first step of such an agent loads that session with `session/load`, so the agent keeps its conversation. It does so only when the harness advertises `loadSession`, as claude-agent-acp does.
- The step's output and log then say `the <agent> session <id> continues from before the run stopped`.
- A `run` or `item` agent's step that was running is told, after its prompt, that it was interrupted, when, and that its working directory may hold part of the first attempt.
- A session that cannot be loaded is replaced by a new one. That happens when the harness does not offer `session/load` or no longer has the session, or when its llm row or cwd changed. It also happens when its llm row hit a usage limit or an API error earlier in this run, when the run folder's record of it names another agent, or when the run folder kept no id of a `run` agent's session.
- The step's `session` then says why, as `a new <agent> session: its session from before the run stopped could not be continued (<why>)`. It shows in the events and under the step in `runs status`. The agent's prompt says it has no context from the steps before.

### Limiting agents from outside

Two variables in looprail's own environment limit agent steps. A step's `env` can't set them. A program that starts runs can.

| Variable | Holds |
| -------- | ----- |
| `LOOPRAIL_MODELS` | A comma-separated list of the only models agent steps may use. Unset, every model is allowed. |
| `LOOPRAIL_MCP_SERVERS` | A JSON array of stdio MCP servers every agent session gets, each `{"name", "command", "args", "env"}`. |

- A step on a model that is not listed fails before its harness starts. A step that names no model gets the first on the list.
- A model a person picks must be on the list too. On a claude-agent-acp row, the list is checked against the versioned id as written, not the alias the session selects.
- A server's `env` names variables of looprail's environment to pass on, so their values stay out of the array.
