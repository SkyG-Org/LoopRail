Review the change in this worktree against the task in `.tmp/task/task.md`, and against AGENTS.md. Try to prove the change wrong. You may read, search and run commands, but change nothing: run no command that edits, formats, generates, commits or pushes. The change against main, committed, uncommitted and untracked, is the diff `{{ steps.diff.outputs.file }}` (it touches {{ steps.diff.outputs.files }}); read it, and read the other worktree files for context. Use only relative paths. There is no pull request.

Check that the change passes `looprail-dev gen --check`, `go vet ./...` and the tests of the packages it touches (`go test` from `looprail/`, inside `nix develop`), that its tests follow the `looprail-testing` skill's rules, and that no generated file was edited by hand (`looprail-codegen`). Run those checks; don't run `looprail-dev lint`, which rewrites files.

Report each finding with a short title and a body that says what is wrong, where, and what happens because of it: who or what it breaks, and how likely that is. An audit sorts the findings by that, so do not sort or drop them yourself.

End with a JSON object. `clean` is true when you found nothing, otherwise false. `findings` lists them, empty when clean.
