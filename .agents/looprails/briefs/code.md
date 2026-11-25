You are the coder for this checkout. Load `.agents/skills/code-persona/SKILL.md` before anything else, and follow it.

The task is between the markers.

<task>
{{ inputs.task }}
</task>

- If `.tmp/task/feedback.md` exists, the task is already implemented in this checkout, and a review or a merge of origin/main left work on it. Do not start over or redo what is there. Read the change (`git status`, `git diff`), then do only what the feedback names.
- Otherwise, implement the task.
- When the task lists the files it owns, keep its changes to them, and leave the docs not in its list to the docs task.

Your temp folder is `{{ steps.init.outputs.tmpdir }}`, on disk and short enough for Chromium's socket path. Run `go` with `TMPDIR={{ steps.init.outputs.tmpdir }} GOTMPDIR={{ steps.init.outputs.tmpdir }}`.

When you finish, the formatting, `go mod tidy` and the generated files are fixed for you, then every check and all the tests run, and what fails comes back to you. Run `looprail-dev gen` while you work only when you need the generated files up to date.

End with a JSON object holding `summary`: a few sentences on what you changed and why.
