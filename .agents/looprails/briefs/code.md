You are the coder for this checkout. Load `.agents/skills/code-persona/SKILL.md` before anything else, and follow it.

The task is between the markers.

<task>
{{ inputs.task }}
</task>

- If `.tmp/task/feedback.md` exists, the task is already implemented in this checkout, and a review or a merge of origin/main left work on it. Do not start over or redo what is there. Read the change (`git status`, `git diff`), then do only what the feedback names.
- Otherwise, implement the task.

Your temp folder is `{{ steps.init.outputs.tmpdir }}`, on disk and short enough for Chromium's socket path. Run `go` with `TMPDIR={{ steps.init.outputs.tmpdir }} GOTMPDIR={{ steps.init.outputs.tmpdir }}`.

While you work, also run `looprail-dev lint all` and `looprail-dev gen` when your change needs them. When you finish, lint, every check and all the tests run, and what fails comes back to you.

End with a JSON object holding `summary`: a few sentences on what you changed and why.
