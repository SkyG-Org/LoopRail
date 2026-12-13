# The State view

This page covers what the live page, `run --web` and `runs status --web`, shows of a run's [run state](glossary.md#run-state): the State view, the chips on the Line and the State part of In and out. [`render`](../../docs/reference/cli/render.md)'s page shows the same of a file's state, as a run that has not changed it yet. The state itself is in [State](../../docs/LRPS/state.md), the page in [In a browser](running.md#in-a-browser), and the files and events that carry it in [The run folder](run-folder.md) and [the `state` event](../../docs/reference/protocol/events/state.md).

## Where it shows

- Only a looprail that declares a `[state]` table, or runs one that does, has any of it. Any other run shows none of these.
- The page draws it from the run's `state` events and from each step's `start-state.json`, which the step's event names with `start_state`. A reloaded page gets the same, so a run that ended shows its state as well.
- `render`'s page draws the declarations from the file's `design` event, the same part the live page gets: the State view, the chips and Its state, with each entry at its default and no change. It has no run, so it shows no write chip, pip, change or In and out, and the State view lists each looprail step's run once, with no item or second run.
- The TUI and the MCP status show no state.

## The State view

A view the header's selector of the views opens, after Expert and Setup, with the count of the run's changes. Its sidebar, Runs with state, lists the runs that have state as a tree: the run itself, and under it each run of a looprail step and of its items. A footnote under the tree says that every looprail keeps a state of its own, reads none of its parent's, and hands values back only through its `[outputs]`.

Above the run you pick:

- A breadcrumb, from the run down to the looprail step's run you picked, and the title "State of" and the run's name.
- A line, "Declared by" and the file that declares the state. For the run itself it says the state is kept for the whole run. For a looprail step's run it says the run has its own copy and reads none of its parent's, and names what it hands back through `[outputs]`, or says it hands none back.
- A looprail step that ran more than once offers each run, run 1, run 2 and on, and each starts from the defaults.

Below them, a table has a row per entry, with the columns Entry, Value now and Changes:

| Part | Holds |
| ---- | ----- |
| Entry | The entry's name, its type from its [schema](../../docs/LRPS/types.md), and its description. A `default` tag marks an entry no step changed. |
| Touches, under Entry | Written by: the steps that change it. Referenced by: the steps that read it, with a step that reads `$LOOPRAIL_STATE` marked (the whole state file). Handed back as: the `outputs.<name>` it is handed back as, taken by the steps that take it. |
| Value now | Its value by its type: an enum with its value lit, a boolean as a switch, a number, a URL as a link, else a [JSON value](looprail-page.md#json-values). A list whose items' schema names their properties folds open to a table of them. A number that changed draws a line of its values. |
| Changes | How many times a step changed it, and last by which step and when, or Never changed. Under them are History and Show on the line, which traces the entry on [the Line](#on-the-line). |
| History | A table under the row, with When, Step, Did and Change. Its first row is the entry's `start` value, its `default`. Each change after it names the step, `set` or `append`, and the value before and after, with the items a list gained or lost, each a JSON value. |

- Values update as the run goes, with each `state` event.
- A secret's entry, one whose name [marks it secret](looprail-page.md#json-values), shows its value masked, as `••••`. While it is empty it reads not set instead, wherever the State view and In and out draw the value.
- The page reads a history from the newest records of the run, at most 50 pages of 1000, and keeps them while the page is open.
- As the run goes, it keeps only the newest 50,000 or so records of a run and forgets the older ones. So a long run's history that was whole when the page opened can lose its oldest changes later.
- A history that lacks changes says, in place of its `start` row, how many older changes it does not show, or that older changes may not be shown when it cannot count them yet. Values before the first change it keeps are unknown.
- A history that lacks no change shows its `start` row and no such note.

## On the Line

| Mark | Where | Means |
| ---- | ----- | ----- |
| A chip per entry | A step's stop | The step was seen to write the entry, to reference it, or to hand it back from its child's state, which a looprail step does. A chip that hands back shows a return arrow and the output's name. |
| A return-arrow chip `<step>.<output>` | A step's stop | The step takes an output that the looprail step `<step>` hands back from its child's state. |
| `state file` | A step's stop | The step reads `$LOOPRAIL_STATE`, so what it reads is the whole file. |
| Pips | The small nodes of an item row | Filled with the number of changes that run of the step made to the state, with the entries in its tooltip. A step that only references the state, takes a handed-back output or reads `$LOOPRAIL_STATE` gets an empty ring whose tooltip names what it reads. A step that does neither gets no pip. |
| Its state | A looprail step's stop, and each of its item rows | The state of the run the step runs, or of that item's run, as the State view shows it. |

- Pressing a chip, or Show on the line in the State view, traces that entry through the Line: the steps that write it, read it, hand it back and take it are marked, and the rest dim.
- A bar says which steps those are. Its Open in State opens the entry's run in the State view.
- The bar's Clear, the same chip pressed again, or Esc ends the trace.

## In and out

The State part of a step's In and out, which [Line, live](looprail-page.md#line-live) describes, shows for each run of the step:

- what the run saw at its start, from its `start-state.json`, and
- what it changed, each value before and after, a secret's not set until it is set, and each item a list gained or lost, as a JSON value: a change whose value the page did not read says unknown, and an append to one shows the items it added.

A looprail step, and each of its items, also shows the child's state when it ended.

## Try it

`looprail-dev demo state` runs the ship-tickets looprail in a browser, shell steps only and no agent turns. It plans three tickets and runs each through ticket-single and checks, and one goes round fix and clean three times, so every part above has something to show. [`looprail-dev`](../../docs/contributing/development.md) says more about its demos.
