# Titles of item runs

This page covers how the [operator](operator.md#what-the-operator-is) titles each for_each item's run of a looprail step, and how every front names a step inside it by that title. The run's own title is in [The run's title](operator.md#the-runs-title).

## Who sets it

A looprail step's run has no operator of its own, so the run's operator titles each for_each item's run of a looprail step too. A step inside it is then named after its item, not its index.

- The operator calls `notes.title` with `step`, the item's run named as `run.status` names its steps, such as `run-waves[0]/single-ticket[2]`, and a few words from its inputs, such as `#1563` for a ticket's issue or `wave 3` for a wave.
- It writes that run's own `operator/title.txt`, and records an `operator` event of kind `title` with the item's step and `item`, which changes no title of the run itself. Each later `step` event of the item carries the title, read from that file.
- A note turn's prompt lists the item runs that run with no title, with their inputs, and those that run with one. One run can cover several things in turn, as one ticket-waves run covers every wave, so the operator titles it again when what it is on changes.
- A `title.txt` in the item run's folder, beside its `state.json`, wins as a person's title does, and `notes.title` then writes nothing.

## Where it shows

Every front names the item by its run's title in place of its index, and by its index until it has one: a step shows as `run-waves[wave 3]/single-ticket[#1563]/code` in place of `run-waves[0]/single-ticket[2]/code`.

| Front | Shows the title as |
| ----- | ------------------ |
| The terminal UI | The item's label |
| Both web pages | The item's label, and a step's name in its detail and its waits |
| `runs status --watch` | The names of questions and waits |
| `runs status` | The step names under "Waiting for" and "Waiting on you" |
| `get_looprail_status` | An item's `title`, and a step's `shown` |
| The `--std` protocol | The `title` of a looprail step's item's `step` event, and the `operator` event of kind `title` |
| The operator's `run.progress` | The `shown` of the step that runs now and of each item on the way to it |

The title is only a name the fronts show. The step's name in the events, the paths of the run folder, `{{ steps.* }}` references and the checkpoint keep the index. A run that has not been titled yet, or two given the same title, are shown as the operator left them.
