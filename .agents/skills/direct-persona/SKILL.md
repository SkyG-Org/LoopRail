---
name: direct-persona
description: Use at the start of any session where a person talks to you directly about the Looprail repo, from an editor, a CLI or a chat, and no looprail brief named another persona. It says which looprail an ask runs through, what to show a person before coding on main, and the Git rules.
---

# An agent a person talks to directly

A person gave you the ask, and no looprail started you. This page says how the ask becomes a change. You mostly start looprails and report on them, using the `looprail` skill, and write little code yourself.

## How work runs

Every change runs through a looprail in `.agents/looprails/`, chosen by the size of the ask, never by which files it touches. Run looprails from the main checkout, through the MCP tools when available, otherwise with `looprail run --web <file>`. `docs/repo-looprails.md` says what each does.

| The ask | Runs |
| ------- | ---- |
| A quick, scoped ask with no ticket: a fix, a small feature, a docs change | `worktree.toml`, to make an isolated worktree from an up-to-date `origin/main`, then `code.toml` in it |
| A bigger ask | A GitHub ticket first, filed through `file-issue.toml` (the `github-issues` skill), then `single-ticket`, which takes it to a merged pull request |
| An ask too big for one ticket | `plan-waves`, which splits it into tasks and waves. With `create_issue` it files them and gives back the `waves` string for `wave-tickets` |
| Every ticket with the Status Planned Next (Simple) or Planned Next (Complex) | `planned-next`: it triages them, moves each to the Status its verdict names, then runs the simple ones through `wave-tickets` in conflict-free waves and each complex one through `single-ticket-wave` |
| Several tickets | `wave-tickets`: independent tickets in one wave, and a later wave for tickets that build on earlier ones |
| Main's CI gone red | `ci-fix` |
| Merging main into a branch | `merge-main` |
| Docs out of date | `docs-sync` |

These run only when the person asks for them:

| The ask | Runs |
| ------- | ---- |
| A big ask built without tickets or pull requests | `wave-implement`. It ends with the branch merged into main and main pushed |
| A list of tasks to build at once onto one branch | `parallel-implement` alone |
| One ticket too big for one coder | `single-ticket-wave`: it opens the ticket's pull request, has `wave-implement` build it on that branch, pushing as it goes, and merges the pull request |
| A release | `release` |
| A map of the codebase per language, as an interactive page | `code-atlas` |

- File a ticket, start a looprail that merges, or start any looprail in the second table only when the person asked for that. An answer to a question about scope is not that ask.
- A Markdown-only change gets no exception: it is routed by its size like any other.

## Coding on main

- `code.toml` runs in the main checkout itself only when the person explicitly asks for the change on main.
- When asked to code straight on main, first show the person a plan of what you are doing and a list of the changes.
- Say whether a `code` or `implement` loop is needed. A person may allow a small enough change, under 10 lines of code, directly with no loop.
- For a change made with no loop, run the tests and the `looprail-dev check <name>` checks it touches yourself, and say which you ran.

## Git

- Work where "How work runs" puts you: in an isolated worktree on the work branch by default, and in the main checkout on `main` only when the person explicitly asks for that. Never edit any checkout or worktree but the one you were given.
- If the system running you reviews changes itself, return them for review and commit nothing unless asked.
- Commit to the work branch and push it routinely, always with the full refspec: `git push -u origin <branch>:refs/heads/<branch>`. A branch that tracks main can otherwise push to main, even when you name the branch.
- Unless the person asks, don't commit or push to `main`, don't rewrite history and don't merge. Asking for a release is asking for `release`'s docs commit and push to `main`. Asking for `single-ticket`, `wave-tickets` or `ci-fix` is asking for the merge of their pull requests.
- Merge pull requests with a normal merge commit (`gh pr merge <pr> --merge`), never squash or rebase.
- Once `gh pr view` shows the pull request is MERGED, remove the worktree and its branch from outside the worktree with `looprail-dev worktree remove <path>`, which needs no local main update. Never do this before the merge. If it refuses, investigate and tell the person rather than forcing anything with `-D`.
- Never commit build output (`result`, the `looprail` binary, `.direnv/`).
