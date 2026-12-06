# The State view

This page covers what the live page, `run --web` and `status --web`, shows of a run's [run state](glossary.md#run-state): the State view, the chips on the Line and the State part of In and out. [`render`](../reference/cli/render.md)'s page shows the same of a file's state, as a run that has not changed it yet. The state itself is in [State](../LRPS/state.md), the page in [In a browser](running.md#in-a-browser), and the files and events that carry it in [The run folder](run-folder.md) and [the `state` event](../reference/protocol/events/state.md).

## Where it shows

- Only a looprail that declares a `[state]` table, or runs one that does, has any of it. Any other run shows none of these.
- The page draws it from the run's `state` events and from each step's `start-state.json`, which the step's event names with `start_state`. A reloaded page gets the same, so a run that ended shows its state as well.
- `render`'s page draws the declarations from the file's `design` event, the same part the live page gets: the State view, the chips and Its state, with each entry at its default and no change. It has no run, so it shows no write chip, pip, change or In and out, and the State view lists each looprail step's run once, with no item or second run.
- The TUI and the MCP status show no state.

## The State view

A view beside Line and Setup. It lists the runs that have state as a tree: the run itself, and under it each run of a looprail step and of its items. A looprail step that ran more than once offers each run, and each starts from the defaults.

For the run you pick, each entry shows:

| Part | Holds |
| ---- | ----- |
| Schema and value | The entry's type, from its [schema](../LRPS/types.md), and its value now. |
| Writes, references | The steps that change it and the steps that read it. |
| Changes | Each change a step made to it: the step, `set` or `append`, and when. |
| History | How its value changed over the run, which the page reads only from the newest records of the run, at most 50 pages of 1000: a history bigger than those says how many older changes it does not show, and values before the first change it read are unknown. |

Values update as the run goes, with each `state` event.

## On the Line

| Mark | Where | Means |
| ---- | ----- | ----- |
| A chip per entry | A step's stop | The step was seen to write the entry, to reference it, or to hand it back from its child's state, which a looprail step does. |
| `state file` | A step's stop | The step reads `$LOOPRAIL_STATE`, so what it reads is the whole file. |
| Pips | The small nodes of an item row | The state entries the item's steps wrote or read. |
| Its state | A looprail step's stop | The state of the run the step runs, as the State view shows it. |

- Pressing a chip traces that entry through the Line: the steps that write it, read it and hand it back are marked, and the rest dim.
- Clear, the same chip pressed again, or Esc ends the trace.

## In and out

The State part of a step's In and out, which [Line, live](looprail-page.md#line-live) describes, shows for each run of the step:

- what the run saw at its start, from its `start-state.json`, and
- what it changed: a change whose value the page did not read says unknown, and an append to one shows the items it added.

A looprail step, and each of its items, also shows the child's state when it ended.

## Try it

`looprail-dev demo state` runs the ship-tickets looprail in a browser, shell steps only and no agent turns. It plans three tickets and runs each through single-ticket and checks, and one goes round fix and clean three times, so every part above has something to show. [`looprail-dev`](../contributing/development.md) says more about its demos.
