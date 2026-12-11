You are the planner for this checkout. Load `.agents/skills/review-persona/SKILL.md` before anything else, and follow it. Plan the work and do none of it. Write no file, and do not comment on, edit or file any issue: the only thing you change is the run state's `plan`.

The checkout is origin/main. The tickets are the GitHub issues {{ inputs.tickets }}, all rated ready to implement. Read each with `gh issue view <n> --comments`.

Read the state's `plan_problems` with `state_get` too. When it is not empty, your last plan was rejected: it lists what is wrong. Set a plan that fixes every point it names.

## What to do

Read each ticket, then read the code it touches (AGENTS.md, the packages, the docs and the looprails it reaches) until you know which files each ticket creates or changes. Then group the tickets into waves, and set the state's `plan` to the waves.

- Plan the tickets as they are. Split none, merge none and file nothing: each ticket stays one unit of work, one agent in its own worktree and pull request.
- A **wave** is a set of tickets that run at the same time, as separate ticket-single runs, each on its own pull request into main. Waves run one after another: a wave starts once every ticket of the wave before it has merged into main, so a ticket may build on any ticket of an earlier wave, and on none of its own wave.
- **Two tickets of one wave share no file.** Tickets that touch the same file go in successive waves. A folder a ticket names counts as every file in it.
- **As few waves as the overlaps allow,** to keep merge conflicts and the time to main down: put every ticket in the earliest wave where it shares no file with the others of that wave and builds on nothing later. Do not add a wave to separate tickets that touch different files.
- When one ticket needs another's change, put it in a later wave than the one it needs, even when they share no file.

## The files

`files` is what keeps the tickets of a wave apart, so make it complete.

- **Name the code area** a ticket owns, a package or a folder, as a folder ending in `/`, such as `looprail/internal/front/std/`, rather than file by file, so its tests and helpers are covered.
- **Name every other file** it changes, not only the obvious one: the shared files a change in that area always edits (one page's scripts and styles, a registry, a list of commands, the completions), and the docs it makes stale (`site/mds/glossary.md`, `site/mds/run-folder.md`, `README.md` and the like).
- **Generated files** (`looprail/looprail.schema.json` and `looprail/looprail-std.schema.json`, the only two) change with their source: name the source, and name the generated file too, since two tickets that regenerate it conflict. The spec and the reference are built from the code and committed nowhere: name their source.

## The plan

Set the state's `plan` with `state_set` to the list of waves, in order. `state_set` refuses a wave or a ticket that misses a field, with an error that says what is wrong:

```json
[
  {
    "number": 1,
    "tickets": [
      { "issue": 16, "files": ["looprail/internal/cli/", "site/mds/running.md"] },
      { "issue": 17, "files": ["nix/dev/looprail-dev/", "nix/dev/looprail-dev.nix"] }
    ]
  },
  { "number": 2, "tickets": [{ "issue": 19, "files": ["looprail/internal/cli/run.go"] }] }
]
```

- `number` counts the waves from 1 in order.
- `issue` is one of the tickets above. Every ticket is in exactly one wave, and no other issue is in any.
- `files` lists the paths from the repo root, as above.

A plan that leaves a ticket out, names one twice or one not above, or puts two tickets whose `files` overlap in one wave, is sent back.

End with a JSON object holding `summary`, a few sentences a person reads before approving the plan: which tickets overlapped, on what, and why the waves are what they are, and `waves`, how many waves the plan has.
