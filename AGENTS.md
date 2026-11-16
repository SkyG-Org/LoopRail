# Agent guidelines

Rules for anyone, human or AI, changing this repo.

## How work runs

Every change runs through a looprail in [.agents/looprails/](.agents/looprails/), chosen by the size of the ask, never by which files it touches. Start them from the main checkout. Always call a looprail through the looprail MCP tools when they are available. Otherwise run it with `looprail run --web <file>`, which serves the run's live page. Plain `looprail run <file>` in a shell is the last choice, for when neither is possible. Through MCP, `start_looprail` takes the file and its inputs (`{"file": ".agents/looprails/implement.toml", "inputs": {...}}`), each looprail also has its own tool (`looprail_implement`, `looprail_single-ticket`, …) whose arguments are its inputs, and `get_looprail_status` with `wait_seconds` follows the run: show the user its "Show the user" part and make the call its "Next" part names. `validate_looprail` (or `looprail validate <file>`) checks a looprail file you changed.

- **A quick, scoped ask** (a fix, a small feature, a docs change, with no ticket) runs `implement.toml`, with `task`, `branch` and `worktree` as inputs. It writes the task to `task.md` in the checkout, has an agent build it, and runs the local gates (`looprail-dev lint all`, `looprail-dev gen --check`, `looprail-dev test affected`), sending a red gate back to the agent up to 10 times and failing loudly after that. Opus builds the change, Sonnet makes the first two repairs of a red gate, and Opus every repair after them. It leaves the change uncommitted: it opens no pull request, runs no review and merges nothing, so the human says what happens to the change next. By default it runs in an isolated worktree made by `worktree.toml` from an up-to-date `origin/main`:
  `looprail run .agents/looprails/worktree.toml '{"branch": "chore/json-lint", "worktree": ".worktrees/json-lint"}'`, then
  `looprail run .agents/looprails/implement.toml '{"task": "Add a --json flag to looprail validate", "branch": "chore/json-lint", "worktree": ".worktrees/json-lint"}'`.
  Only when the human explicitly asks for the change on main does it run in the main checkout itself, with branch `main` and worktree `.`:
  `looprail run .agents/looprails/implement.toml '{"task": "Fix the typo in README.md", "branch": "main", "worktree": "."}'`.
- **A bigger ask** becomes a GitHub ticket first, filed with the `github-issues` skill, and then runs through `single-ticket`. Several tickets that don't depend on each other run through `multi-ticket`, and tickets that build on each other run in waves through `wave-tickets`, all described below. These open, review and merge pull requests, and need `where`.
- **An agent already running as a step of a looprail** (the `code` step of `implement`, a reviewer, a fixer) does that step's work itself, in the checkout it was given. It never starts `implement` or any other looprail, and never files a ticket to hand its task on.

When you pick up work for a GitHub ticket, run it with the `single-ticket` looprail rather than by hand, from the main checkout, with `where` always set: `looprail run .agents/looprails/single-ticket.toml '{"issue": 123, "type": "feature", "slug": "named-agents", "where": "Claude Code CLI"}'` (through MCP: `looprail_single-ticket` with those same arguments). It runs: worktree, code, draft pull request, sync with main, local review and fixes, docs sync, push, follow-up issue and merge. The review never fails on a finding, and the implement step fails loudly when the local gates are still red after 10 fixes: it has at most 2 rounds of review, and gives back what was built and the `must_fix` and `optional_fix` issues it did not address, ranked by blast radius and risk. The follow-up issue is filed only when there are such issues, and the looprail's last step returns both summaries. The review's fixer is Sonnet, and Opus tries once more the findings it leaves unfixed; the gate after a fix each gets two Sonnet repairs before Opus takes over. A merge conflict with main, before the review or when landing, goes to Sonnet first, and a check then holds the merge until no file is unmerged, no conflicted file keeps a conflict marker and the local gates are green: each rejection goes to Opus, at most twice, and a resolution still rejected fails the run with nothing committed or pushed. Landing marks the pull request ready and merges it once GitHub says the branch is mergeable to main (no conflicts, not behind). GitHub CI is not waited on and is not a merge gate: a failing or pending check does not hold the merge. When you are given a batch of tickets, run `.agents/looprails/multi-ticket.toml` instead, with the numbers as a string: `looprail run .agents/looprails/multi-ticket.toml '{"issues": "12,15,19", "where": "Claude Code CLI"}'`. It drops tickets that already have an open pull request, closes the ones whose problem is gone, groups the rest by code area into batch issues, runs `single-ticket` on each batch as a `looprail` step of the same run (so its steps show as `single[<n>]/<step>` and get what the run's own steps get, such as the subscription a run in nbot uses), and reports the batches that merged and the ones that did not, with what each built and the issues each did not address. A failed step of a batch first asks whether to continue that batch; a batch that stops fails the block, which cancels the other batches and asks whether to continue the run or stop it. When later tickets build on earlier ones, run `.agents/looprails/wave-tickets.toml` instead, with the waves as one string, tickets separated by commas and waves by semicolons, up to 50: `looprail run .agents/looprails/wave-tickets.toml '{"waves": "16,17;19,20,21", "where": "Claude Code CLI"}'`. It is a loop: each pass picks the first wave that still has an open ticket, runs `single-ticket` on every open ticket of it at the same time (the type from the ticket's `bug` or `chore` label, `feature` otherwise, and the slug from its title), and goes round again while a later wave has an open ticket, so a wave starts only when every ticket before it is closed, which merging its pull request does. A review finding never stops it, because the code looprail leaves those in a follow-up issue; a ticket that fails anyway asks first, as `w[<i>]/<step>`, whether to continue it. A continue past a ticket that did not merge ends the run at that wave, and the report says `INCOMPLETE` with the tickets still open. No looprail here asks a person before merging. `where` is required: inside nbot in Slack it is the link to the current Slack thread (get it from the `running` tool, picking your row by who asked and the thread title), and anywhere else it is the harness doing the work, such as Claude Code CLI or Zed. The looprail names it on the issue, in the body of the pull request it opens, and in a comment on the pull request each time it picks the pull request up again.

The `looprail-dev`, `looprail-testing` and `looprail-codegen` skills in [.agents/skills/](.agents/skills/) cover formatting and linting, choosing tests, and regenerating generated files with the `looprail-dev` command.

The `github-issues` skill in [.agents/skills/github-issues/SKILL.md](.agents/skills/github-issues/SKILL.md) covers filing an issue from a request: the type and area labels, the nbot looprails project, and the Priority and Effort issue fields (the only place either lives).

## Environment

- `nix develop` (`nix/dev/shell.nix`) gives Go 1.27, gopls, staticcheck, delve, git, nixpkgs-fmt and `looprail-dev`, plus `claude-agent-acp` for the doctor and acp tests and the demos, and pi with `tsc`, which `TestExtensionTypeChecks` (`looprail/pi`) uses to type-check looprail's pi extension against pi's declarations, and on Linux Chromium, which `TestResponsiveRunNavigation` (`looprail/internal/render`) drives headless through the live run page at phone and desktop widths; outside `nix develop` those tests skip. Use it rather than system tools. `go` is only on PATH inside that shell. With `CI` set, the tests that need `claude-agent-acp`, `tsc` or `chromium` fail instead of skipping when it is missing.
- `looprail-dev` (a nushell script, `nix/dev/looprail-dev.nu`, on the PATH in `nix develop`, with zsh, bash and nushell completions in `nix/dev/completions/`) wraps the day-to-day commands. `looprail-dev lint go|nix|all [--watch]` rewrites formatting (`gofmt`, `nixpkgs-fmt`) and then runs `go vet` and staticcheck, which only report. `looprail-dev test unit|affected|race|all` runs the test sets described under "Checks before you finish". `looprail-dev gen [spec|pages|all] [--check]` regenerates the generated files. `looprail-dev run <args>` builds looprail from this checkout and runs it with the arguments, and `looprail-dev demo [home|parallel]` runs a dummy looprail from `looprail/testdata/demo` in web mode. `looprail-dev <command> --help` lists the options. The skills `looprail-dev`, `looprail-testing` and `looprail-codegen` in `.agents/skills/` say when to use which, and the briefs in `.agents/looprails/briefs/` point the agents at them.
- Go code lives in `looprail/`, and that's where `go` commands run. Nix files and docs live at the repo root.
- Build looprail with `nix build .#looprail` (static, `CGO_ENABLED=0`) or run it with `nix run .#looprail -- version`. Test it with `go test ./...` from `looprail/`. Release it with `looprail run .agents/looprails/release.toml` from a clean, up-to-date main: when anything under `looprail`, `docs/looprail-install.md`, `flake.nix`, `flake.lock` or `nix` changed since the last `looprail-*` release, it runs `docs-sync` against that release and pushes the docs to main, has an agent write the notes, builds the binaries and publishes the release `looprail-<version>` with them attached. Otherwise it stops after its first step. With no earlier release, pass `since` to choose the first commit the notes cover. The looprail files it runs live in `.agents/looprails/`, with the agents' briefs in `.agents/looprails/briefs/` and the code of every shell step in `.agents/looprails/scripts/<looprail>/<step>.sh`. A shell step's `run` is one `sh .agents/looprails/scripts/...` call with the template values as arguments, and a script that works in a worktree takes it as its first argument and `cd`s into it, because the path is relative to the main checkout. `TestRepoLooprailsLoad` and `TestRepoLooprailScripts` load and validate every committed looprail file there, and fail on inline shell code, a missing script or a script no step runs, so a change to a step, a brief or a script that breaks a reference fails the tests. The looprail file format is `looprail/SPEC.md`, with the JSON Schema `looprail.schema.json` beside it. Both are generated from the code and never edited by hand: a change to the format updates the descriptions and examples in Go, in `looprail/internal/spec`, and `go run ./internal/spec/gen` from `looprail/` rewrites the files. The generator fails, naming the field or example, when a field has no description or an example no longer loads as it says. Every load error is built by a rule (`internal/looprail/rules.go`, `internal/tmpl/rules.go`), which SPEC.md lists with an example that breaks it: a new check adds a rule and an example in `internal/spec`.

## Versioning

Versions look like `YYYY.MM.DD-HHMMSS-<commit-sha>`. `nix/packages/version.nix` builds the string from the commit date and short rev (with `-dirty` for uncommitted trees) and passes it to the binary with `-X main.version`. Don't hardcode a version anywhere. `looprail version` prints it, and a plain `go build` reports `dev`.

## Checks before you finish

Run from `looprail/`, and all must pass:

```
gofmt -l .          # must print nothing
go vet ./...
go test ./...
```

Or, from anywhere in the repo, inside `nix develop`:

```
looprail-dev lint all
looprail-dev gen --check
looprail-dev test affected
```

Keep tests deterministic under `-race`:

- Call `t.Error` and `t.Fatal` only from the test's own goroutine (cleanups count). A goroutine sends its result over a channel, and the test checks it.
- Don't add a package-level var as a knob for tests. Put the value on the struct, or in an unexported option that defaults to the production constant.
- Wait for background work with `waitfor.WaitFor`, never with one read straight after a related event or a fixed sleep.
- A harness whose work outlives the test, such as a process that writes after the test returns, registers a `t.Cleanup` after `t.TempDir()` that settles the work and waits for it within a bound. Otherwise the work can write after the dir is gone, or hang the test.
- Prove a race fix with `go test -race -count=N -run <Test>` on the test itself. One passing run proves nothing.

If you changed `flake.nix`, `nix/`, `looprail/go.mod` or `looprail/go.sum`, also run from the repo root:

```
nix build .#looprail
```

- Flakes only see files tracked by git. `git add` new files before a nix build.
- After changing Go dependencies, run `go mod tidy` from `looprail/`, then set `vendorHash` in `flake.nix` to the `got:` hash the next `nix build .#looprail` prints.
- The Nix build skips tests (`doCheck = false`). `go test` is the real test run.

## Merges

This repo has no GitHub Actions that a merge waits for. Ticket looprails (`single-ticket`, `multi-ticket`, `wave-tickets`, `land`) merge a pull request once GitHub says it is mergeable to main: no conflicts, and the branch already holds `origin/main`. A failing or pending GitHub check does not hold the merge. The local gates still run in the worktree before the pull request is opened and again after review and conflict resolution.

## Package rules

- Each package does one job. Put new code where its job is, and don't create a package for a single function.
- The `looprail` module is this repo's only Go module. Packages under `looprail/internal/` stay internal.
- Shared test waits go in `internal/waitfor`. ACP test helpers go in `internal/acptest`.
- A test waits with `waitfor.WaitFor`, which fails the test when it times out, never with a hand-written loop or a fixed sleep.

## Code style

- **Few comments. Code should document itself.** Only add a comment when the code really is unclear, such as a non-obvious reason, a protocol quirk or a race. Don't add comments that repeat the code, section banners or doc comments on obvious functions.
- Follow the existing style: short functions, early returns, errors wrapped with `%w`, and user-facing text written plainly.
- Key struct literals for types from other packages, or `go vet` will complain.
- Keep a function's arguments, results and locals from using a package's name.

## Behaviour you must not break

- The looprail file format and its load errors: every load error is built by a rule, and SPEC.md lists it with an example.
- The `--std` line protocol: types and field descriptions in `internal/std`.
- The MCP tools: handler inputs and `internal/mcpserver/catalog.go`.
- The ACP harness interface: `harness.Start` takes opaque argv and talks ACP. Agent steps always speak ACP to a harness.
- Machine-readable outputs of shell steps (`$NBOT_LR_OUTPUTS`, `$NBOT_LR_RUN_DIR`).

## Docs

Update the matching doc in the same change:

- looprail's line protocol → the types in `looprail/internal/std` and the field descriptions in `protocol.go`, which the generator writes into `PROTOCOL.md`. Its MCP tools → the handler inputs and `internal/mcpserver/catalog.go`, written into `MCP.md`. The looprail file format → `internal/spec`, written into `SPEC.md` and `looprail.schema.json`.
- Install and upgrade → `docs/looprail-install.md`, and `README.md` for the overview.
- Workflow → "How work runs" in this file, and the looprails in `.agents/looprails/` with their briefs.
- Rules → this file.

Designs that aren't built yet live as GitHub issues. When you build one, move what it describes into the docs above, and let the pull request close the issue.

Never edit `SPEC.md`, `PROTOCOL.md`, `MCP.md` or `looprail.schema.json` by hand. `TestSpecMatchesTheCommittedFiles` and `TestGeneratedGuideIsCurrent` fail when they are stale.

## Git

- Work where "How work runs" puts you: in an isolated worktree on the work branch by default, and in the main checkout on `main` only when the human explicitly asks for that. Every ask is routed by its scope, never by the files it touches: a Markdown-only change gets no exception. Never edit any checkout or worktree but the one you were given. Inside nbot, you return the changes for review and commit nothing unless asked.
- Commit to the work branch and push it routinely, always with the full refspec: `git push -u origin <branch>:refs/heads/<branch>`. A branch that tracks main can otherwise push to main, even when you name the branch.
- Unless the human asks, don't commit or push to `main`, don't rewrite history and don't merge.
- Merge pull requests with a normal merge commit (`gh pr merge <pr> --merge`), never squash or rebase.
- Once `gh pr view` shows the pull request is MERGED, update the local main, then remove the worktree and its branch from outside the worktree: `git worktree remove <path>` and `git branch -d <branch>`. Never do this before the merge. If `-d` refuses, investigate and tell the human rather than forcing with `-D`.
- Never commit build output (`result`, the `looprail` binary, `.direnv/`).
