# The repo's looprails

This page covers the looprails in `.agents/looprails/`, which do the work on this repo. When to run which is in [AGENTS.md](../AGENTS.md#how-work-runs).

## Running them

- Run them from the main checkout, inside `nix develop`.
- Their shell steps call only `looprail-dev`, except the three ticket looprails, whose shell steps call `python3 .agents/looprails/scripts/tickets/...` and `gh`. [Development](development.md#environment) says when to re-enter the shell.
- Nothing commits or pushes unless the table says so. Only `ci-fix.toml` waits on GitHub CI.
- The coder agents keep one session per ticket or task, with `lifetime = "item"`, and wave-implement's fixer one per run. The other agents get one per step.

```
looprail run .agents/looprails/worktree.toml '{"branch": "feature/123/named-agents"}'
looprail run .agents/looprails/code.toml '{"task": "Add a --json flag to looprail validate", "worktree": ".worktrees/feature-123-named-agents"}'
looprail run .agents/looprails/single-ticket.toml '{"issue": 123}'
looprail run .agents/looprails/plan-waves.toml '{"issue": 123, "create_issue": true}'
looprail run .agents/looprails/wave-implement.toml '{"task": "Add a --json flag to every command"}'
looprail run .agents/looprails/single-ticket-wave.toml '{"issue": 123}'
looprail run .agents/looprails/wave-tickets.toml '{"waves": "16,17;19,20,21"}'
looprail run .agents/looprails/merge-main.toml '{"worktree": ".worktrees/feature-123-named-agents"}'
looprail run .agents/looprails/docs-sync.toml '{"against": ""}'
looprail run .agents/looprails/release.toml
looprail run .agents/looprails/ticket-review.toml '{"repo": "SkyG-Org/LoopRail", "discussion": 215}'
looprail run .agents/looprails/ticket-apply.toml '{"repo": "SkyG-Org/LoopRail", "decisions": "decisions.json", "dry_run": false}'
looprail run .agents/looprails/ticket-triage.toml '{"repo": "SkyG-Org/LoopRail", "issue": 123}'
```

## What each does

| File                 | What it does                                                                                                     |
| -------------------- | ---------------------------------------------------------------------------------------------------------------- |
| `checks.toml`        | Runs every `looprail-dev check` at once. A failed check leaves `.tmp/checks/<name>.failure`.                     |
| `implement.toml`     | An Opus coder does `task` in `worktree`; lint runs, then every check and the tests at once. Failures go back to it at most 20 times, then a person is asked. |
| `review.toml`        | A Sonnet review against main. An audit sorts findings into `must_fix`, `optional_fix` and `ignore`.              |
| `code.toml`          | `implement.toml`, then, with `merge_main`, a merge of origin/main, then `review.toml`. Must_fix findings go back once, then a person is asked. |
| `worktree.toml`      | Makes `<worktrees_root>/<branch as one folder name>` on a new branch from an up-to-date origin/main, or from `base`, tracking nothing. |
| `merge-main.toml`    | Merges origin/main into a clean checkout's branch and commits. Conflicts and broken checks go to `code.toml`. Never pushes. |
| `docs-sync.toml`     | Agents update the docs a change made stale, then `looprail-dev gen` runs.                                        |
| `single-ticket.toml` | Takes one issue to a merged pull request: it commits, pushes and merges, then removes its worktree and branch.   |
| `wave-tickets.toml`  | Runs `single-ticket.toml` on each wave's open tickets at once, one wave after another.                           |
| `plan-waves.toml`    | A Fable planner splits `task` or `issue` into tasks and waves. With `create_issue`, it files them.               |
| `release.toml`       | On a clean main with gh logged in, builds and publishes the GitHub release `looprail-<version>`.                 |
| `parallel-implement.toml` | Builds a list of tasks at once, each on its own branch, and merges them into one branch. Pushes it only with `push_remote`. |
| `wave-implement.toml` | Plans a task into waves, builds each with `parallel-implement.toml`, reviews, then merges into main and pushes main. |
| `single-ticket-wave.toml` | Takes one issue to a merged pull request through `wave-implement.toml`, pushing the branch as each wave lands. |
| `ci-fix.toml`        | When main's latest `main-checks` run is red, fixes it on a branch and merges the fix once CI passes on it.       |
| `ticket-review.toml` | Splits a repo's tickets into items, judges each against a pinned commit, maps what is left to features and components, proposes fixes per group, and builds one HTML report whose Copy JSON is the decision file. Posts one comment at most. |
| `ticket-apply.toml`  | Takes that decision file: files one ticket per feature or group decided `fix`, comments on every original ticket with where each item went, and closes them. `dry_run` (the default) only shows the plan. |
| `ticket-triage.toml` | One new issue: splits it, places each item against the roadmap and the open fix tickets, comments its suggestion, and does what a person picks. |


## Details

| File | Detail |
| ---- | ------ |
| `implement.toml` | Takes `feedback`. With that, or with must_fix findings a review left, the coder only fixes those. The failing checks and tests of one round go back to the coder together. Its checkout gets a scratch folder under `~/.cache/lrt/`, which `looprail-dev` uses as `TMPDIR`, off the `/tmp` tmpfs. A coder that must not go on, as for a format change no LRP covers, writes why to `.tmp/task/blocked.md`; the `blocked` gate after it then fails and the run asks a person with that text, and `task init` clears the file. |
| `review.toml` | Writes `.tmp/review/findings.md` and `.tmp/review/optional-findings.md`. Posts nothing to GitHub. |
| `code.toml` | `merge_main` is the commit message for the work; single-ticket gives it, and it is empty otherwise. With it, once implement passes and main moved, the work is committed and origin/main merged in, and checks run on a clean merge. Conflicts or broken checks go back to implement as feedback at most twice, then the merge is committed, so the review sees merged code. Empty, nothing is merged or committed, which keeps `merge-main.toml`'s own code runs from merging again. |
| `docs-sync.toml` | `against` is `HEAD` (the default) for the uncommitted change, empty for everything since the merge-base with origin/main, or a commit or tag. |
| `wave-tickets.toml` | Starts a wave once every earlier ticket is closed. Reports in `report.md` in its run folder. |
| `plan-waves.toml` | Plans in `scope_dir`, or in `scope/` in its run folder, so runs at the same time never share a plan. Prints its plan to `plan.md` there. A plan that breaks a rule goes back at most 3 times. Tasks in a wave touch no file in common, a folder a task names counting as every file in it. Overlapping tasks go in successive waves or become one task, and the summary says why. Gives back the `waves` string `wave-tickets.toml` takes. |
| `release.toml` | Fast-forwards main. When looprail changed since the last release, it runs `docs-sync.toml` and commits and pushes the docs to main. |

`single-ticket.toml`:

1. Runs `code.toml` with `merge_main`, so origin/main is merged in before the review, and opens a draft pull request.
2. Runs `docs-sync.toml` and `merge-main.toml`, which catches a move of main since and normally has nothing to do.
3. Merges with a merge commit, which closes the issue, and deletes the branch on origin. A refused merge goes back to merge-main at most twice.
4. Puts what the reviews left into one follow-up issue.

`ci-fix.toml` does nothing when main's CI is green. Otherwise it:

1. Runs `code.toml` on `fix/ci/<short sha>`, with the failing jobs and logs as the task.
2. Opens a draft pull request and dispatches `main-checks` on the branch.
3. Sends a red run back to the coder at most 20 times. A run it cannot judge, such as gh failing or a timeout, stops the loop instead.
4. Merges with a merge commit once every job passed on the branch's pushed commit, then removes the worktree and branch.

`parallel-implement.toml`:

1. Takes `tasks` as a JSON list of `{"task", "category", "id"?}`, and makes `branch`'s worktree from origin/main unless it exists.
2. Gives each task the branch `<branch>--<id>` from `branch`. It runs `implement.toml` with the Opus 5.5 coder for `hard` tasks and the Sonnet 5.5 coder for `easy` ones.
3. Commits each task's worktree and merges its branch into `branch` in the list's order. A conflict goes to an Opus 5.5 merge-resolve agent.
4. Removes the task worktrees and branches once all are merged.
   With `push_remote`, it then pushes the branch.

`wave-implement.toml`:

1. Takes `task` as plain text, `base`, the branch on origin to start from (origin/main by default), and `worktrees_root`. A looprail that runs it may also give `branch`, `push_remote` and `land`.
2. Has `plan-waves.toml`'s planner give each task a category, `easy` or `hard`. The planner works in `scope/` in this run's folder, so two runs at once each build their own plan.
3. Merges each wave into `branch`, by default `feature/<the plan's title>`, made from `base`, before the next wave starts from it.
4. Sends the review's must_fix findings to an Opus 5.5 fixer at most twice, then asks a person.
5. Runs `merge-main.toml`, then merges the branch into main with a merge commit and pushes main, with no pull request. Then it removes the worktree and branch.
   With `land` false, it stops after `merge-main.toml` and leaves the branch and worktree to the looprail that runs it.
6. With `push_remote`, pushes the branch after each wave, after the fixer's commit and after `merge-main.toml`.

`single-ticket-wave.toml`:

1. Makes the issue's branch and worktree, as `single-ticket.toml` does, starts the branch with an empty commit, and opens the draft pull request that closes the issue.
2. Runs `wave-implement.toml` on that branch with `push_remote` on and `land` off, so the pull request shows each wave as it lands.
3. Runs `merge-main.toml` again, then merges the pull request with a merge commit, closing the issue, and deletes the branch on origin. A refused merge goes back to merge-main at most twice.
4. Puts what the review left into one follow-up issue, then removes the worktree and branch.

## The ticket looprails

The three share [`briefs/tickets/CONVENTIONS.md`](../.agents/looprails/briefs/tickets/CONVENTIONS.md): the work folder `<run folder>/tickets`, the item IDs `<ticket>-<k>`, the verdicts, and the version 2 decision file. Their scripts are python3 standard library only, and `gh` runs with the login of the environment.

`ticket-review.toml` takes `repo`, `state` (`open` or `all`), an optional `commit` and `discussion`:

1. `fetch` clones the repo read-only into the work folder at the commit, or the default branch's head, and writes each ticket with its comments.
2. An Opus `splitter` breaks each ticket into findings and requests with a category and difficulty; a Sonnet `judge` gives each item KEEP, DONE, DUPLICATE, OBSOLETE, NOTE_ONLY or UNSURE against the checkout. A DONE or OBSOLETE without evidence goes through the judge again, and `verdict-final` loops back at most twice before asking a person.
3. A Fable `architect` maps the codebase into features and components; `confirm-map` asks a person to confirm them (`stop` ends the run). The KEEP and UNSURE items get one feature, one component and a confidence; high and medium ones are grouped by feature x component, low ones set aside.
4. The architect writes one proposal per group, then consolidates them into new features, listed one by one, and topic groups. `coverage` checks every kept item appears exactly once.
5. `report` builds `report/review-report.html`: the prune sets with their evidence, the features and groups with reject / fix / other, and a Copy JSON button. `publish` puts it, the proposals and `final-review.json` in a secret gist and, with `discussion`, posts the links there.

After every for_each agent step a save step writes each entry to its own file, so the scripts read the work folder.

`ticket-apply.toml` takes `repo`, `decisions` (a path, or the JSON itself), `project` (`Looprails Roadmap` by default), `dry_run` (true by default), `allow_unset` and `discussion`:

1. `validate` refuses a file that is not version 2, names an item twice, has a decision that is not reject, fix, other or unset, or an unset one without `allow_unset`, or names a ticket the repo does not have.
2. `plan` reads every original ticket's live state, finds tickets an earlier run created by the marker `<!-- ticket-apply: <repo> <id> -->`, and writes the creates, comments, closes, project adds and the drift (tickets someone else closed). `plan-report` renders it as `plan.md`. With `dry_run`, the run ends here.
3. `approve` asks "Apply it? (apply/stop)". Then `create` files the tickets, four at once, labelling features `feature` and adding them to the project, and records each in `created.json`, so a resumed run files nothing twice. `comment-other` posts each `other` note on its original tickets.
4. `close` posts on every original one comment that lists each item and where it went, then closes it as not planned; an already closed ticket gets the comment only. `verify` recounts and fails naming any mismatch; `summary` writes and posts the links.

`ticket-triage.toml` takes `repo`, `issue` and `project`. `fetch` saves the issue and lists the open `feature` and `Fix:` tickets; `split` and `place` (Opus, then Sonnet) say for each item whether it is a new feature, overlaps an open ticket, is already done on main, or should stay; `suggest` posts one comment with the items and a suggestion; `decide` asks a person (label-feature / merge / close-done / leave) and `act` does that one thing.

## The checks looprail

`checks.toml` runs every check at once. Its optional input `worktree` is the checkout to check, `.` by default. [Repository checks](checks.md) lists the checks themselves.

1. `looprail-dev check list` prints `{"checks":[{"name":"go-format"}, ...]}`.
2. `looprail-dev check {{ each.name }}` runs once per name, with `for_each`. A check that fails is rerun once before it counts as failed, as [Failure files](checks.md#failure-files) says.
3. `looprail-dev check list --failed` outputs `failures`: each failed check's name and failure file, empty when all passed.

The looprail's gate accepts exit 1, so one failure does not stop the others. Any other exit asks a person.
