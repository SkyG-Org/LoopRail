Fix the change in this worktree, on the branch {{ inputs.branch }}. The task the change implements is in the file `task.md` in the root of this worktree. Three files there, each of which may be missing, say what to fix:

- `review-findings.md`: the findings of the review that must be fixed. Fix every one.
- `unfixed-findings.md`: the must-fix findings an earlier round could not fix. Try each again.
- `gates.log`: the output of the local gates (`looprail-dev lint all`, `looprail-dev gen --check`, `looprail-dev test affected`), which failed on the change as it stands. Fix what made them fail. The failure is most often near the end.

If all three are missing or empty, change nothing and say so. Fix nothing else: findings that can wait are in `optional-findings.md`, and are not yours.

Follow AGENTS.md and keep the docs matching. Use the `looprail-dev` and `looprail-testing` skills in `.agents/skills/`: run `looprail-dev lint all` and the tests the fixes touch, and `looprail-dev gen --check` if you changed a generated file's source (`looprail-codegen`). Edit files only; do not commit or push.

Test only what the fixes touch: `go test -timeout 120s -run '<tests>' ./<package>` from `looprail/`, inside `nix develop`. Don't run `looprail-dev test affected` or a whole package's suite yourself: the gate after you runs `looprail-dev test affected`. The `-timeout` makes a hung test fail in 2 minutes with every goroutine's stack. Run every test command in the foreground, with a `timeout` shorter than your shell tool's limit, such as `timeout 540 nix develop -c …`. Never send a test run to the background, and never wait on one with a `pgrep -f`, `pkill` or `sleep` loop: `pgrep -f` matches the loop's own command line, so the loop never ends. If a command still ends up in the background, wait for its completion notice, or for the `[exited with code` line at the end of its output file.

When you are done, rewrite `unfixed-findings.md` so that it holds only the findings of `review-findings.md` and of its own earlier text that are still not fixed, each as a `##` heading with its title, then its body and why you could not fix it. Remove the file when every finding is fixed. Leave `review-findings.md`, `optional-findings.md` and `gates.log` alone.

End with a JSON object: `done` is what you changed, and what you could not fix.
