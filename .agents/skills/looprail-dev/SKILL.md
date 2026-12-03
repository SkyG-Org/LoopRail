---
name: looprail-dev
description: Use when you need to format, lint, vet, staticcheck, test or regenerate files in the Looprail repo. It covers the `looprail-dev` command that `nix develop` puts on the PATH, which wraps all of them.
---

# Using `looprail-dev`

`looprail-dev` is in `nix develop` (source: `nix/dev/looprail-dev/`, nushell modules). Run it from anywhere in the repo. Use it instead of typing `gofmt`, `staticcheck` or `go run` of the generator by hand, so you run the same steps the local gates do.

```
looprail-dev check <name>|all [--staged] [--json] [--state]
looprail-dev check list
looprail-dev hook pre-commit|pre-push
looprail-dev auto-fix list|all|<group>|<fixer>
looprail-dev branch update-main
looprail-dev branch commit <message> [--issue <n>] [--push]
looprail-dev branch start [--base <rev>] [--message <msg>]
looprail-dev worktree add <branch> [root] [--base <ref>] [--issue <n> --title <t>]
looprail-dev worktree remove <path> [--into <ref>]
looprail-dev ticket read <issue> [root] [--base <branch>] [--prefix <name>] [--reuse <branch>]
looprail-dev ticket pr <issue>
looprail-dev pr open <issue> <title> [--base <branch>] [--empty]
looprail-dev pr merge <url> [--close <issue>] [--close-if <true|false>]
looprail-dev pr scrap <url> [--comment <text>]
looprail-dev scope read [task] [--issue <n>]
looprail-dev scope print|issues|link [source] --title <t> --summary <s> [--parent <n>]
looprail-dev wave open <waves> [--base <branch>]
looprail-dev wave report <waves> [--base <branch>]
looprail-dev wave close <wave_issues> <waves> [--base <branch>]
looprail-dev followup list [root]
looprail-dev followup check|close|report [--sha <sha>]
looprail-dev followup items <answer> [--sha <sha>]
looprail-dev planned list [root]
looprail-dev planned triage [root] [--checkout <path>] [--sha <sha>]
looprail-dev planned check <tickets...> [--summary <s>]
looprail-dev planned umbrella <answer> <tickets...> [--summary <s>]
looprail-dev planned closes <url> <issues...>
looprail-dev planned done <url> <umbrella> <tickets...>
looprail-dev release check [since]
looprail-dev release docs|build
looprail-dev release publish <version> <dir> <notes>
looprail-dev fix-main status [root]
looprail-dev fix-main push <worktree> <commit> [url]
looprail-dev fix-main report
looprail-dev diff [remote/branch] [--base <rev>]
looprail-dev scratch
looprail-dev merge start [message] [--remote <ref>]
looprail-dev merge settle <message> <conflicted> [--remote <ref>]
looprail-dev lint go|nix|all [--watch]
looprail-dev test unit|affected|race|all [--json] [--state]
looprail-dev gen spec|pages|all [--check]
looprail-dev gen pages --watch
looprail-dev run <looprail args>
looprail-dev demo [home|parallel|foreach|wave|state]
looprail-dev <use> --help
```

Use `auto-fix toml-format` to format TOML, and `check toml-format` and `check toml-lint` to check it.

See [Repository checks](../../../docs/contributing/checks.md) for checks, Git hooks and auto-fixes. [Development](../../../docs/contributing/development.md) covers linting, testing and generation.

`branch update-main` fetches origin/main and fast-forwards local main.

`branch start` prints `{"base": "<sha>"}` for the code loop: with `--base` the merge base of that revision with HEAD, committing nothing; without it, it commits everything first when anything changed, then prints HEAD. `diff --base <rev>` prints the change since that revision, with the changes a merge of origin/main brought left out.

`ticket read`, `worktree`, `branch commit` and `pr` are the git and GitHub steps of `.agents/looprails/single-ticket.toml`. Every push names the full refspec, so none can reach main.

single-ticket runs `pr open --empty` right after making the worktree, so the draft pull request is open for the whole code loop; `--empty` commits an empty commit for a branch with none yet.

`--base` on `ticket read` and `pr open` aims a change at another branch than main, whose pull request has no closing keyword. `pr open` then links the branch to the issue before its first push, so the pull request shows in the issue's Development box. `pr merge --close <issue>` closes the issue after the merge. `worktree remove --into` checks that branch for the merge instead of origin/main. `.agents/looprails/single-ticket-wave.toml` uses them.

`ticket pr` finds the open pull request an issue already has, into any branch, for single-ticket to ask a person whether to reuse it. `ticket read --reuse <branch>` continues on that branch: the worktree starts from `origin/<branch>`, and its `catch_up` item has merge-main.toml merge the base in with `resolve` before the work starts. `pr open` moves a kept pull request to `--base` when it goes elsewhere. `pr scrap` closes a pull request a person chose not to reuse and deletes its branch on origin and here, with its worktree.

`worktree add --issue --title` records the issue on the branch, and every commit `looprail-dev` makes there but the merge of origin/main then starts with `(issue-<n>): <title>` and ends with `(#<n>)`, through `commit-message` in `shared.nu`; `branch commit --issue` only names the issue on a branch with none recorded. "Environment" in `docs/contributing/development.md` gives the format.

`scope` holds the long steps of `.agents/looprails/plan-waves.toml`: `read` the task, `print` (with `--record`) checks the planner's plan, `issues` lists the issues that file it and `link` makes them sub-issues, and prints the task issues as `waves` and the wave issues as `wave_issues`. With `--parent <n>` they file no parent and nest the waves under issue `n`.

`wave open` lists the tickets of `.agents/looprails/wave-tickets.toml` not landed: into main a ticket is landed once its issue is closed; with `--base <branch>` other than main, once its issue is closed or its pull request into that branch is merged, which covers a merge whose close failed.

`wave report` writes its report: each wave's tickets and their state, CLOSED or MERGED on such a base. `wave close` closes, as completed, each wave issue whose tasks have all landed; `<wave_issues>` names one per wave, in wave order, such as `538;536`. Its other steps are `gh` and `jq` inline.

`followup` holds the steps of `.agents/looprails/merge-followups.toml`:

- `list` lists the open issues whose Status on the Looprails: Roadmap project is Follow Up, and checks out origin/main on a detached HEAD to verify them against.
- `check` checks the grouper's groups and prints the plan.
- `items` turns each group into file-issue.toml's inputs once a person answers `file`.
- `close` closes the follow-ups the new issues merged and those found obsolete.
- `report` writes the report to `.tmp/merge-followups/` from file-issue.toml's outputs. The `file` step appends them to the run state in item order, and the report matches them to the groups by that order.
- `worktree remove` removes the detached checkout too.

`planned` holds the steps of `.agents/looprails/planned-next-simple.toml` and `.agents/looprails/ticket-batch.toml`. Each is safe to run again.

- `list` lists the open issues whose Status on the Looprails: Roadmap project is Planned Next (Simple), but those titled `[Needs Scoping]`, and checks out origin/main on a detached HEAD for the agents to read.
- `triage` applies the triager's verdicts from the run state. It retitles a ticket that needs scoping `[Needs Scoping] <title>` and moves one too complex to Planned Next (Complex), each with one comment, and prints the ready tickets as ticket-batch's one item, or none.
- `check` checks the planner's waves, every ready ticket in exactly one wave and no two tickets of a wave sharing a file, and prints them as `wave-tickets` takes them.
- `umbrella` turns them into the batch issue file-issue.toml files once a person answers `run`.
- `closes` adds a `Closes #<n>` line per ticket to the master pull request's body.
- `done` comments on each ticket with its link and sets the tickets and the batch issue to Done.

`pr merge --close-if false` leaves the issue of `--close` open, which `single-ticket` passes from its `close` input.

`release` holds the steps of `.agents/looprails/release.toml`. `check` stops a release of a main that did not change, whose date has a release or whose checks are not green. `build` builds the `looprail-release` package and checks its version, and `publish` creates the GitHub release. `docs`, which the release does not run, commits and pushes on main what a docs-sync run by hand changed. "Releasing" in `docs/contributing/development.md` covers it.

`fix-main` holds the steps of `.agents/looprails/ci-fix.toml`. `status` reads `main-checks` on origin/main's last commit and, when it is red, checks the commit out in `<root>/ci-fix` and builds the fixer's task from the failed jobs' logs. `push` reads the run state's `failures` and pushes the fix straight to main only when they are empty, the fixer changed something and main has not moved. `report` reads the state and prints the outcome. "ci-fix" in `docs/contributing/development.md` covers it.

`merge start` and `merge settle` are the merge steps of `.agents/looprails/merge-main.toml`: `start` commits the work and merges origin/main without committing, and `settle` commits a clean merge every check passed on, or prints what the coder must fix. With its `resolve` input, merge-main.toml runs the coder on that itself and commits the finished merge.

`looprail-dev` runs the main checkout's scripts, not your worktree's: "Environment" in `docs/contributing/development.md` says how to run a branch's scripts instead.

If you add or rename a mode or flag in `nix/dev/looprail-dev/`, update the completions in `nix/dev/completions/` and this file.
