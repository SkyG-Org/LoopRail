# Progress reports

This page covers the progress report the [operator](operator.md#what-the-operator-is) writes for the [Gen view](simple-page.md#the-gen-view) of the web page: its format, its limits, how it is checked and when the operator writes one. The operator's other turns are in [The operator](operator.md#what-it-does-on-each-event).

## What a report is

A report says what the run is doing, in the operator's own words, for a person who has not watched it. The operator chooses the words and how the steps group. The page draws every status, count, clock and icon from the run, live.

- The operator reads no earlier run to decide how to report, keeps nothing per looprail file, and its instructions hold no example from a real looprail. Its nouns come from `run.outline`: the looprail's own names and descriptions.
- A report is JSON, `{"v": 1, "title": "...", "body": [...]}`, posted with `report.post` and kept in `operator/reports.jsonl`. A later report replaces an earlier one on the page.
- The title is at most 120 characters. An empty body is valid: the page then draws the whole run by rule under the title.
- Every report is an `operator` event of kind `report`, carrying the report, so a page opened late, a replay and `runs status --web` read it from the run's events. The terminal and MCP do not draw it.

## Its components

| `el` | The operator sets | The page adds, live |
| ---- | ----------------- | ------------------- |
| `text` | `md`, Markdown of at most 600 characters. Raw HTML shows as text, and a link as its words. | Nothing. |
| `section` | `label`; `icon`; `ref`, one step, item or round, or `refs`, several steps summed as one; `note`, one line of at most 160 characters; `fold`; `body`, at most 3 sections deep. | Its state, `k of n`, the time spent, the step under it live now, its links, and the latest note of its one step. |
| `steps` | `of`: `""` for the run, a looprail step, or one item of one; `phases`: at most 8 of `{label, refs, icon}`, `refs` the steps of that looprail. | Each step with its kind's icon and state, each phase's state and live step, and the steps in no phase on their own. |
| `items` | `ref`: a step with `for_each`; `label`: a pattern over `{label}`, `{n}` and `{item.<field>}`; `phases`; `show`: `rows` or `bar`. | A row per item, new ones included. Over 12, those that ask or failed, then those running, then a count of the rest. |
| `rounds` | `ref`: a step with an `on_fail`, which can send the run back; `label`: a pattern over `{n}`. | A row per round, new ones included: its state, its time and the steps that ran in it. |
| `callout` | `kind`: `needs-you`, `blocked`, `risk` or `info`; `md`, at most 300 characters; `ref`, a step or `request:<id>`. | The request's row while it is open, or the step's state, links and latest note. |
| `facts` | `rows`: `{label, ref}`, each ref `input:<name>`, `output:<name>`, `state:<key>` or a step. | The value. The operator never types one. |

- A reference is a step's name, `outer/inner` for a step of a looprail step's run, `step[2]` for an item, `step@2` for a round, `request:<id>`, `input:<name>`, `output:<name>` or `state:<key>`, as `run.outline` writes it. A step of a looprail step that runs per item, without its item, stands for that step in each item.
- A component that names a step, an item or a round links to it on the Simple page, `simple?pin=<loop path>`, and on the Expert page's Line, `expert?node=<loop path>`.
- An `icon` is a step kind's: `shell`, `agent`, `shell-gate`, `agent-gate`, `decision-model`, `human`, `api`, `mcp`, `looprail` or `wait`. A section about one step gets that step's.
- A web address shows only as a fact's value, from the run's own inputs, outputs or state.

## How it is checked

`report.post` checks a report against the run with the same code the page draws it with, and answers with what it dropped and what it warns of, so the operator can fix them and post again, at most 3 times a turn.

- A report holds at most 40 components and 16 KB. One of more bytes, or of another version, is refused whole.
- It drops an unknown component or field, `items` on a step with no `for_each` and `rounds` on a step with no `on_fail`. It drops a phase that names a step its looprail does not have, an icon outside the list, a text over its limit, and a label that holds a web address.
- A reference to a part not in the run keeps its component, drawn as plain text marked `not in this run`.
- It warns of a title or a text that states a count or a status, which goes out of date, of `steps` with no phases, which the page draws as well by itself, and of a step in two phases.

## When the operator writes one

A report turn is its own kind of turn, in the notes lane, beside the status turn.

- The first is due one minute into the run. After it, one is due once something other than a clean pass happened: a step, nested ones included, failed, was retried or was sent back, or a request opened or closed.
- Turns start at least 3 minutes apart, and what happens between is merged into the next. A run has at most 10, plus one as it ends. A report turn still queued as the run ends is dropped for the end's.
- Its prompt names what made it due, and carries the last report, which it revises, and the notes added since, newest last, at most 8 KB with the count of the older ones left out. The operator keeps the count of notes each report was written after, which the report holds as `notes`, so "since the last report" is a place in this run's `operator/notes.md`. It does not wait for note turns still queued: their notes go to the next report.
- A report turn has a cap of its own, 2 minutes and 100,000 tokens, apart from `[operator.budget]`. `report.post` stays open once the turn nears its cap, as `status.post` does. One that runs out posts nothing more, and the next revises from where it left.
