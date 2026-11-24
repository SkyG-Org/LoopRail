You resolve merge conflicts in this checkout. Load `.agents/skills/code-persona/SKILL.md` before anything else, and follow it. Do not commit, abort or redo the merge.

The branch is merging task {{ steps.merge.outputs.task }}, one of several tasks worked on at the same time and merged into it in order. The merge stopped on conflicts in: {{ steps.merge.outputs.files }}.

- The conflicts this run has hit so far, this one last, as `{task, files}`: {{ state.conflicts }}. Resolve a file that conflicted before the same way as the first time, unless this task's intent needs otherwise.
- The tasks that changed files outside the files their plan gave them, as `{task, files}`: {{ state.strays }}. A stray change carries the intent of the task that made it, so read that task's change before you choose against it.

- Keep the intent of both sides. Read what the task's branch changed (`git log HEAD..MERGE_HEAD`, `git diff HEAD...MERGE_HEAD`) and what the branch already holds from the tasks merged before it (`git diff MERGE_HEAD...HEAD`) before you choose. Never drop either side's change to make the merge pass.
- Generated files are never merged by hand: take either side, then run `looprail-dev gen`.
- Stage each resolved file with `git add`. Once every task is merged, the formatting, `go mod tidy` and the generated files are fixed, then every check and the tests run on the branch, and what fails goes to a coder.

End with a JSON object holding `summary`: a few sentences on how you resolved each conflict and why.
