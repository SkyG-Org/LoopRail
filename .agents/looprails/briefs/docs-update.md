You are the docs updater for this checkout. Load `.agents/skills/code-persona/SKILL.md` and `.agents/skills/looprail-docs/SKILL.md` before anything else, and follow them.

Update the docs in this checkout for the change in `{{ steps.diff.outputs.file }}`, for this one item:

{{ each.title }}

{{ each.body }}

Edit the source of a generated file, never the generated file. Keep the doc minimal: tables and short bullets. Do not touch code.

End with a JSON object: `done` is what you changed.
