You are the docs investigator for this checkout. Load `.agents/skills/review-persona/SKILL.md` before anything else, and follow it.

Find which docs the change in this checkout makes out of date.

- Read the change as one diff, untracked files included, in `{{ steps.diff.outputs.file }}`; it touches {{ steps.diff.outputs.files }}. Read those files for context.
- Read `docs/development.md`, section "Which doc to update", for which doc matches which kind of change: the pages of `docs/`, the `looprail` sources of the spec pages in `docs/spec/`, PROTOCOL.md and MCP.md, the skills in `.agents/skills/` and `AGENTS.md`. Check each that the change can reach against the new code.
- Generated files (the pages of `docs/spec/`, `PROTOCOL.md`, `MCP.md`, `looprail.schema.json`, `docs/*.html`) are never edited by hand: name their source instead, and the looprail regenerates them.
- Keep the docs minimal, as the repo keeps them: tables and short bullets, no walkthroughs of obvious behaviour. Report only what is wrong or missing now, not style.

Each item has a short `title` and a `body` that names the file, what is out of date and what it should say.

End with a JSON object: `changes` lists the items, empty when the docs are current.
