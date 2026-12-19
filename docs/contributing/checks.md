# Repository checks

This page covers the repo's read-only checks, the tests that call outside tools, and the Git hooks. The test modes are in [Development](development.md#tests).

## Running checks

Enter `nix develop`, then run `looprail-dev check <name>` for one check, or `looprail-dev check all` for all of them, which reports every failure.

- `--json` prints one object for a named check, such as `{"name":"docs","status":"passed","report":""}`, and `{"checks":[...]}` in execution order for all of them. Progress and tool output go to stderr.
- A status is `passed`, `flaky` or `failed`, as [Failure files](#failure-files) says, and `report` holds the failure. The command exits 1 if any result is `failed` and 0 otherwise.
- `--state` is for a looprail's shell step. It appends each `failed` result to the looprail's `failures` state, and exits 0 even when a check failed.

What runs them:

- The [Git hooks](#git-hooks) run the fast checks at each commit, and the rest with the affected tests at each push.
- CI runs every check, the auto-fixes and the tests on `main`, the tests under `-race` with one job per Go package. Its `lint` job fails when `looprail-dev auto-fix all` changes a tracked file or leaves an untracked one, which also covers stale generated files.
- The `site` workflow builds and checks the site, as [The website](site.md#how-it-is-checked) says.
- An agent runs only the checks and tests its change touches, and never all of them as a last pass unless its brief asks.

## Fixing what they find

Checks change nothing. Review what a fixer rewrites yourself.

- `looprail-dev auto-fix all` runs every fixer of the registry in `nix/dev/looprail-dev/autofix.nu`. Each rewrites files so the check it names passes: formatting, `go mod tidy`, the Python lint fixes and the generated files.
- `looprail-dev auto-fix <group>` or `<fixer>` runs only those. A fixer that fails prints its error and the others still run.
- `looprail-dev lint [go|nix|all]` formats, then runs `go generate`, `go vet` and `staticcheck`, which only report: fix those by hand. `--watch` reruns it when a Go or Nix file changes.

## The checks

The registry in `nix/dev/looprail-dev/check.nu` is the only list of checks, and names each one's tier. `nix/dev/go-packages.toml` holds the Go checks' packages and test filters, and is read from the checkout every time.

| Area                  | Checks                                                                          | What they guard                                                                                                                         |
| --------------------- | ------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------- |
| The tree              | `conflicts`, `docs`, `naming`, `security`                                       | No merge markers, the four [docs rules](updating-docs.md#the-rules-every-doc-follows), each repo looprail's title, known vulnerabilities and secrets |
| Formatting            | `go-format`, `nix-format`, `toml-format`, `toml-lint`                           | Formatted Go, Nix and TOML, and TOML that lints with no warning                                                                         |
| Go                    | `vet`, `staticcheck`, `tidy`                                                    | `go vet`, `staticcheck` and a tidy `go.mod`                                                                                             |
| Python                | `python-lint`, `python-format`, `python-types`, `python-unit`, `python-dist`    | Every Python file under `python/` and `nix/dev/` linted, formatted and typed by the package's rules, its unit tests, and the sdist, the pure wheel and one platform wheel per release target. Each must build and pass the archive rules. The host's wheel runs a looprail through its CLI |
| The file format       | `lrp`, `format`, `generated`, `looprails`                                       | A format change has its LRP, the schema matches the loader, generated files match their sources, and every repo looprail loads         |
| The protocols         | `std`, `mcp`, `acp`, `shell`                                                    | The `--std` wire, the MCP tools, the harness argv passed unchanged, and a shell step's environment                                      |
| The front ends        | `parity`, `web`                                                                 | The page, the TUI and MCP show the same run, and the pages and the site work in headless Chromium                                       |
| The module's design   | `structure`, `structure-vocabulary`                                             | No new copy, denied import or re-declared vocabulary, as [The structure checks](structure.md) say                                       |
| The repo's own tools  | `tooling`, `nix-build`                                                          | The `looprail-dev` commands and hooks, and the Nix packages when what they are built from changed                                       |

- Go checks run with `-count=1` and a five-minute timeout per package. None calls a paid model or needs credentials.
- The checks catch regressions. They do not prove backwards compatibility, or replace reviewing a deliberate format or protocol change.
- Nor do they enforce design beyond what `parity` and `structure` name, comment quality, every documentation rule, or deterministic concurrency.

### The lrp check

It compares the checkout with its merge-base with origin/main, and passes on main.

- A format change is a change to the looprail schema beyond its descriptions, to `internal/spec/since.go` beyond its comments, or to the set of load-rule ids. A rule may be reworded or move file with no LRP.
- A format change fails unless it adds a new LRP under `looprail/lrp/proposals/` and bumps `spec.Version`, and that LRP's `since` is the new version. A bump with no new LRP fails too.
- A released migrator is frozen: its test data, for a version at or below the merge-base's, may not change or go.
- It then runs the `internal/spec/migrate` tests, which fail on a missing migrator, fix or before-and-after pair, and migrate the corpus of past-spec looprails.

### The generated check

- `looprail-gen` writes the two JSON Schemas, `python/src/looprail/protocol.py` and `python/src/looprail/looprail_model.py`. The check fails when a committed one differs from a fresh generation.
- The spec's pages and the reference are built in memory and written nowhere. The check builds them from the checkout, so each failure [The spec page](site.md#the-spec-page) lists fails it.
- It also holds the docs' relative links to files that exist and the glossary's terms to their links, and fails on a retired name of the project or of a command.

### The web check

- It type-checks and lints the pages' TypeScript, with the rules in `looprail/internal/front/lint/README.md`.
- It drives the Expert page, the Simple page and the live page in headless Chromium, against faked and recorded runs.
- It runs the page's pure modules in `node`, and builds the site and checks every page, as [The website](site.md#how-it-is-checked) says.
- A missing `tsc`, `biome` or `node` skips its tests, or fails them when `CI` is set.

### Front-end parity

The page, the TUI and the MCP server show the same run, each from `front/model` alone. [Front-end parity](parity.md) says what each part covers, what its failure says, and what to do when you add an event, a field, a reply, a tool or a resource.

## Tests no check runs

`looprail-dev test` runs these, and each test's doc comment says what it checks.

### Command line tests

The `internal/cli` tests hold every node of the command registry, as [Commands](development.md#commands) says: each node is complete, dispatches, completes and prints its help. The help goldens are in `internal/cli/testdata/help/`, and the test's `-update` flag rewrites them. The completion tests source the script in bash, zsh, fish and nushell, and a missing shell skips its test.

### Harness contract tests

A contract test checks that an outside tool still behaves as looprail expects. `TestACPContract*`, in `internal/agent/harness`, start each built-in harness with an empty `HOME` and check the ACP handshake. Others check a read-only session, a blocking tool call and a compaction.

- `nix develop` provides `claude-agent-acp`, `codex-acp` and `pi-acp`. The others come from your machine's PATH.
- A missing binary skips its test, or fails it when `LOOPRAIL_HARNESS_TESTS=1` is set.
- The claude tests run against a fake Anthropic API and need no login. A test that prompts another harness's real model uses your own login, so it skips unless `LOOPRAIL_PAID_TESTS=1` is set.
- `LOOPRAIL_BLOCKING_TOOL_WAIT`, a Go duration, sets how long the blocking tool waits. A run longer than `go test`'s `-timeout` needs that flag raised, with `go test` from `looprail/`.
- No CI job runs them, and the `acp` check leaves them out, because they run the tools on your PATH.

**The sign-in contract.** `TestACPContractAuth`, in `internal/agent/harness`, starts each built-in harness to sign in, with an empty `HOME` and a browser stand-in first on `PATH`. It checks what [Signing in to agent harnesses](../../site/mds/harness-sign-in.md) relies on, against `authContracts`, and logs each harness's row of this table:

| Harness | Methods it advertises | `auth_required` from `session/new` | `authenticate` | Link the stand-in catches |
| ------- | --------------------- | ---------------------------------- | -------------- | ------------------------- |
| claude-agent-acp 0.112.0 | `claude-login`, `console-login`, both `terminal` | No: it takes a session, so a check calls it unconfirmed and a run finds out at the prompt | Not called: no `agent` method | None: the terminal method prints its own |
| codex-acp 2.9.0 | `api-key`, `chat-gpt`, both `agent` | Yes | `chat-gpt` blocks until the browser comes back | Yes, its `redirect_uri` on `127.0.0.1:1455` |
| grok | `grok.com`, `agent` | Yes | Blocks while the device code waits | Yes, a device-code link, which needs the network |
| goose 1.60.2 | `goose-provider`, `agent` | No: a missing provider is an internal error | Returns at once and signs nothing in | None |
| pi-acp 0.0.35 | `pi_terminal_login`, `terminal` | Yes | Not called: no `agent` method | None: pi draws its own login screen |

- Whether `authenticate` returns once the sign-in completes needs a person, so no test proves it. The fake of `internal/agent/acptest` stands in for each shape, and `internal/harnessauth`'s tests drive the form through it.
- A harness that is not on `PATH` skips its case, as above.

### pi extension and page module tests

`looprail/internal/install/pi` tests the pi extension that `looprail install` writes, with the `node`, `tsc` and `pi` of `nix develop`. `TestPageModulesInNode` runs `node --test` on every `*.test.js` under `looprail/internal/front/ts/`, so a new module's test needs no change to it. A missing tool skips either, or fails it when `CI` is set.

### System One live tests

`TestLive*`, in `looprail/internal/systemone/live_test.go`, make real calls to each decision-model provider preset, with that provider's API key from the environment.

- They skip under `-short`, when their key is not set, and when the provider is overloaded or unreachable.
- With `LOOPRAIL_HARNESS_TESTS=1`, every skip except `-short` is a failure.
- The offline tests check each preset against the fake server in `systemonetest`.

## What the tests leave out

These areas are accepted as untested. A change of mind means adding the job or the measure and taking the line out of this table.

| Area                  | Not tested                                                              | What covers part of it                                         |
| --------------------- | ----------------------------------------------------------------------- | -------------------------------------------------------------- |
| Platforms             | linux arm64 and darwin arm64: every check and test runs on linux amd64  | `nix-build` cross-compiles every release target, but runs none. The Python release's `run-cli` job runs each target's bundled CLI on a runner of that target |
| System One live calls | No CI job has an API key, so none calls a real provider                 | The fake backend and the offline tests                         |
| The page's scripts    | Nothing measures which lines of the page's scripts the tests reach      | Headless Chromium tests and the build's strict `tsc`           |
| Smaller               | No test runs `nix/packages/install.sh`, and the spec loader has no fuzz target | The `format` check's tests of the loader                |

## Failure files

- A check that fails runs once more on its own, and passes if that rerun passes. Nothing is skipped.
- A check that fails both runs exits 1 and writes the rerun's output to `.tmp/checks/<name>.failure`.
- A check that passes only on the rerun is flaky: it writes the first failure's output to `.tmp/checks/<name>.flaky`, says so on stderr and exits 0.
- A check that passes removes the file it did not write. `.tmp/` is ignored by Git.

## Git hooks

`nix develop` registers the repo's hooks: entered inside a checkout, it sets `git config core.hooksPath .githooks`. The path is relative, so each worktree runs the hook files of its own branch. A value that points somewhere else is left alone, and the shell says so on entry.

| Hook         | Runs                                                                        | On                                                  |
| ------------ | --------------------------------------------------------------------------- | --------------------------------------------------- |
| `pre-commit` | `looprail-dev hook pre-commit`: the checks of the `commit` tier, each with `--staged` | What is staged                            |
| `pre-push`   | `looprail-dev hook pre-push`: the checks of the `push` tier, then `looprail-dev test affected` | The checkout as it is, uncommitted changes included |

- A hook runs every check of its tier, reports each failure, and stops the commit or push when any failed.
- Skip a hook once with `git commit --no-verify` or `git push --no-verify`.
- Hooks are local and can be skipped. They are not a server-side merge check or a security boundary.

To run a hook's checks yourself:

```sh
looprail-dev hook pre-commit
looprail-dev check tidy --staged
```

- **The staged export.** A `--staged` check runs on a copy of the staged files, outside the checkout, so untracked files and unstaged edits cannot make it pass. Ignored local files and Git submodules are missing from it, so checks must not need them.
- **The Nix build.** `nix-build` builds the packages `nix_build` names in `nix/dev/go-packages.toml`, when a file under `nix_build_sources` there changed. It refuses an untracked file under those sources: stage the inputs you have reviewed, as checks never stage for you.
- **A hash mismatch.** After a dependency change causes one, review the update, then set `vendorHash` in `flake.nix` to the reported `got:` hash.
