## Answer a run

A run that waits for its inputs or for an answer does not move on until `provide_looprail_input` answers it. Each pending request has an `id` and a `kind`, and its `answer` holds the arguments of the call that answers it. `get_looprail_requests` gives every open request with that call. A request is one of six kinds, each answered with its own arguments:

| Kind | Asks | Answer with |
| --- | --- | --- |
| `migrate` | Whether to update the looprail files of an older spec major before the run starts. `migrate` holds each file with its diff and the places left by hand. | `action` `update` or `cancel` |
| `confirm` | To review the run's inputs, models and limits before it starts. | `confirm`, with `start` and any changes |
| `inputs` | The input form. | `inputs` |
| `question` | A step's question, or a failure's. | `text`, `action`, `values` or `files`, as below |
| `checkpoint` | Whether to continue from a checkpoint, and for the request `proceed`, from one that no longer matches. | `continue`, with the request's own `id` |

Give one kind of answer per call. An argument the open request does not take is refused, naming the request's kind. Leave `id` out only when one open request takes the answer; the request `proceed` is answered only by its id.

The answer is a reply, which the run takes from any front end, so another session, the terminal UI or the page may answer the same request. The first answer wins: a later one is refused, saying the request closed.

The offer to update the files, of kind `migrate`, comes only for a run a person starts in the terminal UI or the page. `update` writes the files and goes on, and `cancel` ends the run before any step. It answers the waiting run; `migrate_looprail` is the tool that rewrites files on disk, with no run:

```json
{"run_id": "release-3f9a01c2", "id": "migrate", "action": "update"}
```

The confirmation, of kind `confirm`, also comes only for a run a person starts there. `start` true starts the run and false cancels it. `inputs`, `models`, `limits` and `kinds` change what it showed, and what they leave out keeps it:

```json
{"run_id": "release-3f9a01c2", "id": "confirm", "confirm": {"start": true, "inputs": {"version": "1.4.1"}}}
```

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

A checkpoint, of kind `checkpoint`, is answered with `continue` and its own `id`, `checkpoint` or `proceed`:

```json
{"run_id": "release-3f9a01c2", "id": "checkpoint", "continue": true}
```

To the checkpoint question, true continues from the checkpoint and false starts from the first step. The mismatch is the request `proceed`, answered only by its id, so a late or repeated answer to the checkpoint question never approves it: true continues from a checkpoint that no longer matches, and false ends the run.

## Control a run

A live run takes controls once its steps start, as its status's `controls` says. `control_looprail_run` pauses it, which lets the steps at work finish and starts no other, resumes it, or kills it at once, and answers with its status after it. Every front end on the run shows it paused, and a control the run refuses, such as a pause of a paused run, is an error that says why:

```json
{"run_id": "release-3f9a01c2", "control": "pause"}
```

`set_looprail_title` gives the run a person's title, which the status, the terminal UI and the page show. The operator sets none while it stands, and an empty title gives the operator's back:

```json
{"run_id": "release-3f9a01c2", "title": "Ship 1.4"}
```

`stop_operator_turn` stops one of the operator's turns, queued or running, by the id `get_looprail_operator` gives it:

```json
{"run_id": "release-3f9a01c2", "turn": "t4"}
```

## Ask the operator

A looprail with an `[operator]` table has an operator beside its run. When the user asks what is going on, `ask_operator` puts their question to it, on a running run or an ended one, and answers with what it says. While the run goes, the question joins the operator's queue, and it answers in its live session. The answer is also written to `operator/answers/<n>.md` in the run folder:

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

`cancel_looprail` stops a run and keeps its checkpoint. A run that takes controls is killed as `control_looprail_run` kills it, so it settles its steps and writes its own done event. Any other run, or one that refuses the kill, has its process and everything it started interrupted. The answer is the run's status, then a line that says which it did.

```json
{"run_id": "release-3f9a01c2"}
```

`resume_looprail` lets a paused run go on, as `control_looprail_run` resumes it. It continues a cancelled, failed or interrupted run from its checkpoint, in the same run folder, with the inputs the checkpoint recorded. The answer says which it did. What the checkpoint marks finished does not run again; a step in flight runs again. A resume is refused when the looprail file, a file it runs, a brief or the inputs changed since the checkpoint was saved: start a new run then.

When the server starts, it looks in the runs folder and reports every run that left a checkpoint. A run that stopped before it finished is reported as interrupted, and one that ended as failed, for example when the harness that started an earlier server exited and the server stopped its runs. They are never started again on their own, and `resume_looprail` continues them.

When the client closes the server, every run it owns is cancelled the same way, and keeps its checkpoint.

## Capacity

Runs are not capped by count, so a start or resume is never refused for how many runs are active. Instead every step takes a slot of its kind, shared by every run in your home, whichever server or terminal started it. At most 30 agent steps (`agent` and `agent-gate`), 10 shell steps per CPU (`shell` and `shell-gate`), 4 `script` steps per CPU, 50 `mcp` steps and 50 API calls (`api` and `decision-model`) run at once.

A step whose kind is full waits for a free slot, and the run says so in its output. The server passes its `--kind-limit kind=N` flags on to its runs.

A looprail's `[limits.<key>] max_parallel` caps how many of its own units hold that key at once, such as `shell` or `agent.claude-agent-acp`. It caps each run on its own, not the server. `get_looprail_capacity` shows both: per kind the steps running in your home against its limit, and per limit key the slots in use and waiting summed over the runs, each run's share and its own `max`.
