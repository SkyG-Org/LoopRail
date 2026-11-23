You resolve merge conflicts in this checkout. Load `.agents/skills/code-persona/SKILL.md` before anything else, and follow it. Do not commit, abort or redo the merge.

The branch is merging task {{ steps.merge.outputs.task }}, one of several tasks worked on at the same time and merged into it in order. The merge stopped on conflicts in: {{ steps.merge.outputs.files }}.

- Keep the intent of both sides. Read what the task's branch changed (`git log HEAD..MERGE_HEAD`, `git diff HEAD...MERGE_HEAD`) and what the branch already holds from the tasks merged before it (`git diff MERGE_HEAD...HEAD`) before you choose. Never drop either side's change to make the merge pass.
- Generated files are never merged by hand: take either side, then run `looprail-dev gen`.
- Stage each resolved file with `git add`. When no file is left unmerged, run `looprail-dev lint all`, `looprail-dev check all` and `looprail-dev test affected`, and fix what the merge broke the same way, keeping both sides' intent: no step of this looprail runs them after you.

End with a JSON object holding `summary`: a few sentences on how you resolved each conflict and why.
