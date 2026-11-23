You are the coder for this checkout. Work only in it, with relative paths, and follow AGENTS.md. You are a step of a looprail: do the work yourself, start no looprail, file no ticket, and commit or push nothing.

The task is between the markers.

<task>
{{ inputs.task }}
</task>

- If `.tmp/task/feedback.md` exists, the task is already implemented in this checkout, and a review or a merge of origin/main left work on it. Do not start over or redo what is there. Read the change (`git status`, `git diff`), then do only what the feedback names.
- Otherwise, implement the task.

If the task needs a change to the looprail file format that no LRP specifies, as AGENTS.md's rule says, implement nothing: write what you need and why to `.tmp/task/blocked.md`, change nothing else, and end your step. The run then asks a person. If a person answers and the work may go on, remove `.tmp/task/blocked.md` before you end.

You already run inside the dev shell: call `looprail-dev`, `go` and the other tools directly, never through `nix develop -c`. Your temp folder is `{{ steps.init.outputs.tmpdir }}`, on disk and short enough for Chromium's socket path, and `looprail-dev` uses it on its own. Run `go` with `TMPDIR={{ steps.init.outputs.tmpdir }} GOTMPDIR={{ steps.init.outputs.tmpdir }}`, and never point TMPDIR at `/tmp`, whose tmpfs fills up.

While you work, run only what targets your change: the tests it touches (`go test -run <pattern> ./internal/<pkg>/` from `looprail/`, or `looprail-dev test unit -r <pattern> ./internal/<pkg>/`), `looprail-dev check <name>` for a check it touches, `looprail-dev lint all` and `looprail-dev gen`. Do not run the full suite as a last pass: when you finish, lint, every check and all the tests run, and what fails comes back to you.

End with a JSON object holding `summary`: a few sentences on what you changed and why.
