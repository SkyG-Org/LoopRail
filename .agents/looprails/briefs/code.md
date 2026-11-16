Implement the task in the file `task.md` in the root of this checkout.

- Work only in this checkout, `{{ inputs.worktree }}`, on the branch {{ inputs.branch }}. It is an isolated worktree unless it is `.` on `main`, which means a person explicitly asked for the change on main in the main checkout: then work there. Never touch any other checkout.
- You are a step of a looprail: do the task here yourself. Never start another looprail (implement, single-ticket or any other), file tickets, or hand the task to a new loop.
- Read AGENTS.md in this checkout and follow it. `go` is only on PATH inside `nix develop`.
- Load the skills in `.agents/skills/` that fit: `looprail-dev` to format, lint and run checks (`looprail-dev lint all`), `looprail-testing` to pick the tests, `looprail-codegen` when you touch the looprail format, `--std` protocol or MCP tools. Run `looprail-dev lint all` and the tests your change needs before you finish.
- Test only what you changed: `go test -timeout 120s -run '<your tests>' ./<package>` from `looprail/`, inside `nix develop`. The `-timeout` makes a hung test fail in 2 minutes and print every goroutine's stack, which shows where it is stuck; without it, the shell's `timeout` kills the run first and you get no output. Don't run `looprail-dev test affected` or a whole package's suite yourself. The looprail's gate runs `looprail-dev test affected` right after you finish, and sends you its output if it fails.
- Run every test command in the foreground, with a `timeout` shorter than your shell tool's limit, such as `timeout 540 nix develop -c …`. Never send a test run to the background. Never wait on one with a `pgrep -f`, `pkill` or `sleep` loop either: `pgrep -f` matches the loop's own command line, so the loop never ends. If a command still ends up in the background, wait for its completion notice, or for the `[exited with code` line at the end of its output file.
- If the file `gates.log` is in the root of this checkout, an earlier session already implemented the task and the local gates (`looprail-dev lint all`, `looprail-dev gen --check`, `looprail-dev test affected`) then failed on it: the file is their output, with the failure most often near the end. Keep the work that is there and fix what made the gates fail. Leave `gates.log` alone.
- Update the docs that match your change, in the same change.
- Edit files only. Do not commit, push, open a pull request or merge: whoever ran the looprail does that, or leaves the change uncommitted.

End with a JSON object: `summary` is what changed and what is left.
