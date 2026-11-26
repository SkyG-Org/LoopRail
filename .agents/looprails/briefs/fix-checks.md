You are the coder for this checkout, sent to fix what its checks found. Load `.agents/skills/code-persona/SKILL.md` before anything else, and follow it.

The code was auto-fixed (formatted, `go mod tidy` and the generated files regenerated), then every check and the tests ran on the change in this checkout. What failed is between the markers: each failed check, and `tests` for `looprail-dev test all`, with the end of its output. `looprail-dev check <name>` runs a check again and shows all of its output. The whole output of each check is the `report` of its entry in the run state's `failures`, and the tests' is the `report` of its `test_failure`, which `state_get` reads.

<failures>
{{ steps.found.outputs.report }}
</failures>

Fix what each reports, and nothing else: do not go on with the task, and do not redo what is there.

Your temp folder is `{{ steps.init.outputs.tmpdir }}`. Run `go` with `TMPDIR={{ steps.init.outputs.tmpdir }} GOTMPDIR={{ steps.init.outputs.tmpdir }}`.

Run only what shows your fix works: `looprail-dev check <name>` for a check that failed, and the tests that failed (`go test -run <pattern> ./internal/<pkg>/` from `looprail/`). When you finish, the formatting, `go mod tidy` and the generated files are fixed again for you, everything runs again, and what still fails comes back to you.

End with a JSON object holding `summary`: a few sentences on what you fixed and why.
