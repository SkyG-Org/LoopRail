# The repo's looprails

This page covers the looprails in `.agents/looprails/`, which do the work on this repo. When to run which is in "How work runs" in the [`direct-persona` skill](../.agents/skills/direct-persona/SKILL.md).

## Running them

- Run them from the main checkout, inside `nix develop`.
- Their shell steps call only `looprail-dev`. [Development](development.md#environment) says when to re-enter the shell.
- Nothing commits or pushes unless the table says so. Only `ci-fix.toml` waits on GitHub CI.
- Only `release.toml`, or a person through `looprail-dev branch update-main`, moves the local main or the main checkout. The others branch from origin/main and push to origin, so after a looprail merges, the local main stays behind origin/main until the person updates it.
- The coder agents keep one session per ticket or task, with `lifetime = "item"`. The other agents get one per step.
- Each turns on an [operator](operator.md) that runs on Haiku, or on Grok 4.5 when Haiku does not start. A run gets only the operator of the file it was started from.

```
looprail run .agents/looprails/worktree.toml '{"branch": "feature/123/named-agents"}'
looprail run .agents/looprails/code.toml '{"task": "Add a --json flag to looprail validate", "worktree": ".worktrees/feature-123-named-agents"}'
looprail run .agents/looprails/single-ticket.toml '{"issue": 123}'
looprail run .agents/looprails/plan-waves.toml '{"issue": 123, "create_issue": true}'
looprail run .agents/looprails/wave-implement.toml '{"task": "Add a --json flag to every command"}'
looprail run .agents/looprails/single-ticket-wave.toml '{"issue": 123}'
looprail run .agents/looprails/wave-tickets.toml '{"waves": "16,17;19,20,21"}'
looprail run .agents/looprails/planned-next.toml
looprail run .agents/looprails/merge-main.toml '{"worktree": ".worktrees/feature-123-named-agents"}'
looprail run .agents/looprails/docs-sync.toml '{"against": ""}'
looprail run .agents/looprails/release.toml
looprail run .agents/looprails/file-issue.toml '{"title": "...", "body": "...", "area": "cli", "type": "bug"}'
looprail run .agents/looprails/code-atlas.toml '{"languages": "go,nushell"}'
```

## What each does

| File                 | What it does                                                                                                     |
| -------------------- | ---------------------------------------------------------------------------------------------------------------- |
| `checks.toml`        | Runs every `looprail-dev check` at once. A failed check leaves `.tmp/checks/<name>.failure`.                     |
| `auto-fixes.toml`    | Runs every `looprail-dev auto-fix` group at once: formatting, `go mod tidy` and `looprail-dev gen`, with no agent. |
| `verify.toml`        | `auto-fixes.toml`, then every check and the tests, then `implement.toml` with what failed as `feedback`, when anything did. |
| `implement.toml`     | An Opus coder does `task` in `worktree`. Then, in rounds: `auto-fixes.toml` runs, every check and the tests run at once, and the coder fixes what failed. After 20 rounds a person is asked. |
| `review.toml`        | A Sonnet code audit of the change against main and `task`. An audit sorts findings into `must_fix`, `optional_fix` and `ignore`. |
| `code.toml`          | `implement.toml`, then, with `merge_main`, a merge of origin/main, then `review.toml`. Must_fix findings go back once, through the run state, then a person is asked. |
| `worktree.toml`      | Makes `<worktrees_root>/<branch as one folder name>` on a new branch from an up-to-date origin/main, or from `base`, tracking nothing. |
| `merge-main.toml`    | Merges origin/main into a clean checkout's branch and commits. Conflicts and broken checks go to `code.toml`. Never pushes. |
| `docs-sync.toml`     | Agents update the docs a change made stale, then `looprail-dev gen` runs.                                        |
| `single-ticket.toml` | Takes one issue to a merged pull request: it commits, pushes and merges, then removes its worktree and branch.   |
| `wave-tickets.toml`  | Runs `single-ticket.toml` on each wave's open tickets at once, one wave after another.                           |
| `plan-waves.toml`    | A Fable planner splits `task` or `issue` into tasks and waves. With `create_issue`, it files them.               |
| `planned-next.toml`  | On demand: one agent triages every open issue with the Status Planned Next (Simple) or Planned Next (Complex) for detail, size, a needed LRP and order. Each ticket whose verdict puts it in another Status moves there first, with a comment. The simple ones then run through `wave-tickets.toml` in waves planned to avoid merge conflicts, and after them each complex one through `single-ticket-wave.toml`. |
| `release.toml`       | On a clean main with gh logged in, builds and publishes the GitHub release `looprail-<version>`.                 |
| `parallel-implement.toml` | Builds a list of tasks at once, each on its own branch, and merges them into one branch. Then runs `verify.toml` on it (auto-fixes, every check and the tests, with `implement.toml` fixing what fails) and commits what that changed. Pushes it only with `push_remote`. |
| `wave-implement.toml` | Plans a task into waves, builds each with `parallel-implement.toml`, reviews (`implement.toml` fixes the must_fix findings), then merges into main and pushes main. |
| `single-ticket-wave.toml` | Takes one issue to a merged pull request through `wave-implement.toml`, pushing the branch as each wave lands. |
| `ci-fix.toml`        | When main's latest `main-checks` run is red, fixes it on a branch and merges the fix once CI passes on it.       |
| `code-atlas.toml`    | Agents map the code per language, its structure, features, components, tests and config, and where the languages meet, into `.tmp/reports/code-atlas.html`. Changes no other file. |
| `file-issue.toml`    | Files one issue: checks for open duplicates, rates effort and priority on Haiku, labels it and sets its issue fields. Every looprail that files an issue runs it. |


## Details

| File | Detail |
| ---- | ------ |
| `implement.toml` | The coder gets `task` in its brief. Takes `feedback`, and `handed_notes`, the feedback a merge or a review left, which code.toml and wave-implement hand on as a JSON list of `{from, text}`, since an input cannot be a list. With either, the coder only fixes what they name: `task init` puts them in the run state's `notes`, which the coder reads with `state_get`. The `code` step runs once. Each round after it runs `auto-fixes.toml`, then every check and the tests, so vet and staticcheck run once per round. `list` empties the state's `failures`, each check that fails appends itself to it, the tests set the state's `test_failure`, and `found` gathers both, with the end of each output, for `fix`'s brief. The checks run as steps of implement itself rather than through `checks.toml`, so their reports are in its own state, and `found` and the `ci` gate read them from `$LOOPRAIL_STATE`, never from the command line, which takes at most about 128 KB in one argument. A fixer that fails does not stop the round: the check that verifies it fails and reaches `fix`. `fix` names the same agent as `code`, so the session that wrote the change fixes it, and a round that failed sends the run back to `auto-fixes`. Its checkout gets a scratch folder under `~/.cache/lrt/`, which `looprail-dev` uses as `TMPDIR`, off the `/tmp` tmpfs. A coder that must not go on, as for a format change no LRP covers, sets the state's `blocked` to why; the `unblocked` gate after it then fails and the run asks a person with that text, and `task init` empties it. |
| `review.toml` | The reviewer runs no code or tests: it looks for duplicate implementation, security problems and a change that does not match `task`. `task` is the task the change implements, handed down by the looprail that runs it and put in the reviewer's and the auditor's briefs; with none, the check against the task is skipped. Hands back `must_fix`, the audit's must_fix findings from its state, empty when there are none. Also writes `.tmp/review/findings.md` and `.tmp/review/optional-findings.md`, which single-ticket's follow-up reads. Posts nothing to GitHub. |
| `merge-main.toml` | Runs `auto-fixes.toml` before the checks on a clean merge, so stale generated files fix themselves. The checks run in its own steps and keep what failed in its state's `failures`, which `merge broken` reads. Takes `task`, the task the branch implements. Its `code.toml` runs get that as their task and the merge's work as `feedback`, so their review checks the branch against what it is for. |
| `code.toml` | `round` hands implement its inputs, with the run state's `merge_feedback` and `review_feedback` as `handed_notes`, and empties them; both gates send the run back to `round`. `merge_main` is the commit message for the work; single-ticket gives it, and it is empty otherwise. With it, once implement passes and main moved, the work is committed and origin/main merged in, and `auto-fixes.toml` and the checks run on a clean merge, keeping what failed in the state's `failures`. `settle` commits a clean merge every check passed on, or sets `merge_feedback` to the task for the coder, and the `merged` gate sends that back at most twice, so the review sees merged code. Empty, nothing is merged or committed, which keeps `merge-main.toml`'s own code runs from merging again. `findings` sets `review_feedback` to the must_fix findings review.toml hands back, and the `reviewed` gate sends them back once. |
| `docs-sync.toml` | `against` is `HEAD` (the default) for the uncommitted change, empty for everything since the merge-base with origin/main, or a commit or tag. |
| `wave-tickets.toml` | Starts a wave once every earlier ticket is closed. Reports in `report.md` in its run folder. |
| `plan-waves.toml` | Keeps the task, the plan's waves and what is wrong with them in its run state (`scoped_task`, `plan` and `plan_problems`), so runs at the same time never share a plan, and prints the plan as Markdown. A plan that breaks a rule goes back at most 3 times. Tasks in a wave touch no file in common, a folder a task names counting as every file in it. Overlapping tasks go in successive waves or become one task, and the summary says why. With `create_issue`, each issue goes through `file-issue.toml`, a task's with its type and area, `repo-quality` when the plan gives none. The issues, recorded in the state's `filed`, are then linked as sub-issues. Gives back `plan`, the checked waves as one JSON string per wave, from `scope print`'s `wave_json`, with `title` and `summary`, and with `create_issue` the `waves` string `wave-tickets.toml` takes. |
| `planned-next.toml` | Takes tickets from the Statuses Planned Next (Simple) and Planned Next (Complex) of the [Looprails: Roadmap project](https://github.com/orgs/SkyG-Org/projects/15); the project has no plain Planned Next. Needs a gh token with the `project` scope. Takes `statuses`, separated by commas, and `worktrees_root`. Keeps the tickets, each with its current Status and text, the `verdicts` and the `waves` in its run state, where its agents read and set them. A verdict is one of `simple`, `complex`, `needs-scoping` and `later`, so the state refuses any other. A set of verdicts or waves that breaks a rule goes back to its agent at most 3 times, with what is wrong in the state's `verdict_problems` or `wave_problems`. Nothing runs when no ticket has the Statuses. |
| `file-issue.toml` | Gives back `url`, `number`, `priority` and `effort`. Its `follow-up` and `needs-scoping` issues also get the project Status Follow Up and Needs Scoping. Needs a gh token with the `project` scope. Its type sets the labels and issue type: `bug` is `bug` and `Bug`, `feature` is `feature` and `Feature`, `chore` is `chore` and `Task`, `follow-up` is `chore`, `followup` and `Task`, and `needs-scoping` is `chore`, `needs: scoping` and `Task`. Its area adds `area: <area>`, made when the repository lacks it. |
| `release.toml` | Fast-forwards main. When looprail changed since the last release, it runs `docs-sync.toml` and commits and pushes the docs to main. |

`single-ticket.toml`:

1. Runs `code.toml` with `merge_main`, so origin/main is merged in before the review, and opens a draft pull request.
2. Runs `docs-sync.toml` and `merge-main.toml`, which catches a move of main since and normally has nothing to do.
3. Merges with a merge commit, which closes the issue, and deletes the branch on origin. A refused merge goes back to merge-main at most twice.
4. Puts what the reviews left into one follow-up issue, filed through `file-issue.toml`.

`ci-fix.toml` does nothing when main's CI is green. Otherwise it:

1. Runs `code.toml` on `fix/ci/<short sha>`, with the failing jobs and logs as the task.
2. Opens a draft pull request and dispatches `main-checks` on the branch.
3. Sends a red run back to the coder at most 20 times. A run it cannot judge, such as gh failing or a timeout, stops the loop instead.
4. Merges with a merge commit once every job passed on the branch's pushed commit, then removes the worktree and branch.

`parallel-implement.toml`:

1. Takes `tasks` as a JSON list of `{"task", "category", "id"?, "files"?}`, and makes `branch`'s worktree from origin/main unless it exists. The tasks, each with its branch and worktree, go to the run state's `task_worktrees`, which the later steps read.
2. Gives each task the branch `<branch>--<id>` from `branch`. It runs `implement.toml` with the Opus 5.5 coder for `hard` tasks and the Sonnet 5.5 coder for `easy` ones. A task with `files` has them listed after its text, as the files it owns, with the files the other tasks own, which it is not to change.
3. `find-strays` records in the run state's `strays`, as `{task, files}`, the files each task with `files` changed outside them, committed or not, leaving out the generated files `looprail-dev gen` writes. Strays never fail the run.
4. Commits each task's worktree and merges its branch into `branch` in the list's order. A conflict is recorded in the run state's `conflicts`, as `{task, files}`, and goes to an Opus 5.5 merge-resolve agent, whose brief shows both lists.
5. Removes the task worktrees and branches once all are merged.
6. Runs `verify.toml` on `branch`, so the merges and the resolver's changes get the auto-fixes, every check and the tests, and a coder fixes what fails. Commits what that changed.
   With `push_remote`, it then pushes the branch.
7. Hands back `strays` and `conflicts`, from the run state, and `overlaps`, both as one JSON text, which a shell command can take as one word where a list of objects fails. The state is the run's own: no task's coder reads it, so it records what happened rather than showing the coders each other's work.

`wave-implement.toml`:

1. Takes `task` as plain text, `base`, the branch on origin to start from (origin/main by default), and `worktrees_root`. A looprail that runs it may also give `branch`, `push_remote` and `land`.
2. Has `plan-waves.toml`'s planner give each task a category, `easy` or `hard`, and keeps the plan it hands back in the run state's `plan`. That plan is one JSON string per wave, so `wave start` gets each wave as an argument of its own and no argument holds the whole plan. It keeps the waves few and the tasks of a wave about the same size, gives each task one code area, a folder, and leaves the shared docs to one docs task in the last wave. `looprail-dev scope print` sends back a plan that names a generated file, and warns of a task with more than three times the median number of files of its wave.
3. Merges each wave into `branch`, by default `feature/<the plan's title>`, made from `base`, before the next wave starts from it. Each task's coder gets the task's `files` and those of the other tasks of its wave. `overlaps` appends each wave's `strays` and `conflicts`, tagged with the wave's number, to this run's state, and the run hands both back. Which waves are merged is the run state's `done`, so a resumed run goes on from there, and a fresh run on the branch starts again from the first wave.
4. Sends the review's must_fix findings to `implement.toml` at most twice, then asks a person. `findings` keeps them in the run state's `review_feedback`, `pending` hands them to implement as `handed_notes` with `task round --noted`, and implement's rounds run the auto-fixes, every check and the tests on the fix.
5. Runs `merge-main.toml`, then merges the branch into main with a merge commit and pushes main, with no pull request. Then it removes the worktree and branch.
   With `land` false, it stops after `merge-main.toml` and leaves the branch and worktree to the looprail that runs it.
6. With `push_remote`, pushes the branch after each wave, after the fixes' commit and after `merge-main.toml`.

`single-ticket-wave.toml`:

1. Makes the issue's branch and worktree, as `single-ticket.toml` does, starts the branch with an empty commit, and opens the draft pull request that closes the issue.
2. Runs `wave-implement.toml` on that branch with `push_remote` on and `land` off, so the pull request shows each wave as it lands.
3. Runs `merge-main.toml` again, then merges the pull request with a merge commit, closing the issue, and deletes the branch on origin. A refused merge goes back to merge-main at most twice.
4. Puts what the review left into one follow-up issue, filed through `file-issue.toml`, then removes the worktree and branch.

`planned-next.toml`:

1. `looprail-dev project read` sets the run state's `tickets` to each open issue of the repository whose project Status is Planned Next (Simple) or Planned Next (Complex), with that Status and its text.
2. One triager agent goes over every ticket and checks that it has enough detail to do the work, how big it is, that an LRP exists when the change needs one (any change to the looprail file format does, as AGENTS.md says), and that nothing must land before it. Each ticket gets a verdict, and each verdict a Status:

   | Verdict | The ticket | Status |
   | ------- | ---------- | ------ |
   | `simple` | One coder's pull request. | Planned Next (Simple) |
   | `complex` | Clear, with no open decision and no missing LRP, and one pull request, but too big for one coder. | Planned Next (Complex) |
   | `needs-scoping` | Missing detail, an open decision or a needed LRP that does not exist. | Needs Scoping |
   | `later` | Workable but not to run now, such as one blocked on another ticket or an LRP that must merge first. | Ready for Work |

3. `looprail-dev project move` moves each ticket whose verdict's Status is not its current one, and comments on the issue where it moved and why. A ticket already in its column is left alone. This ends before any ticket runs.
4. A Fable planner puts the `simple` tickets in waves. Tickets of one wave touch no file in common, and it uses as few waves as the dependencies allow, so work reaches main fast. `looprail-dev project waves` checks the plan and gives the `waves` string.
5. Runs `wave-tickets.toml` on it.
6. Runs `single-ticket-wave.toml` on each `complex` ticket, all at once, after the waves are merged, and also when no ticket was simple.

`file-issue.toml`:

1. A Haiku agent searches the open issues for ones that overlap. When it finds any, a person is asked whether to file anyway, with them under `## Related issues`, or to stop and file nothing. A `follow-up` never waits: they go under `## Related issues` and the issue is filed, so single-ticket's follow-up never pauses.
2. Two more Haiku agents, at the same time, read only the title and body. One rates the effort and the other the priority, never `Urgent`, which is a person's call.
3. Files the issue with `looprail-dev issue create`, then sets its Priority and Effort issue fields with `looprail-dev issue fields`, which reads them back and fails when they differ.
4. Puts a `follow-up` on the Looprails: Roadmap project with the Status Follow Up and a `needs-scoping` issue with the Status Needs Scoping, with `looprail-dev project file`. The other types are not put on it.
4. Puts a `follow-up` on the Looprails: Roadmap project with the Status Follow Up and a `needs-scoping` issue with the Status Needs Scoping, with `looprail-dev project file`. The other types are not put on it.

## The checks looprail

`checks.toml` runs every check at once. Its optional input `worktree` is the checkout to check, `.` by default. [Repository checks](checks.md) lists the checks themselves.

1. `looprail-dev check list` prints `{"checks":[{"name":"go-format"}, ...]}`.
2. `looprail-dev check {{ each.name }} --state` runs once per name, with `for_each`. A check that fails is rerun once before it counts as failed, as [Failure files](checks.md#failure-files) says. One that fails both runs is appended to the run state's `failures` as `{name, report}`, its output, and the step still exits 0, so one failure does not stop the others. Any other exit asks a person.
3. The looprail hands back `failures` from its state, empty when all passed. No step reads the failure files.

`implement.toml`, `verify.toml`, `code.toml` and `merge-main.toml` run the same two steps themselves, with `looprail-dev check list --state`, which also empties `failures` for each round. That keeps the failures in their own state, which the step after the checks reads from `$LOOPRAIL_STATE`. A looprail step's outputs reach a shell step only on its command line, where a long report would pass Linux's limit of about 128 KB for one argument. On a merge, `check list false` lists no check when no clean merge is open, so the checks are skipped.

## The auto-fixes looprail

`auto-fixes.toml` runs the auto-fix registry, `nix/dev/looprail-dev/autofix.nu`, the way `checks.toml` runs the checks. Its optional input `worktree` is the checkout to fix, `.` by default. "To fix what they find" in [Repository checks](checks.md) lists the fixers.

1. `looprail-dev auto-fix list` prints `{"groups":[{"name":"go"}, {"name":"nix"}]}`. A group is the fixers that read or write the same files.
2. `looprail-dev auto-fix {{ each.name }}` runs once per group, with `for_each`, so the groups run at the same time. The fixers of one group run one after another, in registry order: in `go`, `tidy` and `generated` read the Go files `go-format` rewrites, and `generated` the `go.mod` `tidy` rewrites.

A fixer that fails prints its error and exits 0, so it never stops the run: the check that verifies it fails next, and reaches the fixing agent. Any other failure asks a person.

`verify.toml` runs it after an agent whose change no implement loop checked, then every check and the tests. `looprail-dev task broken` turns what failed, from the state's `failures` and `test_failure`, into one item of `task`, `feedback` and `worktree`, and `implement.toml` runs on it. The feedback keeps at most 64 KiB of the reports, so it fits one argument of implement's `task init`.

## The code atlas looprail

`code-atlas.toml` maps the codebase into one self-contained HTML page. Its optional inputs are `languages`, comma-separated language names (empty maps every language found), and `out`, the page's path, `.tmp/reports/code-atlas.html` by default. It starts many agents, so run it on purpose.

Every result lives in the run's `[state]`: no agent writes a file, and only the last step writes the page. It is one flat file because a child looprail has its own state, whose results would reach the report only inlined into a shell command, past the 128 KiB argv limit on a real repo.

1. `looprail-dev atlas scan` classifies `git ls-files` by extension, and files with none by their shebang, and sets the state's `found_languages`: each with its file count, the git pathspecs that list its files and its folders. Prose and data, such as Markdown, TOML, JSON, YAML and lock files, are no language. It fails when no language is left.
2. Five Sonnet analysts per language run at once, with `for_each` over `found_languages`: `structure` (what calls what), `features` (systems that span folders), `components` (isolated parts), `tests` (each kind, explained in plain language) and `config` (flags, environment variables, config files). Each appends `nodes`, `links` and a summary to the state. `max_parallel` caps the Claude sessions at 8.
3. An Opus 5.5 aggregator per language links the aspects together, appends `aliases` for duplicates and for link ends that name no node, and writes the language's overview.
4. A Fable linker finds where the languages meet, such as Nix wrapping nushell or a looprail's shell steps calling `looprail-dev`, and records each boundary as a node of the language `cross`.
5. `looprail-dev atlas report` reads `$LOOPRAIL_STATE`, merges each alias's node into its target, drops the links with a missing end and writes the page. The page holds the data and makes no network request: filters by language and aspect, a search, an overview, a tree per language, a graph, lists of features, components, tests and config, and the selected node's links. The URL keeps the selection.
