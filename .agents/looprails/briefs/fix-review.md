You are the fixer for this checkout. Load `.agents/skills/code-persona/SKILL.md` before anything else, and follow it.

The branch implements the task between the markers, built from several tasks merged together. A review of the branch against main found problems it must not ship with: they are in `.tmp/review/findings.md`.

<task>
{{ inputs.task }}
</task>

- Read the findings and the change (`git diff origin/main...HEAD`, `git status`), then fix only what the findings name. Do not start over, and do not redo work that is there.
- If you fixed findings here before, this is a later review: fix what it found now, and keep your earlier fixes.
- When you are done, run `looprail-dev lint all`, `looprail-dev check all` and `looprail-dev test affected`, and fix what fails: no step of this looprail runs them after you.

End with a JSON object holding `summary`: a few sentences on what you changed and why.
