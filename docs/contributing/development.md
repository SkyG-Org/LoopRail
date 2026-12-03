# Development

This page covers working on this repo's code: the environment, where code goes, code style, versioning, tests, generated files and which doc a change updates. The rules an agent follows are in [AGENTS.md](../../AGENTS.md) and the skills it names, and the checks in [Repository checks](checks.md).

## Environment

`nix develop` (`nix/dev/shell.nix`) is the development environment. The flake provides every tool needed to build, test and run the code, so use it rather than system tools.

- `looprail-dev` is on the PATH inside `nix develop`. It wraps the day-to-day commands: `check`, `hook`, `auto-fix`, `lint`, `test`, `gen`, `run` and `demo`.
- `looprail-dev --help` lists the commands, and `looprail-dev <use> --help` a use's.
- Entering it registers the repo's Git hooks, as [Git hooks](checks.md#git-hooks) says.
- On Linux it provides the `chromium` the browser tests run. It is wrapped with `DBUS_SESSION_BUS_ADDRESS=disabled:`, so its launches stay off the desktop's session bus, whose `xdg-desktop-portal` leaks memory on each one.
- It also provides `dbus-daemon`, which the notifier's test starts as a private session bus with no services, so no test reaches the desktop.

The other `looprail-dev` commands are the steps of the looprails in `.agents/looprails/`:

| Commands | Looprail | What the looprail does |
| -------- | -------- | ---------------------- |
| `merge start`, `merge settle` | `merge-main.toml` | Merges origin/main into the branch, as `looprail-dev merge --help` says. With `resolve`, the coder fixes what the merge leaves and commits it, instead of handing it back |
| `ticket pr`, `ticket read`, `worktree add`, `worktree remove`, `branch commit`, `pr open`, `pr merge`, `pr scrap` | `single-ticket.toml` | Takes an issue from a new worktree to its merged pull request |
| `scope read`, `scope print`, `scope issues`, `scope link` | `plan-waves.toml` | Scopes a task into waves of parallel tasks. With `create_issue`, files them as a parent issue with sub-issues |
| `wave open`, `wave close`, `wave report` | `wave-tickets.toml` | Runs single-ticket on every ticket of a wave at once, and starts the next wave only once every ticket before it has landed |
| `pr open --base`, `pr merge --close`, `wave open --base`, `worktree remove --into` | `single-ticket-wave.toml` | Runs one issue that is too big for one coder as waves of sub-issues, into a `ticket/<issue>/<slug>` branch |
| `followup list`, `followup check`, `followup items`, `followup close`, `followup report` | `merge-followups.toml` | Merges the open follow-ups on the Looprails: Roadmap project into fewer issues |
| `fix-main status`, `fix-main push`, `fix-main report` | `ci-fix.toml` | Reads main-checks on main's last commit, and when it failed fixes it and pushes the fix straight to main |
| `decide audit-diff`, `decide audit`, `decide diff`, `decide docs` | `review.toml`, `docs-sync.toml` | Review sorts each finding with the Jev decision model, and docs-sync asks it whether the change makes a doc out of date |

**single-ticket.**

- It opens the draft pull request before the code loop, with an empty commit when the branch has none, and pushes the work to it.
- When the issue already has an open pull request, into any branch, it asks a person whether to reuse it.
- On reuse, merge-main.toml with `resolve` merges the base in and the coder resolves the conflicts. single-ticket then continues on that branch, and moves the pull request to the base.
- On new, it closes that pull request and deletes its branch, on origin and locally, with its worktree. Then it starts afresh.
- It files its follow-ups with `file-issue.toml`, which needs only `gh`, `jq` and a key of the Jev decision model, and puts every issue it files on the Looprails: Roadmap project.
- `worktree add --issue <n> --title <t>` records the issue in the local git config keys `branch.<branch>.issueNumber` and `branch.<branch>.issueTitle`. `worktree remove` drops them with the branch.
- Every commit `looprail-dev` makes on such a branch reads `(issue-<n>): <title> - <message> (#<n>)`, or `(issue-<n>): <title> (#<n>)` when the message is the title. That covers the work, the docs sync and the pull request's merge commit into the base.
- A merge of origin/main into the branch keeps git's default message. A branch with no recorded issue keeps the message as given.

**The waves.**

- wave-tickets takes the `waves` that plan-waves files, such as `16,17;19,20,21`. Given the `wave_issues` plan-waves files, such as `15;18`, it closes each wave's issue once every ticket of the wave has landed. `wave report` writes its report.
- single-ticket-wave makes the issue's waves sub-issues of it, and runs the tasks into the ticket branch through the same files with a `base`. The draft pull request of that branch is the only one that closes the issue.
- GitHub closes no issue for a merge into a branch other than main. So `pr open --base` links a task's branch to its issue, for the issue's Development box. `pr merge --close` closes the task issue when its pull request merges into the ticket branch.
- A task is landed once its issue is closed or its pull request is merged (`wave open --base`). Its worktree goes once it is on that branch (`worktree remove --into`).

**merge-followups.**

- It verifies each follow-up's findings against a detached checkout of origin/main, and groups the ones that still apply into what one pull request can do.
- Once a person agrees, it files each group as a needs-scoping issue through file-issue.toml, with `ask_on_duplicates` false.
- It closes the follow-ups it merged as not planned, and those whose findings no longer apply as completed. It writes a report to `.tmp/merge-followups/`.

**ci-fix.**

- Run it on demand in a checkout of the repo, with `gh` logged in and a push to main allowed. Nothing schedules it.
- `fix-main status` fetches origin/main and reads the latest `main-checks` run on its last commit. Green stops the run. Pending (not run yet, queued or running) and cancelled skip it without waiting, and the next run checks that commit again.
- On a red run it checks the commit out on a detached HEAD in `.worktrees/ci-fix`, and hands the fixer the failed jobs, the lines that name a failure and the end of each failed job's log.
- Each round is the fixer, then `auto-fix.toml` and `checks.toml`. A failure sends the run back to the fixer, for three rounds at most.
- `fix-main push` commits and pushes straight to main only when every check passed, the fixer changed something and origin/main is still the commit checked. The push is never forced. It then removes the checkout. Otherwise it pushes nothing and keeps the checkout.
- `fix-main report` hands back the outcome (`green`, `pending`, `cancelled`, `fixed` or `unfixed`), the commit checked, the CI state, the rounds used and the pushed commit, or why nothing was pushed and what each round tried.

**The Jev decision model.**

- `file-issue.toml` rates an issue's effort, priority and readiness, `review.toml` sorts each finding, and `docs-sync.toml` asks whether a change makes a doc out of date, through the decision model `jev`: TypeSafe, then OpenRouter, then opencode. Set `TYPESAFE_API_KEY`, `OPENROUTER_API_KEY` or `OPENCODE_API_KEY` first; with none, the decision step fails and asks a person.
- A `ready` or an `ignore` below a confidence of 0.8 counts as Needs Scoping or optional_fix, and so does a finding left unanswered. An answer below 0.1 skips the docs investigator. A diff over 200000 bytes is left out of the audit, and goes to the investigator unasked. These cutoffs are provisional until a replay of past runs calibrates them: the readiness one is in `file-issue.toml`, the others in `nix/dev/looprail-dev/decide.nu`.

**Temp files and diffs.**

- Inside a looprail run, `looprail-dev` keeps its temp files, and `go`'s, in the run's `TMPDIR` and `GOTMPDIR`. Every looprail of `.agents/looprails/` declares them in `[config.tmpdirs]` ([Where the temp folders go](../guide/run-folder.md#where-the-temp-folders-go)).
- Outside a run it keeps them in the checkout's scratch folder, `lrt/<hash of the checkout path>` under `$XDG_CACHE_HOME` or `~/.cache`, rather than the `/tmp` tmpfs. It makes that folder on first use. `looprail-dev scratch` prints it, for the commands run outside `looprail-dev`.
- `looprail-dev diff [remote/branch]` fetches the named branch (default `origin/main`) and prints a patch from its merge base with HEAD to the current worktree. It includes committed changes, staged and unstaged edits, and non-ignored untracked files. Each invocation uses a temporary index.

`looprail-dev` runs the main checkout's `nix/dev/looprail-dev/*.nu` on every call, so a running looprail, the MCP server and an open shell all pick up a change to them on the next call. The main checkout is the one the worktrees hang off, found through `git rev-parse --git-common-dir`.

- The launcher, `nix/dev/looprail-dev-launcher.sh`, picks the scripts, and `looprail-dev check tooling` tests its choice.
- A change to the scripts in the main checkout, pulled or edited, committed or not, takes effect on the next call.
- A worktree runs main's scripts too, which match main's looprail files, and its own edits do not change the checks that judge it. To try a branch's scripts, set `LOOPRAIL_DEV_SRC=<worktree>/nix/dev/looprail-dev`. A folder with no `main.nu` fails the call.
- `LOOPRAIL_DEV_SRC=store` runs the build from when the shell was entered. So does a call in a checkout whose main checkout has no `nix/dev/looprail-dev/main.nu`, such as another repo, or outside any checkout.
- Adding a tool to the dev shell still needs `nix develop` re-entered, or `direnv reload`.

## Where code goes

| Path | Holds |
| ---- | ----- |
| `looprail/` | The Go code, and where `go` commands run. It is the repo's only Go module. |
| `looprail/cmd/looprail` | Only `main`, which calls `internal/cli`. |
| `looprail/cmd/looprail-gen` | The generator of the docs. |
| `looprail/internal/cli` | The commands. |
| `looprail/internal/spec` | The looprail file format. |
| `looprail/internal/spec/schema` | The JSON Schema that an input, an output or a state entry declares: reading it, its load rules, and what the reference checks and the front ends ask of it. It imports nothing of `internal/spec`, which imports it. [Types](../LRPS/types.md) says what an author writes. |
| `looprail/internal/spec/migrate` | The [migrators](../guide/glossary.md#migrator): they edit a looprail file in place, keeping comments and layout. Each breaking version's is `v<version>.go`. It also plans and writes the update of a file and the files it runs. `looprail migrate`, the offer to update and `migrate_looprail` call it. |
| `looprail/internal/askhuman` | The rules of the `ask_human` tool, for its bridge, the front ends, the MCP server and the operator: question kinds, the form schema subset, checking an answer, the legacy `ask` and `choices`, the tool's result, attachments and uploads. It imports nothing under `internal/run/` or `internal/front/`. |
| `looprail/internal/agent/` | The agent harnesses and sessions. |
| `looprail/internal/run/` | Running a looprail. |
| `looprail/internal/runner` | The engine side of a run: reading the looprail, checking its harnesses, the inputs, the controls and the run's telemetry. It offers to update the files of an older spec major before the run loads them. It is also the [runner](../guide/glossary.md#runner) process that `run` and the MCP server start. |
| `looprail/internal/procgroup` | The process group each shell command, MCP server and harness runs in, which dies with looprail. |
| `looprail/internal/front/` | The front ends. |
| `looprail/internal/docgen/` | The doc generators: `specdoc` writes `docs/LRPS/` and the schema, and `guidedoc` writes `docs/reference/` and the guide page. |
| `looprail/internal/systemone` | The client for the decision-model providers: their presets and the three wire formats. |
| `looprail/internal/telemetry` | The anonymous usage telemetry: its switches, events, queue and background sender. |
| `looprail/internal/notify` | The desktop notifier of a run: its settings, the classifier that turns `--std` events into notifications, the rate-limited dispatcher, and a D-Bus sink on Linux. It imports `front/events` and nothing under `internal/run/`. [Notifications](../guide/notifications.md) says what a person sees. |
| `looprail/internal/browser` | Opening a page in the person's browser, for `render`, `run --web` and the notifier's click. |
| `looprail/internal/front/icons` | The run's status icons, which the live page's tab and the notifier show. |
| `looprail/internal/scripting` | The Starlark engine the operator's scripts run in: validation, and in-process runs under limits, with only the language's built-ins. A copy of `safeg/scripting` from safety-harness that may diverge from it. |
| `looprail/bgtask`, `looprail/lrinfo` | Outside `internal/`, because another repo imports them. |
| `nix/`, `flake.nix` | The Nix files. |
| `nix/dev/looprail-dev/` | `looprail-dev`: one nushell module per use, and the helpers several uses share in `shared.nu`. |
| `.githooks/` | The Git hooks, which call `looprail-dev hook`; [Git hooks](checks.md#git-hooks) covers them. |
| `README.md`, `docs/` | The docs. |
| `site/` | The landing page, which [The website](site.md) covers. |

- Each package does one job. Put new code where its job is, and don't create a package for a single function.
- Packages under `looprail/internal/` stay internal. A front end may import `internal/askhuman`.
- `internal/runner` imports no front end but `front/std`: a front end attaches to the runner through `internal/front/attach`. `looprail-dev check parity` fails on an import of `front/web` or `front/tui`. The runner runs the notifier beside its events.
- `internal/cli` runs no looprail in its own process: every mode of `run` starts the runner with `runner.Start` and attaches to it. `looprail-dev check parity` fails on a call of `runner.Run` there.
- A front end reads what an event points to, such as a step's log or the operator's note, through `internal/front/content`, which may import `run/logs`, `run/rundir` and `run/operator` so the front end does not.
- The lines of the `--std` protocol are the types of `internal/front/events`, which imports nothing under `internal/run/`. A new event or reply is one new file there, which registers itself in the protocol's table. `internal/front/std` turns the engine's types into them, and `internal/front/design` builds the `design` event from a loaded file, for `front/std` and for `render`'s page, which draws a file's `[state]` from it.
- `internal/front/model` is the view of a run every front end shows. It applies the `--std` events in order, and says what each event changed. It holds the run, its design, its steps with their items and attempts, the open requests, the limits and the operator.
- The model keeps pointers to logs, never their content, and imports `front/events` and nothing under `internal/run/`.
- A front end that follows a runner wraps itself in `attach.Adapter`. That applies each event to a model and hands the model, the change and the content reader on. It lives in `front/attach`, so the model never reaches `internal/run/` through `front/content`.
- A new field of an event is consumed or ignored, with a reason, in the model's declaration in `internal/front/parity/coverage_test.go`, or `looprail-dev check parity` fails.
- A new element of the live page, named by its `data-el`, or a new pane of the TUI needs its entry in `internal/front/parity.toml`, or `looprail-dev check parity` fails. A command that follows a run reaches its front end through `attachFront` in `internal/cli/follow.go`. [Front-end parity](checks.md#front-end-parity) says what the tests compare.
- Shared test waits go in `internal/waitfor`.
- A test that runs git, itself or through the code it tests, calls `gittest.Isolate` from `internal/gittest` first. Otherwise, run from a Git hook, it inherits `GIT_DIR`, `GIT_INDEX_FILE` and the other variables that point git at the outer repository, and writes to that repository's index.
- Headless Chromium for a page's tests goes through `internal/front/render/browsertest`. A test binary starts one Chromium on the first page a test opens and drives it with chromedp, and the `TestMain` of each package that opens pages calls `browsertest.Run`, which stops it when the tests end.
- Each page opens in a tab of a browser context of its own, so pages share no storage unless a test opens them in one `browsertest.NewProfile`, as a reload does. Dark mode and reduced motion are emulated per tab with `browsertest.Dark` and `browsertest.ReducedMotion`, never set as browser flags.
- A page test that shares no files, server or global state calls `t.Parallel()`. At most half of `GOMAXPROCS` tabs, and at least two, run at once. Under `-race` or with `CI` set, two tabs run at once, and a tab gets 8 times its virtual time budget in real time rather than 4.5.
- ACP test helpers go in `internal/agent/acptest`.
- System One test helpers, with the fake server, go in `internal/systemone/systemonetest`.
- Telemetry test helpers, with the fake collector, go in `internal/telemetry/telemetrytest`. The `TestMain` of a package whose code records events sets `LOOPRAIL_TELEMETRY=off`.
- A test turns telemetry on with `telemetrytest.On`, which bounds each send to half a second, in the test and in the binaries it starts. `telemetrytest.Terminal` makes one writer count as a terminal, so the test sees the notice. The tests of telemetry's hard rules across every collector reply are in `internal/cli/telemetry_e2e_test.go`.
- Desktop notifications are off in a Go test binary, the runners it starts included, so no test reaches the desktop. A test that checks what a run notifies sets `LOOPRAIL_NOTIFY_TEST_SINK` (`notify.EnvTestSink`) to a file, which the runner appends each notification to as a JSON line, as `internal/cli/notify_test.go` does.

### The packages looprail-dev runs

`nix/dev/go-packages.toml` holds the Go packages and build targets `looprail-dev` runs: each Go check's packages and filters, the generator, the binary's build target, the demo folder, and the packages whose tests read repo files.

- `looprail-dev` reads it from the checkout on every command. A change that moves a package updates that file and needs no re-entry of the shell.
- Never write a package path into the `.nu` sources.
- A `looprail-dev` use with one action of its own is a top-level command. Others nest their commands, as `export def "main hook pre-commit"`.
- After adding or renaming a mode or flag, update the completions in `nix/dev/completions/` and the `looprail-dev` skill.

## Code style

- Few comments. Code should document itself.
- Add a comment only when the code really is unclear, such as a non-obvious reason, a protocol quirk or a race.
- Don't add comments that repeat the code, section banners or doc comments on obvious functions.
- Follow the existing style: short functions, early returns, errors wrapped with `%w`, and user-facing text written plainly.
- Key struct literals for types from other packages, or `go vet` will complain.
- Keep a function's arguments, results and locals from using a package's name.

## Versioning

A version is semver: `YYYY.M.D+<short commit>` for a stable release, such as `2026.12.2+e67c989`, and `YYYY.M.D-dev+<short commit>` for every other build. [`looprail version`](../reference/cli/version.md) prints one, beside the spec version.

- `nix/packages/version.nix` builds both from the commit's UTC date, without the time or leading zeros, and its short rev, which ends in `-dirty` for an uncommitted tree. `-dev` is a pre-release, so it sorts below the stable version of its date, and the commit is build metadata. `release_test.nu` holds this.
- There is no release counter: a version without `-dev` is stable, and only a release is stamped with one.
- The default `looprail` package carries the `-dev` form, passed with `-X main.version`. A plain `go build` stays `dev`.
- `looprail-release` (`nix/packages/looprail-release.nix`) builds the static binary of each target in `nix/packages/release-targets.json`, stamped with the stable form, and their `SHA256SUMS`. The release attaches its output, and the site's page and `install.sh` download it from the latest release, as [The website](site.md) says.
- Telemetry stays off for `dev`, a `-dev` version and one ending in `-dirty`.
- Don't hardcode a version anywhere.

### Releasing

`.agents/looprails/release.toml` releases looprail from main. Run it in the main checkout, on a clean main, with `gh` logged in. Its shell steps are `looprail-dev release check|build|publish`.

1. `check` fast-forwards main and finds the last release, the newest GitHub release tagged `looprail-*`, or the `since` input. It stops the run when nothing under `release_paths` in `release.nu` changed since it, when today or HEAD's date has a release already, since there is one stable release a day, or when `main-checks` did not pass on HEAD.
2. Once `check` passes, `notes` has an agent write the notes, `## Features` then `## Fixes and small changes`.
3. Beside `notes`, `build` builds `looprail-release` at HEAD, and fails unless a binary prints a stable version of HEAD.
4. `approve` shows a person the version, the commit, the checksums and the notes. On stop, nothing is published.
5. `publish` creates the GitHub release on HEAD, tagged `looprail-<YYYY.M.D>` and titled `Looprails <YYYY.M.D>`, marked latest, with the binaries and `SHA256SUMS`. Its body opens with `assets/favicon.svg` beside the name, then the notes. A test holds that file equal to the pages' favicon.

The release does not sync the docs. `looprail-dev release docs` commits and pushes what a docs-sync run left changed on main, when you run one by hand.

The run hands back the release's link and its tag. `publish` creates the release with your `gh`, so it starts `.github/workflows/pages.yml`, which deploys the site from that tag to GitHub Pages, as [The website](site.md#deploying-it) says.

## Tests

Run tests through `looprail-dev test <mode>` inside `nix develop`. Outside it `go` is not on the PATH, and the tests that need `claude-agent-acp`, `tsc`, `node`, `chromium` or `dbus-daemon` skip themselves, so the run proves less. The tests that call outside tools are in [Repository checks](checks.md#harness-contract-tests).

| Mode       | Runs                                                        | Use it                                      |
| ---------- | ----------------------------------------------------------- | ------------------------------------------- |
| `unit`     | `go test ./...` from `looprail/`                            | While editing.                              |
| `affected` | The packages the branch's changes reach.                    | After changing the code. The pre-push hook runs it. |
| `race`     | `affected` with `-race`                                     | To prove a race fix on the test itself.     |
| `all`      | `go test -count=1 ./...`                                    | A full run with nothing from the cache.     |

- `affected` covers the changed packages, everything importing them, and the packages whose tests read a changed file. Those are `read_by_tests` in `nix/dev/go-packages.toml`.
- `affected` runs everything when `go.mod`, `go.sum` or the flake changed.
- Narrow a run with `--run <pattern>`, `--count N` and `-v`, or name packages after the mode.
- The page's pure scripts, such as `live-notes-model.js`, `line-fit.js` and `live-trail-names.js` in `looprail/internal/front/render/assets/js/`, hold the decisions that need no DOM and export themselves for Node. Their tests are `nodetest/*.test.js` there, run with `node --test` by `TestPageModulesInNode`, so every mode that runs the `render` package runs them and a change to the page's scripts reaches them in `affected`. A browser test keeps only the wiring and the geometry that need a real page.

With `--json`, stdout contains one document, `{"tests":[...]}`, with one result per package-qualified top-level test. If `--run` selects one result, stdout contains that object directly. An empty selection gives `{"tests":[]}`.

Each object has `name`, `status` and `report`. A passed test has an empty report, and a failed or skipped test includes its Go output, including subtests. A package that fails to build or fails outside an individual test gets a failure result. Go's exit code is preserved.

`--state` is for a looprail's shell step. It appends each `failed` result to the looprail's `failures` state, and exits 0 even when a test failed. Add `--json` for the document. Without it, the output is what `go test` prints, rebuilt from its events, and comes when the run ends.

Tests stay deterministic under `-race`:

- Call `t.Error` and `t.Fatal` only from the test's own goroutine. Cleanups count. A goroutine sends its result over a channel, and the test checks it. A goroutine that waits uses `waitfor.Until`, which takes no `t`, and sends what it returns.
- Don't add a package-level var as a knob for tests. Put the value on the struct, or in an unexported option that defaults to the production constant.
- Wait for background work with `waitfor.WaitFor`, which fails the test when it times out. Never use a hand-written loop, a fixed sleep, or one read straight after a related event.
- A harness whose work outlives the test registers a `t.Cleanup` after `t.TempDir()` that settles the work and waits for it within a bound. Otherwise the work can write after the dir is gone, or hang the test.
- Prove a race fix with `looprail-dev test race --run <Test> --count 20 <pkg>`. One passing run proves nothing.

Tests stay small and few. What costs time is what a test starts: each fake agent, runner or MCP server is the test binary started again. `looprail-dev test race` and CI's race step set `GORACE=atexit_sleep_ms=0`, since otherwise each such child that exits 0 sleeps a second before it exits.

- Test a rule with a unit test of the function that decides it. Keep an integration or end-to-end test only for what the whole path alone proves: that the parts are wired together, what a person sees, or a contract with a real tool. One such test per path is enough.
- Group slow integration tests that check the same path into one test, a table of cases over one fixture, rather than a test each. A case that only changes the input to a decision belongs in that decision's unit test.
- Start a process once per test, not once per case, when one per test proves the same.
- A test that runs `doctor` or starts harnesses fakes `PATH`, so it never starts what the machine has installed.
- Before adding an integration test, look for one that already builds the same fixture, and add the case there.

## Generated files

Run `looprail-dev gen` after a change to the source of a generated file, and commit what it rewrites. Never edit an output by hand.

[`nix/dev/generated-files.toml`](../../nix/dev/generated-files.toml) lists every file and folder the generator writes, each with the source it is generated from. It lists apart the hand-written files that hold a marked copy of a generated part, which a change may still edit outside the markers.

`looprail-dev scope` reads the manifest to refuse a plan that names a generated file, and `looprail-dev gen --help` points to it. A test in `looprail/cmd/looprail-gen/` fails when the manifest and what the generator writes differ, so a change that makes the generator write a new file or folder adds its entry there.

- Each page of `docs/reference/` is written whole, from its template in `internal/docgen/guidedoc/pages/`. A template holds a page's prose, such as each README's and the telemetry page's, so edit the template to change it.
- The MCP pages take each tool's summary and details from `internal/front/mcpserver/catalog.go`, its arguments from the `jsonschema` tags of the handler inputs, and the run states from `States()`. The protocol pages take one file per event and per reply of `internal/front/events`, with its summary, details, field descriptions and example. The telemetry page takes the event structs and their `desc` tags, `Envelope` and `ErrorClasses` from `internal/telemetry/events.go`.
- The command line's index and the page per command take each command's summary, details, arguments, flags and exit codes from `internal/cli`, as `looprail help --json` prints it, from the templates `internal/docgen/guidedoc/pages/cli.md.tmpl` and `command.md.tmpl`.
- The marked copies show the files of `docs/examples/`. The generator loads each looprail there, and fails on one that does not load.
- `looprail-dev gen pages` writes only `docs/looprail.html`, from the user docs, the diagrams in `assets/diagrams/` and the generated files, laid out by `internal/docgen/guidedoc`. Git ignores it.
- `lrinfo` renders the guide page's Markdown with goldmark as CommonMark and GitHub's tables, strikethrough, task lists and bare links. The site's build, `nix build .#looprail-site`, generates the page again, as [The website](site.md) says.
- The page keeps a link only to a section of the page or a web address, and shows any other link as its text. Of raw HTML it draws only an `<a id>` anchor, a slot, and an `<img>` of a diagram on a line of its own between blank lines, and drops or escapes the rest.
- Run `looprail-dev gen pages --watch` to build `docs/looprail.html` locally and rebuild it as you edit its sources. If generation fails, fix the source and the watcher retries on save. Press Ctrl-C to stop.
- `looprail-dev gen --check` fails when generating would change a tracked file, or add, remove or rewrite an untracked one.
- The generator writes every page of `docs/LRPS/` and `docs/reference/`, and removes one it no longer writes. Add a new page to Git, and commit a removed one.
- `TestSpecMatchesTheCommittedFiles` and `TestGeneratedGuideIsCurrent` fail when a committed file is stale, missing or extra: the first for `docs/LRPS/`, the second for `docs/reference/`. They never read `docs/looprail.html`: the tests of the page build it in memory.

The spec's pages:

- `README.md` is the index, from `pages/index.md.tmpl`.
- Each subject has a page, from `pages/<name>.md.tmpl`.
- Each step kind has a page, from `pages/kinds/<kind>.md.tmpl`, under a header generated from `spec.KindFields`. A new kind with no template fails the generator, naming it.
- Each rule group has a page, `rules/<group>.md`, generated whole. A new group needs its line in `groupDescs`, or the generator fails naming it.
- Write a link as `#anchor` wherever its heading is. Anchors are unique across the pages, and the generator fails on a link that goes nowhere.
- Each field table and each example section is shown exactly once across the pages.

A new load check adds a rule, in `internal/spec/rules.go` or `internal/spec/tmpl/rules.go`, and an example in `internal/docgen/specdoc` that breaks only that rule. The generator fails, naming the field or rule, when a description or example is missing.

### Proposals in the code

[LRP-0000](../LRPS/proposals/0000.md) sets out what an LRP covers and its life. In the code:

- An LRP is `internal/spec/lrp/proposals/<NNNN>-<slug>.md`, and a migration guide `internal/spec/lrp/migrations/<version>.md`. The binary embeds both, so `looprail spec` and the MCP tools serve them.
- The spec version is `spec.Version`.
- A new or changed field or kind needs an entry in `spec.SinceTable`, keyed by its place (`KindPlace(kind)` for a kind). The entry names the LRP and the spec version, which must match the LRP's `since` once it is implemented. The implementing pull request adds these entries along with the `spec.Version` bump.

The generator writes each LRP and guide into the spec's pages, with an index of the LRPs and a changelog of the implemented ones by version. It adds the LRP's number to each heading of its body, and a guide's version to each of its headings, so their anchors stay unique across the spec. It fails on two LRPs with one number, an unknown status or type, an implemented LRP with no `since`, a breaking LRP with no migration guide, and a guide that names an LRP that does not exist. It also fails on:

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
- a step with no mark, or a mark that is neither `automatic` nor `by hand`;
- two steps of one guide with the same fix id.

The pull request of a breaking LRP, a MAJOR version, holds, beside the LRP and the `spec.Version` bump:

- the guide, `internal/spec/lrp/migrations/<version>.md`, with a fix id and a mark on each step, as above;
- the migrator, `internal/spec/migrate/v<version>.go`, registered in `migrators`, with a [fix](../guide/glossary.md#fix) per step of the guide: the same ids, marks and order;
- a `before` and `after` pair per fix, in TOML and JSON, under `internal/spec/migrate/testdata/<version>/<fix id>/`, which that fix alone turns one into the other;
- a corpus under `testdata/<version>/corpus/`, the repo's looprails copied from main before the change, and their copies moved by hand under `testdata/<version>/moved/`.

A change with nothing mechanical still ships a migrator, whose fixes are all by hand, so the offer names each place. A MINOR or PATCH version has no guide and no migrator. The current loader loads only the output of the last hop, the latest migrator. An earlier migrator writes a spec it no longer reads, so its own pairs alone check it, and a released migrator's test data is frozen. The `lrp` check fails on a change to that frozen data and runs the `internal/spec/migrate` tests, which fail on a missing migrator, fix or pair, as [The lrp check](checks.md#the-lrp-check) says.

## Which doc to update

Update the matching doc in the same change.

| A change to | Updates |
| ----------- | ------- |
| The looprail file format, as [LRP-0000](../LRPS/proposals/0000.md#what-an-lrp-covers-lrp-0000) bounds it | Its sources under [Generated files](#generated-files), which write `docs/LRPS/`, and a proposal, an LRP, in `internal/spec/lrp/proposals/`. LRP-0000 sets out the process. |
| The format, in a breaking way | Also a migration guide in `internal/spec/lrp/migrations/`, and its migrator in `internal/spec/migrate/` with its test data, as [Proposals in the code](#proposals-in-the-code) lists. The generator fails on a breaking LRP with no guide, and the `lrp` check on a guide with no migrator. |
| How looprail implements the format: the CLI, the front ends, the run folder, logs, events, telemetry, scheduling, process control or the operator's internals | No LRP. The rows below, and the user doc for the behaviour. |
| The `--std` line protocol or the MCP tools | Their sources under [Generated files](#generated-files), which write `docs/reference/protocol/` and `docs/reference/mcp/`. No LRP. |
| A command, its flags or its exit codes | [Command line](../reference/cli/README.md) |
| What a run shows or how it is answered | [Running a looprail](../guide/running.md) for the ways to run one and what each shows. [Run control](../guide/run-control.md) for answering a failure, changing a step for one run with `--set`, the limits across runs and agent steps during a run |
| The run folder, checkpoints, `runs` or `status` | [The run folder](../guide/run-folder.md) |
| Install or upgrade | [Installing looprail](../guide/looprail-install.md) |
| A harness or provider looprail knows | [Setting up agents](../guide/agent-setup.md) |
| A telemetry event, field, switch, file or env var | [Telemetry](../reference/telemetry.md), from the sources under [Generated files](#generated-files): an event or field is its struct's `desc` tag, and the rest is the page's template. |
| A check or a contract test | [Repository checks](checks.md) |
| The landing page, or what the site publishes | [The website](site.md) |
| A term the docs use | [Glossary](../guide/glossary.md) |
| A looprail in `docs/examples/`, or what the quickstart runs | [Worked examples](../guide/examples.md), and [Your first looprail](../guide/quickstart.md) when it changes what `tidy` prints |
| A rule for agents | `AGENTS.md` when it holds for every agent. Otherwise the skill in `.agents/skills/` for the persona or the job it belongs to |

Designs that aren't built yet live as GitHub issues. When you build one, move what it describes into the docs above, and let the pull request close the issue.
