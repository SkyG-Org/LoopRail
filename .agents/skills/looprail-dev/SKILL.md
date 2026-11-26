---
name: looprail-dev
description: Use when you need to format, lint, vet, staticcheck, test or regenerate files in the Looprail repo. It covers the `looprail-dev` command that `nix develop` puts on the PATH, which wraps all of them.
---

# Using `looprail-dev`

`looprail-dev` is in `nix develop` (source: `nix/dev/looprail-dev/`, nushell modules). Run it from anywhere in the repo. Use it instead of typing `gofmt`, `staticcheck` or `go run` of the generator by hand, so you run the same steps the local gates do.

```
looprail-dev check <name>|all [--staged]
looprail-dev check list [--failed [--exit-code]]
looprail-dev hook pre-commit|pre-push
looprail-dev auto-fix list|all|<group>|<fixer>
looprail-dev task init [--feedback <text>]
looprail-dev task failures [--exit-code] [--report]
looprail-dev task broken [--task <text>]
looprail-dev task blocked
looprail-dev diff compute [base] [--fetch]
looprail-dev review findings [--clear] [--exit-code] [--json [--task <text>]]
looprail-dev review followup <issue> <title> <pr>
looprail-dev worktree add <branch> [root]
looprail-dev merge main [--task <text>]
looprail-dev merge broken true|false [--task <text>]
looprail-dev merge commit
looprail-dev merge early [message]
looprail-dev merge settle <message> true|false
looprail-dev worktree remove <path>
looprail-dev branch update-main
looprail-dev branch commit <message> [--issue <n>] [--push]
looprail-dev branch push
looprail-dev branch land
looprail-dev ci check|diagnose|pr-open|run|verdict
looprail-dev parallel plan|strays|overlaps|merge|merged|cleanup
looprail-dev wave prepare|start|next|overlaps|finish
looprail-dev ticket read <issue> [root]
looprail-dev pr open <issue> <title>
looprail-dev pr merge <url>
looprail-dev wave plan <waves> [root]
looprail-dev wave done <waves> <wave>
looprail-dev wave report <waves>
looprail-dev scope read <task> [--issue <n>] [--dir <folder>]
looprail-dev scope print <source> [--dir <folder>]
looprail-dev scope issues <source> [--dir <folder>]
looprail-dev scope filed <key> <number> <url> [--dir <folder>]
looprail-dev scope link <source> [--dir <folder>]
looprail-dev issue create <title> <body> [--area <area>] [--type <type>] [--related <list>]
looprail-dev issue fields <number> --priority <p> --effort <e>
looprail-dev project set <issue> <status>
looprail-dev project file <issue> <type>
looprail-dev project read [status...] [--dir <folder>]
looprail-dev project verdicts [root] [--dir <folder>]
looprail-dev project waves [root] [--dir <folder>]
looprail-dev project move <issue> <status> <comment>
looprail-dev release check [since]
looprail-dev release docs
looprail-dev release version
looprail-dev release build <os> <arch> <version>
looprail-dev release publish <version> <notes>
looprail-dev atlas scan [languages] [--outputs <file>]
looprail-dev atlas report <state-file> [--out <path>]
looprail-dev lint go|nix|all [--watch]
looprail-dev test unit|affected|race|all
looprail-dev gen spec|pages|all [--check]
looprail-dev gen pages --watch
looprail-dev run <looprail args>
looprail-dev demo [home|parallel|foreach|wave|state]
looprail-dev <use> --help
```

- `check` runs read-only named checks: `conflicts`, `docs`, `go-format`, `nix-format`, `vet`, `staticcheck`, `tidy`, `parity`, `generated`, `format`, `std`, `mcp`, `acp`, `shell`, `web`, `tooling`, `nix-build`, `security`, or `all`. `--staged` checks an isolated index export. Each has a hook tier in the registry. Coverage limits are in `docs/checks.md`, and checks never stage for you.
- `hook pre-commit` runs the `commit` tier of checks with `--staged`, and `hook pre-push` the `push` tier and then `test affected`; each reports every failure and exits 1 on any. `nix develop` registers `.githooks`, which calls them, as `core.hooksPath`: "Git hooks" in `docs/checks.md`. Every commit, merge and push `looprail-dev` makes passes `--no-verify`.
- `check list` prints `{"checks":[{"name":...}]}`, every name `check all` runs; `--failed` prints `{"failures":[{"name":...,"file":...}]}`, the checks whose `.tmp/checks/<name>.failure` exists. A check that fails is rerun once: failing both runs writes that file with the rerun's output and exits 1, passing only the rerun writes `.tmp/checks/<name>.flaky` with the first failure and exits 0, and a pass removes the file it did not write. `--exit-code` also exits 1 when any check failed, printing the failure files on stderr.
- `task init` writes `.tmp/task/feedback.md` from `--feedback` followed by the task `merge settle` left (`.tmp/merge/feedback.md`) and the last review's must_fix findings (`.tmp/review/findings.md`), both of which it takes over, only when there is any. The task itself reaches the coder through its brief, so it writes none, and removes a `.tmp/task/task.md` an older version left. It removes `.tmp/task/blocked.md`, old `.tmp/checks/*.failure` and `*.flaky` files and `.tmp/tests.failure`, empties the checkout's scratch folder (`$XDG_CACHE_HOME` or `~/.cache`, then `lrt/<hash of the checkout path>`), and prints `{"base": <tree>, "tmpdir": <folder>}`: the checkout before the coder starts, and that folder. While the folder exists, every `looprail-dev` command run in that checkout sets `TMPDIR` and `GOTMPDIR` to it.
- `task failures` prints `{"failures":[{"name":...,"file":...}]}`: the failed checks, as `check list --failed` does, and `tests` when `.tmp/tests.failure` exists. `--exit-code` prints the files on stderr and exits 1 when any is there, for the implement loop's gate. `--report` prints only `{"failed": <bool>, "report": <text>}`: whether anything failed, and each failure's name, file and the last 100 lines of its output, empty when nothing failed. The implement loop's `failures` step hands it to the fixer's brief. `test all --failure-file` writes `.tmp/tests.failure` before it starts and removes it only when the tests pass.
- `task broken` prints `{"broken": [...]}`: one item when a check or the tests failed, as `task failures` lists them, with `--task`, the failures (each with the end of its output) as `feedback` and the checkout as `worktree`, the inputs `implement.toml` takes; empty otherwise. `verify.toml` runs implement on it.
- `task blocked` passes when `.tmp/task/blocked.md` is missing; otherwise it prints the file on stderr and exits 1, so the implement loop's gate after the coder asks a person.
- `diff compute` writes the change since `base` (by default, or when empty, the merge-base with origin/main; `--fetch` fetches main and the tags first), uncommitted and untracked files included, to `.tmp/diff/changes.diff`, and prints `{"file": ..., "files": [...]}`. It snapshots the checkout through a copy of the index, so the real one is never touched.
- `review findings` prints the review's must_fix findings (`.tmp/review/findings.md`), nothing when there are none. `--clear` removes them before a review; `--exit-code` exits 1 when there are any, for the code loop's gate. `--json` prints `{"open": <bool>, "items": [...]}`, where `items` holds one item of `--task` and the checkout as `worktree` when there are findings, for wave-implement to run `implement.toml` on.
- `review followup` lists the one follow-up issue to file with every finding the reviews left in `.tmp/review/`, by category: `findings.md` (must_fix left unfixed), `optional-findings.md` and `ignored-findings.md`. It prints `{"items": [...]}`, one item of `title`, `body`, `area` (the reviewed issue's `area:` label, else `repo-quality`) and type `follow-up` for `file-issue.toml`, or none when all are empty.
- `issue create` and `issue fields` are file-issue.toml's GitHub side. `issue create` files the issue with its type's labels and issue type and the label `area: <area>`, which it makes when the repository lacks it, adds `--related` under `## Related issues`, and prints `{"url", "number"}`. `issue fields` sets the Priority and Effort issue fields through GraphQL, reads them back, fails when they differ, and prints `{"priority", "effort"}`.
- `project set` puts an issue on the Looprails: Roadmap project (https://github.com/orgs/SkyG-Org/projects/15) when it is not on it, and gives it a Status: Follow Up, Needs Scoping, Ready for Work, Planned Next (Simple), Planned Next (Complex) or Done. It needs a gh token with the `project` scope. `project file` gives a filed issue the Status its file-issue type calls for (follow-up: Follow Up, needs-scoping: Needs Scoping, any other type none), which file-issue.toml runs. `project move` is `project set` and a comment on the issue that says why.
- `project read` writes every open issue of this repository with one of the Statuses (each argument may name several, separated by commas; Planned Next (Simple) and Planned Next (Complex) by default) to `tickets/<n>.md` and `tickets.json` in the folder, `planned-next/` in the run's folder by default, each with its current Status, and prints `{"dir", "count", "items": [{"issue", "title", "status"}]}`. `project verdicts [worktrees_root]` checks the triage agent's `verdicts.json`, each ticket exactly once as simple, complex, needs-scoping or later, which give the Statuses Planned Next (Simple), Planned Next (Complex), Needs Scoping and Ready for Work, with a reason for all but a simple ticket that stays put. It prints `{"simple_count", "moves", "complex"}`: `moves` holds only the tickets whose Status changes, each with the comment that says where and why, and `complex` the complex tickets as `{"issue", "worktrees_root"}` for single-ticket-wave. `project waves` checks the planner's `waves.json`, every simple ticket in one wave, no generated file named and no file shared by two tickets of a wave, and prints `{"items": [{"waves", "worktrees_root"}]}` for wave-tickets. A bad file fails and its problems go to `verdicts.failure` or `waves.failure` beside it, for planned-next.toml's next agent turn.
- `worktree add` fetches main and makes the worktree `root/<branch>` (`root` is `.worktrees` by default) on a new branch from origin/main that tracks nothing, so a plain push never reaches main. The branch becomes one folder name: each run of characters other than letters, digits, `.`, `-` and `_` turns into `-`, so `feature/123/live-trace` lands in `.worktrees/feature-123-live-trace`. A worktree already there on that branch is kept; any other folder there is an error. It prints `{"worktree": <path>}`.
- `merge main` fails on uncommitted or untracked changes or an open merge, fetches main and merges origin/main with `--no-commit`. It prints `{"conflicted": <bool>, "conflicts": [...], "clean": [...]}`: `conflicts` holds one item (`task`, which is `--task`, the task the branch implements, or a line saying none was given; the resolution as `feedback`; the checkout as `worktree`; the conflicted `files`) when the merge conflicted, `clean` one item (the checkout as `worktree`) when it merged cleanly and is open; a fast-forward leaves both empty. `merge broken <conflicted>` prints `{"broken": [...]}`: one item (the same `task`, a fix naming the failed checks as `feedback`, and the `worktree`) when a clean open merge has check failures, empty otherwise. `merge commit` commits the open merge with `git add --all`, and does nothing when none is open. Neither pushes. During an open merge, `diff compute` and the checks diff against origin/main itself.
- `merge early <message>` and `merge settle <message> <conflicted>` are code.toml's merge before the review, and do nothing with an empty message. `merge early` commits an open merge (one the coder finished); otherwise, when the branch does not hold origin/main after a fetch, it commits everything with the message, clears the check failures and merges origin/main with `--no-commit`, printing `{"conflicted": <bool>, "clean": [...]}`. `merge settle` commits a clean open merge with no check failures, and otherwise exits 1, leaving the merge open and the resolution or fix task in `.tmp/merge/feedback.md`.
- `worktree remove` fetches main and refuses, touching nothing, while the branch is not merged into origin/main. It then removes the worktree and deletes the branch only while it is still at the commit it checked. It never reads or moves the local main or the main checkout.
- `branch update-main` fetches main and fast-forwards the local main to origin/main (`merge --ff-only` when main is checked out, so unrelated uncommitted changes are left alone). It is for a person: of the looprails, only `release` moves the local main, which `release check` fast-forwards the same way.
- `branch commit` stages everything and commits it, when anything changed; `--issue <n>` ends the message with ` (#<n>)`. `--push` then pushes the branch to its own name on origin (full refspec), also when nothing was committed, and refuses on main.
- `ticket read`, `pr open` and `pr merge` are single-ticket's GitHub side, through `gh`. `ticket read` reads an open issue as the task, with branch `<bug|chore|feature>/<issue>/<slug>` and its worktree, and, without `--wave`, `merge_main`, the commit message `<title> (#<issue>)` for code.toml's merge before the review. `pr open` pushes the branch and opens a draft pull request that closes the issue, keeping one the branch already has open; a branch with no commit beyond origin/main fails. `pr merge` pushes, marks it ready and merges it with a merge commit, failing unless GitHub reports it merged, then deletes the branch on origin (the local branch stays for `worktree remove`).
- `wave plan`, `wave done` and `wave report` run wave-tickets: the first wave (`16,17;19` style) with an open ticket, whether the next wave should run (exit 1), and a report in `report.md` in the run's folder (`.tmp/waves/` outside a run).
- `branch push` sends the branch to its own name on origin, never to main. `branch land` merges the branch into main with a merge commit and pushes main, with no pull request; wave-implement uses it.
- `ci check`, `ci diagnose`, `ci pr-open`, `ci run` and `ci verdict` are what ci-fix calls. `ci diagnose` gives the fix branch `fix/ci/<short sha>` and its worktree, or no item when main's CI is green. `ci run` dispatches `main-checks` on the branch and waits; `ci verdict` fails while problems remain.
- `parallel plan`, `parallel strays`, `parallel overlaps`, `parallel merge`, `parallel merged` and `parallel cleanup` are what parallel-implement calls. `plan` makes the branch's worktree from origin/main and one `<branch>--<id>` worktree per task, lists a task's `files` and the other tasks' after its text, and its `checkout` output holds one item of that worktree and every task as one, for `verify.toml` once they are merged. `strays` appends to the run state's `strays` the files each task's worktree changed, committed or not, that its `files` do not cover, leaving out the generated files, and never fails for them. `overlaps` prints the run state's `strays` and `conflicts` as one JSON text, which `wave overlaps` takes as one word. `merge` merges the task branches in list order and leaves a conflict open, appending it to the run state's `conflicts`. `merged` exits 1 while a merge is open or a task branch is not merged. `cleanup` removes the task worktrees and branches once merged.
- `wave prepare`, `wave start`, `wave next`, `wave overlaps` and `wave finish` are what wave-implement calls. `prepare` names the scope folder, `scope` in the run's folder, that plan-waves plans in. `start` saves the plan from that folder (`--scope`) and makes the work branch's worktree, and its item hands `--task`, the task the branch implements, on to the review and to merge-main. `next` prints the first unmerged wave as parallel-implement inputs, each task with its `files`. `overlaps` appends a wave's strays and conflicts, from parallel-implement's `overlaps` output in each `w` entry, to the run state, tagged with the wave. `finish` records a wave as merged and exits 1 while a later wave remains.
- `scope read`, `scope print` and `scope issues` run plan-waves. They work in a scope folder: `--dir`, else `scope` in the run's folder (`$LOOPRAIL_CURRENT_RUN_DIR`), else `.tmp/scope`, so runs at the same time never read or clear each other's plan.
  - `scope read` takes the task as text or an open issue with its comments, writes `task.md` in the scope folder, clears the earlier plan there and prints `{"source", "title", "dir"}`.
  - `scope print` checks the planner's `plan.json` (waves numbered from 1, each task with its type and files, no generated file among them, no file in two tasks of one wave, a folder a task names counting as every file in it), writes `plan.md` beside it with a warning for a task that names more than three times the median number of files of its wave, and prints `{"file", "waves", "tasks", "plan"}`. A bad plan fails and writes `plan.failure` there for the planner.
  - `scope issues` lists the issues that file the plan, a parent, one per wave and one per task, as `file-issue.toml` takes them, each with a `key` (`parent`, `wave-<n>`, `task-<id>`). It prints `{"items": [...]}` and clears what an earlier run recorded as filed.
  - `scope filed` records the issue filed for a key in `filed/` in the scope folder.
  - `scope link` makes each wave a sub-issue of the parent and each task one of its wave, names them by number in the bodies, and prints `{"url", "waves"}`, where `waves` is the string wave-tickets takes, such as `16,17;19,20,21`.
- `release check`, `release docs`, `release version`, `release build` and `release publish` run the release looprail. `release check` fails unless the checkout is a clean main, fetches main and the tags, fast-forwards main, and prints `{"previous", "base", "changed", "paths", "docs"}`: the last published `looprail-` release on GitHub, the base (`since`, else that release, else the first commit), whether `looprail/`, `docs/looprail-install.md`, `flake.nix`, `flake.lock` or `nix/` changed since it, and one docs-sync item against the base when they did. `release docs` commits what docs-sync changed on main and pushes main. `release version` builds `.#looprail` with Nix and prints `{"version", "targets"}`, the version its binary reports (refusing a dirty one) and the systems to build. `release build` writes the static binary `.tmp/release/dist/looprail-<os>-<arch>` with that version. `release publish` checks HEAD is the version's commit, writes `SHA256SUMS`, creates the GitHub release `looprail-<version>` marked latest with the notes and the binaries, and prints `{"url"}`.
- `atlas scan` and `atlas report` run code-atlas.toml. `atlas scan` classifies the tracked files by extension, and files with none by shebang, skipping prose and data, and prints `found_languages=<JSON list of {name, files, pathspecs, dirs}>` for `$LOOPRAIL_STATE_UPDATES`, kept to the comma-separated `languages` when given; it fails when none is left, and `--outputs` appends `count=<n>` to that file. `atlas report` reads the run's state file, merges each alias's `from` node into its `to`, drops links with a missing end (saying how many on stderr), and writes one self-contained page from `atlas.html` to `--out` (`.tmp/reports/code-atlas.html` by default), printing `file=`, `nodes=` and `links=` lines.
- The git commands that change refs retry while another git process holds a lock, since parallel tickets share one repository.
- Where its code lives, and the packages file it reads, are in "Where code goes" in `docs/development.md`.
- `auto-fix` runs the auto-fix registry in `autofix.nu`: commands that only rewrite files so a check passes, each with its group and the check that verifies it. `go-format` (`gofmt -w`), `tidy` (`go mod tidy`) and `generated` (`looprail-dev gen`) make the `go` group, run in that order; `nix-format` (`nixpkgs-fmt`) the `nix` group. `list` prints `{"groups":[{"name":...}]}` for `auto-fixes.toml`'s `for_each`; a group or a fixer's name runs it; `all` (the default) runs every group in turn. A fixer that fails prints its error and the others still run, and the command exits 0: the check it names reports it. A new fixer is one registry entry plus its completion, and the `tooling` check fails when a fixer names a check that does not exist.
- `lint` is for people: it runs the registry's formatters (`go-format`, `nix-format`), then `go vet` and `staticcheck`, which only report. Every step runs even when one fails, and the exit code is non-zero if any failed. Fix what the report names by hand and run it again. `--watch` reruns on every change. The looprails run `auto-fix` and the checks instead.
- `run` builds looprail from the checkout into `.direnv/bin` and runs it with the arguments. `demo` runs a dummy looprail from `looprail/internal/cli/testdata/demo` in web mode, for trying the live page: `home` (the default) is a smart-home pipeline with a haiku agent gate and two shell steps, `parallel` splits a request into six sub-asks that run at once, with one shell gate failing on purpose so a person has to answer. They need `claude-agent-acp` and cost a few small haiku turns. `foreach` runs a dummy rollout of shell and shell-gate steps that shows for_each in every shape, with looprail steps three levels deep and a probe that loops back once, and costs no agent turns. `wave` runs a dummy single-ticket-wave of shell, shell-gate and looprail steps nested four deep, three waves of 3, 4 and 2 tasks with a merge conflict, two ci failures and a review that loop back once, and costs no agent turns either. `state` runs the ship-tickets looprail, shell steps nested two deep that declare `[state]` and change it as they go: it plans three tickets, runs single-ticket on each, and each runs checks; ticket 415 goes round fix and clean three times. It costs no agent turns, and it is the demo to try the live page's State view on.
- `test` and `gen` are in the `looprail-testing` and `looprail-codegen` skills.

After a change to `nix/dev/looprail-dev/*.nu`, re-enter `nix develop`: "Environment" in `docs/development.md` says why.

If you add or rename a mode or flag in `nix/dev/looprail-dev/`, update the completions in `nix/dev/completions/` and this file.
