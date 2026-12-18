# Progress reports

This page covers the progress report the [operator](operator.md#what-the-operator-is) writes for the [Gen view](simple-page.md#the-gen-view) of the web page: how to turn it on, its format, its tokens, its pictures, the agent part, how it is checked and when the operator writes one. The operator's other turns are in [The operator](operator.md#what-it-does-on-each-event).

## Turning it on

The Gen view is a preview behind the [feature flag](configuration.md#feature-flags) `features.gen`, which is off by default. Turn it on with `looprail config set features.gen true`, or for one shell with `LOOPRAIL_FEATURE_GEN=on`.

- Off, a run's operator takes no report turn, so no model spend goes to one, and the pages offer Simple and Expert alone. Its other turns are the same.
- A run reads the flag and the [`gen.*` settings](configuration.md#the-gen-view) once, as it starts: `run`, `runs resume`, or `looprail mcp` from its own config file and environment, read again for each run. Changing them later changes nothing in a run that is going.
- The page reads the flag and `gen.batch_seconds`, `gen.quiet_ok_minutes` and `gen.redraw_every_minutes` of the process that serves it, `run --web` or `runs status --web`. Off, a run that recorded reports shows no Gen entry, and its `report` events stay in the run folder.

## What a report is

A report says, for a person who has not watched the run, what matters, what the run does now in one sentence, and, only when it says more than the sentence, one picture. It names the live agent step the page shows and says what it does, and it may add a note on what asks a person. The page computes every state, count, clock and round itself: the operator writes a token where one goes.

```json
{"v": 3,
 "matters": "Whether the essay's sources hold up under review.",
 "now":     "The writer is on draft {round:write}, after the critic's send-back",
 "because": "The critic wants citations for two claims.",
 "focus":   {"shape": "loop", "ref": "critic", "work": "write", "judge": "critic", "noun": "draft",
             "why": "What matters is what each review sends back."},
 "agent":   {"ref": "write", "as": "the writer", "doing": "Finding sources for the two claims.",
             "next": "Then the critic reads it again.", "quiet_ok": "5m",
             "pin": {"ref": "write", "seq": 412, "because": "It names the claims it cannot cite."}},
 "attention": [{"ref": "request:q1", "crux": "Cut the claim or keep it uncited?", "lean": "cut", "sure": "some",
                "why": "The rest of the argument stands without it."}],
 "more": ["flow:outline"]}
```

| Key | The operator sets | Limit |
| --- | --- | --- |
| `now` | Always: what the run does now. | 140 characters |
| `matters` | In its first report: what a person cares about in this run. | 140 |
| `because` | Only for what the page does not show: the cause, the risk. | one sentence, 200 |
| `focus` | Optional: one picture, with `why`, below. | `why` 100 |
| `agent` | Optional: the live agent step to show, below. | `as` 24, `doing` 140, `next` 160 |
| `attention` | Optional: a note on a row of What asks you. `ref` is `request:<id>`, `stall:<step>` or `fault:<step>`; `crux` the matter in one line; on a request, `lean` an option's id with `sure` (`low`, `some` or `high`) and `why`. | `crux` and `why` 140 |
| `more` | Optional: earlier pictures of this run to keep one click away, as `shape:ref`. | 2 |

- A reference is a step's name, `outer/inner` for a step of a looprail step's run at any depth, `step[2]` for an item, `step@2` for a round, or `request:<id>`, as `run.outline` writes it.
- `matters`, `focus` and the agent's `ref`, `as` and `quiet_ok` stay until a later report of the same run changes them. A report that names another agent step keeps none of the last one's. Nothing else carries over, and nothing is read from another run.
- `report.post` keeps, beside what the operator wrote, when it posted it (`posted`), when its picture was first drawn (`drawn`), its `now` with its tokens filled (`said`), the `said` of the six reports before it (`earlier`), and the pictures `more` names (`shelf`).

## Tokens

The operator never types a state, count, clock or round. In `now`, `because`, `matters`, the agent's `doing` and `next`, a label and a fact's `value`, it writes a token, and the page fills it as it draws.

| Token | The page fills it with |
| --- | --- |
| `{clock:REF}` | How long its live part runs, counting on; once it ended, how long it ran. |
| `{count:REF}` | How many of its items, or of its looprail's steps, are done, of how many: `3 of 5`. |
| `{count:REF:running}` | How many of them run now. |
| `{round:REF}` | The round of its loop. |
| `{left:REF}` | How many rounds a gate's loop has left, by its `max_loops`. |
| `{tools:REF}`, `{files:REF}`, `{silence:REF}` | An agent step's tool calls, the files it edited, and how long it wrote nothing. |
| `{waited:REQUEST}` | How long a request has waited. |

A digit anywhere else is refused, but in an id as `#123` or text in backticks: a word with a digit in it, as `v2`, goes in backticks.

## The picture

A `focus` is one picture, of one of six shapes, with `why`. A report that leaves `focus` out keeps the last picture; `"focus": {"shape": "none"}` clears it, and the page draws no picture. A picture changes or clears at most once per `gen.redraw_every_minutes`, and a new picture after a clear waits for it too; only the run's first picture is never held.

| Shape | Fields | The page draws |
| --- | --- | --- |
| `fact` | `ref`, `value` (one token), `label` | One large live value, its unit small beside it, and its label under it. On the live agent step it holds the agent's one row. |
| `flow` | `places`: 2 to 5 of `{label, refs}` | The stages in the run's order: passed, live with its clock, not yet. |
| `items` | `of` (a `for_each` step), `noun`, `each`: 2 to 5 of `{label, refs}` under `of` | A tile per item, shaded by the stop it is at, with a count and a legend; with 6 items or fewer, a card per item with its stops as a bar. |
| `loop` | `ref` (a gate), `work`, `judge`, `noun` | A card per round of the gate's loop, each settled round with the judge's own words, and the live round. |
| `fork` | `ref` (a gate), `pass`, `fail` | The gate, and what follows it either way, in the operator's words. |
| `scene` | `frame`, `lanes`, `pieces`, `places` | A column per place and a row per lane, as [Scenes](#scenes) says. |

- A picture whose steps all finished stays, drawn as done, until the next report; after 30 seconds the page draws a `fact` by rule on the longest-running live step in its place, and says so.
- Once the run ended, the page draws one `fact` by rule: the run's time and how many agent steps ran.

## Scenes

A `scene` is for a run that needs lanes or more stages than a `flow`. Its `frame` is the part of the run the picture is inside: a looprail step at any depth, or one item of one; left out, the whole run. Its `pieces` are the items of a `for_each` step under the frame, `{of, noun, label}`, and its `lanes`, optional, an outer `for_each` step above them, one row per item.

- Its `places` are at most 7 stages a piece moves through, each `{label, icon, refs, show}`. A step in no place is not drawn, and the places are drawn in the run's order with the loops of its `on_fail` between them.
- `label` in `lanes` and `pieces` is a path into the item's own value, as `$.language`. `show` is one live fact of a place: `{"last": true}`, `{"round": true}`, or `{"value": "state:<key>", "label": "..."}`.
- The page draws 6 lanes and 12 pieces a lane, and folds the rest by state. A piece's card keeps its name, clock and round; the agent card shows its lines and tool calls.

## The agent

`agent.ref` is the live agent step the page's agent card shows; left out, the longest running. `as` is the operator's name for it. `doing` and `next` say what it does and what comes next, in the operator's words; the page shows how long ago the operator wrote them and how many notes the agent wrote since.

- `pin`, `{ref, seq, because}`, picks out one thought or message of the step by the `seq` of one of its records, as the turn's prompt and `log.read` give it. The page shows that record's whole text, never rewritten, with the operator's reason, and the newest line under it.
- `plan` and `at` are only for parts the agent named itself, in its own words: the page draws them as a bar with the one it is on.
- `quiet_ok`, `1m` to `15m`, is how long the step may stay quiet before the page asks a person to look; with none, `gen.quiet_ok_minutes`. A step is quiet while a tool call of it has no result yet, its newest or one it runs beside others, or while it wrote no record; its silence counts from its newest record. A step with every call answered that wrote a thought, a message or a result and then nothing is thinking, not quiet.

## Older reports

A report recorded as `v: 2` draws its `title` as `now`, its `why` as `because`, its scene as a `scene` picture, and a `do` mark on a request as a note on it; its other marks are not drawn. A report of `v: 1` draws its title and why.

## How it is checked

`report.post` checks a report against the run with the same code the page draws it with. A turn has 3 tries.

- A refusal counts as a try, and so does a report that fails its check, such as one over 16 KB, of another version or unreadable. The tries are counted from the turn's journal, so the count survives a restart of the tool server.
- On the first and second try it refuses, saving nothing and saying what to fix: a text over its limit; a digit outside a token, an id or backticks; a ref not in the run, or a token of one, or a token of no known kind.
- It refuses more than one `focus`, a shape it does not know, a shape with a field missing, a `fact` whose `value` is not one token, a `flow` or `items` of fewer than 2 or more than 5 stops, and a `loop` or `fork` whose `ref` is no gate.
- It refuses a note whose row is not open now, a `lean` that is not an option of its request or has no `sure` and `why`, a `pin` that is no `thought` or `message` of its step, a `quiet_ok` outside 1 to 15 minutes, and more than two `more`.
- A `scene` is checked as the scene of `v: 2` was: at most 7 places, not the frame's steps one to one, no step in two places, no label that is its own step's name or states a status, count, time or round.
- The third try is never refused: each text is cut at its last sentence end inside its limit, and what else breaks a rule is dropped.
- It warns of a count spelled out, as "three of five", a `focus` with no `why`, a key of the scene format (`title`, `why`, `scene`, `marks`), no `matters` in the first report, and a report equal to the last one.
- It answers with what it dropped, warns of and kept from the last report, a picture it held, and `off_picture`: the live steps the page draws nowhere, neither in What asks you, the picture nor the agent step, which is the longest running when the report names none. The page counts the same steps in its chip row.

## When the operator writes one

A report turn is its own kind of turn, in the notes lane, beside the status turn. The first is due one minute into the run. After it, the first of these triggers makes one due, and turns start at least 1 minute apart.

| Trigger | When | Setting |
| --- | --- | --- |
| Updates | After 5 steps or items passed, failed, were retried or sent back, or requests opened or closed. | `gen.report_after_updates` |
| Time | 5 minutes after the last report turn started. | `gen.report_every_minutes` |
| The agent said something | A live agent step wrote a thought or a message since the last report turn started, at most once per 2 minutes. | `gen.agent_report_minutes` |
| The agent went quiet | A live agent step stayed quiet past its `quiet_ok`, inside a tool call with no result or before its first record, or that silence ended. | `gen.quiet_ok_minutes` |
| Off the picture | More than half of the live steps are neither in the picture nor the agent step, within the redraw limit. | `gen.redraw_every_minutes` |

- A run has at most 60 report turns, `gen.max_reports`, plus one as it ends. A turn that ends with the one word `unchanged` posts nothing and counts.
- At most one waits: what becomes due while one waits or runs is carried by the one that waits, or the next, and its prompt names every reason since the last.
- The first turn's prompt holds the run's design. Each later one holds the last report as the page draws it and the notes added since, at most 8 KB of the newest. It also holds each live agent step's thoughts and messages since the last report turn, each with its `seq`, at most 8 KB of the newest, how long each has been quiet, and each open request's option ids.
- A report turn still queued as the run ends is dropped for the end's, and one running is ended. The end's report runs after the final note, with a wait of its own, and its `now` is what the page says once the run ended.
- A report turn has a cap of its own, 2 minutes and 100,000 tokens, apart from `[operator.budget]`.
- Every report is an `operator` event of kind `report`, kept in `operator/reports.jsonl` in the run's own folder, so a page opened late, a replay and `runs status --web` read it. The terminal and MCP do not draw it.

## Its tools

| Tool | Kind | Gives |
| ---- | ---- | ----- |
| `run.outline` | read | This run as a tree: each step's ref, kind, state, rounds, send-backs and description, item counts and labels, each nested looprail's name and description, the inputs, outputs and state keys, and the open requests with their option ids. What passed or has not started is folded. |
| `report.post` | own | Posts the Gen view's report, keeping what it leaves out of the last as above. It refuses what breaks a rule and says what to fix; that, or a report that fails its check, counts as a try. It answers with what it dropped, warns of, kept and held, and with `off_picture`. |
| `log.read` | read | A step's log, each line with its `seq`, which a `pin` names. |

Folded, the outline of the deepest recorded run stays under 32 KB, about a ninth of a report turn's tokens. With `all`, which folds nothing, it can pass the 64 KB a tool result holds and be cut.
