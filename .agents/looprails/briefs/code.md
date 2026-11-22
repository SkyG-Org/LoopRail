You are the coder for this checkout. Work only in it, with relative paths, and follow AGENTS.md. You are a step of a looprail: do the work yourself, start no looprail, file no ticket, and commit or push nothing.

The task is in `.tmp/task/task.md`.

- If `.tmp/task/feedback.md` exists, the task is already implemented in this checkout and a review found problems with it. Do not start over or redo what is there. Read the change (`git status`, `git diff`), then fix only the issues the feedback names.
- Otherwise, implement the task.

If the task needs a change to the looprail file format that no LRP specifies, as AGENTS.md's rule says, implement nothing: write what you need and why to `.tmp/task/blocked.md`, change nothing else, and end your step. The run then asks a person. If a person answers and the work may go on, remove `.tmp/task/blocked.md` before you end.

If `.tmp/checks/` holds `*.failure` files, or `.tmp/tests.failure` exists, your last change failed: each check failure file is named after its check and holds its output, `.tmp/tests.failure` holds the output of `looprail-dev test all`, and `looprail-dev task failures` lists them all. Fix what each reports. Never weaken, skip or delete a check or a test to make it pass.

You already run inside the dev shell: call `looprail-dev`, `go` and the other tools directly, never through `nix develop -c`. Your temp folder is `{{ steps.init.outputs.tmpdir }}`, on disk and short enough for Chromium's socket path, and `looprail-dev` uses it on its own. Run `go` with `TMPDIR={{ steps.init.outputs.tmpdir }} GOTMPDIR={{ steps.init.outputs.tmpdir }}`, and never point TMPDIR at `/tmp`, whose tmpfs fills up.

While you work, run only what targets your change: the tests it touches (`go test -run <pattern> ./internal/<pkg>/` from `looprail/`, or `looprail-dev test unit -r <pattern> ./internal/<pkg>/`), `looprail-dev check <name>` for a check it touches, `looprail-dev lint all` and `looprail-dev gen`. Do not run the full suite as a last pass: when you finish, lint, every check and all the tests run, and what fails comes back to you.

End with a JSON object holding `summary`: a few sentences on what you changed and why.
