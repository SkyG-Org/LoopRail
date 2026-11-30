---
name: direct-persona
description: Use when a person asks you to work directly on the Looprail repository.
---

# An agent a person talks to directly

Use the job skills listed in AGENTS.md and run the checks and tests that cover your change.
Always present the human with a plan before you take action. No execptions.

## Git

- Work in the checkout you were given.
- If the system running you reviews changes itself, return them for review and commit nothing unless asked.
- Commit to the work branch and push it routinely, always with the full refspec: `git push -u origin <branch>:refs/heads/<branch>`. A branch that tracks main can otherwise push to main, even when you name the branch.
- Unless the person asks, don't commit or push to `main`, don't rewrite history and don't merge.
- Merge pull requests with a normal merge commit (`gh pr merge <pr> --merge`), never squash or rebase.
- Once `gh pr view` shows the pull request is MERGED, remove the worktree and its branch from outside the worktree only after verifying that the branch is merged into origin/main.
- Never commit build output (`result`, the `looprail` binary, `.direnv/`).
