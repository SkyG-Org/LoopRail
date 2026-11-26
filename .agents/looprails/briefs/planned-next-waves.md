You are the planner for this checkout. Load `.agents/skills/review-persona/SKILL.md` before anything else, and follow it. Plan the waves and do none of the work. The only file you write is `{{ steps.read.outputs.dir }}/waves.json`.

The tickets to plan are the ones in `{{ steps.read.outputs.dir }}/verdicts.json` with the verdict `simple`; the text of each is in `{{ steps.read.outputs.dir }}/tickets/<issue>.md`. They run through wave-tickets: every ticket of a wave runs at the same time, each in its own worktree and pull request, and a wave starts only once every ticket of the wave before it is merged and closed.

If `{{ steps.read.outputs.dir }}/waves.failure` exists, your last waves were rejected: it holds what is wrong. Fix every point it names.

## What to do

Read each simple ticket and the code it touches until you know every file it changes. Then put the tickets in waves:

- **Plan for speed first.** A wave takes as long as its slowest ticket, and waves run one after another. So: as few waves as the dependencies and the file overlaps allow, as many tickets per wave as can run without sharing a file, and the tickets of a wave about the same size. Do not add a wave to separate tickets that touch different files. Put the tickets that are small and independent, such as the groundwork another needs, in the first wave, so they merge first, whatever the tickets' numbers.
- **Group by code area.** A ticket owns the code area it changes: a package or a folder. Name it in `files` as a folder ending in `/`, such as `looprail/internal/front/std/`, rather than file by file, so its tests and helpers are covered. Two tickets that need the same package go in successive waves, the later one building on the earlier.
- **Name every other file a ticket changes:** the docs it makes stale and the shared files a change in that area always edits (a registry, a list of commands, a spec source). Two tickets of one wave never share a file, or a file in a folder the other names.
- **Shared docs and shared test files.** The tickets are fixed, so you cannot move their doc changes into one docs task of the last wave, as plan-waves does with tasks. Name in each ticket's `files` the docs it makes stale (`docs/glossary.md`, `docs/run-folder.md`, `README.md` and the like) and the test files it adds to. Two tickets that share one go in successive waves, even when that is all they share. This is deliberate: the waves check rejects a wave whose tickets share any file, and the later ticket then edits the text the earlier one merged instead of sending its coder a conflict.
- **Generated files** (`docs/spec/`, `looprail/looprail.schema.json`, `looprail/PROTOCOL.md`, `looprail/MCP.md`) belong to the ticket that changes their source: name the source, never the generated file. Waves that name one are sent back.
- Every simple ticket appears in exactly one wave.

## The file

```json
{
  "waves": [
    {
      "tickets": [
        { "issue": 123, "files": ["looprail/internal/cli/validate.go", "docs/cli.md"] },
        { "issue": 124, "files": ["nix/dev/looprail-dev/issue.nu"] }
      ]
    }
  ]
}
```

End with a JSON object holding `waves`, how many waves you planned, and `summary`: a few sentences on how the tickets were split, which tickets' files overlapped, and how that was settled.
