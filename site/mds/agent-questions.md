# Agent questions

This page covers the tool `ask_human`, with which an agent step puts an [agent question](glossary.md#agent-question) to a person in the middle of its turn: who gets it, what it takes and returns, its attachments, and what its wait means for the run. To answer one, follow [Watch and answer a run](../docs/#watch); how each front end shows it is in [Running a looprail](running.md).

## Who gets it

Every [`agent`](../../docs/LRPS/kinds/agent.md) and [`agent-gate`](../../docs/LRPS/kinds/agent-gate.md) step on a [harness](glossary.md#harness) gets `ask_human`. No setting turns it on or off.

- Its [MCP](glossary.md#mcp) server is called `looprail-ask` in the session. looprail serves it itself, with the hidden command `looprail ask-tools <socket>`.
- Such a step's prompt gets a note: the tool exists, and is only for an ambiguity that neither the repository nor the brief can settle, with one precise question.
- The [operator](glossary.md#operator) gets neither the tool nor the note.
- The turns looprail adds to a step's session, to summarise a failure, fix one before a retry or talk with a person about it, may see the tool, but a call during them is refused.

## What it takes

| Argument | Holds |
| -------- | ----- |
| `prompt` | The question, with what the person needs to answer it. It may not be empty. |
| `kind` | The shape of the answer, from [the kinds](#the-kinds). Unset, it is `text`. |
| `options` | The options of a `choice` or `multi_choice` question, each an `id`, with a `label` and a `description` when it helps. Ids are distinct. Other kinds take none. |
| `schema` | A `form` question's JSON Schema. Other kinds take none. |
| `default` | The answer an empty reply takes: a whole answer of the kind. A reply is empty when it holds nothing or only blank text, or, for a form, when no field is left once blank fields are left out. An empty `multi_choice` list is an answer that picks none. |
| `attachments` | Files shown with the question, each a `path` and a `label`. [Attachments](#attachments) says which are allowed. |

A call looprail refuses is a tool error and asks nobody: a kind it does not know, a missing or extra `options` or `schema`, a schema outside the form subset, a default that does not fit, or an attachment it will not show.

## The kinds

A `human` step that sets `input` asks a [typed question](glossary.md#typed-question) of these kinds, under the same rules, as [Input](../../docs/LRPS/kinds/human.md#input) says. Declining, a note beside the value and files the person gives stay an agent question's alone.

| Kind | The answer's value | A front end that reads only the question's text and choices sees |
| ---- | ------------------ | ----------------------------------------------------------------- |
| `text` | A string | The prompt |
| `confirm` | `true` or `false` | The prompt, with the choices `yes` and `no` |
| `choice` | One option's id | The prompt and the options, with the ids as its choices |
| `multi_choice` | A list of distinct option ids | The prompt and the options, to answer with ids separated by commas |
| `form` | An object the schema accepts | The prompt and the fields, to answer with a JSON object |

- A form's schema is a flat object. Each property has type `string`, `number`, `integer`, `boolean` or `array`, with `title`, `description`, `default`, `enum`, `minimum`, `maximum`, `exclusiveMinimum`, `exclusiveMaximum`, `minLength`, `maxLength`, `pattern`, `items`, `minItems`, `maxItems` and `uniqueItems` as its type allows. The top takes `required`, `title`, `description` and `additionalProperties`.
- An `array`'s `items` has type `string`, `number`, `integer` or `boolean`, with `title`, `description` and its type's keywords, a string `enum` among them. Or it has type `object`, with `properties` that are each one of those types, `required` and `additionalProperties`. Its `additionalProperties` says what its other keys hold, as JSON Schema reads it: any value when it is left out or `true`, one of those types when it is the schema of one, and none when it is `false`. An object item that allows no other key names its `properties`.
- A list typed as text, as a front end that reads only text sends it, is a JSON list or values separated by commas or new lines, each read as the items' type. A list of objects is only JSON.
- A form field left blank, or only spaces, is left out of the answer, whatever its type. A blank required field is refused as required.
- A front end refuses an answer whose value does not fit, naming the field, and the question goes on waiting. The tool's call ends only with an answer that fits, a decline or the end of the wait. A person may decline any agent question, which leaves it to the agent.

## What it returns

| Field | Holds |
| ----- | ----- |
| `status` | `answered`; `declined`, when the person left it to the agent; `cancelled`, when the question was withdrawn; or `pending`, on grok only, as [Blocking](#blocking) says |
| `value` | The answer, of the question's kind |
| `text` | What the person wrote beside the value, when it is not the value itself |
| `files` | The paths of the files the person gave, stored in the run folder |
| `guidance` | What to do when no answer came: go on with its best judgment and state the assumption it made, or fail if a guess is unsafe |

### When asking fails

When the front end that asks the question fails before an answer, a decline or a cancel, the call ends as the tool error `asking a person failed: <cause>`. It is no answer and no decline, and it carries no `guidance`. So that the agent neither guesses nor stalls, a looprail whose agent may ask should say in its brief what to do on this error, such as fail the step or name what it needed in an output a later step asks a person for.

This differs from a run with nobody left to ask, which [Blocking](#blocking) covers: there the call gets no result at all.

## Attachments

- A relative path is from the step's working directory.
- Once its symlinks are followed, each file must be a regular file inside the step's working directory or the run folder. A path with `..` that leaves both, a symlink out of them and an absolute path elsewhere are refused.
- A question shows up to 10 files, each at most 20 MiB. The question carries each file's resolved path, size and media type.
- A file the person gives with an answer, at most 20 MiB, is copied into `<run folder>/questions/<question id>/`, and the result names the copy. A file that is missing or too large is refused, and the question goes on waiting. The web page takes at most 10 files, 100 MiB in all, for one question, as [The `--web` server](web-server.md#routes) says.

## Secrets

The values of the variables the step takes as `{{ env.<NAME> }}`, and those its MCP servers are given, are replaced with `[env.<NAME>]` in every text of the question before it is asked, and in the answer the run's log records. Neither the question's event nor any log holds them.

## Blocking

The call blocks the agent's turn until the question ends. looprail sets no timeout on it.

- While it waits, the step's `waiting` says `a person's answer to question <id>`, the id the front ends answer it by.
- The question and its answer are `question` and `answer` records of the step run's log, as well as of the run's own. A step holds one open question, and each `for_each` item and each step that runs beside it one of its own. A second call while one is open is a tool error.
- The agent's call being withdrawn, as when its harness cancels it, withdraws the question. Cancelling or stopping the run ends the call as `cancelled`.
- When nobody can answer, as in a run with no front end left to ask, the call gets no result: the step fails with that error and the run stops, with no question about the failure.
- The step keeps its [slots](glossary.md#slot) under the run's [limits](glossary.md#limits) and those across runs while it waits.
- A [pause](glossary.md#pause) holds only the units that have not started, so it leaves the question open, and a person may still answer it.
- A step's `idle_limit` times only the wait for background tasks after a turn ends, so it never cuts the call short.

How long each harness lets one MCP call run is in [A tool call that waits for a person](agent-setup.md#a-tool-call-that-waits-for-a-person). claude-agent-acp lets the call run almost 28 hours, Claude Code's default `MCP_TOOL_TIMEOUT` (1e8 ms), and codex-acp a week, which looprail sets as each server's `tool_timeout_sec`. grok fails a call after 6000 seconds, which looprail cannot change, so with grok:

- A call still waiting 10 minutes before that cap gets the result `pending`, whose guidance tells the agent to end its turn with no final message.
- The question stays open. Once the person answers, the result goes to the same session as the next prompt, and the step reads its outputs from the reply to that.

## When a run is continued

A call that blocks does not survive the end of looprail's process, so a run continued after a restart starts each unfinished agent step again from its brief.

- So that nobody is asked twice, that step's prompt gets a section after the note on `ask_human`. It lists each question the step's agent asked in an earlier run of the same step, and of the same `for_each` item, that a person answered, in the order they were asked.
- Each entry holds the question's `prompt`, its kind, and the answer as the tool returned it: the value, the person's note and the stored files, or that the person declined. `prompt` is the agent's own question, without the answer instructions and options the record's `text` adds, and falls back to the record's `text` for a log written before the field existed. The section says they need not be asked again.
- looprail reads them from the `question` and `answer` records of the run's own log, over every session. A question with no answer is left out. The same holds within one session: a retry of the step, or a later loop of it, lists the questions its earlier runs had answered.
- A step with no answered question gets no section, and neither does a session without `ask_human`, such as the operator's or a failure's summary.
