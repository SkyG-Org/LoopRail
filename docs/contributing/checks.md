# Repository checks

This page covers the repo's read-only checks, the tests that call outside tools, and the Git hooks. The test modes are in [Development](development.md#tests).

Enter `nix develop`, then run `looprail-dev check <name>` for one check, or `looprail-dev check all` for all of them, which reports every failure.

With `--json`, a named check prints one object, such as `{"name":"docs","status":"passed","report":""}`. Running all checks prints `{"checks":[...]}` in execution order. Progress and tool output go to stderr.

The `report` string is empty for `passed`, holds the first failure for `flaky` (the retry passed), and holds the retry's failure for `failed`. The command exits 1 if any result is `failed` and 0 otherwise.

`--state` is for a looprail's shell step. It appends each `failed` result to the looprail's `failures` state, and exits 0 even when a check failed. The output stays as it is without it; add `--json` for the document.

What runs them:

- The [Git hooks](#git-hooks) run the fast checks at each commit, and the rest with the affected tests at each push.
- CI runs every check, the auto-fixes and the tests on `main`. It runs the tests only under `-race`, one job per Go package, and its `tests (-race)` job passes when every package passed, as [Tests](development.md#tests) says. Its `lint` job fails when `looprail-dev auto-fix all` changes a tracked file or leaves an untracked one. That also covers stale and missing generated files.
- The `site` workflow builds the site and checks its built pages on a pull request that touches what it is built from, and `pages` deploys it at a release, as [The website](site.md#how-it-is-checked) says.
- An agent runs only the checks and tests its change touches, and never all of them as a last pass unless its brief asks.

Checks change nothing. To fix what they find (review the result yourself):

- `looprail-dev auto-fix all` runs every fixer of the auto-fix registry, in `nix/dev/looprail-dev/autofix.nu`. Each rewrites files so the check it names passes:

  | Fixer         | Runs                                       | Group | Check it fixes |
  | ------------- | ------------------------------------------ | ----- | -------------- |
  | `go-format`   | `gofmt -w .` in `looprail/`                | `go`  | `go-format`    |
  | `tidy`        | `go mod tidy` in `looprail/`               | `go`  | `tidy`         |
  | `toml-format` | `tombi format --offline` on the TOML files | `go`  | `toml-format`  |
  | `generated`   | `looprail-dev gen`                         | `go`  | `generated`    |
  | `nix-format`  | `nixpkgs-fmt` on the Nix files             | `nix` | `nix-format`   |

  `looprail-dev auto-fix <group>` or `<fixer>` runs only those. A fixer that fails, such as `gofmt` on Go that does not parse, prints its error and the others still run; its check then reports it. A new fixer is one more registry entry, which `auto-fix` completes with no other change. The `tooling` check fails when a fixer names a check that does not exist.

- `looprail-dev lint [go|nix|all]`, `all` by default, runs the registry's `go-format` and `nix-format`, which rewrite files, then `go generate`, `go vet` and `staticcheck`, which only report: fix those by hand. `--watch` reruns it when a Go or Nix file changes.

| Name          | What runs                                                                                                                                                                                                                                                                                                   |
| ------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `conflicts`   | Fails on an unmerged file, or a tracked or untracked line starting with `<<<<<<<` or `>>>>>>>`                                                                                                                                                                                                              |
| `docs`        | Fails on a Markdown file, tracked or not, that breaks one of the four [docs rules](updating-docs.md#the-rules-every-doc-follows): over 300 lines, a cell over 300 characters, a sentence over 50 words or a line over 600 characters. It names each file, line, rule and size. No file is exempt            |
| `lrp`         | Fails on a format change with no new LRP in `looprail/lrp/proposals/`, or a change to a released migrator's test data, then runs the `internal/spec/migrate` tests. It reads the load-rule ids from the Go sources, as [the lrp check](#the-lrp-check) says |
| `naming`      | Fails when a looprail in `.agents/looprails/` has no entry in `looprail_titles` in `nix/dev/looprail-dev/check.nu`, an entry names no file, or a `[metadata] name` differs from its entry, naming the file and the declared and expected titles |
| `go-format`   | `gofmt -l`                                                                                                                                                                                                                                                                                                  |
| `nix-format`  | `nixpkgs-fmt --check` on the Nix files                                                                                                                                                                                                                                                                      |
| `toml-format` | `tombi format --offline --check` using the repository’s `tombi.toml`                                                                                                                                                                                                                                        |
| `toml-lint`   | `tombi lint --offline --error-on-warnings` using the same configuration and local Looprail schema, so a warning fails the check                                                                                                                                                                             |
| `vet`         | `go vet ./...`                                                                                                                                                                                                                                                                                              |
| `staticcheck` | `staticcheck ./...`                                                                                                                                                                                                                                                                                         |
| `tidy`        | `go mod tidy -diff`, which rewrites nothing                                                                                                                                                                                                                                                                 |
| `parity`      | The `internal/front/parity` tests but the replay: event coverage, element coverage and the import rules. The replay and the same-call test run with the tests. [Front-end parity](#front-end-parity) says what each covers                                                                                  |
| `generated`   | `TestSpecMatchesTheCommittedFiles` and three tests of the tracked files in `internal/cli`, and the `sitegen/guide` tests: the two schemas are current, the Spec page builds from the code and the guides, and the docs' links land. [The generated check](#the-generated-check) has the detail |
| `format`      | `internal/docgen/specdoc`, `internal/spec`, `spec/rules`, `spec/tmpl`, `spec/schema` and `looprail/lrp` tests: schema matches loader, documented examples, load errors, field and rule coverage, LRP and migration parsing, and the breaking-LRP-needs-guide rule                                                        |
| `std`         | The `internal/front/std`, `internal/front/events` and `internal/notify` tests: wire field coverage, accepted replies, the engine's JSON of a step and a failure, and what each recorded event notifies. The D-Bus sink's test starts a private `dbus-daemon`, and skips when it is not on `PATH`            |
| `mcp`         | All `internal/front/mcpserver` tests: the catalog, tools and states agree, and a status reports what the TUI shows of each recorded run                                                                                                                                                                                                                               |
| `acp`         | `internal/agent/harness` tests except `TestClaude*` and `TestACPContract*`, with fake ACP processes. `TestOpaqueArgv` passes spaces, quotes, shell metacharacters and a newline unchanged                                                                                                                   |
| `shell`       | `TestShell*` in `internal/run/kinds`: outputs through LOOPRAIL_OUTPUTS, quoting, an absolute LOOPRAIL_CURRENT_RUN_DIR                                                                                                                                                                                       |
| `web`         | Every test in `internal/front/render`, `internal/front/progress`, `internal/front/web2` and `sitegen/...`, whose tests build the site, and `TestRender*`, `TestWebServesAWaitingRun` and `TestStatusWeb*` in `internal/cli`. [The web check](#the-web-check) has the detail                                         |
| `tooling`     | Runs every `*_test.nu` in `nix/dev/looprail-dev/`, which check the developer commands, the launcher's choice of scripts and its quoting of arguments, failure files, staged checks, Git hooks, completions, auto-fixes, package selection and LRP checks                                                                                 |
| `looprails`   | Builds `looprail` from the checkout, then runs `looprail validate` from the root on every `*.toml` in `.agents/looprails/` and below `docs/examples/`, with the looprails each one runs. It names each file that does not load                                                                              |
| `nix-build`   | `nix build --no-link --no-update-lock-file` of `…#looprail`, `…#looprail-release` and `…#looprail-site`, when what they are built from changed: the packages, the vendorHash, the cross-compiled release targets and the site, whose build gets the whole of `site/`, `docs/` and `assets/` |
| `security`    | `govulncheck ./...` for known vulnerabilities, then `gitleaks` for secrets in a checkout's history or a `--staged` copy                                                                                                                                                                                     |

- The Go checks' packages and `-run` and `-skip` filters come from `nix/dev/go-packages.toml`, read from the checkout every time. A change that moves a Go package updates that file, with no need to re-enter `nix develop`. The `tooling` check fails when a path it lists is missing.
- Go checks run with `-count=1` and a five-minute timeout per package. `acp` calls no paid model and needs no credentials.
- These checks catch regressions. They do not prove backwards compatibility, or replace reviewing a deliberate format or protocol change. Nor do they enforce design, comment quality, every documentation rule, or deterministic concurrency.
- Keep the rules in the testing skill. `looprail-dev test affected` can include external integration tests.

## What the larger checks cover

### The lrp check

- It compares the checkout, untracked files included, with its merge-base with origin/main, or origin/main itself during a merge. It passes on main.
- A format change is a change to `looprail.schema.json` other than its descriptions or an `"additionalProperties": true`, which JSON Schema assumes when it is missing. A change to `internal/spec/since.go` other than its comments is one too, and so is a change to the ids of the load rules.
- A format change fails unless it adds a new LRP under `looprail/lrp/proposals/` and bumps `spec.Version`, and that LRP's `since` is the new version. A draft LRP the merge-base holds with no `since` counts as new once the change sets its `since`. A bump with no new LRP fails too.
- The rule ids are compared over all load rules as one set: each `rules.New` call in `looprail/internal/spec/rules.go` and `looprail/internal/spec/tmpl/rules.go`, an id given as a constant read from its declaration in `looprail/internal/spec/schema/load.go`, at the merge-base and in the checkout. So a rule may be reworded or move file with no LRP. An id added or removed is a format change named with its file, and an id declared twice counts as added.
- `TestTheLRPCheckReadsEveryLoadRule`, in `looprail/internal/spec/`, fails on a `rules.New` call the check would miss: one in a Go file that `rule_files` in `nix/dev/looprail-dev/check.nu` does not name, one through another name for the package, or one whose group is not `rules.<Group>` or whose id is neither a string nor a constant.
- A released migrator is frozen. A file under `internal/spec/migrate/testdata/<version>/` that the merge-base holds fails when it changes or goes, and `<version>` is at or below the merge-base's `spec.Version`. A new file, and any file of a later version, is free.
- The `internal/spec/migrate` tests check that each migrator's guide steps are its fixes, with the same ids, marks and order. Each fix has a before and after pair in TOML and JSON, which that fix alone turns one into the other.
- The corpus of past-spec looprails migrates with no error. Only the lines a change names differ, and a second run changes nothing. Once the places left by hand are done, the file loads to the same schemas and agents as its hand-moved copy. The Doc keeps its comments, order and layout.

### The generated check

- The two JSON Schemas are the only generated files. `TestSpecMatchesTheCommittedFiles` fails when `looprail spec --json` or `looprail spec --std` does not print `looprail/looprail.schema.json` or `looprail/looprail-std.schema.json` byte for byte.
- The spec's pages and the reference (the MCP, protocol, telemetry and command line pages, the command line's an index and a section per command) are built in memory and written nowhere. The `sitegen/guide` tests build the Spec page from the checkout, so each failure [The spec page](site.md#the-spec-page) lists fails the check, a command's section that does not match its node's flags and exit codes among them.
- `TestEveryGlossaryTermIsLinked` in `looprail/sitegen/guide/docs_test.go` checks every anchor of `site/mds/glossary.md` is linked from another guide, a page of `docs/` or `README.md`, and every such link names an anchor that exists. `TestRelativeLinksLeadToFiles`, in the same package, holds every relative link of `docs/`, `README.md` and `.agents/skills/` to a file that exists or a page the spec page holds, links in code blocks and absolute, other-site and pure-anchor targets excepted.
- `TestNoTrackedFileHoldsTheRetiredName` fails when a tracked file holds the project's former name, in any case. `TestSourceDrawsOnTheOutputPackage` fails on a non-test file of `internal/cli` that writes an ANSI escape, imports lipgloss or writes a usage line of its own outside `help.go`, so the commands draw on `internal/front/ui`.
- `TestNoTrackedFileNamesARenamedCommandByItsOldName` git-greps the tracked files for `looprail (ask|reflect|status|answer)` and fails on a line that names a command moved under runs by its old name. Its allow-lists spare the alias table of `site/mds/configuration.md`, the pi extension and the LRP pages, which keep the names of their time.

### The web check

- The page's own scripts are TypeScript, compiled in strict mode by the page's tsconfig when `go generate` runs.
- `TestPageScriptsTypeCheck` type-checks the browser tests' scripts with `tsc --checkJs`. It checks them against the declarations `tsc` emits from the Expert page's TypeScript, and the tests' own globals in `testdata/test-globals.d.ts`. A script that calls what the root `looprail` does not have fails it, as `TestPageScriptsTypeCheckCatchesAnUnknownCall` shows. A missing `tsc` skips them, or fails them when `CI` is set.
- `TestPagesDefineNoGlobalButTheRoot`: the pages `looprail render` writes and the live page define no global of their own but `looprail`, the root [ts/README.md](../../looprail/internal/front/ts/README.md#the-root) gives the reasons for.
- `TestPageScriptsLint` and `TestPageScriptsLintCatchesEachRule` lint the pages' TypeScript under `looprail/internal/front/` with `biome` and `front/biome.json`: no `any` without a stated reason, no unused code, no floating promise, no `@ts-ignore`, namespace not `module`, and the `html-sinks.grit` plugin holds every HTML sink to a static string.
- The tests hold the same files to the rules biome has no rule for: no `@ts-nocheck`, no source suppression but an `any` with its reason, and `///` references only by path. The rules live in `looprail/internal/front/lint/README.md`. A missing `biome` skips the tests, or fails them when `CI` is set. Like every test of the `web` check, CI runs them with the tests.
- The page draws no graph, its links land, and its markup is balanced and carries every hook the scripts reach for.
- In headless Chromium the page shows the Line view with its on_fail paths, the Setup view, step details, the filter, the chooser and the theme.
- The live page draws the looprail from a `design` event and follows a faked run. It finds each element of the web inventory by its `data-el`. It shows a shell step's whole output, a `for_each` step's rows, the Setup limits and the status bar's Pause, Resume and Stop…, which asks first.
- It covers the operator's note lines, trail and live work on a failure, and the failure bar and modal with its decision bar, keys and operator column. It also covers the shared modal shell (`TestLiveModal`), In and out (`TestLiveIO`), an editable fix, and Ask Operator and Self-reflect with their Stop. On the page `run --web` serves, the header shows the Simple page's Ask Operator control, which opens the Ask Operator view and, as Close Operator, leaves it (`TestLiveServedAskOperatorIsTheSimplePagesControl`).
- Setup hides key values. The default live page shows recorded questions and failures, and draws a run whose looprail file was deleted.
- The Simple page's tests replay trimmed real runs and check the Now strip, counts and time line at chosen points, the page drawn on the server, and the Steps panel of a pinned step of each kind and state. Edits of the replays add a failure that asks, a question while pinned and a resumed run with no earlier `output.log`. The panel's headings and classes must stay the Expert page's.
- In headless Chromium, the Simple page's script swaps in a change and pins a stop with no reload, moving the focus to the panel and back. Fed events by render's `live-prelude.js`, the Expert page's scripts it carries open the request, failure, Stop and Outputs modals, and the value viewer and the `+n` inputs modal open above a modal: the header's row of inputs stays pressable above the scrim of an open modal. Render's `live-inputs.js` checks the same `+n` on the Expert page run `--web` serves, its inputs drawn from the view stream.
- Each test binary runs its page tests in parallel tabs of one shared headless Chromium, as [Where code goes](development.md#where-code-goes) says.
- The site's tests are the tests of `looprail/sitegen/sitetest`, which build the site from `site/` and check every page: the header and footer, links, nothing loaded from another site, render's look, the release downloads, and each page in headless Chromium, as [The website](site.md#how-it-is-checked) says.

## Front-end parity

The web page and the TUI show the same run. The `parity` check covers element coverage, event coverage and the import rules. The replay and the same-call test run with the tests.

| Part                 | Where                                                                                      | Runs                                                                                                                                                                                                                          |
| -------------------- | ------------------------------------------------------------------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Element coverage     | `internal/front/parity/elements_test.go`                                                   | In the check: each element of `internal/front/parity.toml` against the page's `data-el` attributes and the TUI's registered panes. The Simple page has no entry and is exempt                                            |
| Same run, same facts | `TestTheSameRunShowsTheSameFacts` in `internal/front/parity/replay_test.go`                | With the tests, in headless Chromium: each recorded run of `internal/front/parity/testdata`, replayed into the page through the live prelude and `testdata/live-parity.js` of `front/render`, and into the TUI with `teatest` |
| Same call            | `TestRunAndStatusReachTheirFrontEndsThroughTheSameCall` in `internal/cli/samecall_test.go` | With the tests: `run --web`, `runs status --web <run-id>` and `runs status --watch <run-id>` follow one run, and each front end gets the same events from `attachFront`, byte for byte                                                  |
| MCP, same facts      | `TestAStatusReportsWhatTheTUIShowsOfARecordedRun` in `internal/front/mcpserver/parity_test.go` | In the `mcp` check: each recorded run, replayed into the TUI's model and into the MCP server's, gives in `get_looprail_status` the TUI's run state, steps, runs and retries, items and open requests at each stop |

- Element coverage: every `data-el` of the page's assets has an entry in `parity.toml`, with the TUI's pane that shows it or an exemption with a reason. Every entry's pane is registered, and every registered pane is in an entry.
- Event coverage: every event and field of `--std` is consumed or ignored, with a reason, by a consumer `coverage_test.go` declares, `front/model` the first. The live page's `ts/expert/state/live-design.ts` reads each field of the `design` event the page says it consumes.
- Import rules: `front/web`, `front/web2`, `front/tui` and `front/term` reach none of `run/engine`, `run/flow` and `run/operator`, directly or through the packages they import, but through a package `exempt` in `layering_test.go` names with its reason: `front/attach`, `front/content` and `lrinfo`. A hit names its chain, as `front/tui -> front/term -> run/engine`, and an exemption no longer needed fails. `internal/cli` calls no `runner.Run`, and `front/events`, `front/model` and `front/progress` reach nothing under `run/`.
- Element coverage and the same-run replay compare only the Expert page and the TUI. The Simple page (`front/web2`) keeps its exemption, since its header is the Expert page's own, whose elements, `status-bar` among them, have entries. It has its own replay tests in `front/web2`.
- The replay stops while the offer to update the files waits, and once it was taken, while each question of the run waits. It stops at the end too, with the logs as they stood then.
- At each stop, for each element with `facts` in `parity.toml`, it compares what the page and the TUI's pane show. That is the run's state, step names and states, the run and retry each step is on, the for_each items and the open requests. It is also an open typed question's kind, option ids in the order they show, and shown proposal, and the failure's choices and the step runs the trail lists.
- For the offer to update the files, it compares each file with its counts and the step that runs it, each place left by hand, and its choices. A difference names the `data-el`, the pane, the fact and the row.
- A recorded run is the folder of any run: copy its `events.jsonl` and its `logs/` into a folder of its own under `internal/front/parity/testdata/`, and the replay picks it up. Replace the paths of the machine it ran on, such as `/home/<you>/...`, with `/w`.
- The same-call test fails when a command reaches its front end with another function than `attachFront`, in `internal/cli/follow.go`, or is given another front function.
- `parity.toml` lists the server facts too: each field of an MCP tool's answer that `front/model` does not hold, such as `pid`, `last_output` or the cursor, with why only the server knows it. `TestEachServerFactHasItsReason` fails on an entry with no reason. The MCP server builds every other field from the `model.Run` it follows each run's events into. It lists as well, under `left_out`, each field of `model.Run` that no MCP answer gives, with why the status leaves it out; `TestEachLeftOutFieldHasItsReason` fails on an entry with no reason, or that names no field of `model.Run`.
- The live prelude fakes the server's search of a run's records for every live page scenario. `TestTheLivePreludeSearchesAsTheServerDoes` in `internal/front/web/fakesearch_test.go` runs that fake under node, and asks it and the server's search the same queries over the same records. So the page tests cannot pass against a search the server does not have.

## Command line tests

The `internal/cli` tests hold every node of the command registry, as [Commands](development.md#commands) says. No check runs them: `looprail-dev test` does, and CI's race job of `internal/cli`.

- The registry tests: `TestEveryNodeIsComplete` fails on a node that lacks what every node declares, or on two top-level commands at one position of a group. `TestDispatchAcceptsOnlyNodes` checks that each node's path calls it, and that any other word exits 2 with `"<word>" is not a command`. `TestCompleteEveryNode` completes each command, flag and argument kind.
- The behaviour test, `TestEveryNodeHelpBehaves`: `<command> --help` and `-h` print on stdout what `help <command>` prints and exit 0, with no escape code written to a buffer, and an unknown flag exits 2 with a line on stderr. The help goldens test, `TestHelpMatchesTheGoldens`, pins the help of the overview and of every command that is not hidden, plain and coloured, against the goldens in `internal/cli/testdata/help/`, and the test's `-update` flag rewrites them.
- The `generated` check runs the `sitegen/guide` tests, which hold each command's section to its node's flags and exit codes.
- `TestBashCompletionShell`, `TestZshCompletionShell`, `TestFishCompletionShell` and `TestNushellCompletionShell` in `looprail/internal/cli/completion_shell_test.go` source the script `looprail completion` prints in each shell and compare its candidates with the engine's, and `TestOldBashCompletionShell` runs the pre-protocol bash script `testdata/completion/looprail-v1.bash` against this binary. A missing shell skips its test; `nix develop` provides bash, zsh, fish and nushell. The nushell test pins nushell 0.116.1, because its completion API changes between releases.

## Harness contract tests

A contract test checks that an outside tool still behaves as looprail expects.

- `TestACPContract*` in `internal/agent/harness` start each built-in harness through `harness.Start`, in a temporary directory, with an empty `HOME` and no harness's key or setting in the environment. The codex and grok blocking tool and read-only tests and the compaction tests of all but claude are the exception, below.
- With an empty `HOME`, pi's Command Code provider has no cached catalog, so pi waits up to 10 seconds for the live one before it answers. `acptest.IsolatedEnv` points `COMMANDCODE_MODELS_URL` at a closed local port, so pi starts without the network.
- Each handshake has 30 seconds, and pi's has 2 minutes. pi-acp starts two Node processes, and pi transforms its TypeScript extension with Babel unless `TMPDIR` caches it. That is under a second on an idle machine, but took 17 to 59 seconds with 30 busy processes per core, as on a runner during the race tests.
- They check that initialize agrees on the ACP version and that `session/new` returns a session id.

| Test                                                      | Binary and arguments |
| --------------------------------------------------------- | -------------------- |
| `TestACPContractClaude`                                   | `claude-agent-acp`   |
| `TestACPContractCodex`                                    | `codex-acp`          |
| `TestACPContractGrok`                                     | `grok agent stdio`   |
| `TestACPContractGoose`                                    | `goose acp`          |
| `TestACPContractPi`                                       | `pi-acp`             |
| `TestACPContractClaudeServerTools`                        | `claude-agent-acp`   |
| `TestACPContractClaudeReadOnly`                           | `claude-agent-acp`   |
| `TestACPContractCodexReadOnly`                            | `codex-acp`          |
| `TestACPContractGrokReadOnly`                             | `grok agent stdio`   |
| `TestACPContractClaudeBlockingTool`                       | `claude-agent-acp`   |
| `TestACPContractClaudeAskHuman` (in `internal/run/kinds`) | `claude-agent-acp`   |
| `TestACPContractCodexBlockingTool`                        | `codex-acp`          |
| `TestACPContractGrokBlockingTool`                         | `grok agent stdio`   |
| `TestACPContractClaudeCompaction`                         | `claude-agent-acp`   |
| `TestACPContractCodexCompaction`                          | `codex-acp`          |
| `TestACPContractGrokCompaction`                           | `grok agent stdio`   |
| `TestACPContractGooseCompaction`                          | `goose acp`          |
| `TestACPContractPiCompaction`                             | `pi-acp`             |

- `nix develop` provides `claude-agent-acp`. The others come from your machine's PATH. A missing binary skips with `<binary> is not on PATH`, or fails when `LOOPRAIL_HARNESS_TESTS=1` is set.
- No CI job runs them. A job that runs them on a schedule would label the issue it opens for a failure `tests`.
- The claude tests also send one prompt, to a fake Anthropic API. The others call no model, except the codex and grok blocking tool and read-only tests and the compaction tests.
- The `*BlockingTool` tests give the session one MCP server, served by the test binary, whose tool blocks and then answers. The turn must end with that answer, after the block. [A tool call that waits for a person](../../site/mds/agent-setup.md#a-tool-call-that-waits-for-a-person) has what they found.
- The block is `LOOPRAIL_BLOCKING_TOOL_WAIT`, a Go duration: 75 seconds by default, longer than the 60 seconds a harness caps an MCP call at when it takes the MCP SDKs' default, and `65m` for the long run.
- `go test` stops every test at its `-timeout`, 10 minutes by default, and `looprail-dev test` has no flag for it. Run the long run from `looprail/` as `LOOPRAIL_BLOCKING_TOOL_WAIT=65m go test -timeout 80m -run 'BlockingTool$' ./internal/agent/harness/`. A `-timeout` shorter than the block and 2 minutes fails the tests at once, naming the one they need.
- The codex and grok ones prompt the real model with your own login, so they skip unless `LOOPRAIL_PAID_TESTS=1` is set.
- The `*Compaction` tests run a read-only session, as a gate's is: a first turn, the harness's `/compact` command, and a turn after it. No turn may fail, a refused permission above all, `Spec.OnCompaction` must hear a completed compaction, and the last message of the turn after it must hold no compaction notice. Claude's must also carry its tokens.
- A `*Compaction` test logs what the harness sent, each session update's kind, title, tool kind, status, `_meta` and `rawOutput` and each other notification or request, when it fails, and with `-v` when it passes.
- `TestACPContractClaudeCompaction` runs against the fake Anthropic API and needs no login. The codex, grok, goose and pi ones prompt the real model with your own login, so they skip unless `LOOPRAIL_PAID_TESTS=1` is set.
- What each harness sent on 2026-11-26:

  | Harness                         | What it sent                                                                                                                                                                                        | Result |
  | ------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------ |
  | claude-agent-acp 0.100.0        | A `Compact conversation` tool call of kind think, ended with no figures, then an update with no status whose `_meta.jetbrains.air.contextCompaction` holds the trigger, the tokens and the duration | passes |
  | codex-acp 2.8.0 (codex 0.171.0) | The same tool call, with no figures at all, and a `usage_update` before and after                                                                                                                   | passes |
  | grok 1.0.77                     | Only the extension notification `_x.ai/session_notification`, whose update `auto_compact_completed` holds `tokens_before` and `tokens_after`, and no `usage_update` at all                          | passes |
  | goose 1.51.0                    | With the `claude-acp` provider, a message that `/compact` is not available, as that provider manages its own context                                                                                | fails  |
  | pi                              | Not run: `pi-acp` was not on PATH                                                                                                                                                                   | -      |

- `TestACPContractClaudeServerTools` runs the session read-only with one MCP server, served by the test binary, whose tools it may call, as the operator's session runs. The model calls that server's tool, then asks to write a file and to run a command: the tool must run, and the file and the command must not be made.
- The `*ReadOnly` tests run a read-only session with that server, as the operator's runs. The model reads, greps and lists a file in a folder outside the session's, calls the server's tool, and asks to run a command. No read, search, list or server call may be refused, and the command must not run.
- `TestACPContractClaudeReadOnly` runs against the fake Anthropic API. It also checks that Bash, Write and Edit are not offered, and that a refusal's reason, for another server's tool, reaches the model. The codex and grok ones prompt the real model with your own login, so they skip unless `LOOPRAIL_PAID_TESTS=1` is set. A refusal there must be of a command.
- `TestACPContractClaudeAskHuman` runs an agent step through the engine on the real `claude-agent-acp`, against the fake Anthropic API, whose model calls [`ask_human`](../../site/mds/agent-questions.md). The tool server is the test binary serving the hidden `ask-tools` command, and the person's answer must reach the model as the tool's result. It skips or fails as the claude tests above do.
- With the empty `HOME` no harness is logged in. A harness may refuse `session/new` with ACP's auth_required error, or, as goose does, with an internal error saying a configuration value is not found. That passes when initialize agreed on the ACP version.
- A handshake has 30 seconds. `TestACPContractFailsOnABrokenCommand` checks that a bad command fails at initialize, with no ACP version agreed, rather than hangs.

They run the tools on your PATH, so the `acp` check leaves them out. Run them with `looprail-dev test`.

## pi extension tests

`looprail/internal/install/pi` tests the pi extension that `looprail install` writes, with the `node`, `tsc` and `pi` that `nix develop` provides.

| Test                            | What it checks                                                                                                                                               | Needs       |
| ------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------ | ----------- |
| `TestExtensionTypeChecks`       | `index.ts` type-checks against the declarations of the `pi` on PATH                                                                                          | `tsc`, `pi` |
| `TestOpenQuestion*`, `TestLog*` | the log readers, cut out of `index.ts`                                                                                                                       | `node`      |
| `TestExtensionStateLogic`       | the whole extension against a stub pi, with its own clock: first look, end, question, resume, cancel, a question an hour old, two copies, a load thrown away | `node`      |

- A missing tool skips the test, or fails it when `CI` is set.

## Page module tests

`TestPageModulesInNode` in `looprail/internal/front/render` runs `node --test` on every `*.test.js` under `looprail/internal/front/ts/`, using the `node` that `nix develop` provides. They test the page scripts that decide with no document under them. The test is part of the `web` check, and CI runs it with the tests. The TypeScript modules are namespaces under the one `looprail` global, and the tests run each from its compiled script through `ts/load.js`.
`live-notes-model` (what a note says, where the notes go for a width, the stored toggle) is `ts/expert/notes/live-notes-model.ts`. `live-trail-names` (how the trail's jump index names an item) is `ts/expert/trail/live-trail-names.ts`, `line-fit` (when the Line draws its rows anew) is `ts/expert/page/line-fit.ts`, and `markdown` (how agent text and briefs render as Markdown) is `ts/common/markdown.ts`.
`live-loopback` (how the Line names an item and words a loop back) and `live-model` (what the rows read of a step's runs and items, and the folding rules) are `ts/expert/model/live-loopback.ts` and `ts/expert/model/live-model.ts`, and `live` (how the run's messages make its run, step and request views) is `ts/expert/core/live.ts`. Each is tested beside it.

- A missing `node` skips the test, or fails it when `CI` is set.
- A new pure TypeScript module's test needs no change to the test, and the page carries a compiled script by its base name in `pageScripts` (or `stateScripts`, or `theme-head.js`). When its name starts with `live`, the live page carries it on its own.

## System One live tests

`TestLive*` in `looprail/internal/systemone/live_test.go` make real calls to each decision-model provider preset of `systemone.Lookup`, at its own endpoint and in its own wire format. Each test asks a yes/no, a choice and a score question at once.

| Test | Preset | Model | Key |
| ---- | ------ | ----- | --- |
| `TestLiveTypeSafe` | `typesafe` | `jev-latest` | `TYPESAFE_API_KEY` |
| `TestLiveCommandCode` | `commandcode` | `typesafe/jev` | `COMMAND_CODE_API_KEY`, or for now `COMMAND_CODE_API_KEY2` when it is set |
| `TestLiveOpencode` | `opencode` | `jev-1.14` | `OPENCODE_API_KEY` |
| `TestLiveOpenRouter` | `openrouter`, and its `/api/alpha/decisions` route | `typesafe/jev-1.14` | `OPENROUTER_API_KEY` |
| `TestLiveOpenAI` | `openai` | `gpt-6-luna` | `OPENAI_API_KEY` |
| `TestLiveGoogle` | `google`, which no live call has verified yet | `gemini-decision-1` | `GEMINI_API_KEY` |

- They skip under `-short`, when their key is not set, and when the provider is overloaded or unreachable.
- With `LOOPRAIL_HARNESS_TESTS=1`, every skip except `-short` is a failure.
- The offline tests check each preset's answers and error bodies against the fake server in `systemonetest`. The samples they use are in `looprail/internal/systemone/testdata/`.

## What the tests leave out

These areas are accepted as untested: no job and no measure covers them. A change of mind means adding the job or the measure and taking the line out of this table.

| Area                  | Not tested                                                                                                                                                                                                                                                                  | Why it is accepted                                                                    | What covers part of it                                                                                         |
| --------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------- |
| Platforms             | linux arm64 and darwin arm64, which `nix/packages/release-targets.json` ships beside linux amd64. Every job of `main-checks.yml` runs on the self-hosted NixOS runner, so the tests run on linux amd64 only. `proc_other.go`, in `internal/run/supervisor`, runs in no test | No runner of another platform                                                         | `nix-build` cross-compiles every target in `looprail-release`, but runs none; `proc_other.go` is a small file    |
| System One live calls | `TestLive*` run in no CI job, so no CI run calls a real provider                                                                                                                                                                                                              | No API key in CI                                                                      | The fake backend in `systemonetest` and the offline tests; see [System One live tests](#system-one-live-tests) |
| The page's scripts    | Which lines of the page's scripts the tests reach — the TypeScript under `front/ts/` and its compiled output in `assets/gen/`; nothing measures it                                                                                                                            | The page is not Go, and a coverage tool for headless Chromium is not worth its upkeep   | Headless Chromium tests and the build's strict `tsc`                                                             |
| Smaller               | `nix/packages/install.sh` is run by no test, and the only fuzz target is `FuzzValidate` in `internal/scripting`; the spec loader and `spec/tmpl` have none                                                                                                                  | A short script, and a loader the format tests already pin                             | `TestTheInstallScriptDownloadsFromTheRelease` reads the script's base address; the `format` check's tests of the loader and `spec/tmpl`          |

## Failure files

- A check that fails runs once more on its own, and passes if that rerun passes. A check passes only when a run of it passes; nothing is skipped.
- A check that fails both runs exits 1 and writes the rerun's output to `.tmp/checks/<name>.failure`, also with `--staged`, for a person to read.
- A check that passes only on the rerun is flaky: it writes the first failure's output to `.tmp/checks/<name>.flaky`, says so on stderr and exits 0.
- A check that passes removes the file it did not write: a first-run pass removes both.
- `.tmp/` is ignored by Git. Two runs of the same check in one checkout share the file.
- `check all` runs the checks one after another and exits 1 if any failed.

## Git hooks

`nix develop` registers the repo's hooks: entered inside a checkout, it sets `git config core.hooksPath .githooks`. The path is relative, so each worktree runs the hook files of its own branch, though the checks they call are the main checkout's, as [Environment](development.md#environment) says.

A `core.hooksPath` that points at this repo's `.githooks` by an absolute path, the main checkout's or a worktree's, is rewritten to that relative path, and the shell says so once. A value that points somewhere else is left alone, and the shell says so on entry.

| Hook         | Runs                                                                                                                                                                                                  | On                                                  |
| ------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------- |
| `pre-commit` | `looprail-dev hook pre-commit`: the `commit` tier, `conflicts`, `docs`, `lrp`, `naming`, `go-format`, `nix-format`, `toml-format`, `toml-lint`, `vet`, `staticcheck`, `tidy` and `parity`, each with `--staged` | What is staged                                      |
| `pre-push`   | `looprail-dev hook pre-push`: the `push` tier, every other check, then `looprail-dev test affected`                                                                                                   | The checkout as it is, uncommitted changes included |

- Each check in the registry, `registry` in `nix/dev/looprail-dev/check.nu`, names its tier, and the registry is the only list of checks. The `tooling` check fails on a check with no tier or an unknown one, and so does each hook.
- A hook runs every check of its tier and the tests, reports each failure, and stops the commit or push when any failed. A failed check reruns once, as [Failure files](#failure-files) says.
- `.githooks/pre-commit` and `.githooks/pre-push` call `looprail-dev` directly when it is on the PATH, and through `nix develop --command` otherwise, so a hook enters the dev shell at most once. A push that only deletes remote branches runs nothing.
- Skip a hook once with `git commit --no-verify` or `git push --no-verify`.

To run a hook's checks yourself:

```sh
looprail-dev hook pre-commit
looprail-dev check tidy --staged
```

**The staged export.**

- Each check exports the staged files with `git checkout-index` to an emptied folder, `looprail-staged/<checkout hash>/<check>` in `$XDG_CACHE_HOME` or `~/.cache`. Untracked files and unstaged edits cannot make it pass.
- The folder is the same on every run, because `go vet` and `staticcheck` cache their results by path. Two staged runs of one check in one checkout at once share it.
- The export changes nothing in your checkout and is removed afterwards. To test work in progress, run `looprail-dev check all`.
- Stage new check tooling before you try its staged form. Do not change what is staged while a hook runs.
- Ignored local caches and config are missing from the export, so checks must not need them.
- Git submodules are not exported.

**The Nix build.**

- **What.** `nix-build` builds the packages `nix_build` names in `nix/dev/go-packages.toml`: `looprail`, `looprail-release` and `looprail-site`.
- **When.** It runs when a file under `nix_build_sources` there changes, deletions included: `flake.nix`, `flake.lock`, `nix/`, `looprail/`, `site/`, `docs/` and `assets/`, what the flake, the packages' filesets and the site generator's build read.
- **Compared to.** `--staged` compares what is staged to HEAD. Without it, as at pre-push, checks compare to the merge-base with origin/main plus local and untracked changes, falling back to HEAD.
- **Staged.** The build uses a path flake of the export, with HEAD's commit timestamp as `lastModified` and the revision `dirty`.
- **Standalone.** The check refuses an untracked file under those sources, because a Git-flake build would leave them out. Stage the inputs you have reviewed. Checks never stage for you.
- **To build regardless,** run `nix build .#looprail .#looprail-release .#looprail-site`.
- **Hash mismatch.** After a dependency change causes one, review the update, then set `vendorHash` in `flake.nix` to the reported `got:` hash.
- **Tests.** Nix packaging skips them, so the contract and affected tests run separately.

**Limits.**

- The first run may fetch a lot. It can be slow, or fail without network or cache access.
- A successful build proves the current platform only. Hooks are local and can be skipped. They are not a server-side merge check or a security boundary.
