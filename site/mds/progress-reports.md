# Progress reports

This page covers the progress report the [operator](operator.md#what-the-operator-is) writes for the [Gen view](simple-page.md#the-gen-view) of the web page: how to turn it on, its format and its scene, the scene by rule, its limits, how it is checked and when the operator writes one. The operator's other turns are in [The operator](operator.md#what-it-does-on-each-event).

## Turning it on

The Gen view is a preview behind the [feature flag](configuration.md#feature-flags) `features.gen`, which is off by default. Turn it on with `looprail config set features.gen true`, or for one shell with `LOOPRAIL_FEATURE_GEN=on`.

- Off, a run's operator takes no report turn, so no model spend goes to one, and the pages offer Simple and Expert alone. Its other turns are the same.
- A run reads the flag and the [`gen.*` settings](configuration.md#every-setting) once, as it starts: `run`, `runs resume`, or `looprail mcp` from its own config file and environment, read again for each run. Changing them later changes nothing in a run that is going.
- The page reads the flag and `gen.batch_seconds` of the process that serves it, `run --web` or `runs status --web`. Off, a run that recorded reports shows no Gen entry, and its `report` events stay in the run folder. On, a run that wrote no report shows the Gen view with its scene drawn by rule.

## What a report is

A report is one picture of what the run does now, which the operator draws for this run and draws again from scratch when the work moves on: a headline, one sentence of why, a scene and a few stickers. The page puts every live value on the scene: where each piece is, its state, clock, round and count. The operator never types one.

```json
{"v": 2,
 "title": "Chapters with tables need a person",
 "why":   "Wide tables break the page layout in every language.",
 "scene": {
   "frame":  "translate",
   "lanes":  {"of": "translate", "label": "$.language"},
   "pieces": {"of": "translate/chapters", "noun": "chapter", "label": "$.short"},
   "places": [
     {"label": "Translating", "icon": "agent", "refs": ["translate/chapters/draft"]},
     {"label": "Checked by a reader", "icon": "agent-gate", "refs": ["translate/chapters/review", "translate/chapters/fix"]},
     {"label": "Setting the pages", "icon": "shell", "refs": ["translate/chapters/typeset"], "show": {"last": true}}]},
 "marks": [{"ref": "request:t7", "tag": "do", "why": "pick a layout for wide tables"}]}
```

| Key | The operator sets | The page does with it |
| --- | --- | --- |
| `title` | At most 70 characters: the state of play as an outcome, never the looprail's name or the run's title. | The headline. With no report, the run's own title. |
| `why` | One sentence, at most 200 characters, only for what no picture shows. | One line under the headline, with who drew the scene and when. |
| `scene` | The frame, lanes, pieces and places, below. | The picture. With none, the scene by rule. |
| `marks` | At most 5 of `{ref, tag, why}`: `tag` is `do`, `risk`, `cause`, `watch` or `slow`, `why` at most 60 characters. | A sticker on the place, piece or row of what asks you that draws that ref. One whose part changed state since the report fades and reads "as of the report". |

## The scene

| Key | What it is |
| --- | --- |
| `frame` | The part of the run the picture is inside: a looprail step at any depth, as `outer/inner`, or one item of one, as `outer[2]`. Left out, the whole run. |
| `pieces` | The things being worked on inside the frame: `{of, noun, label}`, `of` a step with `for_each` at or under the frame. Left out, the scene is one piece, the frame itself. |
| `lanes` | Optional: an outer `for_each` step above the pieces' step that groups them, `{of, label}`, one row per item. |
| `places` | At most 7 stages a piece moves through, each `{label, icon, refs, show}`: a label of at most 40 characters in the operator's words, an icon of a step kind, and the steps of the stage. |

- `label` in `lanes` and `pieces` is a path into the item's own value, as `$.language`; with none, the item's label.
- A place's `refs` are steps a piece moves through: steps of the pieces' looprail, or of the frame's for one piece, at any depth. A looprail step stands for every step under it. A step in no place is not drawn.
- `show` is one live fact a place draws: `{"last": true}`, the live step's last line; `{"round": true}`, the round of its loop with its `max_loops`; or `{"value": "<output or state ref>", "label": "..."}`.
- The places are drawn in the run's order, whatever order the report gives, and the loops between them come from the run's `on_fail`.
- A place's icon is the one the report gave it, else the icon of its first step's kind; a gate's is the gate icon the Expert page uses.
- A reference is a step's name, `outer/inner` for a step of a looprail step's run, `step[2]` for an item, `step@2` for a round, `request:<id>`, `output:<name>`, `output:<step>/<name>` or `state:<key>`, as `run.outline` writes it.

## The scene by rule

The page draws a scene by rule, with the same parts, in two cases only: before the operator's first scene, and while its scene is behind, when more than half of the run's live steps are off its picture. The byline says so, as "drawn by rule until the operator's first report" or "the operator's picture is behind; drawn by rule". The operator's next scene replaces it.

- The frame is the deepest part of the run that holds most of its live steps, or, on the way down to it, the `for_each` looprail step the pieces are under.
- The pieces are the deepest `for_each` step on that way, and the lanes the `for_each` step above it on that way, if any.
- The places are the pieces' steps, a stage ending at each gate and each `human` step, at most 7.
- It reads only the run's steps, their `needs`, `on_fail`, `for_each`, kinds and nested looprails.

A report recorded in the first format, `v: 1`, still draws its title, why and marks, on the scene by rule; its `lens`, `focus`, `names` and `body` are no longer drawn.

## Off the picture

A live step, one that runs, asks, waits or failed, is off the picture when it is outside the frame or in no place. The page lists it in its footer with a link, as it does a live step on the picture that has no card: a piece's fourth live step, or one in a piece past the 12 a row draws or in a folded lane. An asking or failed step is in What asks you too, so nothing live is ever hidden.

- `report.post` answers with `off_picture`, the live refs its scene does not draw.
- Each report turn's prompt says, by rule, how many live steps are off the picture and under which part of the run, and asks for a redraw from scratch around them. With none off the picture, it says the picture still shows where the run is.
- When more than half of the live steps, those that run, ask, wait or failed, are off the picture, a report turn is due at once, within the redraw limit and the one-minute floor between turns.

## How it is checked

`report.post` checks a report against the run with the same code the page draws it with. A turn has 3 tries.

- A refusal counts as a try, and so does a report that fails its check, such as one over 16 KB, of another version or unreadable. Its answer says "try N of 3 failed: nothing was saved".
- The tries are counted from the turn's journal, so the count survives a restart of the tool server.
- On the first and second try it refuses, and saves nothing, a text over its limit and a title that opens with the looprail's name or the run's title.
- It refuses a scene of 8 places or more, places that are the frame's steps one to one, or a step in two places. It refuses a frame, lanes, pieces or ref that is not in the run.
- It refuses a place's label equal to the name or description of one of the place's own steps. A step in another place, or in none, may share the label.
- It refuses a place's label, a `show` label, or the `noun` of the lanes or the pieces that states a status, a count, a time or a round. On the last try such a place is dropped, and such a `show` label or noun is left out.
- The third try is never refused: each text is cut at its last sentence end inside its limit, and a title loses the name. A label that names its own step is kept, and a step in two places is kept in the first. The places past 7 and what else breaks a rule of the scene are dropped.
- It drops, with a line each: a mark whose ref is no step, item, round or request of the run, and a sixth mark. An unknown tag becomes `watch`, and an unknown icon the step's own.
- It warns, naming the words it matched, of: no scene; more than one sentence in `why`; 3 or more step names of one looprail in `why`; and narration, as "then", "after that", "follows" or "once … has".
- It also warns of a `why` or a mark that repeats the title or its step's description, more than 2 ids with no gloss, over 50 words in all, and a report equal to the last one.

## When the operator writes one

A report turn is its own kind of turn, in the notes lane, beside the status turn. Each report may carry a whole new scene; nothing about a scene is kept between runs, and the operator reads no earlier run.

- The first is due one minute into the run. After it, one is due after 5 updates or 5 minutes since the last report turn started, whichever comes first: `gen.report_after_updates` and `gen.report_every_minutes`, `0` turning that trigger off. An update is a step, nested ones included, that passed, failed, was retried or was sent back, or a request that opened or closed.
- Turns start at least 1 minute apart. At most one waits: what becomes due while one waits or runs, off the picture too, is carried by the one that waits, or the next, and its prompt names every update since the last report.
- A run has at most 24 report turns, `gen.max_reports`, plus one as it ends. A turn that ends with the one word `unchanged` posts nothing and counts, and the page keeps the last report with its age.
- A report changes the scene once 3 minutes passed since the last report that did, the first included: `gen.redraw_every_minutes`, `0` for no limit. A report inside that time keeps the last scene and saves its own title, why and marks. A first scene after a report with none is never held.
- `report.post` holds the rule, and its answer says the redraw was held and when a redraw is allowed. It costs no extra try. The turn's prompt says whether it may redraw.
- The first turn's prompt holds the run's design. A later one carries the last report, for reference only: nothing of it carries over unless the operator writes it again. Each carries the notes added since, as the operator's evidence, at most 8 KB of the newest. The end's prompt asks for the outcome as the title, and one sentence on what a person should check or do next.
- A report turn still queued as the run ends is dropped for the end's, and one running is ended. The end's report runs after the final note, with a wait of its own.
- A report turn has a cap of its own, 2 minutes and 100,000 tokens, apart from `[operator.budget]`.
- Every report is an `operator` event of kind `report`, kept in `operator/reports.jsonl` in the run's own folder, so a page opened late, a replay and `runs status --web` read it. The terminal and MCP do not draw it.

## Its tools

| Tool | Kind | Gives |
| ---- | ---- | ----- |
| `run.outline` | read | This run as a tree: each step's ref, kind, state, rounds, send-backs and description, item counts and labels, each nested looprail's name and description, and the inputs, outputs and state keys. What passed or has not started is folded, and `open` lists a folded part whole. |
| `report.post` | own | Posts the Gen view's picture, replacing the earlier report. It refuses a report over a limit or a scene that breaks a rule and says what to fix; that, or a report that fails its check, counts as a try. It answers with what it dropped, warns of and held, and with `off_picture`. |

Folded, the outline of the deepest recorded run stays under 32 KB, about a ninth of a report turn's tokens. With `all`, which folds nothing, it can pass the 64 KB a tool result holds and be cut.
