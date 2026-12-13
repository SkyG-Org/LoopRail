# Development

This page covers working on this repo's code: the environment, where code goes, code style, versioning, tests, generated files and which doc a change updates. The rules an agent follows are in [AGENTS.md](../../AGENTS.md) and the skills it names, and the checks in [Repository checks](checks.md).

## Environment

`nix develop` (`nix/dev/shell.nix`) is the development environment. The flake provides every tool needed to build, test and run the code, so use it rather than system tools.

- `looprail-dev` is on the PATH inside `nix develop`.
- Entering it registers the repo's Git hooks, as [Git hooks](checks.md#git-hooks) says.
- On Linux it provides the `chromium` the browser tests run. It is wrapped with `DBUS_SESSION_BUS_ADDRESS=disabled:`, so its launches stay off the desktop's session bus, whose `xdg-desktop-portal` leaks memory on each one.
- It also provides `dbus-daemon`, which the notifier's test starts as a private session bus with no services, so no test reaches the desktop.

`looprail-dev` has two kinds of commands:

- The day-to-day commands for working on the code: `check`, `hook`, `auto-fix`, `lint`, `test`, `gen`, `diff`, `scratch`, `run` and `demo`.
- The workflow helpers, the shell steps of the looprails in `.agents/looprails/`: `merge`, `branch`, `worktree`, `ticket`, `pr`, `scope`, `wave`, `followup`, `planned`, `release`, `fix-main` and `decide`.

Each use is one nushell module in `nix/dev/looprail-dev/`, and the helpers several uses share are in `shared.nu`. A use with one action of its own is a top-level command, such as `looprail-dev diff`. A use with several nests them as `looprail-dev <group> <action>`, such as `looprail-dev merge start`.

Run `looprail-dev --help` for the list of commands, and `looprail-dev <command> --help` for what one does and its flags. That help is the reference for humans and agents alike, and this page does not repeat it. `nix/dev/looprail-dev/cli.nu` builds it from the commands' signatures, and prints it on stdout. A bare `looprail-dev`, or a group such as `looprail-dev merge` with no action, prints the help on stderr and exits 2. An unknown word prints `looprail-dev: "<words>" is not a command` and exits 2.

**Temp files and diffs.**

- Inside a looprail run, `looprail-dev` keeps its temp files, and `go`'s, in the run's `TMPDIR` and `GOTMPDIR`. Every looprail of `.agents/looprails/` declares them in `[config.tmpdirs]` ([Where the temp folders go](../../site/mds/run-folder.md#where-the-temp-folders-go)).
- Outside a run it keeps them in the checkout's scratch folder, `lrt/<hash of the checkout path>` under `$XDG_CACHE_HOME` or `~/.cache`, rather than the `/tmp` tmpfs. It makes that folder on first use. `looprail-dev scratch` prints it, for the commands run outside `looprail-dev`.
- `looprail-dev diff [remote/branch]` fetches the named branch (default `origin/main`) and prints a patch from its merge base with HEAD to the current worktree. It includes committed changes, staged and unstaged edits, and non-ignored untracked files. Each invocation uses a temporary index.

`looprail-dev` runs the main checkout's `nix/dev/looprail-dev/*.nu` on every call, so a running looprail, the MCP server and an open shell all pick up a change to them on the next call. The main checkout is the one the worktrees hang off, found through `git rev-parse --git-common-dir`.

- The launcher, `nix/dev/looprail-dev-launcher.sh`, picks the scripts, and `looprail-dev check tooling` tests its choice.
- The launcher quotes each argument that is not a plain word, and the value of a `--name=VALUE` by the same rule, so `--issue=7` stays a number. That way a flag value or a positional that starts with `-`, such as an issue titled `--json: …`, reaches the command whole. `nu main.nu <args>` would leave such an argument unquoted, and split it or run it. Only an argument that is one flag-shaped word, such as `--json` or `-x`, is still read as a flag where a positional is expected.
- It hands nu `source <dir>/main.nu; main <args>` to run. When an argument is `-h` or `--help`, the launcher instead hands nu `looprail-dev-help` (`nix/dev/looprail-dev/cli.nu`) the line it would have run and the arguments, which prints looprail-dev's own help for the command they name. `looprail-dev-help` runs the line when each `-h` or `--help` is the value of a flag, as in `--comment -h`.
- A change to the scripts in the main checkout, pulled or edited, committed or not, takes effect on the next call.
- A worktree runs main's scripts too, which match main's looprail files, and its own edits do not change the checks that judge it. To try a branch's scripts, set `LOOPRAIL_DEV_SRC=<worktree>/nix/dev/looprail-dev`. A folder with no `main.nu` fails the call.
- `LOOPRAIL_DEV_SRC=store` runs the build from when the shell was entered. So does a call in a checkout whose main checkout has no `nix/dev/looprail-dev/main.nu`, such as another repo, or outside any checkout.
- Adding a tool to the dev shell still needs `nix develop` re-entered, or `direnv reload`.

## Where code goes

| Path | Holds |
| ---- | ----- |
| `looprail/` | The Go code, and where `go` commands run. It is the repo's only Go module. |
| `looprail/cmd/looprail` | Only `main`, which calls `internal/cli`. |
| `looprail/cmd/looprail-gen` | The generator of the two JSON Schemas, `looprail.schema.json` and `looprail-std.schema.json`, and nothing else. `looprail-dev gen` runs it. |
| `looprail/internal/cli` | The commands: the registry, `registry.go`, and a file per command, as [Commands](#commands) says. |
| `looprail/internal/spec` | The looprail file format. |
| `looprail/internal/spec/schema` | The JSON Schema that an input, an output or a state entry declares: reading it, its load rules, and what the reference checks and the front ends ask of it. It imports nothing of `internal/spec`, which imports it. [Types](https://looprails.skyg.ca/guide/#format-types) says what an author writes. |
| `looprail/internal/spec/migrate` | The [migrators](../../site/mds/glossary.md#migrator): they edit a looprail file in place, keeping comments and layout. Each breaking version's is `v<version>.go`. It also plans and writes the update of a file and what it runs. `looprail migrate`, the offer to update and `migrate_looprail` call it. |
| `looprail/internal/askhuman` | The rules of the `ask_human` tool, for its bridge, the front ends, the MCP server and the operator: question kinds, the form schema subset, checking an answer, the legacy `ask` and `choices`, the tool's result, attachments and uploads. It imports nothing under `internal/run/` or `internal/front/`. |
| `looprail/internal/agent/` | The agent harnesses and sessions. |
| `looprail/internal/run/` | Running a looprail. |
| `looprail/internal/runner` | The engine side of a run: reading the looprail, checking its harnesses, the inputs, the controls and telemetry. It offers to update the files of an older spec major before the run loads them. It is also the [runner](../../site/mds/glossary.md#runner) process that `run` and the MCP server start. |
| `looprail/internal/procgroup` | The process group each shell command, MCP server and harness runs in, which dies with looprail. |
| `looprail/internal/front/` | The front ends. |
| `looprail/internal/docgen/specdoc` | The file format's docs: the spec's pages, which `looprail spec` serves and the site's Spec page shows, their templates in `pages/`, the field descriptions and examples, and the format's JSON Schema. |
| `looprail/lrp` | The proposals, LRPs, in `proposals/`, and the migration guides in `migrations/`, embedded so the binary serves them, and the one spec-version parser and order, as [Proposals in the code](#proposals-in-the-code) says. |
| `looprail/internal/systemone` | The client for the decision-model providers: their presets and the three wire formats. |
| `looprail/internal/telemetry` | The anonymous usage telemetry: its switches, events, queue and background sender. |
| `looprail/internal/update` | The update check: whether a newer release is out, its switches, its cache and the notice. [Installing looprail](../../site/mds/install.md) says what a person sees. |
| `looprail/internal/feature` | What telemetry, the update check, the notifier, the config file, front/ui and front/tui share: the switch variables' values, the rule for a release build and whether a writer is a person's terminal. It imports nothing of looprail. |
| `looprail/internal/fsx` | Replacing a file whole, through a temp file of its own beside it, named `.<base>.*.tmp`, and a rename, with its mode, folder, fsync and a last check before the rename. Every writer that replaces a file goes through `fsx.Replace`. It imports nothing of looprail. |
| `looprail/internal/text` | Cutting, folding and timing the text looprail shows, rune by rune with one ellipsis: `Clip` for prose, `ClipHard` for a fixed width, `ClipBytes` for a byte bound, `FirstLine`, `OneLine` and `Elapsed`. Every caller cuts through it. It imports nothing of looprail. |
| `looprail/internal/notify` | The notifier of a run: its settings, the classifier of `--std` events, the rate-limited dispatcher and its sinks: D-Bus on Linux, and the notify command. It imports `protocol/events` and nothing under `internal/run/`. [Notifications](../../site/mds/notifications.md) says what a person sees. |
| `looprail/internal/userconfig` | A person's own settings in `~/.looprail/config.toml`: the schema, loading each value with its source, the owner and mode check, the move of older files, and locked atomic writes. Every feature reads its settings through it. [Configuration](../../site/mds/configuration.md) says what a person sees. |
| `looprail/internal/browser` | Opening a page in the person's browser, for `render`, `run --web` and the notifier's click. |
| `looprail/internal/front/icons` | The run's status icons, which the live page's tab and the notifier show. |
| `looprail/internal/front/progress` | A run's progress, timings and estimate as numbers, with no words: the tree of steps and items, the place that runs now and the waits for a person. It imports nothing under `internal/run/`. The Simple page draws it, and `optools.RunProgress` reads it from a run folder. |
| `looprail/internal/front/ui` | How the CLI draws what a person reads: the colour rules (`NO_COLOR`, `FORCE_COLOR`, a terminal, `TERM=dumb`, `CLICOLOR`), the ANSI-16 palette, the symbols, the helpers (`Title`, `Heading`, `Text`, `KeyValues`, `Terms`, `Table`, `Checks`, `Hints`, `Error`, `Warning`, `Usage`) and the live `Region`. |
| `looprail/internal/redact` | Hiding secrets from what the operator reads: the run's own values, through the hider a caller gives, and text that looks like a secret, as `[redacted]`. `redacttest` holds the fixture its callers' tests read. |
| `looprail/internal/scripting` | The Starlark engine the operator's scripts run in: validation, and in-process runs under limits, with only the language's built-ins. A copy of `safeg/scripting` from safety-harness that may diverge from it. |
| `looprail/bgtask`, `looprail/lrinfo` | Outside `internal/`, because another repo imports them. `lrinfo` is what that repo reads of the spec, and the Markdown renderer the site builds on. |
| `looprail/sitegen/` | The site generator `looprail-dev gen site` runs: `build` builds `site/` into `site/out/`, `guide` builds the Spec page's body from the code, `highlight` colours code at build time, `linkcheck` checks the built pages' links, and `sitetest` tests the built site. [The website](site.md) covers it. |
| `nix/`, `flake.nix` | The Nix files. |
| `nix/dev/looprail-dev/` | `looprail-dev`: one nushell module per use, and the helpers several uses share in `shared.nu`. |
| `.githooks/` | The Git hooks, which call `looprail-dev hook`; [Git hooks](checks.md#git-hooks) covers them. |
| `README.md`, `CONTRIBUTING.md`, `docs/` | The pitch, the way in for human contributors, the maintainers' docs in `docs/contributing/` and the examples in `docs/examples/`. [Updating the docs](updating-docs.md#the-layout) lays them out. |
| `site/` | The site's sources: `templates/`, `static/` and the guides in `mds/`, which the generator builds into `out/`. [The website](site.md#the-layout) lays it out. |

- Each package does one job. Put new code where its job is, and don't create a package for a single function.
- Packages under `looprail/internal/` stay internal. A front end may import `internal/askhuman`.
- `internal/runner` imports no front end but `front/std`: a front end attaches to the runner through `internal/front/attach`. `looprail-dev check parity` fails on an import of `front/web`, `front/web2` or `front/tui`. The runner runs the notifier beside its events.
- `internal/cli` runs no looprail in its own process: every mode of `run` starts the runner with `runner.Start` and attaches to it. `looprail-dev check parity` fails on a call of `runner.Run` there.
- A front end reads what an event points to, such as a step's log or the operator's note, through `internal/front/content`, which may import `run/logs`, `run/rundir` and `run/operator` so the front end does not.
- The lines of the `--std` protocol are the types of `internal/protocol/events`, which imports nothing under `internal/run/`. A new event or reply is one new file there, which registers itself in the protocol's table. Types the run sends as they are, such as `Tokens`, are declared there once and aliased under `run/`, with no converter. `internal/front/std` builds the lines from the engine's events, and `internal/front/design` builds the `design` event from a loaded file, for `front/std` and for `render`'s page, which draws a file's `[state]` from it.
- `internal/front/model` is the view of a run every front end shows. It applies the `--std` events in order, and says what each event changed. It holds the run, its design, its steps with their items and attempts, the open requests, the limits and the operator. It keeps pointers to logs, never their content, and imports `protocol/events` and nothing under `internal/run/`.
- `internal/front/live` is what every front end makes of a log record: the kind of live line it stands for, its text as lines or as one line, and the bounds of what a view keeps. It imports `run/logs` and nothing else under `internal/run/`, and each front end draws the lines its own way.
- `internal/front/term`, the text of `looprail watch` and the TUI's shared helpers, draws `front/model` steps and imports nothing under `internal/run/` but `run/logs`.
- `internal/front/ui` imports nothing of `internal/cli`, `internal/run/` or `internal/front/tui`, which its `TestImportsNoCaller` holds.
- A front end that follows a runner wraps itself in `attach.Adapter`. That applies each event to a model and hands the model, the change and the content reader on. It lives in `front/attach`, so the model never reaches `internal/run/` through `front/content`.
- A new field of an event is consumed or ignored, with a reason, by each consumer of `internal/front/parity` (the model in `coverage_test.go`, the page in `page_consumer_test.go`, the TUI in `tui_consumer_test.go` and the MCP server, which consumes it by a `std` tag), or `looprail-dev check parity` fails. [Front-end parity](parity.md#when-you-change-a-front-end) says what each needs.
- A new element of the live page, named by its `data-el`, or a new pane of the TUI needs its entry in `internal/front/parity.toml`, or `looprail-dev check parity` fails. A command that follows a run reaches its front end through `attachFront` in `internal/cli/follow.go`, which calls `internal/front/follow`, the one call the MCP server follows each run through too, into a `model.Run` per run. An MCP answer's field names its `--std` names in a `std` tag, or is a server fact of `parity.toml`. [Front-end parity](parity.md#when-you-change-a-front-end) says where a change starts.
- Shared test waits go in `internal/waitfor`.
- A test that runs git, itself or through the code it tests, calls `gittest.Isolate` from `internal/gittest` first. Otherwise, run from a Git hook, it inherits `GIT_DIR`, `GIT_INDEX_FILE` and the other variables that point git at the outer repository, and writes to that repository's index.
- The page's CSP allows no external host, so a library the page uses is vendored, unmodified, in `internal/front/render/assets/vendor/`, with its licence. Its README records each file's version, source and sha256, and a test fails when the file differs. `ts/common/markdown.ts` wraps markdown-it, and every view that shows agent text renders it through that wrapper.
- The Simple page, which `--web` serves beside the Expert page, is `internal/front/web2`: the server renders its progress with `html/template` from `front/model`, and `front/web` serves both. It also draws the header's Ask Operator control, selector of the views, inputs and status bar that the Expert page follows through `view?parts=`.
- What a person answers or does on the Simple page is the Expert page's. The page carries the Expert page's live core, headless, and the scripts that `render.SimpleScript` names, and draws from `events` the requests, failures, the offer to update, the controls, the Outputs modal and the Ask Operator view. The modal shell, `ts/common/live-modal.ts`, serves both pages.
- The Simple page takes its progress, timings and estimate from `front/progress` and keeps only their words. `View.Text` gives the status bar's words as one line, which the MCP server's progress notifications send. Its tests replay trimmed copies of real runs' `events.jsonl`, in its `testdata/`, which the tests of `optools` read too. It renders agent text on the server through `lrinfo.MD`, in `web2/md.go`, and strips it to plain text with `plain` wherever it clips a line.
- Both pages' scripts are TypeScript in `looprail/internal/front/ts/`, in three parts: `common/` for the modules both share, `simple/` for the Simple page and `expert/` for the Expert page and the page of `looprail render`. `common/live-header.ts` makes the one header both live pages share work: its folds, the `?open=` address and what stays pinned. It marks the current entry of the selector of the views, and on the Expert page changes the view in place from it. `go generate ./...` in `looprail/` compiles them to each page's `assets/gen/`, which Git ignores, so no compiled script is committed.
- Every page draws a value through the one value component, `looprail.json.value` in `ts/common/json.ts`: its line, or a chip that opens the value viewer, a tree with its secrets masked. The server draws the same markup through `render.Value`, in `render/value.go`, for the Simple page and a page `looprail render` wrote. The MCP app carries the compiled script, inlined. `json.cases.json` holds the two alike, and [The pages' TypeScript](../../looprail/internal/front/ts/README.md) says who draws with which.
- A fresh clone runs `go generate ./...` in `looprail/` before a plain `go build`, which fails until then with `undefined: run_go_generate_in_looprail_first`. `looprail-dev`, the nix packages and CI run it themselves. [The pages' TypeScript](../../looprail/internal/front/ts/README.md) says how the build works.
- Headless Chromium for a page's tests goes through `internal/front/render/browsertest`. A test binary starts one Chromium on the first page a test opens and drives it with chromedp, and the `TestMain` of each package that opens pages calls `browsertest.Run`, which stops it when the tests end.
- Each page opens in a tab of a browser context of its own, so pages share no storage unless a test opens them in one `browsertest.NewProfile`, as a reload does. Dark mode and reduced motion are emulated per tab with `browsertest.Dark` and `browsertest.ReducedMotion`, never set as browser flags.
- A page test that shares no files, server or global state calls `t.Parallel()`. At most half of `GOMAXPROCS` tabs, and at least two, run at once. Under `-race` or with `CI` set, at most a quarter of `GOMAXPROCS` tabs, and at least two, run at once, and a tab gets 8 times its virtual time budget in real time rather than 4.5.
- ACP test helpers go in `internal/agent/acptest`, and System One's, with the fake server, in `internal/systemone/systemonetest`.
- Telemetry test helpers, with the fake collector, go in `internal/telemetry/telemetrytest`. The `TestMain` of a package whose code records events sets `LOOPRAIL_TELEMETRY=off`.
- A test turns telemetry on with `telemetrytest.On`, which bounds each send to half a second, in the test and in the binaries it starts. `telemetrytest.Terminal` makes one writer count as a terminal, so the test sees the notice. The tests of telemetry's hard rules across every collector reply are in `internal/cli/telemetry_e2e_test.go`.
- Notifications are off in a Go test binary, the runners it starts included, so no test reaches the desktop or runs a notify command it did not give. A test that checks what a run notifies sets `LOOPRAIL_NOTIFY_TEST_SINK` (`notify.EnvTestSink`) to a file, which the runner appends each notification to as a JSON line, as `internal/cli/notify_test.go` does.

### Commands

- Each command of `looprail` is a `node` of the registry, `internal/cli/registry.go`, declared in a file of its own, which adds it with `register` from its `init`. A subcommand names its parent's path in `parent`. Dispatch, the help, `help --json`, the usage errors, the completions and the command line's pages of the guide page all read that tree, so a new command edits no shared table. A node's `flags` registers its flags and returns what holds their values, which dispatch parses into the call's `opts`, the other arguments in `pos`.
- `TestEveryNodeIsComplete` asks each node, hidden ones included, for a summary, details, an example that calls it and exit codes, and a top-level one for a group and a position of its own. It also asks for a completion kind for each argument and each flag that takes a value, flag rules that name only its own flags, and a `--json` flag exactly when it has an output schema.
- Every command prints through `internal/front/ui`: an `Out` made for its writer from the call's environment, and its helpers. A command writes no escape code, imports no lipgloss and writes no usage line by hand: `call.usage` prints it, through `usageError`, which builds it from the node. `TestSourceDrawsOnTheOutputPackage`, which the `generated` check runs, holds the rule: no non-test file of `internal/cli` writes an ANSI escape, imports lipgloss, or writes a usage line of its own outside `help.go`.
- To rename a command, give its node the new name, and add the old path to its `aliases` with `until`, the date the hint says it works until. Nothing expires by the clock, and an alias marked `removed` runs nothing, names the new command and exits 2. A command replaced by another path (`replacedBy` on its node) can carry `until` too, which its hint prints the same way an alias's does, as `notify detail` and `notify command set`, `clear` and `show` do with `notifyMovesUntil`.
- A call by an alias runs the command, and records the old name as `alias` on its telemetry command event. At a terminal it prints `looprail: "ask" is now "runs ask"; the old name works until <date>.` at most once a day, never for a quiet command. `help <old name>` shows the command's help. `TestOldNamesGuideGivesTheCLIsDates` holds [configuration.md](../../site/mds/configuration.md)'s "Old names" table to every old name the CLI still takes, with its date or "no date".
- An alias works for at least 90 days and two releases. `status` and `answer`, now `runs status` and `runs answer`, keep theirs for 180 days, and until the `alias` field shows them in under about 5% of those commands' calls.

### The packages looprail-dev runs

`nix/dev/go-packages.toml` holds the Go packages and build targets `looprail-dev` runs: each Go check's packages and filters, the generator, the site generator, the binary's build target, the demo folder, and the packages whose tests read repo files.

- `looprail-dev` reads it from the checkout on every command. A change that moves a package updates that file and needs no re-entry of the shell.
- Never write a package path into the `.nu` sources.
- `looprail-dev`'s bash, zsh, fish and nu completions are generated at package build: `nix/dev/looprail-dev.nix` writes them with `cli.nu`'s `looprail-dev-completions`, read from the commands' signatures, and `cli.nu` builds the help from them too. A new command or flag completes with no other change.
- `looprail`'s own completions come from `looprail completion bash|zsh|fish|nushell` in `internal/cli/completion.go`, whose scripts ask the binary and walk its registry to complete commands, flags and values; the flake's package installs the bash, zsh, fish and nushell scripts.

## Code style

- Few comments. Code should document itself.
- Add a comment only when the code really is unclear, such as a non-obvious reason, a protocol quirk or a race.
- Don't add comments that repeat the code, section banners or doc comments on obvious functions.
- Follow the existing style: short functions, early returns, errors wrapped with `%w`, and user-facing text written plainly.
- Key struct literals for types from other packages, or `go vet` will complain.
- Keep a function's arguments, results and locals from using a package's name.

## Versioning

A version is semver: `YYYY.M.D+<short commit>` for a stable release, such as `2026.12.2+e67c989`, and `YYYY.M.D-dev+<short commit>` for every other build. [`looprail version`](https://looprails.skyg.ca/guide/#command-version) prints one, beside the spec version.

- `nix/packages/version.nix` builds both from the commit's UTC date, without the time or leading zeros, and its short rev, which ends in `-dirty` for an uncommitted tree. `-dev` is a pre-release, so it sorts below the stable version of its date, and the commit is build metadata. `release_test.nu` holds this.
- There is no release counter: a version without `-dev` is stable, and only a release is stamped with one.
- The default `looprail` package carries the `-dev` form, passed with `-X main.version`. A plain `go build` stays `dev`.
- `looprail-release` (`nix/packages/looprail-release.nix`) builds the static binary of each target in `nix/packages/release-targets.json`, stamped with the stable form, and their `SHA256SUMS`. The release attaches its output, and the site's page and `install.sh` download it from the latest release, as [The website](site.md) says.
- Telemetry stays off for `dev`, a `-dev` version and one ending in `-dirty`.
- Don't hardcode a version anywhere.

### Releasing

`.agents/looprails/release.toml` releases looprail from main. Run it in the main checkout, on a clean main, with `gh` logged in. It waits for active CI as described below, then runs `looprail-dev release check|build|publish`.

1. `check` fast-forwards main and finds the last release, the newest GitHub release tagged `looprail-*`, or the `since` input. It stops the run when nothing under `release_paths` in `release.nu` changed since it, when today or HEAD's date has a release already, since there is one stable release a day, or when `main-checks` did not pass on HEAD.
2. Once `check` passes, `notes` has an agent write the notes, `## Features` then `## Fixes and small changes`.
3. Beside `notes`, `build` builds `looprail-release` at HEAD, and fails unless a binary prints a stable version of HEAD.
4. `approve` shows a person the version, the commit, the checksums and the notes. Publishing requires confirmation.
5. `publish` creates the GitHub release on HEAD, tagged `looprail-<YYYY.M.D>` and titled `Looprails <YYYY.M.D>`, marked latest, with the binaries and `SHA256SUMS`. Its body opens with `assets/favicon.svg` beside the name, then the notes. A test holds that file equal to the pages' favicon.

The release does not sync the docs. `looprail-dev release docs` commits and pushes what a docs-sync run left changed on main, when you run one by hand.

The run hands back the release's link and its tag. `publish` creates the release with your `gh`, so it starts `.github/workflows/pages.yml`, which deploys the site from that tag to GitHub Pages, as [The website](site.md#deploying-it) says.

### The start check of the heavy looprails

The ticket workflows check CI before starting work on the target branch. The release workflow checks CI before building. Each uses the latest `main-checks.yml` run on the commit fetched from origin.

- When a run is active, `watch-ci` watches its GitHub Actions run ID locally and signals the sibling wait step `ci-finished`. The wait and watcher each have a two-hour timeout.
- After the wait, or immediately when no run is active, the gate checks the branch commit again. A failed, cancelled or missing run reports the commit and what to do next.
- GitHub starts `main-checks` on pushes to main. For another base, start it with `gh workflow run main-checks.yml --ref <base>`.
- The ticket gate offers retry, skip and stop. The release check requires successful CI to proceed.
- A parent that handles CI passes `check_main = false` to its child. A standalone `ticket-batch` checks CI after approval and before starting its waves.

`ticket-waves` takes `waves` as an array of arrays of issue numbers, such as `[[16,17],[19]]`. Its optional `wave_issues` lists one parent issue per wave in the same order. Both planners return the same wave structure for filed or existing tickets.

## Tests

Run tests through `looprail-dev test <mode>` inside `nix develop`. Outside it `go` is not on the PATH, and the tests that need `claude-agent-acp`, `tsc`, `biome`, `node`, `chromium`, `dbus-daemon`, `zsh`, `fish` or `nushell` (`nu`) skip themselves, so the run proves less. The tests that call outside tools are in [Repository checks](checks.md#harness-contract-tests).

| Mode       | Runs                                                        | Use it                                      |
| ---------- | ----------------------------------------------------------- | ------------------------------------------- |
| `unit`     | `go test ./...` from `looprail/`                            | While editing.                              |
| `affected` | The packages the branch's changes reach.                    | After changing the code. The pre-push hook runs it. |
| `race`     | `affected` with `-race`                                     | To prove a race fix on the test itself.     |
| `all`      | `go test -count=1 ./...`                                    | A full run with nothing from the cache.     |

- `affected` covers the changed packages, everything importing them, and the packages whose tests read a changed file. Those are `read_by_tests` in `nix/dev/go-packages.toml`.
- `affected` runs everything when `go.mod`, `go.sum` or the flake changed.
- Narrow a run with `--run <pattern>`, `--count N` and `-v`, or name packages after the mode.
- Every mode but `race` runs without `-race`. CI runs the tests only under `-race`: `go test -race -count=1` in one job per package that `go list ./...` finds, named `race <package>`, which run side by side. Its `tests (-race)` job passes when every one of them passed. Rerun a failed package's job alone.
- The page's pure decisions, which need no DOM, are TypeScript under `looprail/internal/front/ts/`, with their tests beside them as `<name>.test.js`. `TestPageModulesInNode` runs every `*.test.js` under `ts/` with `node --test`, the compiled scripts loaded through `ts/load.js`, so every mode that runs `render` runs them and a change to the page's scripts reaches them in `affected`. A browser test keeps only the wiring and the geometry that need a real page.

With `--json`, stdout contains one document, `{"tests":[...]}`, with one result per package-qualified top-level test. If `--run` selects one result, stdout contains that object directly. An empty selection gives `{"tests":[]}`.

Each object has `name`, `status` and `report`. A passed test has an empty report, and a failed or skipped test includes its Go output, including subtests. A package that fails to build or fails outside an individual test gets a failure result. Go's exit code is preserved.

`--state` is for a looprail's shell step. It appends each `failed` result to the looprail's `failures` state, and exits 0 even when a test failed. Add `--json` for the document. Without it, the output is what `go test` prints, rebuilt from its events, and comes when the run ends.

Tests stay deterministic under `-race`:

- Call `t.Error` and `t.Fatal` only from the test's own goroutine. Cleanups count. A goroutine sends its result over a channel, and the test checks it. A goroutine that waits uses `waitfor.Until`, which takes no `t`, and sends what it returns.
- Don't add a package-level var as a knob for tests. Put the value on the struct, or in an unexported option that defaults to the production constant.
- `cli.Run` reads the environment and the working directory once, as an `environ`, and passes it to the commands that take one, such as `mcp` and `list`. Such a command reads its variables, `HOME` and `NO_COLOR` among them, from the `environ`, and resolves a relative `--project` against the `environ`'s working directory. `list` takes the project as `--project`, with `--dir` its deprecated alias.
- Code below such a command takes the variables as an argument, as `supervisor.Config.Env` and `notify.ResolveIn` do, rather than calling `os.Getenv` or `os.UserHomeDir`. A test gives such a command its own `environ` instead of calling `t.Setenv` or `t.Chdir`, which keep it from calling `t.Parallel()`. A process the test starts gets them as its `cmd.Env` and `cmd.Dir`.
- Wait for background work with `waitfor.WaitFor`, which fails the test when it times out. Never use a hand-written loop, a fixed sleep, or one read straight after a related event.
- A harness whose work outlives the test registers a `t.Cleanup` after `t.TempDir()` that settles the work and waits for it within a bound. Otherwise the work can write after the dir is gone, or hang the test.
- Prove a race fix with `looprail-dev test race --run <Test> --count 20 <pkg>`. One passing run proves nothing.

Tests stay small and few. What costs time is what a test starts: each fake agent, runner or MCP server is the test binary started again. `looprail-dev test race` and each of CI's race jobs set `GORACE=atexit_sleep_ms=0`, since otherwise each such child that exits 0 sleeps a second before it exits.

- Test a rule with a unit test of the function that decides it. Keep an integration or end-to-end test only for what the whole path alone proves: that the parts are wired together, what a person sees, or a contract with a real tool. One such test per path is enough.
- Group slow integration tests that check the same path into one test, a table of cases over one fixture, rather than a test each. A case that only changes the input to a decision belongs in that decision's unit test.
- Start a process once per test, not once per case, when one per test proves the same.
- A test that runs `doctor` or starts harnesses fakes `PATH`, so it never starts what the machine has installed.
- Before adding an integration test, look for one that already builds the same fixture, and add the case there.

## Generated files

The two JSON Schemas, `looprail/looprail.schema.json` and `looprail/looprail-std.schema.json`, are the only generated files. `looprail/cmd/looprail-gen` writes them, and `looprail-dev gen` runs it. Run it after a change to a schema's source, commit what it rewrites, and never edit a schema by hand.

[`nix/dev/generated-files.toml`](../../nix/dev/generated-files.toml) lists each with the source it is generated from. `looprail-dev scope` reads it to refuse a plan that names a generated file, and `looprail-dev gen --help` points to it.

- `TestTheManifestListsWhatTheGeneratorWrites`, in `looprail/cmd/looprail-gen/`, fails when the manifest and what the generator writes differ, or when it writes a page. A change that makes the generator write a new file adds its entry there.
- `looprail-dev gen --check` fails when generating would change a tracked file, or add, remove or rewrite an untracked one. [The generated check](checks.md#the-generated-check) holds each schema to what `looprail spec` prints.
- `looprail/looprail-std.schema.json`, which `looprail spec --std` prints, is the JSON Schema of the protocol's lines, from the files of `internal/protocol/events` through its `schema.go`. Each line's type is reflected, and each field's doc becomes its description. A field with no doc, or a doc of no field, fails the generator. Run `nix/dev/std-schema-models.sh` by hand after a change to a line's shape. It needs `uv`, and fails when `datamodel-codegen` cannot make pydantic models from the schema, or types as `Any` a field the schema gives a shape. CI does not run it.

The spec and the reference are no files. `looprail spec` serves the spec's pages from memory, and the site's build makes both into its Spec page, as [The spec page](site.md#the-spec-page) says. Link either by its address on the site, such as `https://looprails.skyg.ca/guide/#cli`.

- Each reference page is built from its template in `looprail/sitegen/guide/pages/`. A template holds a page's prose, such as each README's and the telemetry page's, so edit the template to change it.
- The MCP pages take each tool's summary and details from `internal/front/mcpserver/catalog.go`, its arguments from the `jsonschema` tags of the handler inputs, and the run states from `States()`. The protocol pages take one file per event and per reply of `internal/protocol/events`, with its summary, details, field descriptions and example. The telemetry page takes the event structs and their `desc` tags, `Envelope` and `ErrorClasses` from `internal/telemetry/events.go`.
- The command line's index and the page per command take each command's summary, details, arguments, flags and exit codes from its node of the registry in `internal/cli`, as `looprail help --json` prints it, through the templates `cli.md.tmpl` and `command.md.tmpl`.
- `lrinfo` holds the one Markdown renderer, goldmark as CommonMark and GitHub's tables, strikethrough, task lists and bare links. The site's pages and the Spec page render through it: `sitegen/guide` passes its own `Link`, which turns a link into the page's anchor and records each that goes nowhere. It names each heading with the one slug, `internal/anchor`'s, which `specdoc` writes its links with too, so a link the spec checks goes to an id the page has.
- The Spec page keeps a link only to a section of the page or a web address, and shows any other link as its text. Of raw HTML it draws only an `<a id>` anchor, a slot, and an `<img>` of a diagram on a line of its own between blank lines, and drops or escapes the rest.

The spec's pages are built from the templates of `internal/docgen/specdoc/pages/`, keyed by the paths below:

- `README.md` is the index, from `pages/index.md.tmpl`.
- Each subject has a page, from `pages/<name>.md.tmpl`.
- Each step kind has a page, from `pages/kinds/<kind>.md.tmpl`, under a header generated from `spec.KindFields`. A new kind with no template fails `specdoc`, naming it.
- Each rule group has a page, `rules/<group>.md`, generated whole. A new group needs its line in `groupDescs`, or `specdoc` fails naming it.
- Write a link as `#anchor` wherever its heading is. Anchors are unique across the pages, and `specdoc` fails on a link that goes nowhere.
- Each field table and each example section is shown exactly once across the pages.

A new load check adds a rule, in `internal/spec/rules.go` or `internal/spec/tmpl/rules.go`, and an example in `internal/docgen/specdoc` that breaks only that rule. `specdoc` fails, naming the field or rule, when a description or example is missing.

### Proposals in the code

[LRP-0000](../../looprail/lrp/proposals/0000-spec-proposals.md) sets out what an LRP covers and its life. In the code:

- An LRP is `looprail/lrp/proposals/<NNNN>-<slug>.md`, and a migration guide `looprail/lrp/migrations/<version>.md`. The binary embeds both, so `looprail spec` and the MCP tools serve them.
- The spec version is `spec.Version`. `looprail/lrp` holds the one spec-version parser and order: `Version`, `ParseVersion`, `Version.Compare` and `CompareVersionStrings`. `internal/spec`, `internal/spec/migrate`, `internal/runner` and `internal/front/mcpserver` use them.
- A new or changed field or kind needs an entry in `spec.SinceTable`, keyed by its place (`KindPlace(kind)` for a kind). The entry names the LRP and the spec version, which must match the LRP's `since` once it is implemented. The implementing pull request adds these entries along with the `spec.Version` bump.

`specdoc` puts each LRP and guide into the spec's pages, with an index of the LRPs and a changelog of the implemented ones by version. It adds the LRP's number to each heading of its body, and a guide's version to each of its headings, so their anchors stay unique across the spec. It fails on two LRPs with one number, an unknown status or type, an implemented LRP with no `since`, a breaking LRP with no migration guide, and a guide that names an LRP that does not exist. It also fails on:

- a field or kind with no `since` entry;
- a `since` that names an LRP that is missing, or is neither implemented nor accepted;
- a `since` whose version differs from the LRP's `since`;
- a `spec.Version` lower than the highest `since`;
- an LRP that supersedes itself, or names in `supersedes` an LRP whose status is not `superseded`;
- a `superseded` LRP that no LRP names in `supersedes`;
- a breaking LRP whose guide does not list it;
- a guide that lists an LRP that is not breaking, or whose `migration` is another version;
- a guide whose `from` is not below its `to`;
- a guide with no `## Steps` section, or whose `## Steps` lists no step;
- a step with no fix id, or a fix id that is not lowercase words and digits joined by `-`;
- a step with no mark, no colon after its mark, or a mark that is neither `automatic` nor `by hand`;
- two steps of one guide with the same fix id.

The pull request of a breaking LRP, a MAJOR version, holds, beside the LRP and the `spec.Version` bump:

- the guide, `looprail/lrp/migrations/<version>.md`, with a fix id and a mark on each step, as above;
- the migrator, `internal/spec/migrate/v<version>.go`, registered in `migrators`, with a [fix](../../site/mds/glossary.md#fix) per step of the guide: the same ids, marks and order;
- a `before` and `after` pair per fix, in TOML and JSON, under `internal/spec/migrate/testdata/<version>/<fix id>/`, which that fix alone turns one into the other;
- a corpus under `testdata/<version>/corpus/`, the repo's looprails copied from main before the change, and their copies moved by hand under `testdata/<version>/moved/`.

A change with nothing mechanical still ships a migrator, whose fixes are all by hand, so the offer names each place. A MINOR or PATCH version has no guide and no migrator. The current loader loads only the output of the last hop, the latest migrator. An earlier migrator writes a spec it no longer reads, so its own pairs alone check it, and a released migrator's test data is frozen. The `lrp` check fails on a change to that frozen data and runs the `internal/spec/migrate` tests, which fail on a missing migrator, fix or pair, as [The lrp check](checks.md#the-lrp-check) says.

## Which doc to update

Update the matching doc in the same change.

| A change to | Updates |
| ----------- | ------- |
| The looprail file format, as [LRP-0000](../../looprail/lrp/proposals/0000-spec-proposals.md#what-an-lrp-covers) bounds it | Its sources, `internal/spec/` and `internal/docgen/specdoc/`, from which `looprail spec` and the site's Spec page build the spec's pages; and a proposal, an LRP, in `looprail/lrp/proposals/`, as LRP-0000 sets out. |
| The format, in a breaking way | Also a migration guide in `looprail/lrp/migrations/`, and its migrator in `internal/spec/migrate/` with its test data, as [Proposals in the code](#proposals-in-the-code) lists. `specdoc` fails on a breaking LRP with no guide, and the `lrp` check on a guide with no migrator. |
| How looprail implements the format: the CLI, the front ends, the run folder, logs, events, telemetry, scheduling, process control or the operator's internals | No LRP. The rows below, and the user doc for the behaviour. |
| The `--std` line protocol or the MCP tools | Their sources, from which the site builds the reference with the templates of `looprail/sitegen/guide/pages/`: the protocol's from `internal/protocol/events/`, the MCP tools' from `internal/front/mcpserver/`, telemetry's from `internal/telemetry/` and the command line's from `internal/cli/`. No LRP. |
| A command, its flags or its exit codes | Its node in the registry of `internal/cli`, from which the site builds [Command line](https://looprails.skyg.ca/guide/#cli) |
| What a run shows or how it is answered | [Running a looprail](../../site/mds/running.md) for the ways to run one and what each shows. [Run control](../../site/mds/run-control.md) for answering a failure, changing a step for one run with `--set`, the limits across runs and agent steps during a run |
| The run folder, checkpoints, `runs` or `status` | [The run folder](../../site/mds/run-folder.md) |
| Install or upgrade | [Installing looprail](../../site/mds/install.md), which Docs shows |
| A setting of `~/.looprail/config.toml`: its key, default, source order or who may write the file | [Configuration](../../site/mds/configuration.md), and the key in `internal/userconfig/schema.go` |
| A harness or provider looprail knows | [Setting up agents](../../site/mds/agent-setup.md) |
| A telemetry event, field, switch, file or env var | [Telemetry](https://looprails.skyg.ca/guide/#telemetry), from the sources under [Generated files](#generated-files): an event or field is its struct's `desc` tag, and the rest is the page's template. |
| A check or a contract test | [Repository checks](checks.md) |
| The site: Home, Docs' recipes, the cheat sheet, its build or what it publishes | [The website](site.md), and the page's sources as [Updating the docs](updating-docs.md#1-find-the-file-to-edit) says |
| A term the docs use | [Glossary](../../site/mds/glossary.md) |
| Looprail in `docs/examples/`, or quickstart runs | [Examples](../../site/mds/examples.md), and [Quick start](../../site/mds/quickstart.md) when it changes what `tidy` prints |
| A rule for agents | `AGENTS.md` when it holds for every agent. Otherwise the skill in `.agents/skills/` for the persona or the job it belongs to |

Designs that aren't built yet live as GitHub issues. When you build one, move what it describes into the docs above, and let the pull request close the issue.
