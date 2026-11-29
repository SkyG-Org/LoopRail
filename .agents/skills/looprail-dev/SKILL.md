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
looprail-dev worktree add <branch> [root] [--base <ref>]
looprail-dev worktree remove <path>
looprail-dev ticket read <issue> [root]
looprail-dev pr open <issue> <title>
looprail-dev pr merge <url>
looprail-dev scope read [task] [--issue <n>]
looprail-dev scope print|issues|link [source] --title <t> --summary <s>
looprail-dev wave report <waves>
looprail-dev diff [remote/branch] [--base <rev>]
looprail-dev scratch
looprail-dev merge start [message]
looprail-dev merge settle <message> <conflicted>
looprail-dev lint go|nix|all [--watch]
looprail-dev test unit|affected|race|all [--json] [--state]
looprail-dev gen spec|pages|all [--check]
looprail-dev gen pages --watch
looprail-dev run <looprail args>
looprail-dev demo [home|parallel|foreach|wave|state]
looprail-dev <use> --help
```

Use `auto-fix toml-format` to format TOML, and `check toml-format` and `check toml-lint` to check it.

See [Repository checks](../../../docs/checks.md) for checks, Git hooks and auto-fixes. [Development](../../../docs/development.md) covers linting, testing and generation.

`branch update-main` fetches origin/main and fast-forwards local main.

`branch start` prints `{"base": "<sha>"}` for the code loop: with `--base` the merge base of that revision with HEAD, committing nothing; without it, it commits everything first when anything changed, then prints HEAD. `diff --base <rev>` prints the change since that revision, with the changes a merge of origin/main brought left out.

`ticket read`, `worktree`, `branch commit` and `pr` are the git and GitHub steps of `.agents/looprails/single-ticket.toml`. Every push names the full refspec, so none can reach main.

`scope` holds the long steps of `.agents/looprails/plan-waves.toml`: `read` the task, `print` (with `--record`) checks the planner's plan, `issues` lists the issues that file it and `link` makes them sub-issues.

`wave report` writes the report of `.agents/looprails/wave-tickets.toml`: each wave's tickets and whether they are closed. Its other steps are `gh` and `jq` inline.

`merge start` and `merge settle` are the merge steps of `.agents/looprails/merge-main.toml`: `start` commits the work and merges origin/main without committing, and `settle` commits a clean merge every check passed on, or prints what the coder must fix.

After a change to `nix/dev/looprail-dev/*.nu`, re-enter `nix develop`: "Environment" in `docs/development.md` says why.

If you add or rename a mode or flag in `nix/dev/looprail-dev/`, update the completions in `nix/dev/completions/` and this file.
