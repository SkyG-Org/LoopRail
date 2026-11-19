# Agent guidelines

## How work runs

Every change runs through a looprail in [.agents/looprails/](.agents/looprails/), chosen by the size of the ask, never by which files it touches. Run looprails from the main checkout, through the MCP tools when available, otherwise with `looprail run --web <file>`.

- **A quick, scoped ask** (a fix, a small feature, a docs change, with no ticket) runs `worktree.toml` to make an isolated worktree from an up-to-date `origin/main`, then `code.toml` in it. Only when the human explicitly asks for the change on main does `code.toml` run in the main checkout itself.
- **A bigger ask** becomes a GitHub ticket first (use the `github-issues` skill), then runs through `single-ticket`, which takes it to a merged pull request.
- **An ask too big for one ticket** runs through `plan-waves` first: a planner scopes it, from its text or from an issue, into tasks and waves of tasks that touch no file in common, and prints the plan. With `create_issue`, it files a parent issue with a sub-issue per wave and per task, and gives back the `waves` string for `wave-tickets`.
- **Several tickets** run through `wave-tickets`: independent tickets in one wave, and a later wave for tickets that build on earlier ones.
- **A big ask the human wants built without tickets or pull requests** runs `wave-implement`, only when they ask for it: `plan-waves`' planner splits it into waves of easy and hard tasks, `parallel-implement` builds each wave's tasks at once and merges them into one branch, and once the review, its fixer and `merge-main` pass, the branch is merged into main and main is pushed. A list of tasks the human gives, to build at once onto one branch, runs `parallel-implement` alone.
- **Main's CI gone red** runs `ci-fix`, which does nothing while main's latest CI run is green, and otherwise fixes it on a branch and merges the fix once CI passes on it.
- **Merging main into a branch** runs `merge-main`, **docs out of date** run `docs-sync`, and **a release**, when the human asks for one, runs `release`.
- **An agent already running as a step of a looprail** does that step's work itself, in the checkout it was given. It never starts another looprail and never files a ticket to hand its task on.

## Environment

- `nix develop` (`nix/dev/shell.nix`) is the development environment. All tools required to build, test, and run code in this repo are provided by the flake — use it rather than system tools.
- `looprail-dev` is on the PATH inside `nix develop` and wraps the day-to-day commands: `check`, `lint`, `test`, `gen`, `run`, and `demo`. It also holds every command a looprail's shell steps run; the steps call nothing else. Its commands are nested by use, such as `looprail-dev worktree add` and `looprail-dev check list`, with one file per use in `nix/dev/looprail-dev/` and the helpers several uses share in `shared.nu`. Run `looprail-dev --help` for the commands and `looprail-dev <use> --help` for a use's.
- Looprails run inside `nix develop`. Its `looprail-dev` is the build from when the shell was entered, so after changing `nix/dev/looprail-dev/*.nu`, or pulling such a change, re-enter `nix develop` (or `direnv reload`); otherwise a loop runs against the old command and fails with errors such as `output clean is missing`. A new `.nu` file must be added to Git first, since the flake sees only tracked files.
- The Go packages and build targets that looprail-dev runs (each Go check's packages, the generator, the binary's build target, the demo folder, and the packages whose tests read repo files) live in `nix/dev/go-packages.toml`. looprail-dev reads it from the checkout on every command, so a change that moves a package updates that file and needs no re-entry of the shell; a change to the `.nu` sources still does.
- Go code lives in `looprail/`, and that's where `go` commands run. Nix files should either live in `nix/` or in the `flake.nix` and docs live in `README.md` or `docs` folder.

## Versioning

Versions look like `YYYY.MM.DD-HHMMSS-<commit-sha>`. `nix/packages/version.nix` builds the string from the commit date and short rev (with `-dirty` for uncommitted trees) and passes it to the binary with `-X main.version`. Don't hardcode a version anywhere. `looprail version` prints it, followed by the spec version, and a plain `go build` reports `dev`.

## Checks before you finish

Inside `nix develop`, run `looprail-dev check all`; each check is independently runnable as `looprail-dev check <name>` and wired into pre-commit. [Checks and hook setup](docs/checks.md) describes coverage, staged snapshots, dependency tidy and conditional Nix package/vendorHash validation.

Before finishing, also run `looprail-dev lint all`, `looprail-dev gen --check` and `looprail-dev test affected`. Keep tests deterministic under `-race` — see the `looprail-testing` skill.

## Package rules

- Each package does one job. Put new code where its job is, and don't create a package for a single function.
- The `looprail` module is this repo's only Go module. Packages under `looprail/internal/` stay internal.
- `cmd/looprail` holds only `main`, which calls `internal/cli`, where the commands live; `cmd/looprail-gen` writes the generated docs. Under `internal/`, `spec` is the looprail file format, `agent/` the agent harnesses and sessions, `run/` running a looprail, `front/` the front ends, `docgen/` the doc generators and `systemone` the client for the System One API. `bgtask` and `lrinfo` stay outside `internal/` because another repo imports them.
- Shared test waits go in `internal/waitfor`. ACP test helpers go in `internal/agent/acptest`. System One test helpers, with the fake server, go in `internal/systemone/systemonetest`.
- A test waits with `waitfor.WaitFor`, which fails the test when it times out, never with a hand-written loop or a fixed sleep.

## Code style

- **Few comments. Code should document itself.** Only add a comment when the code really is unclear, such as a non-obvious reason, a protocol quirk or a race. Don't add comments that repeat the code, section banners or doc comments on obvious functions.
- Follow the existing style: short functions, early returns, errors wrapped with `%w`, and user-facing text written plainly.
- Key struct literals for types from other packages, or `go vet` will complain.
- Keep a function's arguments, results and locals from using a package's name.

## Behaviour you must not break

`check format`, `std`, `mcp`, `acp`, `shell` and `generated` exercise the format/load rules, protocols, opaque harness argv and shell environment contracts. See [their coverage](docs/checks.md); passing current regression tests does not prove backwards compatibility. Review intentional contract changes explicitly.

## Docs

Update the matching doc in the same change:

- looprail's line protocol → the types in `looprail/internal/front/std` and the field descriptions in `protocol.go`, which the generator writes into `PROTOCOL.md`. Its MCP tools → the handler inputs and `internal/front/mcpserver/catalog.go`, written into `MCP.md`. The looprail file format → `internal/spec` and the descriptions, page templates (`pages/`) and examples in `internal/docgen/specdoc`, written into the pages of `docs/spec/` and `looprail/looprail.schema.json`. `docs/spec/README.md` is the index, with a page per subject, one per step kind (`kinds/`) and one per rule group (`rules/`); a new kind needs its page template, a new rule group its line in `groupDescs`, or the generator fails naming it.
- A change to the looprail file format → a proposal, an LRP, in `looprail/internal/spec/lrp/proposals/` (LRP-0000 sets out the process), and for a breaking change a migration guide in `looprail/internal/spec/lrp/migrations/`. The generator writes them into `docs/spec/proposals/`, `docs/spec/migrations/` and `docs/spec/CHANGELOG.md`, and fails on a breaking LRP with no guide.
- Install and upgrade → `docs/looprail-install.md`, and `README.md` for the overview.
- Loops → "How work runs" in this file, the looprails in `.agents/looprails/` with their briefs, and the repo's looprails in `README.md` ("In this repo").
- Rules → this file.

Designs that aren't built yet live as GitHub issues. When you build one, move what it describes into the docs above, and let the pull request close the issue.

Never edit the pages of `docs/spec/`, `PROTOCOL.md`, `MCP.md`'s generated tables or `looprail.schema.json` by hand. The generator writes every page of `docs/spec/` and removes one it no longer writes; `TestSpecMatchesTheCommittedFiles` and `TestGeneratedGuideIsCurrent` fail when a file is stale, and the first also on a page missing from `docs/spec/` or one the generator does not write.

## Git

- Work where "How work runs" puts you: in an isolated worktree on the work branch by default, and in the main checkout on `main` only when the human explicitly asks for that. Every ask is routed by its scope, never by the files it touches: a Markdown-only change gets no exception. Never edit any checkout or worktree but the one you were given. If the system running you reviews changes itself, return them for review and commit nothing unless asked.
- Commit to the work branch and push it routinely, always with the full refspec: `git push -u origin <branch>:refs/heads/<branch>`. A branch that tracks main can otherwise push to main, even when you name the branch.
- Unless the human asks, don't commit or push to `main`, don't rewrite history and don't merge. Asking for a release is asking for `release`'s docs commit and push to `main`. Starting `single-ticket`, `wave-tickets` or `ci-fix` is asking for the merge of their pull requests.
- Merge pull requests with a normal merge commit (`gh pr merge <pr> --merge`), never squash or rebase.
- Once `gh pr view` shows the pull request is MERGED, update the local main, then remove the worktree and its branch from outside the worktree: `git worktree remove <path>` and `git branch -d <branch>`. Never do this before the merge. If `-d` refuses, investigate and tell the human rather than forcing with `-D`.
- Never commit build output (`result`, the `looprail` binary, `.direnv/`).
