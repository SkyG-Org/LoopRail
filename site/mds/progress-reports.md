# Progress reports

This page covers the progress report the [operator](operator.md#what-the-operator-is) writes for the [Gen view](simple-page.md#the-gen-view) of the web page: how to turn it on, its format, its limits, how it is checked and when the operator writes one. The operator's other turns are in [The operator](operator.md#what-it-does-on-each-event).

## Turning it on

The Gen view is a preview behind the [feature flag](configuration.md#feature-flags) `features.gen`, which is off by default. Turn it on with `looprail config set features.gen true`, or for one shell with `LOOPRAIL_FEATURE_GEN=on`.

- Off, a run's operator takes no report turn, so no model spend goes to one, and the pages offer Simple and Expert alone. Its other turns are the same.
- A run reads the flag and the [`gen.*` settings](configuration.md#every-setting) once, as it starts: `run`, `runs resume`, or `looprail mcp` from its own config file and environment, read again for each run. Changing them later changes nothing in a run that is going.
- The page reads the flag and `gen.batch_seconds` of the process that serves it, `run --web` or `runs status --web`. Off, a run that recorded reports shows no Gen entry, and its `report` events stay in the run folder. On, a run that wrote no report shows the Gen view with every visual drawn.

## What a report is

The page draws the run by itself, live: what runs now, every step, item and round, each status, count and clock, and what comes next. A report is the caption on those pictures: what matters, why, where to look, and a few stickers on parts of the run.

```json
{"v": 1,
 "title": "Converting the archive; old exports trip on mixed dates",
 "why":   "The two that stopped share one cause, so one fix should free both.",
 "lens":  "flow",
 "focus": "files",
 "names": [{"ref": "files", "label": "each yearly export"}],
 "marks": [{"ref": "request:q1", "tag": "do", "why": "answer first; later files have it too"},
           {"ref": "files[8]", "tag": "cause", "why": "mixed date formats"}]}
```

| Key | The operator sets | The page does with it |
| --- | --- | --- |
| `title` | At most 70 characters: the state of play as an outcome, never the looprail's name or the run's title. | The hero's headline. With no report, the run's own title. |
| `why` | One sentence, at most 200 characters, only for what no picture shows. | One line under the headline, with "operator · n min ago". |
| `lens` | `flow`, `items`, `time` or `attention`. | Which visual leads. The tabs let a person pick another; the operator's pick is tagged. |
| `focus` | One ref. | What the lens opens on, while nothing in it asks or failed. |
| `names` | At most 6 of `{ref, label}`, a label at most 28 characters. | The label beside the step's own name, on every visual that draws it. |
| `marks` | At most 5 of `{ref, tag, why}`: `tag` is `do`, `risk`, `cause`, `watch` or `slow`, `why` at most 60 characters. | A sticker on whatever draws that ref. One whose part changed state since the report fades and reads "as of the report". |

- Every key but `v` and `title` is optional: `{"v": 1, "title": "..."}` is a good report of a quiet run.
- The operator never types a status, a count, a time or an estimate, and never says which step runs now: the page owns every live value.
- A mark on a part no visual draws is listed under the lens, with that part's live state.
- A later report replaces the earlier one whole: nothing of the last report is drawn but what the new one says again.
- The operator reads no earlier run, keeps nothing per looprail file, and its instructions hold no example from a real looprail. Its nouns come from `run.outline`.
- Every report is an `operator` event of kind `report`, kept in `operator/reports.jsonl`, so a page opened late, a replay and `runs status --web` read it. The terminal and MCP do not draw it.

## A body

`body` stays valid, so reports recorded before this format still draw, under the visuals. The operator's instructions teach two components of it: `steps` with `phases`, whose labels the rail map draws over the run's own steps, and `facts`, whose `show: "tiles"` draws at most 4 values as tiles beside the run's totals. A body holds at most 3 components.

| `el` | Fields |
| ---- | ------ |
| `text` | `md`, at most 200 characters. |
| `section` | `label`; `icon`; `ref` or `refs`; `note`, at most 100 characters; `fold`; `body`. |
| `steps` | `of`: `""`, a looprail step or one item of one; `phases`: at most 8 of `{label, refs, icon}`. |
| `items` | `ref`: a step with `for_each`; `label`; `phases`; `show`: `rows` or `bar`. |
| `rounds` | `ref`: a step with an `on_fail`; `label`. |
| `callout` | `kind`: `needs-you`, `blocked`, `risk` or `info`; `md`, at most 160 characters; `ref`. |
| `facts` | `rows`: `{label, ref}`, each `input:<name>`, `output:<name>`, `output:<step>/<name>`, `state:<key>` or a step; `show`: `rows` or `tiles`. |

- A reference is a step's name, `outer/inner` for a step of a looprail step's run, `step[2]` for an item, `step@2` for a round, `request:<id>`, `input:<name>`, `output:<name>`, `output:<step>/<name>` for one step's output while the run goes, or `state:<key>`, as `run.outline` writes it.
- A web address shows only as a fact's value, from the run's own inputs, outputs or state.

## How it is checked

`report.post` checks a report against the run with the same code the page draws it with. A turn has 3 tries.

- A refusal counts as a try, and so does a report that fails its check, such as one over 16 KB, of another version or unreadable. Its answer says "try N of 3 failed: nothing was saved".
- The tries are counted from the turn's journal, so the count survives a restart of the tool server.
- On the first and second try it refuses a report with a text over its limit, or a title that opens with the looprail's name or the run's title, and saves nothing. Its answer names each cut, as "why: 262 characters, 62 over".
- The third try is never refused over a limit: each text is cut at its last sentence end inside its limit, a title loses the name, and the report is saved.
- It drops, with a line each: a mark, a name or a focus whose ref is no step, item, round or request of the run, a sixth mark, a seventh name, an unknown lens, and a focus that does not fit the lens, which the page then picks. An unknown tag becomes `watch`.
- The title, `why`, labels and marks go through the count-and-status and web-address checks: a web address is dropped, and a count or a status warned of.
- It warns, naming the words it matched, of: more than one sentence in `why`; 3 or more step names of one looprail in `why`; narration, as "then", "after that", "follows" or "once … has"; and a `why` or a mark that repeats the title or its step's description.
- It also warns of more than 2 ids, as `#123` or a long hex, with no gloss in brackets, of over 50 words in all, and of a report equal to the last one.
- A report holds at most 16 KB. One of more bytes, or of another version, fails its check on any try, the third included, and saves nothing. The drops and warnings of a body are as before: an unknown component or field, a phase of no step, an inventory of a looprail's steps.

## When the operator writes one

A report turn is its own kind of turn, in the notes lane, beside the status turn. A report may be a new picture each time: another lens, focus, names and stickers, to show what matters most now.

- The first is due one minute into the run. After it, one is due after 5 updates or 5 minutes since the last report turn started, whichever comes first: `gen.report_after_updates` and `gen.report_every_minutes`, `0` turning that trigger off. An update is a step, nested ones included, that passed, failed, was retried or was sent back, or a request that opened or closed.
- Turns start at least 1 minute apart. At most one waits: what becomes due while one waits or runs is carried by the one that waits, or the next, and its prompt names every update since the last report.
- A run has at most 24 report turns, `gen.max_reports`, plus one as it ends. A turn that ends with the one word `unchanged` posts nothing and counts, and the page keeps the last report with its age.
- A report redraws the page when its `lens` or `focus` differs from the last one's. A redraw is allowed once 3 minutes passed since the last report that redrew, the first included: `gen.redraw_every_minutes`, `0` for no limit. A new title, `why`, names or stickers on the same lens and focus are free.
- `report.post` holds the rule: a report that redraws too soon is saved with the last report's lens and focus and its own words, and the answer says the redraw was held and for how long. It costs no extra try. The turn's prompt says whether it may redraw.
- The prompt carries the last report, for reference only, and the notes added since, as the operator's evidence, at most 8 KB of the newest. The end's prompt asks for the outcome as the title, and one sentence on what a person should check or do next.
- A report turn still queued as the run ends is dropped for the end's, and one running is ended. The end's report runs after the final note, with a wait of its own.
- A report turn has a cap of its own, 2 minutes and 100,000 tokens, apart from `[operator.budget]`.

## Its tools

| Tool | Kind | Gives |
| ---- | ---- | ----- |
| `run.outline` | read | This run as a tree: each step's ref, kind, state, rounds, send-backs and description, item counts and labels, each nested looprail's name and description, and the inputs, outputs and state keys. What passed or has not started is folded, and `open` lists a folded part whole. |
| `report.post` | own | Posts the caption of the Gen view, replacing the earlier report. It refuses a report over a limit and says what to cut; that, or a report that fails its check, counts as a try. It answers with what it dropped, warns of and held. |

Folded, the outline of the deepest recorded run stays under 32 KB, about a ninth of a report turn's tokens. With `all`, which folds nothing, it can pass the 64 KB a tool result holds and be cut.
