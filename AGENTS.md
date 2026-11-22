# Agent guidelines

This file is what an agent needs for any work on this repo. A skill covers each narrower job, and points to the doc that holds the detail.

## How work runs

Every change runs through a looprail in [.agents/looprails/](.agents/looprails/), chosen by the size of the ask, never by which files it touches. Run looprails from the main checkout, through the MCP tools when available, otherwise with `looprail run --web <file>`. [The repo's looprails](docs/repo-looprails.md) says what each does.

- **Coding on main?** if asked to code straight on main branch, always present the human a plan of what you are doing and a list of changes. Verify if a `code` or `implement` loop is needed. Some small enough changes (under 10 lines of code) may be allowed by the human directly without a loop.
- **A quick, scoped ask** (a fix, a small feature, a docs change, with no ticket) runs `worktree.toml` to make an isolated worktree from an up-to-date `origin/main`, then `code.toml` in it. Only when the human explicitly asks for the change on main does `code.toml` run in the main checkout itself.
- **A bigger ask** becomes a GitHub ticket first, filed through `file-issue.toml` (use the `github-issues` skill), then runs through `single-ticket`, which takes it to a merged pull request.
- **An ask too big for one ticket** runs through `plan-waves` first, which splits it into tasks and waves. With `create_issue`, it files them and gives back the `waves` string for `wave-tickets`.
- **Several tickets** run through `wave-tickets`: independent tickets in one wave, and a later wave for tickets that build on earlier ones.
- **A big ask the human wants built without tickets or pull requests** runs `wave-implement`, only when they ask for it. It ends with the branch merged into main and main pushed. A list of tasks the human gives, to build at once onto one branch, runs `parallel-implement` alone.
- **One ticket too big for one coder** runs through `single-ticket-wave`, only when the human asks for it: it opens the ticket's pull request first, has `wave-implement` build it on that branch, pushing as it goes, and merges the pull request.
- **Main's CI gone red** runs `ci-fix`.
- **Merging main into a branch** runs `merge-main`, **docs out of date** run `docs-sync`, and **a release**, when the human asks for one, runs `release`.
- **An agent already running as a step of a looprail** does that step's work itself, in the checkout it was given. It never starts another looprail and never files a ticket to hand its task on.

## Environment

- Work inside `nix develop`, and use its tools rather than system tools.
- Use `looprail-dev` for checks, lint, tests and generating.
- After a change to `nix/dev/looprail-dev/*.nu`, re-enter `nix develop`.

## Skills

Load the skill for the job before you start it.

| Job                                                             | Skill              |
| --------------------------------------------------------------- | ------------------ |
| Writing or moving Go or Nix code                                | `looprail-code`    |
| Running `looprail-dev`                                          | `looprail-dev`     |
| Choosing or writing tests                                       | `looprail-testing` |
| Changing the file format, the `--std` protocol or the MCP tools | `looprail-codegen` |
| Filing a GitHub issue                                           | `github-issues`    |
| Running a looprail                                              | `looprail`         |

## Checks before you finish

Inside `nix develop`, run:

- `looprail-dev check all`
- `looprail-dev lint all`
- `looprail-dev gen --check`
- `looprail-dev test affected`

[Repository checks](docs/checks.md) says what each check covers. An agent running as a looprail step whose looprail runs these after it, as the implement loop's coder, skips this last pass and runs only what targets its change.

## Behaviour you must not break

`check format`, `std`, `mcp`, `acp`, `shell` and `generated` exercise the format and load rules, the protocols, the opaque harness argv and the shell environment contracts. Passing them does not prove backwards compatibility. Review an intentional contract change explicitly.

- Any change to the looprail file format, as [LRP-0000](docs/spec/proposals/0000.md) defines it, needs an LRP that specifies it before anything is implemented. With no LRP for it, implement nothing: stop and ask the human for help.
- An agent running as a looprail step stops by writing what it needs and why to `.tmp/task/blocked.md`, changing nothing else, and ending its step. The run then asks a person.

## Docs

Update the matching doc in the same change. [Which doc to update](docs/development.md#which-doc-to-update) maps a change to its doc.

- A Markdown file stays under 300 lines, unless there is a really good reason. `looprail-dev check docs` enforces it, and lists the files let off.
- Each file opens by saying what it covers, and covers nothing else.
- Each fact has one home. Another file links to it and does not restate it.
- `README.md` is a map of the docs. It holds no detail of its own.
- This file holds what an agent needs for most work. Anything narrower goes in a skill, and a skill points to the human-facing doc instead of copying it.
- Use tables for lookups and flat bullets for rules. Keep a paragraph to three sentences.
- Define a term once, in `docs/glossary.md`, and link it there on its first use in a page.
- Every doc is reachable from the tables in `README.md`.
- Never edit a generated file by hand: the pages of `docs/spec/`, `looprail.schema.json`, the marked tables of `PROTOCOL.md`, `MCP.md` and `docs/telemetry.md`, and the marked copies of `docs/examples/` files in `README.md` and `docs/examples.md`. Change its source and run `looprail-dev gen`.
- State these rules nowhere else.

## Git

- Work where "How work runs" puts you: in an isolated worktree on the work branch by default, and in the main checkout on `main` only when the human explicitly asks for that. Every ask is routed by its scope, never by the files it touches: a Markdown-only change gets no exception. Never edit any checkout or worktree but the one you were given. If the system running you reviews changes itself, return them for review and commit nothing unless asked.
- Commit to the work branch and push it routinely, always with the full refspec: `git push -u origin <branch>:refs/heads/<branch>`. A branch that tracks main can otherwise push to main, even when you name the branch.
- Unless the human asks, don't commit or push to `main`, don't rewrite history and don't merge. Asking for a release is asking for `release`'s docs commit and push to `main`. Starting `single-ticket`, `wave-tickets` or `ci-fix` is asking for the merge of their pull requests.
- Merge pull requests with a normal merge commit (`gh pr merge <pr> --merge`), never squash or rebase.
- Once `gh pr view` shows the pull request is MERGED, update the local main, then remove the worktree and its branch from outside the worktree: `git worktree remove <path>` and `git branch -d <branch>`. Never do this before the merge. If `-d` refuses, investigate and tell the human rather than forcing with `-D`.
- Never commit build output (`result`, the `looprail` binary, `.direnv/`).
