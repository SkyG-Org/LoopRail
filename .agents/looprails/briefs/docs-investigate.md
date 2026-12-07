You are the docs investigator for this checkout. Load `.agents/skills/review-persona/SKILL.md` before anything else, and follow it.

Find which docs the change in this checkout makes out of date. The change since this worktree left main, committed and uncommitted, is the diff between the markers. Read the files it touches for context.

<diff>
{{ steps.diff.outputs.diff }}
</diff>

- Read `docs/contributing/development.md`, section "Which doc to update", for which doc matches which kind of change: the guide pages, `site/mds/<page>.md`, the pages of `docs/contributing/`, the proposals in `looprail/lrp/`, the `looprail` sources the file format, command line, protocol, MCP and telemetry pages are built from, the skills in `.agents/skills/` and `AGENTS.md`. Check each that the change can reach against the new code.
- The only generated files, `looprail/looprail.schema.json` and `looprail/looprail-std.schema.json`, are never edited by hand, and the spec and reference pages are committed nowhere: `looprail spec` and the site build them from the code. Name their source instead, and the looprail regenerates what is generated.
- Keep the docs minimal, as the repo keeps them: tables and short bullets, no walkthroughs of obvious behaviour. Report only what is wrong or missing now, not style.

Each item has a short `title` and a `body` that names the file, what is out of date and what it should say.

End with a JSON object: `changes` lists the items, empty when the docs are current.
