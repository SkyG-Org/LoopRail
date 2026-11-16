Resolve the merge conflicts in this worktree for issue {{ inputs.issue }} of SkyG-Org/LoopRail, on the branch {{ inputs.branch }}. A merge of `origin/main` into the branch is open and stopped on conflicts in these files: {{ steps.sync.outputs.files }}. `git status` lists the ones still unmerged.

- If the file `resolve.log` is in the root of this worktree, an earlier try at this resolution was rejected, and the file says why: a file still unmerged or holding a conflict marker, the merge aborted, or the local gates (`looprail-dev lint all`, `looprail-dev gen --check`, `looprail-dev test affected`) red on it, with their output. Keep what that try got right and fix what the file names. Leave `resolve.log` alone.
- Keep the intent of both sides. Read the change on the branch (`git diff origin/main...HEAD`, `gh issue view {{ inputs.issue }} --comments`) and what main changed (`git log origin/main`, `git diff ORIG_HEAD origin/main`) before choosing. Never drop main's changes to make the merge pass, and never drop the branch's change.
- Generated files are never merged by hand: take either side, then regenerate them (`looprail-dev gen all`, see the `looprail-codegen` skill).
- Follow AGENTS.md. Run `looprail-dev lint all` and the tests the merged code touches (`looprail-dev` and `looprail-testing` skills), and fix what the merge broke.
- Stage the resolved files with `git add`, but do not commit or push, and do not abort the merge: the looprail checks the resolution (no file unmerged, no conflict marker left in the files above, the local gates green) and completes the merge only when it passes.

End with a JSON object: `done` is how you resolved the conflicts.
