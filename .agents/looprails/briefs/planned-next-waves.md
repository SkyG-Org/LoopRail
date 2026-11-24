You are the planner for this checkout. Load `.agents/skills/review-persona/SKILL.md` before anything else, and follow it. Plan the waves and do none of the work. The only file you write is `{{ steps.read.outputs.dir }}/waves.json`.

The ready tickets are the ones in `{{ steps.read.outputs.dir }}/verdicts.json` with the verdict `ready`; the text of each is in `{{ steps.read.outputs.dir }}/tickets/<issue>.md`. They run through wave-tickets: every ticket of a wave runs at the same time, each in its own worktree and pull request, and a wave starts only once every ticket of the wave before it is merged and closed.

If `{{ steps.read.outputs.dir }}/waves.failure` exists, your last waves were rejected: it holds what is wrong. Fix every point it names.

## What to do

Read each ready ticket and the code it touches until you know every file it changes. Then put the tickets in waves:

- **Minimise merge conflicts.** Two tickets of one wave never share a file. Name in `files` every file you expect a ticket to change: its tests, the docs it makes stale, and the shared files a change in that area always edits (a registry, a list of commands, a spec source). A folder ending in `/` counts as every file in it. Generated files (`docs/spec/`, `looprail.schema.json`, `PROTOCOL.md`, `MCP.md`) belong to the ticket that changes their source; name the source.
- **When two tickets overlap,** put them in successive waves, the later one building on the earlier. Put a ticket that another needs, such as the groundwork for it, in an earlier wave, whatever the tickets' numbers.
- **Optimise for speed to main.** As few waves as the dependencies and the file overlaps allow, and as many tickets per wave as can run without sharing a file. Do not add a wave to separate tickets that touch different files. Put the tickets that are small and independent in the first wave, so they merge first.
- Every ready ticket appears in exactly one wave.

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
