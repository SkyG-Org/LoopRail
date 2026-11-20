# The run folder

This page covers what a run leaves on disk and the commands that read it: the runs folder, checkpoints, `runs`, `runs resume` and `status`. Starting and answering a run is in [Running a looprail](running.md).

## The runs folder

`LOOPRAIL_RUN_DIR` names the folder that holds every run's folder.

- Unset or empty, it is `.tmp/agents/looprail/runs`.
- A relative value is relative to the working directory.
- Each run gets `<LOOPRAIL_RUN_DIR>/<looprail file name>-<hash>`. The hash also covers the working directory.
- A looprail step's looprail gets its own run folder.
- `run`, `runs`, `runs resume`, `status` by run id, `statusline`, `hook post-tool-use`, `mcp` and the pi extension all look for runs there.

Set it to an absolute path and every project shares the folder.

- `runs` and `statusline` then show all their runs.
- `runs resume`, `status --web` and `status --web2` find a run's project from its `state.json`.
- An `mcp` server lists only its own project's interrupted runs. A global one, with `--global`, lists them all.

## What a run folder holds

| Path                   | Holds                                                                                                               |
| ---------------------- | ------------------------------------------------------------------------------------------------------------------- |
| `state.json`           | The looprail, the folder it started in, its hash, the inputs, and every step's status. Replaced after every change. |
| `logs/<session>/looprail/` | The run's own log: one JSONL record per step event, question and answer. A start writes session `0001`, each `--continue` the next. |
| `logs/<session>/<step>~<loop>/` | The log of that run of the step, its retries and its failover, or `<step>~<loop>~<item>/` for a `for_each` item. |
| `steps/<step>/<loop>/` | That run of the step: logs and outputs.                                                                             |
| `checkpoint.json`      | What finished, for `--continue`.                                                                                    |
| `previous/<started>/`  | The record of an earlier run in the same folder.                                                                    |

Each run of an agent step writes these into its `steps/<step>/<loop>/`:

| File | Holds |
| ---- | ----- |
| `prompt.md`, `reply.md` | What the agent was sent and what it answered. |
| `usage.json` | The tokens it spent. |
| `failure-summary.md` | The summary of a failure, when one was written. |

What the agent thinks, says and calls, the files its calls read or edit, its background task updates and the harness's own output are records in the step run's log, under `logs/`. A summary or fix session's records go to the log of the agent step whose session answers. The values of the variables the session is given show there as `[env.<NAME>]`.

Each run of a shell step writes into its log folder a `call` record before each command and a `result` record after it. A command that fails also leaves its whole output there, as `output` records sharing one block: a failure's `log` names that folder.

## Checkpoints

A checkpoint is the run's record of what finished. An interrupted run continues from it, and a run that passes removes it. `checkpoint.json` records:

- the looprail's hash and `spec_version`,
- the hashes and spec versions of the files it runs,
- the hashes of the briefs it reads,
- the static inputs,
- what finished in each step.

| Flag of `run` | What it does |
| ------------- | ------------ |
| `--continue` | Skips what the checkpoint marks finished. A step that was still running runs again from where it stopped. An agent step starts a new session. |
| `--force`, with `--continue` | Continues even when the looprail, a brief or the inputs differ, and prints what differed. |
| `--redo <step>`, with `--continue` | Runs that step, and every step that needs it, again. |
| `--fresh` | Starts from the first step and moves the old record, `logs/` included, into `previous/`. |

- Without `--force`, a difference is exit 2, before any step.
- When a file moved to another spec version, `--continue` names both: `the looprail changed from spec 0.1.0 to 0.2.0 since the checkpoint`.
- `--continue` and `--fresh` cannot be passed together.

## Listing and resuming runs

`runs` lists the run folders in the runs folder, newest first. `runs resume` continues one that has a checkpoint.

- Name the run or a prefix of it. With no name, at a terminal, `runs resume` asks you to pick.
- At a terminal, `runs` opens a list titled with how many runs it shows, such as `Runs (7 of 42) · state: failed · sort: started ↓`.
- Each input takes one line of the table, its value cut to 100 characters. A run's page shows it in full.
- A search looks in each run's id, looprail, file, state and full input values. It ignores case unless it has an uppercase letter.
- `runs resume`'s run picker searches the same way.

| Key | Does |
| --- | ---- |
| `/`, `?` | Search forward or back as you type. Enter keeps the match, Esc goes back. |
| `n`, `N` | Repeat the search, wrapping around the list. |
| `f` | Cycles the state filter: all, unfinished, passed, failed, resumable. |
| `s`, `S` | Cycles the sort (started, looprail, state, run), or flips its direction. |
| `u` | Rereads the runs, keeping the search, filter and sort. |

## Watching a run

`status` reads a run's folder, so it needs no running process and never answers a question. Name the run by its folder, with `--dir`, or by its id, as `looprail runs` lists it.

| Call | Does |
| ---- | ---- |
| `status` | Prints the step list from `state.json`. |
| `status --json` | Prints the record and the checkpoint. |
| `status --watch` | Follows the run from any terminal, for a harness such as Zed that shows no progress. |
| `status --web` | Serves [the browser page](running.md#in-a-browser) for a run started elsewhere, such as through `looprail mcp`. |
| `status --web2` | Serves `run --web2`'s page, in the new design, the same way. |

- `--watch` updates about once a second. At a terminal it shows the run's last 10 log records under the steps, one line each: time, step, source and kind, and the first line of the text. Away from a terminal it prints one line per change.
- `--watch` exits 0 when the run passed, 1 when it failed, and 2 for a wrong invocation or a folder it cannot read. `--web` and `--web2` exit the same way.
- Ctrl-C stops watching, with exit 130, and never stops the run.
- `--web` and `--web2` read the run folders and their `logs/` about once a second, without the run's lock. So the page shows every step change and every record, the records as its trail and as live lines of their steps, for a run that goes on or one that finished. Its search reads the older records from `logs/`.
- `--web` and `--web2` take `--addr` as `run --web` does. Either with the other, `--json` or `--watch` is exit 2.
- Answer a question where the run was started.

## Runs whose process died

- `looprail run` holds `run.lock` while it writes the record.
- `looprail mcp` holds `mcp.lock` while a run's child process lives.
- A record with no exit code and neither lock held belongs to a process that died.
- `status --watch` then says so, prints the command that continues the run, and exits 1.
- `looprail mcp` lists the run as `interrupted`.
